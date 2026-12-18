package api

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OpenFactorioServerManager/factorio-server-manager/bootstrap"
	"github.com/OpenFactorioServerManager/factorio-server-manager/factorio"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setBaseVersion(t *testing.T, v string) {
	t.Helper()
	old := *factorio.GetFactorioServer()
	factorio.SetFactorioServer(factorio.Server{BaseModVersion: v})
	t.Cleanup(func() { factorio.SetFactorioServer(old) })
}

func testModZip(t *testing.T, name string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(name + "/info.json")
	require.NoError(t, err)
	_, err = w.Write([]byte(`{"name":"` + name + `","version":"3.0.0","title":"t","author":"a","factorio_version":"1.1"}`))
	require.NoError(t, err)
	require.NoError(t, zw.Close())
	return buf.Bytes()
}

// fakePortal serves the mod portal api for belt-balancer (installable),
// train-station-overview (download answers 403) and nothing else (non JSON 404).
func fakePortal(t *testing.T) {
	t.Helper()
	zipData := testModZip(t, "belt-balancer")
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/mods/belt-balancer", "/api/mods/train-station-overview":
			name := strings.TrimPrefix(r.URL.Path, "/api/mods/")
			w.Write([]byte(`{"name":"` + name + `","releases":[{"download_url":"/download/` + name + `/abc","file_name":"` + name + `_3.0.0.zip","version":"3.0.0","info_json":{"factorio_version":"1.1"}}]}`))
		case "/download/belt-balancer/abc":
			w.Write(zipData)
		case "/download/train-station-overview/abc":
			http.Error(w, "forbidden", http.StatusForbidden)
		default:
			http.Error(w, "<html>not found</html>", http.StatusNotFound)
		}
	}))
	u, err := url.Parse(srv.URL)
	require.NoError(t, err)
	restore := factorio.SetPortalForTest(u.Host)
	t.Cleanup(func() { restore(); srv.Close() })
}

// isolateCredentials removes the portal credentials for the test and puts back
// whatever was there before (CI logs in to the real portal for other tests).
func isolateCredentials(t *testing.T) {
	t.Helper()
	restoreTestConfig()
	file := bootstrap.GetConfig().FactorioCredentialsFile
	old, readErr := os.ReadFile(file)
	os.Remove(file)
	t.Cleanup(func() {
		if readErr == nil {
			os.WriteFile(file, old, 0664)
		} else {
			os.Remove(file)
		}
	})
}

func saveTestCredentials(t *testing.T) {
	t.Helper()
	isolateCredentials(t)
	require.NoError(t, (&factorio.Credentials{Username: "user", Userkey: "key"}).Save())
}

func postJSON(t *testing.T, route string, body string, h http.HandlerFunc) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest("POST", route, strings.NewReader(body))
	rec := httptest.NewRecorder()
	h(rec, req)
	return rec
}

type installResponse struct {
	Mods    []map[string]interface{} `json:"mods"`
	Results []factorio.ModInstallResult
}

func statusOf(results []factorio.ModInstallResult) map[string]string {
	out := map[string]string{}
	for _, r := range results {
		out[r.Name+"@"+r.Version] = r.Status
	}
	return out
}

func TestInstallMultiplePartialResults(t *testing.T) {
	setBaseVersion(t, "2.0.55")
	fakePortal(t)
	saveTestCredentials(t)
	SetupMods(t, true)
	defer CleanupMods(t)

	body := `[{"name":"base","version":"2.0.55"},{"name":"core","version":"2.0.55"},{"name":"space-age","version":"2.0.55"},
		{"name":"quality","version":"2.0.55"},{"name":"elevated-rails","version":"2.0.55"},
		{"name":"belt-balancer","version":"3.0.0"},{"name":"belt-balancer","version":"9.9.9"},
		{"name":"train-station-overview","version":"3.0.0"},{"name":"missing-mod","version":"1.0.0"}]`
	rec := postJSON(t, "/api/mods/portal/install/multiple", body, ModPortalInstallMultipleHandler)

	// a partial failure is not an error status
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var resp installResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	assert.Equal(t, map[string]string{
		"base@2.0.55":                  factorio.ModSkipped,
		"core@2.0.55":                  factorio.ModSkipped,
		"space-age@2.0.55":             factorio.ModSkipped,
		"quality@2.0.55":               factorio.ModSkipped,
		"elevated-rails@2.0.55":        factorio.ModSkipped,
		"belt-balancer@3.0.0":          factorio.ModInstalled,
		"belt-balancer@9.9.9":          factorio.ModFailed,
		"train-station-overview@3.0.0": factorio.ModFailed,
		"missing-mod@1.0.0":            factorio.ModFailed,
	}, statusOf(resp.Results))
	for _, r := range resp.Results {
		if r.Status != factorio.ModInstalled {
			assert.NotEmpty(t, r.Message, r.Name)
		}
	}
	assert.Contains(t, resp.Results[8].Message, "not found")
	assert.Contains(t, resp.Results[7].Message, "403")
	// only the installed mod shows up in the mod list
	require.Len(t, resp.Mods, 1)
	assert.Equal(t, "belt-balancer", resp.Mods[0]["name"])
	// the save contained all DLC mods, so they stay enabled
	CallRoute(t, "GET", "/mods/dlc", "/mods/dlc", nil, ModDLCGetHandler, http.StatusOK, `{"supported":true,"space_age":true}`)
}

func TestInstallMultipleVanillaSaveDisablesDLC(t *testing.T) {
	setBaseVersion(t, "2.0.55")
	SetupMods(t, true)
	defer CleanupMods(t)

	rec := postJSON(t, "/api/mods/portal/install/multiple", `[{"name":"base","version":"2.0.55"}]`, ModPortalInstallMultipleHandler)
	require.Equal(t, http.StatusOK, rec.Code)

	data, err := os.ReadFile(filepath.Join(bootstrap.GetConfig().FactorioModsDir, "mod-list.json"))
	require.NoError(t, err)
	assert.JSONEq(t, `{"mods":[{"name":"base","enabled":true},{"name":"space-age","enabled":false},{"name":"quality","enabled":false},{"name":"elevated-rails","enabled":false}]}`, string(data))
}

func TestModPackInstallMultiplePartialResults(t *testing.T) {
	setBaseVersion(t, "2.0.55")
	fakePortal(t)
	saveTestCredentials(t)
	SetupModPacks(t, false, true)
	defer CleanupModPacks(t)

	route := "/mods/packs/test/portal/install/multiple"
	body := `[{"name":"space-age","version":"2.0.55"},{"name":"belt-balancer","version":"3.0.0"},{"name":"missing-mod","version":"1.0.0"}]`
	CallRouteJSON(t, route, body, ModPackModPortalInstallMultipleHandler, func(t *testing.T, rec *httptest.ResponseRecorder) {
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var resp installResponse
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
		assert.Equal(t, map[string]string{
			"space-age@2.0.55":    factorio.ModSkipped,
			"belt-balancer@3.0.0": factorio.ModInstalled,
			"missing-mod@1.0.0":   factorio.ModFailed,
		}, statusOf(resp.Results))
		require.Len(t, resp.Mods, 1)
	})
}

// CallRouteJSON calls a mod pack route ({modpack} is "test") and hands the recorder to check.
func CallRouteJSON(t *testing.T, route string, body string, h http.HandlerFunc, check func(*testing.T, *httptest.ResponseRecorder)) {
	t.Helper()
	req := httptest.NewRequest("POST", route, strings.NewReader(body))
	rec := httptest.NewRecorder()
	router := mux.NewRouter()
	router.HandleFunc("/mods/packs/{modpack}/portal/install/multiple", h)
	router.ServeHTTP(rec, req)
	check(t, rec)
}

func TestModDeleteAllKeepsDLCState(t *testing.T) {
	setBaseVersion(t, "2.0.55")
	SetupMods(t, true)
	defer CleanupMods(t)

	CallRoute(t, "POST", "/mods/dlc", "/mods/dlc", strings.NewReader(`{"space_age":false}`), ModDLCSetHandler, http.StatusOK, `{"supported":true,"space_age":false}`)
	CallRoute(t, "POST", "/mods/delete/all", "/mods/delete/all", nil, ModDeleteAllHandler, http.StatusOK, "")
	CallRoute(t, "GET", "/mods/dlc", "/mods/dlc", nil, ModDLCGetHandler, http.StatusOK, `{"supported":true,"space_age":false}`)
}

func TestDLCUnknownOrOldVersionWritesNothing(t *testing.T) {
	for _, v := range []string{"", "1.1.110", "1.0.0"} {
		t.Run("version "+v, func(t *testing.T) {
			setBaseVersion(t, v)
			SetupMods(t, true)
			defer CleanupMods(t)

			path := filepath.Join(bootstrap.GetConfig().FactorioModsDir, "mod-list.json")
			before, err := os.ReadFile(path)
			require.NoError(t, err)
			assert.JSONEq(t, `{"mods":[{"name":"base","enabled":true}]}`, string(before))

			CallRoute(t, "GET", "/mods/dlc", "/mods/dlc", nil, ModDLCGetHandler, http.StatusOK, `{"supported":false,"space_age":false}`)
			CallRoute(t, "POST", "/mods/dlc", "/mods/dlc", strings.NewReader(`{"space_age":true}`), ModDLCSetHandler, http.StatusBadRequest, "")
			// loading a save never adds DLC entries either
			rec := postJSON(t, "/api/mods/portal/install/multiple", `[{"name":"space-age","version":"2.0.55"}]`, ModPortalInstallMultipleHandler)
			require.Equal(t, http.StatusOK, rec.Code)

			after, err := os.ReadFile(path)
			require.NoError(t, err)
			assert.JSONEq(t, string(before), string(after))
		})
	}
}

func fakeAuth(t *testing.T, h http.HandlerFunc) {
	t.Helper()
	srv := httptest.NewServer(h)
	restore := factorio.SetAuthURLForTest(srv.URL)
	t.Cleanup(func() { restore(); srv.Close() })
}

func TestModPortalLoginHandler(t *testing.T) {
	restoreTestConfig()
	isolateCredentials(t)
	login := func(body string) *httptest.ResponseRecorder {
		return postJSON(t, "/api/mods/portal/login", body, ModPortalLoginHandler)
	}

	t.Run("success saves credentials", func(t *testing.T) {
		fakeAuth(t, func(w http.ResponseWriter, r *http.Request) {
			r.ParseForm()
			assert.Equal(t, "6", r.PostForm.Get("api_version"))
			assert.Equal(t, "me", r.PostForm.Get("username"))
			assert.Equal(t, "pw", r.PostForm.Get("password"))
			w.Write([]byte(`{"token":"tok","username":"Me"}`))
		})
		rec := login(`{"username":"me","password":"pw"}`)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var c factorio.Credentials
		ok, err := c.Load()
		require.NoError(t, err)
		assert.True(t, ok)
		assert.Equal(t, "tok", c.Userkey)
		assert.Equal(t, "Me", c.Username)
	})

	t.Run("wrong password returns the message of factorio", func(t *testing.T) {
		os.Remove(bootstrap.GetConfig().FactorioCredentialsFile) // left over from the previous case
		fakeAuth(t, func(w http.ResponseWriter, r *http.Request) {
			// api_version 6 answers HTTP 200 for errors
			w.Write([]byte(`{"data":{},"error":"login-failed","message":"Invalid username or password"}`))
		})
		rec := login(`{"username":"me","password":"bad"}`)
		assert.Equal(t, http.StatusUnauthorized, rec.Code)
		assert.JSONEq(t, `{"error":"login-failed","message":"Invalid username or password"}`, rec.Body.String())
		var c factorio.Credentials
		ok, _ := c.Load()
		assert.False(t, ok, "failed login must not save credentials")
	})

	t.Run("email code flow", func(t *testing.T) {
		fakeAuth(t, func(w http.ResponseWriter, r *http.Request) {
			r.ParseForm()
			if r.PostForm.Get("email_authentication_code") == "123456" {
				w.Write([]byte(`{"token":"tok","username":"me"}`))
				return
			}
			w.Write([]byte(`{"data":{},"error":"email-authentication-required","message":"enter the code"}`))
		})
		rec := login(`{"username":"me","password":"pw"}`)
		assert.Equal(t, http.StatusForbidden, rec.Code)
		assert.JSONEq(t, `{"error":"email-authentication-required","message":"enter the code"}`, rec.Body.String())

		rec = login(`{"username":"me","password":"pw","emailCode":"000000"}`)
		assert.Equal(t, http.StatusForbidden, rec.Code, "wrong code asks again")

		rec = login(`{"username":"me","password":"pw","emailCode":"123456"}`)
		assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	})

	t.Run("unexpected answer is surfaced", func(t *testing.T) {
		fakeAuth(t, func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "<html>maintenance</html>", http.StatusServiceUnavailable)
		})
		rec := login(`{"username":"me","password":"pw"}`)
		assert.Equal(t, http.StatusBadGateway, rec.Code)
		assert.Contains(t, rec.Body.String(), "HTTP 503")
		assert.Contains(t, rec.Body.String(), "maintenance")
	})

	t.Run("unreachable service", func(t *testing.T) {
		restore := factorio.SetAuthURLForTest("http://127.0.0.1:1/api-login")
		defer restore()
		rec := login(`{"username":"me","password":"pw"}`)
		assert.Equal(t, http.StatusBadGateway, rec.Code)
		assert.Contains(t, rec.Body.String(), "could not reach auth.factorio.com")
	})

	t.Run("invalid json", func(t *testing.T) {
		rec := login(`{`)
		assert.Equal(t, http.StatusBadRequest, rec.Code)
	})
}
