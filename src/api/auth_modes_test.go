package api

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/OpenFactorioServerManager/factorio-server-manager/bootstrap"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// setupAuthTest installs a fresh user database, session store and auth policy
// and restores the previous globals afterwards.
func setupAuthTest(t *testing.T, cfg bootstrap.Config) {
	t.Helper()

	oldDB, oldStore, oldCfg := auth.db, sessionStore, authCfg
	t.Cleanup(func() { auth.db, sessionStore, authCfg = oldDB, oldStore, oldCfg })

	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "test.db")), nil)
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&User{}))
	closeOnCleanup(t, db)
	auth.db = db
	cfg.CookieEncryptionKey = base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	sessionStore, err = newSessionStore(cfg)
	require.NoError(t, err)

	authCfg, err = newAuthSettings(cfg)
	require.NoError(t, err)
}

func protectedHandler() http.Handler {
	return AuthMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("user=" + currentUsername(r)))
	}))
}

func do(h http.Handler, remote string, headers map[string]string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", "/api/config", nil)
	req.RemoteAddr = remote
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func proxyConfig() bootstrap.Config {
	return bootstrap.Config{
		AuthMode:          bootstrap.AuthModeProxy,
		ProxyAuthHeader:   "Remote-User",
		ProxyTrustedCIDRs: []string{"10.1.0.0/16", "::1"},
	}
}

func TestAuthLocalUnchanged(t *testing.T) {
	setupAuthTest(t, bootstrap.Config{AuthMode: bootstrap.AuthModeLocal})
	require.NoError(t, auth.addUser(User{Username: "bob", Password: "pw", Role: "admin"}))
	h := protectedHandler()

	// no session: rejected; a proxy header is ignored in local mode
	assert.Equal(t, http.StatusUnauthorized, do(h, "10.1.0.5:1234", map[string]string{"Remote-User": "bob"}).Code)

	// valid session cookie
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/", nil)
	session, err := sessionStore.Get(req, "authentication")
	require.NoError(t, err)
	session.Values["username"] = "bob"
	require.NoError(t, session.Save(req, rec))
	cookie := rec.Result().Cookies()[0]

	res := do(h, "192.0.2.1:99", nil, cookie)
	assert.Equal(t, http.StatusOK, res.Code)
	assert.Equal(t, "user=bob", res.Body.String())

	// session of a deleted user is not accepted
	require.NoError(t, auth.db.Unscoped().Where("username = ?", "bob").Delete(&User{}).Error)
	assert.NotEqual(t, http.StatusOK, do(h, "192.0.2.1:99", nil, cookie).Code)
}

func TestAuthProxyTrustedHeader(t *testing.T) {
	setupAuthTest(t, proxyConfig())
	h := protectedHandler()

	res := do(h, "10.1.2.3:5555", map[string]string{"Remote-User": "alice"})
	assert.Equal(t, http.StatusOK, res.Code)
	assert.Equal(t, "user=alice", res.Body.String())

	// user was auto-created as admin, only once
	has, err := auth.hasUser("alice")
	require.NoError(t, err)
	assert.True(t, has)
	assert.Equal(t, http.StatusOK, do(h, "[::1]:5555", map[string]string{"Remote-User": "alice"}).Code)
	users, _ := auth.listUsers()
	require.Len(t, users, 1)
	assert.Equal(t, "admin", users[0].Role)

	// trusted proxy but no / invalid header
	assert.Equal(t, http.StatusUnauthorized, do(h, "10.1.2.3:5555", nil).Code)
	assert.Equal(t, http.StatusUnauthorized, do(h, "10.1.2.3:5555", map[string]string{"Remote-User": "  "}).Code)
}

func TestAuthProxySpoofedHeaderRejected(t *testing.T) {
	setupAuthTest(t, proxyConfig())
	h := protectedHandler()

	for _, remote := range []string{"192.0.2.9:1", "10.2.0.1:1", "127.0.0.1:80", "garbage"} {
		res := do(h, remote, map[string]string{"Remote-User": "admin"})
		assert.Equal(t, http.StatusUnauthorized, res.Code, remote)
		assert.NotContains(t, res.Body.String(), "user=", remote)
	}
	// X-Forwarded-For must not make an untrusted peer trusted
	res := do(h, "192.0.2.9:1", map[string]string{"Remote-User": "admin", "X-Forwarded-For": "10.1.0.1"})
	assert.Equal(t, http.StatusUnauthorized, res.Code)

	users, _ := auth.listUsers()
	assert.Empty(t, users, "no user may be created from a spoofed header")
}

func TestAuthProxyRequiresTrustedCIDRs(t *testing.T) {
	_, err := newAuthSettings(bootstrap.Config{AuthMode: bootstrap.AuthModeProxy})
	assert.Error(t, err)
}

func TestAuthNoneIsOpen(t *testing.T) {
	setupAuthTest(t, bootstrap.Config{AuthMode: bootstrap.AuthModeNone})
	res := do(protectedHandler(), "192.0.2.1:1", nil)
	assert.Equal(t, http.StatusOK, res.Code)
	assert.Equal(t, "user=", res.Body.String())
}

func TestUserStatusAndLocalOnlyPerMode(t *testing.T) {
	status := func(t *testing.T, h http.Handler, remote string, hdr map[string]string) (int, currentLoginResponse) {
		rec := do(AuthMiddleware(http.HandlerFunc(GetCurrentLogin)), remote, hdr)
		var out currentLoginResponse
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}

	setupAuthTest(t, bootstrap.Config{AuthMode: bootstrap.AuthModeNone})
	code, st := status(t, nil, "192.0.2.1:1", nil)
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, "none", st.AuthMode)
	assert.NotEmpty(t, st.Username)

	setupAuthTest(t, proxyConfig())
	code, st = status(t, nil, "10.1.0.1:1", map[string]string{"Remote-User": "carol"})
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, "carol", st.Username)
	assert.Equal(t, "proxy", st.AuthMode)
	assert.Empty(t, st.Password)
	code, _ = status(t, nil, "192.0.2.1:1", map[string]string{"Remote-User": "carol"})
	assert.Equal(t, http.StatusUnauthorized, code)

	// login and password handlers are disabled outside local mode
	rec := httptest.NewRecorder()
	localOnly(LoginUser)(rec, httptest.NewRequest("POST", "/api/login", nil))
	assert.Equal(t, http.StatusForbidden, rec.Code)
}

func TestCrossSiteRejectedOutsideLocal(t *testing.T) {
	setupAuthTest(t, bootstrap.Config{AuthMode: bootstrap.AuthModeNone})
	req := httptest.NewRequest("POST", "/api/server/start", nil)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	rec := httptest.NewRecorder()
	protectedHandler().ServeHTTP(rec, req)
	assert.Equal(t, http.StatusForbidden, rec.Code)
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	rec = httptest.NewRecorder()
	protectedHandler().ServeHTTP(rec, req)
	assert.Equal(t, http.StatusOK, rec.Code)
}

func TestProxy401CarriesAuthMode(t *testing.T) {
	setupAuthTest(t, proxyConfig())
	for remote, reason := range map[string]string{"10.1.0.1:1": "missing_header", "192.0.2.1:1": "untrusted_peer"} {
		rec := do(AuthMiddleware(http.HandlerFunc(GetCurrentLogin)), remote, nil)
		assert.Equal(t, http.StatusUnauthorized, rec.Code)
		var body map[string]string
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		assert.Equal(t, "proxy", body["auth_mode"])
		assert.Equal(t, "Remote-User", body["header"])
		assert.Equal(t, reason, body["reason"])
	}
}
