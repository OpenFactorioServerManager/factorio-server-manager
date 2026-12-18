package api

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"runtime"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/OpenFactorioServerManager/factorio-server-manager/bootstrap"
	"github.com/OpenFactorioServerManager/factorio-server-manager/factorio"
	"github.com/OpenFactorioServerManager/factorio-server-manager/internal/testenv"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Tests for GHSL-2024-309/310/311 and the same bug classes in the other handlers.
// They run against the real router including the auth middleware.

var authOnce sync.Once

type secEnv struct {
	*testenv.Env
	router *mux.Router
	cookie *http.Cookie
	// outside is a directory next to the factorio dir that must never be touched
	outside string
}

func newSecEnv(t *testing.T) *secEnv {
	t.Helper()
	testenv.Restore(t)
	env, err := testenv.Setup(t.TempDir())
	require.NoError(t, err)
	factorio.SetFactorioServer(factorio.Server{Version: factorio.Version{1, 1, 6, 0}, BaseModVersion: "1.1.6"})

	// SetupAuth is global; run it once, against the first test's config
	authOnce.Do(func() {
		dir, err := os.MkdirTemp("", "fsm-auth")
		require.NoError(t, err)
		tmpDirsToClean = append(tmpDirsToClean, dir)
		_, err = testenv.Setup(dir)
		require.NoError(t, err)
		SetupAuth()
		require.NoError(t, auth.addUser(User{Username: "tester", Password: "pw-for-tests", Role: "admin"}))
	})
	// restore this test's config (SetupAuth keeps its own db/session handles)
	_, err = testenv.Setup(env.Dir)
	require.NoError(t, err)

	// the global config points into this test's temp dir; put a still existing one back
	// afterwards so tests that rely on the config from TestMain keep working (-count=N)
	t.Cleanup(restoreBaseConfig)

	s := &secEnv{Env: env, router: NewRouter(), outside: filepath.Join(env.Dir, "outside")}
	require.NoError(t, os.MkdirAll(s.outside, 0o755))

	rec := s.do(t, "POST", "/api/login", `{"username":"tester","password":"pw-for-tests"}`, nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	for _, c := range rec.Result().Cookies() {
		if c.Name == "authentication" {
			s.cookie = c
		}
	}
	require.NotNil(t, s.cookie)
	return s
}

var tmpDirsToClean []string

var (
	baseDirOnce sync.Once
	baseDir     string
)

func restoreBaseConfig() {
	baseDirOnce.Do(func() {
		dir, err := os.MkdirTemp("", "fsm-base")
		if err != nil {
			panic(err)
		}
		baseDir = dir
		tmpDirsToClean = append(tmpDirsToClean, dir)
	})
	if _, err := testenv.Setup(baseDir); err != nil {
		panic(err)
	}
}

func (s *secEnv) do(t *testing.T, method, target, body string, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	return s.doReader(t, method, target, r, hdr, true)
}

func (s *secEnv) doReader(t *testing.T, method, target string, body io.Reader, hdr map[string]string, auth bool) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, body)
	if auth && s.cookie != nil {
		req.AddCookie(s.cookie)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	s.router.ServeHTTP(rec, req)
	return rec
}

func (s *secEnv) upload(t *testing.T, target, field, filename string, content []byte) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	// build the part by hand so the filename reaches the server unmodified
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="%s"`, field, filename))
	h.Set("Content-Type", "application/octet-stream")
	pw, err := mw.CreatePart(h)
	require.NoError(t, err)
	pw.Write(content)
	mw.Close()
	return s.doReader(t, "POST", target, &buf, map[string]string{"Content-Type": mw.FormDataContentType()}, true)
}

func modZip(t *testing.T, name string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(name + "/info.json")
	require.NoError(t, err)
	w.Write([]byte(`{"name":"` + name + `","version":"1.0.0","title":"t","author":"a","factorio_version":"1.1"}`))
	require.NoError(t, zw.Close())
	return buf.Bytes()
}

func (s *secEnv) sentinel(t *testing.T, name string) string {
	t.Helper()
	p := filepath.Join(s.outside, name)
	require.NoError(t, os.WriteFile(p, []byte("sentinel"), 0o644))
	return p
}

func requireSentinel(t *testing.T, p string) {
	t.Helper()
	b, err := os.ReadFile(p)
	require.NoError(t, err, "file outside the managed dirs disappeared: %s", p)
	assert.Equal(t, "sentinel", string(b), "file outside the managed dirs was modified: %s", p)
}

func assertTreeHasNoFile(t *testing.T, root, base string) {
	t.Helper()
	filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err == nil && info.Name() == base {
			t.Errorf("unexpected file %s", p)
		}
		return nil
	})
}

func routeURL(pattern string) string {
	var sb strings.Builder
	in := false
	for _, r := range pattern {
		switch {
		case r == '{':
			in = true
			sb.WriteString("x")
		case r == '}':
			in = false
		case !in:
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

// every API route, the websocket and the page routes need a session
func TestAllRoutesRequireAuthentication(t *testing.T) {
	s := newSecEnv(t)
	require.NotEmpty(t, apiRoutes)
	for _, route := range apiRoutes {
		target := "/api" + routeURL(route.Pattern)
		rec := s.doReader(t, route.Method, target, strings.NewReader(`{}`), nil, false)
		assert.Equal(t, http.StatusUnauthorized, rec.Code, "%s %s is reachable without authentication", route.Method, target)
	}
	for _, p := range []string{"/ws", "/saves", "/mods", "/server-settings", "/game-settings", "/console", "/logs", "/user-management", "/help"} {
		rec := s.doReader(t, "GET", p, nil, nil, false)
		assert.Equal(t, http.StatusUnauthorized, rec.Code, "GET %s is reachable without authentication", p)
	}
	// a forged cookie must not work either
	req := httptest.NewRequest("GET", "/api/saves/list", nil)
	req.AddCookie(&http.Cookie{Name: "authentication", Value: "forged"})
	rec := httptest.NewRecorder()
	s.router.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	// the only open API route is login
	rec = s.doReader(t, "POST", "/api/login", strings.NewReader(`{"username":"tester","password":"wrong"}`), nil, false)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
}

// GHSL-2024-311
func TestModPackCreateTraversal(t *testing.T) {
	s := newSecEnv(t)
	require.NoError(t, os.WriteFile(filepath.Join(s.ModsDir, "backup.zip"), modZip(t, "backup"), 0o644))
	victim := filepath.Join(s.outside, "backups")
	require.NoError(t, os.MkdirAll(victim, 0o755))

	names := []string{
		"../../../../../important/backups",
		"../outside/backups",
		"../outside",
		"..",
		".",
		"a/b",
		victim,
		"..\\outside\\backups",
		"",
	}
	for _, name := range names {
		body, _ := json.Marshal(map[string]string{"name": name})
		rec := s.do(t, "POST", "/api/mods/packs/create", string(body), nil)
		assert.Equal(t, http.StatusBadRequest, rec.Code, "name %q: %s", name, rec.Body.String())
	}
	assertTreeHasNoFile(t, s.outside, "backup.zip")
	assertTreeHasNoFile(t, s.Dir, "mod-list.json") // nothing was initialized outside of mods/modpacks
	for _, dir := range []string{s.Dir, filepath.Join(s.Dir, ".."), s.outside} {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			assert.NotEqual(t, "backup.zip", e.Name())
		}
	}

	// legit names still work
	for _, name := range []string{"test", "my pack", "pack-1.0"} {
		body, _ := json.Marshal(map[string]string{"name": name})
		rec := s.do(t, "POST", "/api/mods/packs/create", string(body), nil)
		require.Equal(t, http.StatusOK, rec.Code, "name %q: %s", name, rec.Body.String())
		_, err := os.Stat(filepath.Join(s.ModPackDir, name, "backup.zip"))
		assert.NoError(t, err)
	}
	rec := s.do(t, "GET", "/api/mods/packs/list", "", nil)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"name":"my pack"`)
}

func createPack(t *testing.T, s *secEnv, name string) {
	t.Helper()
	rec := s.do(t, "POST", "/api/mods/packs/create", fmt.Sprintf(`{"name":%q}`, name), nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
}

// GHSL-2024-309 and GHSL-2024-310, with the exact payloads of the report
func TestModPackPortalInstallPoCs(t *testing.T) {
	s := newSecEnv(t)
	createPack(t, s, "test")
	home := s.sentinel(t, ".bashrc")
	// the PoC walks up from the mod pack dir; plant a target at the same relative place
	target := filepath.Join(s.ModPackDir, "test", "..", "..", "..", "..", ".bashrc")
	_ = target

	payloads := []string{
		`{"downloadUrl":".attacker.com","fileName":"../../../../.bashrc","modName":"test"}`,
		`{"downloadUrl":"@attacker.com/secret#","fileName":"any","modName":"test"}`,
		`{"downloadUrl":"@attacker.com/secret#","fileName":"any.zip","modName":"test"}`,
		`{"downloadUrl":"/download/x/abc","fileName":"../../../../.bashrc","modName":"test"}`,
		`{"downloadUrl":"/download/x/abc","fileName":"../outside/pwn.zip","modName":"test"}`,
		`{"downloadUrl":"/download/x/abc","fileName":"..\\outside\\pwn.zip","modName":"test"}`,
		`{"downloadUrl":"/download/x/abc","fileName":"/etc/cron.d/pwn.zip","modName":"test"}`,
		`{"downloadUrl":"https://attacker.com/download/x/abc","fileName":"a.zip","modName":"test"}`,
		`{"downloadUrl":"//attacker.com/download/x/abc","fileName":"a.zip","modName":"test"}`,
		`{"downloadUrl":"http://mods.factorio.com/download/x/abc","fileName":"a.zip","modName":"test"}`,
		`{"downloadUrl":"/download/../../api/x/abc","fileName":"a.zip","modName":"test"}`,
	}
	for _, p := range payloads {
		rec := s.do(t, "POST", "/api/mods/packs/test/portal/install", p, nil)
		assert.Equal(t, http.StatusBadRequest, rec.Code, "payload %s: %s", p, rec.Body.String())
		// the non-modpack install endpoint shares the bug class
		rec = s.do(t, "POST", "/api/mods/portal/install", p, nil)
		assert.Equal(t, http.StatusBadRequest, rec.Code, "payload %s: %s", p, rec.Body.String())
		// and the update endpoints
		u := strings.NewReplacer("downloadUrl", "downloadUrl", "modName", "modName").Replace(p)
		rec = s.do(t, "POST", "/api/mods/update", u, nil)
		assert.Equal(t, http.StatusBadRequest, rec.Code, "update payload %s: %s", p, rec.Body.String())
		rec = s.do(t, "POST", "/api/mods/packs/test/mod/update", u, nil)
		assert.Equal(t, http.StatusBadRequest, rec.Code, "pack update payload %s: %s", p, rec.Body.String())
	}
	requireSentinel(t, home)
	assertTreeHasNoFile(t, s.Dir, "pwn.zip")
	assertTreeHasNoFile(t, s.Dir, "any")

	// a valid request is accepted by validation and only fails later (no credentials in tests)
	rec := s.do(t, "POST", "/api/mods/packs/test/portal/install",
		`{"downloadUrl":"/download/belt-balancer/5fc1aca2bfe1b005c6943bf1","fileName":"belt-balancer_3.0.0.zip","modName":"belt-balancer"}`, nil)
	if os.Getenv("factorio_username") == "" {
		assert.Equal(t, http.StatusInternalServerError, rec.Code, rec.Body.String())
		assert.Contains(t, rec.Body.String(), "credentials")
	} else {
		// CI with mod portal secrets: the request passes validation and really downloads
		assert.NotEqual(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	}
}

func TestModUploadFileNames(t *testing.T) {
	s := newSecEnv(t)
	createPack(t, s, "test")
	zipData := modZip(t, "belt-balancer")
	outside := s.sentinel(t, "evil.zip")

	for _, route := range []string{"/api/mods/upload", "/api/mods/packs/test/mod/upload"} {
		for _, name := range []string{"..\\..\\outside\\evil.zip", "..\\evil.zip", "C:\\evil.zip", "a\\b.zip", "x.txt", "x"} {
			rec := s.upload(t, route, "mod_file", name, zipData)
			if runtime.GOOS == "windows" && strings.Contains(name, "\\") {
				continue // mime/multipart reduces backslash names to their base name on Windows
			}
			assert.GreaterOrEqual(t, rec.Code, 400, "%s %q: %s", route, name, rec.Body.String())
			assert.Less(t, rec.Code, 500, "%s %q: %s", route, name, rec.Body.String())
		}
		// slash separated names are reduced to their base name by mime/multipart:
		// the file may only ever land inside the target dir
		rec := s.upload(t, route, "mod_file", "../../../outside/evil.zip", zipData)
		requireSentinel(t, outside)
		_ = rec

		rec = s.upload(t, route, "mod_file", "belt-balancer_3.0.0.zip", zipData)
		assert.Equal(t, http.StatusOK, rec.Code, "%s: %s", route, rec.Body.String())
	}
	_, err := os.Stat(filepath.Join(s.ModsDir, "belt-balancer_3.0.0.zip"))
	assert.NoError(t, err)
	_, err = os.Stat(filepath.Join(s.ModPackDir, "test", "belt-balancer_3.0.0.zip"))
	assert.NoError(t, err)

	// fixed-name settings uploads still work and cannot be redirected
	rec := s.upload(t, "/api/mods/upload", "mod_file", "mod-settings.dat", []byte("dat"))
	assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	b, _ := os.ReadFile(filepath.Join(s.ModsDir, "mod-settings.dat"))
	assert.Equal(t, "dat", string(b))
	rec = s.upload(t, "/api/mods/upload", "mod_file", "mod-list.json", []byte(`{"mods":[{"name":"base","enabled":true}]}`))
	assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	rec = s.upload(t, "/api/mods/upload", "mod_file", "../mod-settings.dat", []byte("dat"))
	requireSentinel(t, outside)

	// uploading to a modpack that does not exist must not crash the server
	rec = s.upload(t, "/api/mods/packs/nope/mod/upload", "mod_file", "a.zip", zipData)
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

func TestSaveHandlers(t *testing.T) {
	s := newSecEnv(t)
	secret := s.sentinel(t, "secret.zip")
	secretNoExt := s.sentinel(t, "secret")

	// upload
	rec := s.upload(t, "/api/saves/upload", "savefile", "my save.zip", []byte("PK-data"))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	b, err := os.ReadFile(filepath.Join(s.SavesDir, "my save.zip"))
	require.NoError(t, err)
	assert.Equal(t, "PK-data", string(b))

	for _, name := range []string{"..\\..\\outside\\secret.zip", "..\\x.zip", "C:\\x.zip", "a\\b.zip"} {
		rec = s.upload(t, "/api/saves/upload", "savefile", name, []byte("x"))
		if runtime.GOOS == "windows" {
			continue // mime/multipart reduces backslash names to their base name on Windows
		}
		assert.Equal(t, http.StatusBadRequest, rec.Code, "name %q: %s", name, rec.Body.String())
	}
	rec = s.upload(t, "/api/saves/upload", "savefile", "x.txt", []byte("x"))
	assert.Equal(t, http.StatusUnsupportedMediaType, rec.Code)
	rec = s.upload(t, "/api/saves/upload", "savefile", "../../outside/secret.zip", []byte("overwritten"))
	requireSentinel(t, secret)
	// not multipart at all: used to panic on a nil form
	rec = s.do(t, "POST", "/api/saves/upload", "garbage", nil)
	assert.Equal(t, http.StatusBadRequest, rec.Code)

	// download
	rec = s.do(t, "GET", "/api/saves/dl/my%20save.zip", "", nil)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "PK-data", rec.Body.String())
	for _, p := range []string{
		"/api/saves/dl/..%2foutside%2fsecret.zip",
		"/api/saves/dl/..%2f..%2foutside%2fsecret",
		"/api/saves/dl/%2e%2e%2foutside%2fsecret.zip",
		"/api/saves/dl/..%5coutside%5csecret.zip",
		"/api/saves/dl/..",
		"/api/saves/dl/" + s.outside + "%2fsecret.zip",
	} {
		rec = s.do(t, "GET", p, "", nil)
		assert.NotEqual(t, http.StatusOK, rec.Code, p)
		assert.NotContains(t, rec.Body.String(), "sentinel", p)
	}

	// remove
	for _, p := range []string{
		"/api/saves/rm/..%2foutside%2fsecret.zip",
		"/api/saves/rm/..%2foutside%2fsecret",
		"/api/saves/rm/..%5coutside%5csecret.zip",
		"/api/saves/rm/..",
	} {
		rec = s.do(t, "GET", p, "", nil)
		assert.GreaterOrEqual(t, rec.Code, 300, p)
	}
	requireSentinel(t, secret)
	requireSentinel(t, secretNoExt)
	rec = s.do(t, "GET", "/api/saves/rm/my%20save.zip", "", nil)
	assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	_, err = os.Stat(filepath.Join(s.SavesDir, "my save.zip"))
	assert.True(t, os.IsNotExist(err))

	// create (would run the factorio binary: names are rejected before)
	for _, p := range []string{"/api/saves/create/..%2foutside%2fnew", "/api/saves/create/..%5coutside%5cnew", "/api/saves/create/.."} {
		rec = s.do(t, "GET", p, "", nil)
		assert.GreaterOrEqual(t, rec.Code, 300, p)
	}
	assertTreeHasNoFile(t, s.Dir, "new.zip")
	assertTreeHasNoFile(t, s.Dir, "new")

	// load mods from save
	for _, name := range []string{"../outside/secret.zip", "..\\outside\\secret.zip", "/etc/passwd", ".."} {
		body, _ := json.Marshal(map[string]string{"saveFile": name})
		rec = s.do(t, "POST", "/api/saves/mods", string(body), nil)
		assert.Equal(t, http.StatusBadRequest, rec.Code, "%q: %s", name, rec.Body.String())
	}

	// start server with a traversing save name
	for _, name := range []string{"../../outside/secret.zip", "/etc/passwd", ".."} {
		body, _ := json.Marshal(map[string]string{"savefile": name})
		rec = s.do(t, "POST", "/api/server/start", string(body), nil)
		assert.Equal(t, http.StatusBadRequest, rec.Code, "%q: %s", name, rec.Body.String())
	}
	rec = s.do(t, "POST", "/api/server/start", `{"savefile":"ok.zip","bindip":"--rcon-password=x"}`, nil)
	assert.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
}

func TestModPackNameInURLCannotEscape(t *testing.T) {
	s := newSecEnv(t)
	createPack(t, s, "test")
	secret := s.sentinel(t, "secret")
	for _, name := range []string{"..", "..%2foutside", "..%2f..%2foutside", "%2e%2e", "..%5coutside"} {
		for _, r := range []struct{ m, p string }{
			{"POST", "/api/mods/packs/" + name + "/delete"},
			{"GET", "/api/mods/packs/" + name + "/download"},
			{"POST", "/api/mods/packs/" + name + "/load"},
			{"POST", "/api/mods/packs/" + name + "/mod/delete/all"},
		} {
			rec := s.do(t, r.m, r.p, `{}`, nil)
			assert.GreaterOrEqual(t, rec.Code, 300, "%s %s", r.m, r.p)
		}
	}
	requireSentinel(t, secret)
	_, err := os.Stat(filepath.Join(s.ModPackDir, "test"))
	assert.NoError(t, err)
	_, err = os.Stat(s.ModPackDir)
	assert.NoError(t, err)
	_, err = os.Stat(s.ModsDir)
	assert.NoError(t, err)
}

func TestModPackDownloadContentDisposition(t *testing.T) {
	s := newSecEnv(t)
	createPack(t, s, "my pack")
	rec := s.do(t, "GET", "/api/mods/packs/my%20pack/download", "", nil)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Header().Get("Content-Disposition"), "my pack.zip")
	zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	assert.NoError(t, err)
	_ = zr
}

func TestMalformedModDoesNotCrashServer(t *testing.T) {
	s := newSecEnv(t)
	// info.json is not json: used to log.Fatal and kill the whole process
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("x/info.json")
	w.Write([]byte("{broken"))
	zw.Close()
	rec := s.upload(t, "/api/mods/upload", "mod_file", "broken.zip", buf.Bytes())
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	rec = s.upload(t, "/api/mods/upload", "mod_file", "garbage.zip", []byte("not a zip"))
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	rec = s.do(t, "GET", "/api/mods/list", "", nil)
	assert.Equal(t, http.StatusOK, rec.Code)
}

var _ = bootstrap.GetConfig
