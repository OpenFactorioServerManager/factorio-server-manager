package api

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OpenFactorioServerManager/factorio-server-manager/bootstrap"
	"github.com/OpenFactorioServerManager/factorio-server-manager/factorio"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------- helpers

func routerServer(t *testing.T, cfg bootstrap.Config) *httptest.Server {
	t.Helper()
	setupAuthTest(t, cfg)
	srv := httptest.NewServer(NewRouter())
	t.Cleanup(srv.Close)
	return srv
}

// noRedirect is a client that reports redirects instead of following them.
func noRedirect() *http.Client {
	return &http.Client{
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func req(t *testing.T, c *http.Client, method, url, body string, hdr map[string]string) (int, string) {
	t.Helper()
	r, err := http.NewRequest(method, url, strings.NewReader(body))
	require.NoError(t, err)
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	resp, err := c.Do(r)
	require.NoError(t, err)
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// protectedPaths lists every route that must sit behind the auth middleware.
func protectedRoutes() []Route {
	routes := append([]Route{}, apiRoutes...)
	for _, p := range []string{"/saves", "/mods", "/server-settings", "/game-settings", "/console", "/logs", "/user-management", "/help", "/ws"} {
		routes = append(routes, Route{Name: "page " + p, Method: "GET", Pattern: p})
	}
	return routes
}

func routePath(r Route) string {
	p := r.Pattern
	if !isPagePath(r) {
		p = "/api" + p
	}
	for _, v := range []string{"{save}", "{mod}", "{modpack}"} {
		p = strings.ReplaceAll(p, v, "x")
	}
	return p
}

func isPagePath(r Route) bool { return strings.HasPrefix(r.Name, "page ") }

func addLocalUser(t *testing.T, name, pw string) {
	t.Helper()
	require.NoError(t, auth.addUser(User{Username: name, Password: pw, Role: "admin"}))
}

// ------------------------------------------------- every route, every mode

func TestRouterLocalModeRejectsAnonymousOnAllProtectedRoutes(t *testing.T) {
	srv := routerServer(t, bootstrap.Config{AuthMode: bootstrap.AuthModeLocal})
	c := noRedirect()
	for _, r := range protectedRoutes() {
		code, _ := req(t, c, r.Method, srv.URL+routePath(r), "{}", nil)
		assert.Equal(t, http.StatusUnauthorized, code, "%s %s", r.Method, routePath(r))
	}
}

func TestRouterLocalModeIgnoresProxyHeader(t *testing.T) {
	srv := routerServer(t, bootstrap.Config{AuthMode: bootstrap.AuthModeLocal, ProxyAuthHeader: "Remote-User", ProxyTrustedCIDRs: []string{"127.0.0.0/8"}})
	addLocalUser(t, "alice", "pw")
	code, _ := req(t, noRedirect(), "GET", srv.URL+"/api/user/status", "", map[string]string{"Remote-User": "alice"})
	assert.Equal(t, http.StatusUnauthorized, code)
}

func TestRouterProxyUntrustedPeerRejectedOnAllRoutes(t *testing.T) {
	// the test client connects from 127.0.0.1, which is not trusted here
	srv := routerServer(t, proxyCfg("10.0.0.0/8"))
	c := noRedirect()
	for _, r := range protectedRoutes() {
		code, body := req(t, c, r.Method, srv.URL+routePath(r), "{}", map[string]string{
			"Remote-User": "admin", "X-Forwarded-For": "10.1.2.3", "X-Real-IP": "10.1.2.3", "Forwarded": "for=10.1.2.3",
		})
		assert.Equal(t, http.StatusUnauthorized, code, "%s %s", r.Method, routePath(r))
		if r.Pattern != "/ws" {
			assert.Contains(t, body, `"untrusted_peer"`, "%s %s", r.Method, routePath(r))
		}
	}
	assert.EqualValues(t, 0, userCount(t), "spoofed requests must not create users")
}

func proxyCfg(cidrs ...string) bootstrap.Config {
	return bootstrap.Config{AuthMode: bootstrap.AuthModeProxy, ProxyAuthHeader: "Remote-User", ProxyTrustedCIDRs: cidrs}
}

func TestRouterProxyTrustedPeer(t *testing.T) {
	srv := routerServer(t, proxyCfg("127.0.0.0/8", "::1"))
	c := noRedirect()
	h := map[string]string{"Remote-User": "alice"}

	code, body := req(t, c, "GET", srv.URL+"/api/user/status", "", h)
	assert.Equal(t, http.StatusOK, code)
	var st currentLoginResponse
	require.NoError(t, json.Unmarshal([]byte(body), &st))
	assert.Equal(t, "alice", st.Username)
	assert.Equal(t, "admin", st.Role)
	assert.Equal(t, "proxy", st.AuthMode)
	assert.Empty(t, st.Password)

	// user management belongs to the local user database
	code, _ = req(t, c, "GET", srv.URL+"/api/user/list", "", h)
	assert.Equal(t, http.StatusForbidden, code)

	// header missing
	code, body = req(t, c, "GET", srv.URL+"/api/user/status", "", nil)
	assert.Equal(t, http.StatusUnauthorized, code)
	assert.Contains(t, body, `"missing_header"`)
}

func TestRouterProxyCustomHeaderName(t *testing.T) {
	cfg := proxyCfg("127.0.0.0/8")
	cfg.ProxyAuthHeader = "X-Authentik-Username"
	srv := routerServer(t, cfg)
	c := noRedirect()

	code, _ := req(t, c, "GET", srv.URL+"/api/user/status", "", map[string]string{"Remote-User": "alice"})
	assert.Equal(t, http.StatusUnauthorized, code, "the default header is not used when another one is configured")
	code, body := req(t, c, "GET", srv.URL+"/api/user/status", "", map[string]string{"x-authentik-username": "bob"})
	assert.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, `"bob"`)
}

func TestRouterLocalOnlyRoutesForbiddenOutsideLocal(t *testing.T) {
	localOnlyReqs := []struct{ method, path, body string }{
		{"GET", "/api/user/list", ""},
		{"POST", "/api/login", `{"username":"alice","password":"x"}`},
		{"POST", "/api/user/add", `{"username":"mallory","password":"x","role":"admin"}`},
		{"POST", "/api/user/remove", `{"username":"alice"}`},
		{"POST", "/api/user/password", `{"old_password":"a","new_password":"b","new_password_confirmation":"b"}`},
	}
	for name, cfg := range map[string]bootstrap.Config{
		"proxy": proxyCfg("127.0.0.0/8"),
		"none":  {AuthMode: bootstrap.AuthModeNone},
	} {
		t.Run(name, func(t *testing.T) {
			srv := routerServer(t, cfg)
			require.NoError(t, auth.ensureProxyUser("alice"))
			before := userCount(t)
			for _, r := range localOnlyReqs {
				code, _ := req(t, noRedirect(), r.method, srv.URL+r.path, r.body, map[string]string{"Remote-User": "alice"})
				assert.Equal(t, http.StatusForbidden, code, r.path)
			}
			assert.Equal(t, before, userCount(t), "no user may be added or removed")
		})
	}
}

func TestRouterNoneModeIsOpenWithSyntheticAdmin(t *testing.T) {
	srv := routerServer(t, bootstrap.Config{AuthMode: bootstrap.AuthModeNone})
	c := noRedirect()
	code, body := req(t, c, "GET", srv.URL+"/api/user/status", "", nil)
	assert.Equal(t, http.StatusOK, code)
	var st currentLoginResponse
	require.NoError(t, json.Unmarshal([]byte(body), &st))
	assert.Equal(t, "none", st.AuthMode)
	assert.Equal(t, "admin", st.Role)
	assert.NotEmpty(t, st.Username)
	assert.EqualValues(t, 0, userCount(t), "none mode creates no users")

	for _, r := range protectedRoutes() {
		// the protected GET routes below are side-effect free; do not execute the others
		if strings.HasPrefix(r.Name, "page ") && r.Pattern != "/ws" {
			code, _ := req(t, c, r.Method, srv.URL+routePath(r), "", nil)
			assert.NotEqual(t, http.StatusUnauthorized, code, routePath(r))
			assert.NotEqual(t, http.StatusSeeOther, code, routePath(r))
		}
	}
}

func TestRouterLocalLoginPasswordLogoutFlow(t *testing.T) {
	srv := routerServer(t, bootstrap.Config{AuthMode: bootstrap.AuthModeLocal})
	addLocalUser(t, "bob", "pw1")
	jar, _ := cookiejar.New(nil)
	c := noRedirect()
	c.Jar = jar

	code, _ := req(t, c, "POST", srv.URL+"/api/login", `{"username":"bob","password":"wrong"}`, nil)
	assert.Equal(t, http.StatusUnauthorized, code)

	code, _ = req(t, c, "POST", srv.URL+"/api/login", `{"username":"bob","password":"pw1"}`, nil)
	require.Equal(t, http.StatusOK, code)

	code, body := req(t, c, "GET", srv.URL+"/api/user/status", "", nil)
	assert.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, `"auth_mode":"local"`)
	assert.Contains(t, body, `"username":"bob"`)
	assert.NotContains(t, body, "pw1")
	assert.Contains(t, body, `"password":""`)

	// the password change uses the authenticated user from the middleware
	code, _ = req(t, c, "POST", srv.URL+"/api/user/password", `{"old_password":"wrong","new_password":"pw2","new_password_confirmation":"pw2"}`, nil)
	assert.Equal(t, http.StatusUnauthorized, code)
	code, _ = req(t, c, "POST", srv.URL+"/api/user/password", `{"old_password":"pw1","new_password":"pw2","new_password_confirmation":"pw2"}`, nil)
	assert.Equal(t, http.StatusOK, code)
	assert.Error(t, auth.checkPassword("bob", "pw1"))
	assert.NoError(t, auth.checkPassword("bob", "pw2"))

	code, _ = req(t, c, "GET", srv.URL+"/api/logout", "", nil)
	assert.Equal(t, http.StatusOK, code)
	code, _ = req(t, c, "GET", srv.URL+"/api/user/status", "", nil)
	assert.Equal(t, http.StatusUnauthorized, code)
}

// ------------------------------------------------------------- websocket

func wsDial(t *testing.T, srv *httptest.Server, hdr http.Header) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	u := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
	d := websocket.Dialer{HandshakeTimeout: 5 * time.Second}
	return d.Dial(u, hdr)
}

func wsExpect(t *testing.T, srv *httptest.Server, hdr http.Header, wantOK bool, msg string) {
	t.Helper()
	conn, resp, err := wsDial(t, srv, hdr)
	if wantOK {
		require.NoError(t, err, msg)
		conn.Close()
		return
	}
	require.Error(t, err, msg)
	require.NotNil(t, resp, msg)
	assert.Equal(t, http.StatusUnauthorized, resp.StatusCode, msg)
}

func TestWebsocketLocalMode(t *testing.T) {
	srv := routerServer(t, bootstrap.Config{AuthMode: bootstrap.AuthModeLocal})
	addLocalUser(t, "bob", "pw")
	wsExpect(t, srv, nil, false, "no session")

	jar, _ := cookiejar.New(nil)
	c := noRedirect()
	c.Jar = jar
	code, _ := req(t, c, "POST", srv.URL+"/api/login", `{"username":"bob","password":"pw"}`, nil)
	require.Equal(t, http.StatusOK, code)
	u, _ := url.Parse(srv.URL)
	var cookie []string
	for _, ck := range jar.Cookies(u) {
		cookie = append(cookie, ck.Name+"="+ck.Value)
	}
	wsExpect(t, srv, http.Header{"Cookie": cookie}, true, "valid session")
	wsExpect(t, srv, http.Header{"Remote-User": {"bob"}}, false, "proxy header must not work in local mode")
}

func TestWebsocketProxyMode(t *testing.T) {
	srv := routerServer(t, proxyCfg("127.0.0.0/8"))
	wsExpect(t, srv, http.Header{"Remote-User": {"alice"}}, true, "trusted peer with header")
	wsExpect(t, srv, nil, false, "trusted peer without header")

	srv2 := routerServer(t, proxyCfg("10.0.0.0/8"))
	wsExpect(t, srv2, http.Header{"Remote-User": {"alice"}}, false, "untrusted peer with header")
	wsExpect(t, srv2, http.Header{"Remote-User": {"alice"}, "X-Forwarded-For": {"10.0.0.1"}}, false, "X-Forwarded-For must be ignored")
}

func TestWebsocketNoneMode(t *testing.T) {
	srv := routerServer(t, bootstrap.Config{AuthMode: bootstrap.AuthModeNone})
	wsExpect(t, srv, nil, true, "none mode is open")
}

// ----------------------------------------------------- CIDR / unit checks

func TestFromTrustedProxy(t *testing.T) {
	s, err := newAuthSettings(proxyCfg("10.1.0.0/16", "192.168.5.7", "2001:db8::/32", "::1"))
	require.NoError(t, err)
	cases := map[string]bool{
		"10.1.2.3:4000":         true,
		"10.1.255.255:1":        true,
		"10.2.0.1:4000":         false,
		"10.0.255.255:4000":     false,
		"192.168.5.7:80":        true, // bare IP entry
		"192.168.5.8:80":        false,
		"[2001:db8:1::5]:443":   true,
		"[2001:db9::1]:443":     false,
		"[::1]:9":               true,
		"[::2]:9":               false,
		"[::ffff:10.1.0.1]:9":   true, // IPv4-mapped IPv6 matches the IPv4 CIDR
		"[::ffff:10.2.0.1]:9":   false,
		"10.1.2.3":              true, // no port
		"":                      false,
		"garbage":               false,
		"unix:@":                false,
		"example.com:80":        false,
		"[fe80::1%eth0]:80":     false,
		"0.0.0.0:80":            false,
		"127.0.0.1:80":          false,
		"[::ffff:127.0.0.1]:80": false,
		"10.1.0.1:notaport":     true, // host part is still the peer IP
	}
	for remote, want := range cases {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = remote
		r.Header.Set("X-Forwarded-For", "10.1.0.1")
		r.Header.Set("X-Real-IP", "10.1.0.1")
		assert.Equal(t, want, s.fromTrustedProxy(r), remote)
	}
}

func TestNewAuthSettings(t *testing.T) {
	s, err := newAuthSettings(bootstrap.Config{})
	require.NoError(t, err)
	assert.True(t, s.isLocal(), "empty mode means local")

	_, err = newAuthSettings(bootstrap.Config{AuthMode: bootstrap.AuthModeProxy})
	assert.Error(t, err, "proxy needs CIDRs")
	_, err = newAuthSettings(proxyCfg("not-a-cidr"))
	assert.Error(t, err)

	s, err = newAuthSettings(bootstrap.Config{AuthMode: bootstrap.AuthModeNone})
	require.NoError(t, err)
	assert.False(t, s.isLocal())
}

func TestValidProxyUsername(t *testing.T) {
	good := []string{"alice", "Alice Smith", "a@b.example", "üser", strings.Repeat("a", 128)}
	bad := []string{"", strings.Repeat("a", 129), "a\nb", "a\rb", "a\x00b", "a\x7fb", "tab\there"}
	for _, g := range good {
		assert.True(t, validProxyUsername(g), g)
	}
	for _, b := range bad {
		assert.False(t, validProxyUsername(b), "%q", b)
	}
}

func TestProxyUsernameWhitespaceTrimmedAndInvalidRejected(t *testing.T) {
	setupAuthTest(t, proxyCfg("10.1.0.0/16"))
	h := protectedHandler()
	res := do(h, "10.1.0.1:1", map[string]string{"Remote-User": "  carol  "})
	assert.Equal(t, "user=carol", res.Body.String())
	assert.Equal(t, http.StatusUnauthorized, do(h, "10.1.0.1:1", map[string]string{"Remote-User": strings.Repeat("x", 200)}).Code)
	assert.EqualValues(t, 1, userCount(t))
}

func TestProxyUsersMappedByExactName(t *testing.T) {
	setupAuthTest(t, proxyCfg("10.1.0.0/16"))
	h := protectedHandler()
	for _, n := range []string{"alice", "alice", "Alice"} {
		assert.Equal(t, http.StatusOK, do(h, "10.1.0.1:1", map[string]string{"Remote-User": n}).Code)
	}
	assert.EqualValues(t, 2, userCount(t), "names are case-sensitive; same name maps to the same user")
}

func TestEnsureProxyUserConcurrent(t *testing.T) {
	setupAuthTest(t, proxyCfg("10.1.0.0/16"))
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = auth.ensureProxyUser("dave")
		}()
	}
	wg.Wait()
	assert.EqualValues(t, 1, userCount(t))
}

func TestProxyUsersCannotLogInWithPassword(t *testing.T) {
	setupAuthTest(t, proxyCfg("10.1.0.0/16"))
	require.NoError(t, auth.ensureProxyUser("erin"))
	u, err := auth.getUser("erin")
	require.NoError(t, err)
	assert.Empty(t, u.Password, "proxy users get an empty, unusable password")
	for _, pw := range []string{"", "x", "erin"} {
		assert.Error(t, auth.checkPassword("erin", pw), "%q", pw)
	}
}

func TestCrossSiteGuardMatrix(t *testing.T) {
	cases := []struct {
		method, site string
		blocked      bool
	}{
		{"POST", "cross-site", true},
		{"PUT", "cross-site", true},
		{"DELETE", "cross-site", true},
		{"POST", "same-origin", false},
		{"POST", "same-site", false},
		{"POST", "none", false},
		{"POST", "", false}, // non-browser clients send no header
		{"GET", "cross-site", false},
		{"HEAD", "cross-site", false},
		{"OPTIONS", "cross-site", false},
	}
	for name, cfg := range map[string]bootstrap.Config{
		"none":  {AuthMode: bootstrap.AuthModeNone},
		"proxy": proxyCfg("10.1.0.0/16"),
	} {
		for _, c := range cases {
			setupAuthTest(t, cfg)
			r := httptest.NewRequest(c.method, "/api/x", nil)
			r.RemoteAddr = "10.1.0.1:1"
			r.Header.Set("Remote-User", "alice")
			if c.site != "" {
				r.Header.Set("Sec-Fetch-Site", c.site)
			}
			rec := httptest.NewRecorder()
			protectedHandler().ServeHTTP(rec, r)
			if c.blocked {
				assert.Equal(t, http.StatusForbidden, rec.Code, "%s %s %s", name, c.method, c.site)
			} else {
				assert.Equal(t, http.StatusOK, rec.Code, "%s %s %s", name, c.method, c.site)
			}
		}
	}

	// the guard is not applied in local mode (cookie auth keeps its previous behavior)
	setupAuthTest(t, bootstrap.Config{AuthMode: bootstrap.AuthModeLocal})
	r := httptest.NewRequest("POST", "/api/x", nil)
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	rec := httptest.NewRecorder()
	protectedHandler().ServeHTTP(rec, r)
	assert.Equal(t, http.StatusUnauthorized, rec.Code, "rejected for the missing session, not for the guard")
}

func TestCrossSiteGuardRunsBeforeProxyAuth(t *testing.T) {
	setupAuthTest(t, proxyCfg("10.1.0.0/16"))
	r := httptest.NewRequest("POST", "/api/x", nil)
	r.RemoteAddr = "10.1.0.1:1"
	r.Header.Set("Remote-User", "mallory")
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	rec := httptest.NewRecorder()
	protectedHandler().ServeHTTP(rec, r)
	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.EqualValues(t, 0, userCount(t), "a blocked cross-site request must not create a user")
}

func TestProxy401Body(t *testing.T) {
	cfg := proxyCfg("10.1.0.0/16")
	cfg.ProxyAuthHeader = "X-Custom-User"
	setupAuthTest(t, cfg)
	rec := do(AuthMiddleware(http.HandlerFunc(GetCurrentLogin)), "10.1.0.1:1", nil)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Contains(t, rec.Header().Get("Content-Type"), "application/json")
	assert.JSONEq(t, `{"auth_mode":"proxy","header":"X-Custom-User","reason":"missing_header"}`, rec.Body.String())

	rec = do(AuthMiddleware(http.HandlerFunc(GetCurrentLogin)), "192.0.2.1:1", map[string]string{"X-Custom-User": "a"})
	assert.JSONEq(t, `{"auth_mode":"proxy","header":"X-Custom-User","reason":"untrusted_peer"}`, rec.Body.String())
}

func TestLocalMode401IsNotProxyJSON(t *testing.T) {
	setupAuthTest(t, bootstrap.Config{AuthMode: bootstrap.AuthModeLocal})
	rec := do(AuthMiddleware(http.HandlerFunc(GetCurrentLogin)), "10.1.0.1:1", nil)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.NotContains(t, rec.Body.String(), "auth_mode", "the frontend must show the login form in local mode")
}

// ------------------------------------------------- lockout / default admin

func TestEnsureLocalAdmin(t *testing.T) {
	t.Run("empty database gets admin", func(t *testing.T) {
		setupAuthTest(t, bootstrap.Config{})
		pw, err := auth.ensureLocalAdmin()
		require.NoError(t, err)
		require.NotEmpty(t, pw)
		assert.NoError(t, auth.checkPassword("admin", pw))
	})
	t.Run("existing login is left alone", func(t *testing.T) {
		setupAuthTest(t, bootstrap.Config{})
		addLocalUser(t, "bob", "secret")
		pw, err := auth.ensureLocalAdmin()
		require.NoError(t, err)
		assert.Empty(t, pw)
		assert.EqualValues(t, 1, userCount(t))
		assert.NoError(t, auth.checkPassword("bob", "secret"))
	})
	t.Run("only passwordless proxy users: admin is created", func(t *testing.T) {
		setupAuthTest(t, proxyCfg("10.1.0.0/16"))
		require.NoError(t, auth.ensureProxyUser("alice"))
		pw, err := auth.ensureLocalAdmin()
		require.NoError(t, err)
		require.NotEmpty(t, pw, "switching back to local must not lock everybody out")
		assert.NoError(t, auth.checkPassword("admin", pw))
		assert.EqualValues(t, 2, userCount(t))
	})
	t.Run("passwordless proxy user named admin gets a password", func(t *testing.T) {
		setupAuthTest(t, proxyCfg("10.1.0.0/16"))
		require.NoError(t, auth.ensureProxyUser("admin"))
		pw, err := auth.ensureLocalAdmin()
		require.NoError(t, err)
		require.NotEmpty(t, pw)
		assert.NoError(t, auth.checkPassword("admin", pw))
		assert.EqualValues(t, 1, userCount(t))
	})
	t.Run("idempotent", func(t *testing.T) {
		setupAuthTest(t, bootstrap.Config{})
		_, err := auth.ensureLocalAdmin()
		require.NoError(t, err)
		pw, err := auth.ensureLocalAdmin()
		require.NoError(t, err)
		assert.Empty(t, pw)
	})
}

// ------------------------------------------------------- session cookie / TLS

func TestNewSessionStoreSecureFlag(t *testing.T) {
	key := "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=" // base64 of 32 bytes
	cases := []struct {
		name string
		cfg  bootstrap.Config
		want bool
	}{
		{"default", bootstrap.Config{}, false},
		{"secure flag", bootstrap.Config{Secure: true}, true},
		{"tls forces secure", bootstrap.Config{TLSCert: "c.pem", TLSKey: "k.pem"}, true},
		{"tls overrides secure=false", bootstrap.Config{Secure: false, TLSCert: "c.pem", TLSKey: "k.pem"}, true},
		{"only cert is not tls", bootstrap.Config{TLSCert: "c.pem"}, false},
	}
	for _, c := range cases {
		c.cfg.CookieEncryptionKey = key
		store, err := newSessionStore(c.cfg)
		require.NoError(t, err, c.name)
		assert.Equal(t, c.want, store.Options.Secure, c.name)
		assert.Equal(t, "/", store.Options.Path, c.name)
		assert.True(t, store.Options.HttpOnly, c.name)
		assert.Equal(t, http.SameSiteLaxMode, store.Options.SameSite, c.name)
	}
	_, err := newSessionStore(bootstrap.Config{CookieEncryptionKey: "!!not base64"})
	assert.Error(t, err)
}

func writeSelfSigned(t *testing.T) (certPath, keyPath string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		IPAddresses:  []net.IP{net.IPv4(127, 0, 0, 1)},
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	require.NoError(t, err)
	keyDer, err := x509.MarshalECPrivateKey(key)
	require.NoError(t, err)
	dir := t.TempDir()
	certPath, keyPath = filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	require.NoError(t, os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600))
	require.NoError(t, os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDer}), 0o600))
	return
}

func TestTLSServerRoundTripWithSecureCookie(t *testing.T) {
	cert, key := writeSelfSigned(t)

	// build the config the way main does: from a conf.json with the TLS settings
	confDir := t.TempDir()
	confPath := filepath.Join(confDir, "conf.json")
	confJSON, _ := json.Marshal(map[string]interface{}{"tls_cert": cert, "tls_key": key, "secure": false})
	require.NoError(t, os.WriteFile(confPath, confJSON, 0o600))
	cfg, err := bootstrap.LoadConfig([]string{"--conf", confPath, "--dir", confDir})
	require.NoError(t, err)
	require.True(t, cfg.TLSEnabled())

	setupAuthTest(t, cfg)
	sessionStore, err = newSessionStore(cfg)
	require.NoError(t, err)
	addLocalUser(t, "bob", "pw")

	pair, err := tls.LoadX509KeyPair(cfg.TLSCert, cfg.TLSKey)
	require.NoError(t, err)
	srv := httptest.NewUnstartedServer(NewRouter())
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{pair}}
	srv.StartTLS()
	defer srv.Close()

	pool := x509.NewCertPool()
	leaf, _ := x509.ParseCertificate(pair.Certificate[0])
	pool.AddCert(leaf)
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, Timeout: 10 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}}

	resp, err := client.Post(srv.URL+"/api/login", "application/json", strings.NewReader(`{"username":"bob","password":"pw"}`))
	require.NoError(t, err)
	resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var sessionCookie *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == "authentication" {
			sessionCookie = c
		}
	}
	require.NotNil(t, sessionCookie)
	assert.True(t, sessionCookie.Secure, "TLS forces the Secure flag even with secure=false")

	// the browser-like jar sends the Secure cookie back over https
	resp, err = client.Get(srv.URL + "/api/user/status")
	require.NoError(t, err)
	resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)

	// the websocket works over wss with the same session
	u := "wss" + strings.TrimPrefix(srv.URL, "https") + "/ws"
	var ck []string
	surl, _ := url.Parse(srv.URL)
	for _, c := range jar.Cookies(surl) {
		ck = append(ck, c.Name+"="+c.Value)
	}
	d := websocket.Dialer{TLSClientConfig: &tls.Config{RootCAs: pool}, HandshakeTimeout: 5 * time.Second}
	conn, _, err := d.Dial(u, http.Header{"Cookie": ck})
	require.NoError(t, err)
	conn.Close()

	// plain HTTP against the TLS port is not served
	plain := &http.Client{Timeout: 5 * time.Second}
	if r2, err := plain.Get("http://" + srv.Listener.Addr().String() + "/api/user/status"); err == nil {
		defer r2.Body.Close()
		assert.NotEqual(t, http.StatusOK, r2.StatusCode)
	}
}

func TestPlainHTTPLoginCookieNotSecureByDefault(t *testing.T) {
	srv := routerServer(t, bootstrap.Config{AuthMode: bootstrap.AuthModeLocal})
	addLocalUser(t, "bob", "pw")
	resp, err := http.Post(srv.URL+"/api/login", "application/json", strings.NewReader(`{"username":"bob","password":"pw"}`))
	require.NoError(t, err)
	resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.NotEmpty(t, resp.Cookies())
	assert.False(t, resp.Cookies()[0].Secure)
}

// ------------------------------------------- integration with admin-only users

func TestSyntheticAndProxyUsersAreAdminsViaIsAdmin(t *testing.T) {
	setupAuthTest(t, bootstrap.Config{AuthMode: bootstrap.AuthModeNone})
	u, err := currentUser(httptest.NewRequest("GET", "/", nil))
	require.NoError(t, err)
	assert.True(t, u.IsAdmin(), "none mode: synthetic user is an admin")

	setupAuthTest(t, proxyCfg("10.1.0.0/16"))
	var got User
	h := AuthMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var err error
		got, err = currentUser(r)
		require.NoError(t, err)
	}))
	assert.Equal(t, http.StatusOK, do(h, "10.1.0.1:1", map[string]string{"Remote-User": "alice"}).Code)
	assert.Equal(t, "alice", got.Username)
	assert.True(t, got.IsAdmin(), "proxy users are admins")

	// no authenticated user without the middleware outside local mode
	_, err = currentUser(httptest.NewRequest("GET", "/", nil))
	assert.Error(t, err)
}

func TestRequireAdminPerMode(t *testing.T) {
	ok := RequireAdmin(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ran")) })
	for name, cfg := range map[string]bootstrap.Config{"none": {AuthMode: bootstrap.AuthModeNone}, "proxy": proxyCfg("10.1.0.0/16")} {
		setupAuthTest(t, cfg)
		rec := do(AuthMiddleware(ok), "10.1.0.1:1", map[string]string{"Remote-User": "alice"})
		assert.Equal(t, http.StatusOK, rec.Code, name)
		assert.Equal(t, "ran", rec.Body.String(), name)
	}

	// a non-admin local user is still refused (#450 rule)
	setupAuthTest(t, bootstrap.Config{AuthMode: bootstrap.AuthModeLocal})
	require.NoError(t, auth.addUser(User{Username: "bob", Password: "pw", Role: RoleUser}))
	srv := httptest.NewServer(NewRouter())
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	c := noRedirect()
	c.Jar = jar
	code, _ := req(t, c, "POST", srv.URL+"/api/login", `{"username":"bob","password":"pw"}`, nil)
	require.Equal(t, http.StatusOK, code)
	code, _ = req(t, c, "GET", srv.URL+"/api/user/list", "", nil)
	assert.Equal(t, http.StatusForbidden, code)
}

func TestLocalAdminRulesWithPasswordlessProxyUsers(t *testing.T) {
	setupAuthTest(t, proxyCfg("10.1.0.0/16"))
	require.NoError(t, auth.ensureProxyUser("alice")) // admin, no password
	require.NoError(t, auth.addUser(User{Username: "bob", Password: "pw", Role: RoleUser}))
	require.NoError(t, auth.addUser(User{Username: "carol", Password: "pw", Role: RoleUser}))

	// the proxy admin cannot log in, so the oldest user *that can* becomes the admin
	_, err := auth.ensureLocalAdmin()
	require.NoError(t, err)
	bob, _ := auth.getUser("bob")
	carol, _ := auth.getUser("carol")
	alice, _ := auth.getUser("alice")
	assert.True(t, bob.IsAdmin(), "oldest user with a password is promoted")
	assert.False(t, carol.IsAdmin())
	assert.True(t, alice.IsAdmin(), "proxy user keeps its role")

	// the passwordless admin does not count as a remaining administrator
	assert.ErrorIs(t, auth.deleteUser("bob"), errLastAdmin)
	// but it can be deleted itself
	assert.NoError(t, auth.deleteUser("alice"))
	has, _ := auth.hasUser("alice")
	assert.False(t, has, "hard delete")
}

func TestPasswordlessOldestUserIsNotPromoted(t *testing.T) {
	setupAuthTest(t, proxyCfg("10.1.0.0/16"))
	// oldest user has no password and no admin role
	require.NoError(t, auth.addUserWithHash(User{Username: "ghost", Password: "", Role: RoleUser}))
	require.NoError(t, auth.addUser(User{Username: "bob", Password: "pw", Role: RoleUser}))
	auth.ensureAdminExists()
	ghost, _ := auth.getUser("ghost")
	bob, _ := auth.getUser("bob")
	assert.False(t, ghost.IsAdmin())
	assert.True(t, bob.IsAdmin())

	// only passwordless users: nobody to promote, ensureAdminExists leaves them alone
	setupAuthTest(t, proxyCfg("10.1.0.0/16"))
	require.NoError(t, auth.addUserWithHash(User{Username: "ghost", Password: "", Role: RoleUser}))
	auth.ensureAdminExists()
	ghost, _ = auth.getUser("ghost")
	assert.False(t, ghost.IsAdmin())
	// ... and ensureLocalAdmin then provides a real admin login
	pw, err := auth.ensureLocalAdmin()
	require.NoError(t, err)
	assert.NoError(t, auth.checkPassword("admin", pw))
	admin, _ := auth.getUser("admin")
	assert.True(t, admin.IsAdmin())
}

func TestSwitchBackToLocalAdminCreatedAsAdminRole(t *testing.T) {
	setupAuthTest(t, proxyCfg("10.1.0.0/16"))
	// a proxy user called admin that was demoted somehow: the lockout fix restores the role
	require.NoError(t, auth.addUserWithHash(User{Username: "admin", Password: "", Role: RoleUser}))
	pw, err := auth.ensureLocalAdmin()
	require.NoError(t, err)
	admin, _ := auth.getUser("admin")
	assert.True(t, admin.IsAdmin())
	assert.NoError(t, auth.checkPassword("admin", pw))
}

// ------------------------------------ #448: StartServer 503 vs. auth modes

func TestStartServerInitFailureRespectsAuthModes(t *testing.T) {
	s := newSecEnv(t)
	require.Error(t, factorio.NewFactorioServer(), "no factorio install in the test env")
	t.Cleanup(func() {
		factorio.SetFactorioServer(factorio.Server{Version: factorio.Version{1, 1, 6, 0}, BaseModVersion: "1.1.6"})
		factorio.ResetInitErrorForTesting()
	})
	t.Cleanup(func() { auth.db.Unscoped().Where("username = ?", "alice").Delete(&User{}) })
	setMode := func(cfg bootstrap.Config) {
		old := authCfg
		t.Cleanup(func() { authCfg = old })
		var err error
		authCfg, err = newAuthSettings(cfg)
		require.NoError(t, err)
	}
	start := func(hdr map[string]string, withCookie bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/api/server/start", strings.NewReader(`{"savefile":"Load Latest"}`))
		r.RemoteAddr = "192.0.2.10:5555"
		for k, v := range hdr {
			r.Header.Set(k, v)
		}
		if withCookie {
			r.AddCookie(s.cookie)
		}
		rec := httptest.NewRecorder()
		s.router.ServeHTTP(rec, r)
		return rec
	}

	// local: the login is required first, then the 503 explains the failed init
	assert.Equal(t, http.StatusUnauthorized, start(nil, false).Code)
	assert.Equal(t, http.StatusServiceUnavailable, start(nil, true).Code)

	// proxy: an untrusted peer is rejected before the handler (no 503 detail leak)
	setMode(proxyCfg("10.0.0.0/8"))
	rec := start(map[string]string{"Remote-User": "alice"}, false)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.NotContains(t, rec.Body.String(), "initialization failed")
	// trusted peer with the header reaches the handler
	setMode(proxyCfg("192.0.2.0/24"))
	assert.Equal(t, http.StatusServiceUnavailable, start(map[string]string{"Remote-User": "alice"}, false).Code)
	assert.Equal(t, http.StatusUnauthorized, start(nil, false).Code)

	// none: open, handler reached
	setMode(bootstrap.Config{AuthMode: bootstrap.AuthModeNone})
	assert.Equal(t, http.StatusServiceUnavailable, start(nil, false).Code)
}
