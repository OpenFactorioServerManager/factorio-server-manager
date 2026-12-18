package factorio

import (
	"bytes"
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/OpenFactorioServerManager/factorio-server-manager/internal/testenv"
)

func setBaseVersion(t *testing.T, v string) {
	t.Helper()
	old := *GetFactorioServer()
	SetFactorioServer(Server{BaseModVersion: v})
	t.Cleanup(func() { SetFactorioServer(old) })
}

func readModList(t *testing.T, dir string) map[string]bool {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "mod-list.json"))
	if err != nil {
		t.Fatal(err)
	}
	var l ModSimpleList
	if err := json.Unmarshal(data, &l); err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, m := range l.Mods {
		out[m.Name] = m.Enabled
	}
	return out
}

func TestIsBuiltinMod(t *testing.T) {
	for _, n := range []string{"base", "core", "space-age", "quality", "elevated-rails"} {
		if !IsBuiltinMod(n) {
			t.Errorf("%s should be built in", n)
		}
	}
	for _, n := range []string{"belt-balancer", "space-age-extras", ""} {
		if IsBuiltinMod(n) {
			t.Errorf("%s should not be built in", n)
		}
	}
}

func TestNewModListWritesDLC(t *testing.T) {
	env := testenv.New(t)
	setBaseVersion(t, "2.0.55")
	if _, err := NewMods(env.ModsDir); err != nil {
		t.Fatal(err)
	}
	got := readModList(t, env.ModsDir)
	for _, n := range []string{"base", "space-age", "quality", "elevated-rails"} {
		if !got[n] {
			t.Errorf("%s missing or disabled in fresh mod-list.json: %v", n, got)
		}
	}
}

func TestNewModListOldFactorioHasOnlyBase(t *testing.T) {
	env := testenv.New(t)
	setBaseVersion(t, "1.1.110")
	if _, err := NewMods(env.ModsDir); err != nil {
		t.Fatal(err)
	}
	got := readModList(t, env.ModsDir)
	if len(got) != 1 || !got["base"] {
		t.Errorf("expected only base, got %v", got)
	}
	mods, _ := NewMods(env.ModsDir)
	if err := mods.ModSimpleList.SetSpaceAge(true); err == nil {
		t.Error("SetSpaceAge must fail on Factorio 1.1")
	}
}

func TestExistingModListGetsDLCAdded(t *testing.T) {
	env := testenv.New(t)
	setBaseVersion(t, "2.0.55")
	os.WriteFile(filepath.Join(env.ModsDir, "mod-list.json"), []byte(`{"mods":[{"name":"base","enabled":true},{"name":"foo","enabled":false}]}`), 0664)
	mods, err := NewMods(env.ModsDir)
	if err != nil {
		t.Fatal(err)
	}
	got := readModList(t, env.ModsDir)
	if !got["space-age"] || !got["quality"] || !got["elevated-rails"] || got["foo"] {
		t.Errorf("unexpected list %v", got)
	}
	if !mods.ModSimpleList.SpaceAgeEnabled() {
		t.Error("space age should be enabled")
	}
}

func TestSetSpaceAgePersists(t *testing.T) {
	env := testenv.New(t)
	setBaseVersion(t, "2.0.55")
	mods, _ := NewMods(env.ModsDir)
	if err := mods.ModSimpleList.SetSpaceAge(false); err != nil {
		t.Fatal(err)
	}
	got := readModList(t, env.ModsDir)
	if !got["base"] || got["space-age"] || got["quality"] || got["elevated-rails"] {
		t.Errorf("vanilla expected, got %v", got)
	}
	reloaded, _ := NewMods(env.ModsDir)
	if reloaded.ModSimpleList.SpaceAgeEnabled() {
		t.Error("vanilla setting not persisted")
	}
	if err := reloaded.ModSimpleList.SetSpaceAge(true); err != nil {
		t.Fatal(err)
	}
	if !readModList(t, env.ModsDir)["space-age"] {
		t.Error("space age not persisted")
	}
}

func TestDeleteAllModsKeepsDLCState(t *testing.T) {
	env := testenv.New(t)
	setBaseVersion(t, "2.0.55")
	mods, _ := NewMods(env.ModsDir)
	mods.ModSimpleList.SetSpaceAge(false)
	mods.ModSimpleList.createMod("foo")
	if err := DeleteAllMods(); err != nil {
		t.Fatal(err)
	}
	got := readModList(t, env.ModsDir)
	if got["space-age"] || !got["base"] {
		t.Errorf("DLC state lost: %v", got)
	}
	if _, ok := got["foo"]; ok {
		t.Error("normal mod survived")
	}
}

func TestSetDLCFromModNames(t *testing.T) {
	env := testenv.New(t)
	setBaseVersion(t, "2.0.55")
	mods, _ := NewMods(env.ModsDir)
	if err := mods.ModSimpleList.SetDLCFromModNames([]string{"base", "space-age", "quality", "elevated-rails", "foo"}); err != nil {
		t.Fatal(err)
	}
	if got := readModList(t, env.ModsDir); !got["space-age"] || !got["quality"] || !got["elevated-rails"] {
		t.Errorf("all DLC expected enabled: %v", got)
	}
	if err := mods.ModSimpleList.SetDLCFromModNames([]string{"base"}); err != nil {
		t.Fatal(err)
	}
	if got := readModList(t, env.ModsDir); got["space-age"] || got["quality"] || got["elevated-rails"] {
		t.Errorf("DLC expected disabled: %v", got)
	}
}

func fakeAuth(t *testing.T, h http.HandlerFunc) {
	t.Helper()
	srv := httptest.NewServer(h)
	old := factorioAuthURL
	factorioAuthURL = srv.URL
	t.Cleanup(func() { srv.Close(); factorioAuthURL = old })
}

func TestFactorioLogin(t *testing.T) {
	testenv.New(t)

	t.Run("success api v6", func(t *testing.T) {
		var form url.Values
		fakeAuth(t, func(w http.ResponseWriter, r *http.Request) {
			r.ParseForm()
			form = r.PostForm
			w.Write([]byte(`{"token":"abc123","username":"RealName"}`))
		})
		err, status := FactorioLogin("me@example.com", "pw", "")
		if err != nil || status != 200 {
			t.Fatalf("%v %d", err, status)
		}
		if form.Get("api_version") != "6" || form.Get("require_game_ownership") != "true" || form.Has("email_authentication_code") {
			t.Errorf("form %v", form)
		}
		var c Credentials
		ok, _ := c.Load()
		if !ok || c.Userkey != "abc123" || c.Username != "RealName" {
			t.Errorf("credentials %+v", c)
		}
	})

	t.Run("wrong password surfaces message with 200 status body", func(t *testing.T) {
		fakeAuth(t, func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte(`{"data":{},"error":"login-failed","message":"Invalid username or password"}`))
		})
		err, status := FactorioLogin("u", "bad", "")
		le, ok := err.(*LoginError)
		if !ok || le.Code != LoginFailed || le.Message != "Invalid username or password" || status != http.StatusUnauthorized {
			t.Fatalf("%#v %d", err, status)
		}
	})

	t.Run("email authentication required, then code", func(t *testing.T) {
		fakeAuth(t, func(w http.ResponseWriter, r *http.Request) {
			r.ParseForm()
			if r.PostForm.Get("email_authentication_code") == "123456" {
				w.Write([]byte(`{"token":"tok","username":"u"}`))
				return
			}
			w.Write([]byte(`{"data":{},"error":"email-authentication-required","message":"Enter the code we mailed you"}`))
		})
		err, status := FactorioLogin("u", "pw", "")
		le, ok := err.(*LoginError)
		if !ok || le.Code != LoginEmailAuthRequired || status != http.StatusForbidden {
			t.Fatalf("%#v %d", err, status)
		}
		if err, status = FactorioLogin("u", "pw", "123456"); err != nil || status != 200 {
			t.Fatalf("%v %d", err, status)
		}
	})

	t.Run("garbage answer is reported, not swallowed", func(t *testing.T) {
		fakeAuth(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(503)
			w.Write([]byte("<html>maintenance</html>"))
		})
		err, status := FactorioLogin("u", "pw", "")
		if err == nil || status != http.StatusBadGateway {
			t.Fatalf("%v %d", err, status)
		}
		if _, ok := err.(*LoginError); ok {
			t.Error("should not be a LoginError")
		}
	})

	t.Run("unreachable", func(t *testing.T) {
		old := factorioAuthURL
		factorioAuthURL = "http://127.0.0.1:1"
		defer func() { factorioAuthURL = old }()
		err, status := FactorioLogin("u", "pw", "")
		if err == nil || status != http.StatusBadGateway {
			t.Fatalf("%v %d", err, status)
		}
	})
}

func TestInstallModsFromPortalPartial(t *testing.T) {
	env := testenv.New(t)
	setBaseVersion(t, "2.0.55")
	saveCredentials(t)
	zipData := makeModZip(t, "belt-balancer")

	fakePortal(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/mods/belt-balancer":
			w.Write([]byte(`{"name":"belt-balancer","releases":[{"download_url":"/download/belt-balancer/abc","file_name":"belt-balancer_3.0.0.zip","version":"3.0.0","info_json":{"factorio_version":"1.1"}}]}`))
		case "/download/belt-balancer/abc":
			w.Write(zipData)
		default:
			http.NotFound(w, r)
		}
	})
	oldClient := portalHTTPClient
	portalHTTPClient = &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	t.Cleanup(func() { portalHTTPClient = oldClient })

	mods, err := NewMods(env.ModsDir)
	if err != nil {
		t.Fatal(err)
	}
	wanted := []WantedMod{
		{"base", Version{2, 0, 55, 0}},
		{"space-age", Version{2, 0, 55, 0}},
		{"quality", Version{2, 0, 55, 0}},
		{"elevated-rails", Version{2, 0, 55, 0}},
		{"belt-balancer", Version{3, 0, 0, 0}},
		{"belt-balancer", Version{9, 9, 9, 0}},
		{"does-not-exist", Version{1, 0, 0, 0}},
	}
	got := InstallModsFromPortal(&mods, wanted)
	want := []string{ModSkipped, ModSkipped, ModSkipped, ModSkipped, ModInstalled, ModFailed, ModFailed}
	if len(got) != len(want) {
		t.Fatalf("%d results: %+v", len(got), got)
	}
	for i := range want {
		if got[i].Status != want[i] {
			t.Errorf("%s: status %s (%s), want %s", got[i].Name, got[i].Status, got[i].Message, want[i])
		}
		if got[i].Status != ModInstalled && got[i].Message == "" {
			t.Errorf("%s has no message", got[i].Name)
		}
	}
	if _, err := os.Stat(filepath.Join(env.ModsDir, "belt-balancer_3.0.0.zip")); err != nil {
		t.Error(err)
	}
	if mods.ModSimpleList.CheckModExists("does-not-exist") {
		t.Error("failed mod registered")
	}
}

// buildHeader builds a level-init.dat in the (unchanged since 0.17) layout the
// parser supports, announcing the given Factorio version and mods.
func buildHeader(ver Version, mods []Mod) []byte {
	var b bytes.Buffer
	u16 := func(v uint) { binary.Write(&b, binary.LittleEndian, uint16(v)) }
	str := func(s string) { b.WriteByte(byte(len(s))); b.WriteString(s) }
	for _, p := range ver {
		u16(p)
	}
	b.WriteByte(0) // 0.17+ extra byte
	str("")
	str("level-01")
	str("base")
	b.Write([]byte{1, 0, 0}) // difficulty, finished, player won
	str("")
	b.Write([]byte{0, 0, 0, 1}) // can continue, finished but continuing, saving replay, non admin debug
	for _, p := range []uint{ver[0], ver[1], ver[2]} {
		b.WriteByte(byte(p)) // loaded_from, optimized 16 bit parts
	}
	u16(ver[3])
	b.WriteByte(1) // allowed commands
	b.WriteByte(byte(len(mods)))
	for _, m := range mods {
		str(m.Name)
		for _, p := range m.Version[:3] {
			b.WriteByte(byte(p))
		}
		binary.Write(&b, binary.LittleEndian, m.CRC)
	}
	return b.Bytes()
}

// The layout is synthetic (no real 2.0 save was available): it checks that the
// DLC mod names and 2.0 version numbers come through the parser.
func TestSaveHeaderSyntheticSpaceAge(t *testing.T) {
	mods := []Mod{
		{Name: "base", Version: Version{2, 0, 55}},
		{Name: "elevated-rails", Version: Version{2, 0, 55}},
		{Name: "quality", Version: Version{2, 0, 55}},
		{Name: "space-age", Version: Version{2, 0, 55}},
		{Name: "belt-balancer", Version: Version{3, 0, 0}},
	}
	data := buildHeader(Version{2, 0, 55, 12345}, mods)
	var h SaveHeader
	if err := h.ReadFrom(bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	if h.FactorioVersion != (Version{2, 0, 55, 12345}) || len(h.Mods) != len(mods) {
		t.Fatalf("%+v", h)
	}
	for i, m := range mods {
		if h.Mods[i].Name != m.Name || h.Mods[i].Version != m.Version {
			t.Errorf("mod %d: %+v", i, h.Mods[i])
		}
	}
}

func TestDefaultBuiltinModsByVersion(t *testing.T) {
	cases := map[string]bool{"": false, "garbage": false, "0.0.0": false, "1.1.110": false, "1.9.9": false, "2.0.0": true, "2.0.55": true, "3.1.0": true}
	for v, dlc := range cases {
		t.Run("version "+v, func(t *testing.T) {
			setBaseVersion(t, v)
			if DLCSupported() != dlc {
				t.Errorf("DLCSupported = %v", !dlc)
			}
			names := map[string]bool{}
			for _, m := range defaultBuiltinMods() {
				if !m.Enabled {
					t.Errorf("%s disabled by default", m.Name)
				}
				names[m.Name] = true
			}
			if !names["base"] {
				t.Error("base missing")
			}
			for _, d := range dlcModNames {
				if names[d] != dlc {
					t.Errorf("%s in default list = %v, want %v", d, names[d], dlc)
				}
			}
		})
	}
}

func TestNoDLCWrittenWithoutKnownVersion(t *testing.T) {
	for _, v := range []string{"", "1.1.110"} {
		t.Run("version "+v, func(t *testing.T) {
			env := testenv.New(t)
			setBaseVersion(t, v)
			// fresh list
			mods, err := NewMods(env.ModsDir)
			if err != nil {
				t.Fatal(err)
			}
			if got := readModList(t, env.ModsDir); len(got) != 1 || !got["base"] {
				t.Errorf("fresh list: %v", got)
			}
			// existing list is not extended
			os.WriteFile(filepath.Join(env.ModsDir, "mod-list.json"), []byte(`{"mods":[{"name":"base","enabled":true}]}`), 0664)
			if mods, err = NewMods(env.ModsDir); err != nil {
				t.Fatal(err)
			}
			if got := readModList(t, env.ModsDir); len(got) != 1 {
				t.Errorf("existing list extended: %v", got)
			}
			// a save does not switch anything
			if err := mods.ModSimpleList.SetDLCFromModNames([]string{"base", "space-age"}); err != nil {
				t.Fatal(err)
			}
			if got := readModList(t, env.ModsDir); len(got) != 1 {
				t.Errorf("DLC written from save: %v", got)
			}
			if err := mods.ModSimpleList.SetSpaceAge(true); err == nil {
				t.Error("SetSpaceAge must fail")
			}
			if mods.ModSimpleList.SpaceAgeEnabled() {
				t.Error("space age reported enabled")
			}
		})
	}
}

func TestModPortalModDetailsStatusBeforeBody(t *testing.T) {
	testenv.New(t)
	setBaseVersion(t, "2.0.55")
	fakePortal(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/mods/html404":
			http.Error(w, "<html>nope</html>", http.StatusNotFound)
		case "/api/mods/html500":
			http.Error(w, "<html>boom</html>", http.StatusInternalServerError)
		default:
			w.Write([]byte(`not json`))
		}
	})
	oldClient := portalHTTPClient
	portalHTTPClient = &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	t.Cleanup(func() { portalHTTPClient = oldClient })

	if _, err, status := ModPortalModDetails("html404"); err == nil || status != http.StatusNotFound {
		t.Errorf("404: %v %d", err, status)
	}
	if _, err, status := ModPortalModDetails("html500"); err == nil || status != http.StatusInternalServerError {
		t.Errorf("500: %v %d", err, status)
	}
	if _, err, status := ModPortalModDetails("badjson"); err == nil || status != http.StatusInternalServerError {
		t.Errorf("bad json: %v %d", err, status)
	}
	if _, err, status := ModPortalModDetails("../x"); err == nil || status != http.StatusBadRequest {
		t.Errorf("bad name: %v %d", err, status)
	}
}

func TestLoginErrorText(t *testing.T) {
	if got := (&LoginError{Code: "c", Message: "m"}).Error(); got != "m" {
		t.Error(got)
	}
	if got := (&LoginError{Code: "c"}).Error(); got != "c" {
		t.Error(got)
	}
}

func TestSaveHeaderTruncatedAndEmpty(t *testing.T) {
	mods := []Mod{{Name: "base", Version: Version{2, 0, 55}}, {Name: "space-age", Version: Version{2, 0, 55}}}
	data := buildHeader(Version{2, 0, 55, 12345}, mods)
	// a complete header parses, one truncated before the mod list is an error, never a panic or a partial success
	var full SaveHeader
	if err := full.ReadFrom(bytes.NewReader(data)); err != nil || len(full.Mods) != 2 {
		t.Fatalf("%v %+v", err, full)
	}
	// (the parser tolerates short reads inside the very last mod entry, so check up to the mod count)
	fixed := len(buildHeader(Version{2, 0, 55, 12345}, nil)) - 1
	for n := 0; n <= fixed; n++ {
		var h SaveHeader
		if err := h.ReadFrom(bytes.NewReader(data[:n])); err == nil {
			t.Errorf("header truncated to %d bytes parsed without error", n)
		}
	}
	// no mods at all
	var h SaveHeader
	if err := h.ReadFrom(bytes.NewReader(buildHeader(Version{2, 0, 55, 12345}, nil))); err != nil || len(h.Mods) != 0 {
		t.Errorf("%v %+v", err, h)
	}
}

// The DLC switch uses the same locked read-modify-write path as the other mod-list
// changes, so concurrent installs and switches do not overwrite each other.
func TestSetSpaceAgeConcurrentWithInstalls(t *testing.T) {
	env := testenv.New(t)
	setBaseVersion(t, "2.0.55")
	if _, err := NewMods(env.ModsDir); err != nil {
		t.Fatal(err)
	}

	const n = 20
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(2)
		go func(i int) {
			defer wg.Done()
			list, err := newModSimpleList(env.ModsDir)
			if err != nil {
				t.Error(err)
				return
			}
			if err := list.createMod(fmt.Sprintf("mod%d", i)); err != nil {
				t.Error(err)
			}
		}(i)
		go func() {
			defer wg.Done()
			list, err := newModSimpleList(env.ModsDir)
			if err != nil {
				t.Error(err)
				return
			}
			if err := list.SetSpaceAge(false); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()

	got := readModList(t, env.ModsDir)
	for i := 0; i < n; i++ {
		if _, ok := got[fmt.Sprintf("mod%d", i)]; !ok {
			t.Errorf("mod%d lost: %v", i, got)
		}
	}
	if got["space-age"] || got["quality"] || got["elevated-rails"] || !got["base"] {
		t.Errorf("DLC state: %v", got)
	}
}
