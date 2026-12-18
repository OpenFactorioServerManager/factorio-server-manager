package factorio

import (
	"archive/zip"
	"bytes"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OpenFactorioServerManager/factorio-server-manager/internal/testenv"
	"github.com/OpenFactorioServerManager/factorio-server-manager/safepath"
)

func TestBuildModDownloadURL(t *testing.T) {
	good := map[string]string{
		"/download/belt-balancer/5fc1aca2bfe1b005c6943bf1":                          "/download/belt-balancer/5fc1aca2bfe1b005c6943bf1",
		"https://mods.factorio.com/download/belt-balancer/5fc1aca2bfe1b005c6943bf1": "/download/belt-balancer/5fc1aca2bfe1b005c6943bf1",
		"/download/some%20mod/abc123":                                               "/download/some mod/abc123",
	}
	for in, wantPath := range good {
		got, err := BuildModDownloadURL(in, "user", "tok&en=1")
		if err != nil {
			t.Errorf("%q rejected: %v", in, err)
			continue
		}
		u, err := url.Parse(got)
		if err != nil || u.Scheme != "https" || u.Host != "mods.factorio.com" || u.Path != wantPath {
			t.Errorf("%q -> %q (path %q)", in, got, u.Path)
		}
		if u.Query().Get("username") != "user" || u.Query().Get("token") != "tok&en=1" {
			t.Errorf("credentials not properly encoded: %q", got)
		}
	}

	bad := []string{
		"",
		"@attacker.com/secret#",         // GHSL-2024-310 PoC
		".attacker.com",                 // GHSL-2024-309 PoC
		"@attacker.com/secret",          // userinfo trick
		"//attacker.com/download/x/abc", // scheme-relative
		"http://mods.factorio.com/download/x/abc", // downgrade
		"https://mods.factorio.com.attacker.com/download/x/abc",
		"https://attacker.com/download/x/abc",
		"https://mods.factorio.com@attacker.com/download/x/abc",
		"https://user:pw@mods.factorio.com/download/x/abc",
		"https://mods.factorio.com:8443/download/x/abc",
		"ftp://mods.factorio.com/download/x/abc",
		"file:///etc/passwd",
		"/download/x/abc?username=a&token=b",
		"/download/x/abc#frag",
		"/download/x/abc?",
		"/download/../../api/x/abc",
		"/download/x/../abc",
		"/download/x/%2e%2e",
		"/download/x%2Fy/abc",
		"/download/x/abc%2F..%2Fz",
		"/download\\x/abc",
		"/api/mods/x",
		"/download/x",
		"/download/x/abc/extra",
		"download/x/abc",
		"/download/x/abc\n",
		"/download/x/ab c",
		"/download/x/ab%00c",
		"mods.factorio.com/download/x/abc",
		strings.Repeat("a", 3000),
	}
	for _, in := range bad {
		got, err := BuildModDownloadURL(in, "u", "t")
		if err == nil || !errors.Is(err, ErrInvalidDownloadURL) {
			t.Errorf("%q accepted as %q (err %v)", in, got, err)
		}
	}
}

func TestModPortalDetailsURL(t *testing.T) {
	got, err := modPortalDetailsURL("belt-balancer")
	if err != nil || got != "https://mods.factorio.com/api/mods/belt-balancer" {
		t.Errorf("got %q, %v", got, err)
	}
	got, _ = modPortalDetailsURL("a b")
	if got != "https://mods.factorio.com/api/mods/a%20b" {
		t.Errorf("not escaped: %q", got)
	}
	for _, bad := range []string{"", ".", "..", "../x", "a/b", "a?b", "a#b", "a%2fb", "a\\b"} {
		if _, err := modPortalDetailsURL(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if _, err, code := ModPortalModDetails("../../x"); err == nil || code != http.StatusBadRequest {
		t.Errorf("ModPortalModDetails traversal: err=%v code=%d", err, code)
	}
}

func TestDisallowedIPs(t *testing.T) {
	for _, ip := range []string{"127.0.0.1", "::1", "10.0.0.5", "192.168.1.1", "172.16.0.1", "169.254.169.254", "0.0.0.0", "fe80::1", "fd00::1"} {
		if !isDisallowedIP(parseIP(t, ip)) {
			t.Errorf("%s should be disallowed", ip)
		}
	}
	for _, ip := range []string{"8.8.8.8", "1.1.1.1", "2606:4700:4700::1111"} {
		if isDisallowedIP(parseIP(t, ip)) {
			t.Errorf("%s should be allowed", ip)
		}
	}
	// the production client refuses to connect to loopback at all
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("request reached a loopback server")
	}))
	defer srv.Close()
	if _, err := newModPortalClient(false).Get(srv.URL); err == nil {
		t.Error("loopback connection was allowed")
	}
}

func makeModZip(t *testing.T, name string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(name + "/info.json")
	if err != nil {
		t.Fatal(err)
	}
	w.Write([]byte(`{"name":"` + name + `","version":"1.0.0","title":"t","author":"a","factorio_version":"1.1"}`))
	zw.Close()
	return buf.Bytes()
}

func setupServer(t *testing.T) {
	t.Helper()
	SetFactorioServer(Server{Version: Version{1, 1, 6, 0}, BaseModVersion: "1.1.6"})
}

// fakePortal points the download code at a local TLS server and records requests.
func fakePortal(t *testing.T, h http.HandlerFunc) {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	u, _ := url.Parse(srv.URL)
	oldBase, oldClient := modPortalBase, modPortalClient
	modPortalBase = url.URL{Scheme: "https", Host: u.Host}
	c := newModPortalClient(true)
	c.Transport.(*http.Transport).TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	modPortalClient = c
	t.Cleanup(func() { srv.Close(); modPortalBase, modPortalClient = oldBase, oldClient })
}

func saveCredentials(t *testing.T) {
	t.Helper()
	if err := (&Credentials{Username: "user", Userkey: "secret-key"}).Save(); err != nil {
		t.Fatal(err)
	}
}

func TestDownloadModRejectsBeforeNetwork(t *testing.T) {
	env := testenv.New(t)
	setupServer(t)
	saveCredentials(t)
	hit := false
	fakePortal(t, func(w http.ResponseWriter, r *http.Request) { hit = true })

	mods, err := NewMods(env.ModsDir)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct{ url, file string }{
		{"/download/x/abc", "../../../../.bashrc"}, // GHSL-2024-309
		{"/download/x/abc", "/etc/cron.d/evil"},
		{"/download/x/abc", "..\\..\\evil.zip"},
		{"/download/x/abc", "sub/dir.zip"},
		{"/download/x/abc", "not-a-zip.txt"},
		{"/download/x/abc", ""},
		{"@attacker.com/secret#", "any.zip"}, // GHSL-2024-310
		{".attacker.com", "any.zip"},
		{"//attacker.com/download/x/abc", "any.zip"},
	}
	for _, c := range cases {
		err := mods.DownloadMod(c.url, c.file, "x")
		if err == nil {
			t.Errorf("DownloadMod(%q, %q) succeeded", c.url, c.file)
		}
	}
	if hit {
		t.Error("a rejected request reached the network")
	}
	assertDirEmptyExceptModList(t, env.ModsDir)
	if _, err := os.Stat(filepath.Join(env.Dir, ".bashrc")); err == nil {
		t.Error(".bashrc was created")
	}
}

func assertDirEmptyExceptModList(t *testing.T, dir string) {
	t.Helper()
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.Name() != "mod-list.json" {
			t.Errorf("unexpected file %s in %s", e.Name(), dir)
		}
	}
}

func TestDownloadModLegitimate(t *testing.T) {
	env := testenv.New(t)
	setupServer(t)
	saveCredentials(t)
	var gotPath, gotUser, gotToken string
	zipData := makeModZip(t, "belt-balancer")
	fakePortal(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotUser, gotToken = r.URL.Path, r.URL.Query().Get("username"), r.URL.Query().Get("token")
		w.Write(zipData)
	})
	mods, err := NewMods(env.ModsDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := mods.DownloadMod("/download/belt-balancer/5fc1aca2bfe1b005c6943bf1", "belt-balancer_3.0.0.zip", "belt-balancer"); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/download/belt-balancer/5fc1aca2bfe1b005c6943bf1" || gotUser != "user" || gotToken != "secret-key" {
		t.Errorf("request: %q %q %q", gotPath, gotUser, gotToken)
	}
	if _, err := os.Stat(filepath.Join(env.ModsDir, "belt-balancer_3.0.0.zip")); err != nil {
		t.Error(err)
	}
	if !mods.ModSimpleList.CheckModExists("belt-balancer") {
		t.Error("mod not registered in mod-list.json")
	}
}

func TestDownloadModRedirects(t *testing.T) {
	env := testenv.New(t)
	setupServer(t)
	saveCredentials(t)
	zipData := makeModZip(t, "m")

	t.Run("https redirect to storage is followed and carries no credentials", func(t *testing.T) {
		var storageQuery string
		storage := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			storageQuery = r.URL.RawQuery
			w.Write(zipData)
		}))
		defer storage.Close()
		fakePortal(t, func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, storage.URL+"/blob?sig=abc", http.StatusFound)
		})
		mods, _ := NewMods(env.ModsDir)
		if err := mods.DownloadMod("/download/m/abc", "m_1.0.0.zip", "m"); err != nil {
			t.Fatal(err)
		}
		if storageQuery != "sig=abc" {
			t.Errorf("redirect target got query %q", storageQuery)
		}
	})

	t.Run("redirect to plain http is refused", func(t *testing.T) {
		hit := false
		plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hit = true }))
		defer plain.Close()
		fakePortal(t, func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, plain.URL+"/x", http.StatusFound)
		})
		mods, _ := NewMods(env.ModsDir)
		err := mods.DownloadMod("/download/m/abc", "m2_1.0.0.zip", "m2")
		if err == nil || hit {
			t.Errorf("err=%v hit=%v", err, hit)
		}
		if strings.Contains(err.Error(), "secret-key") {
			t.Error("token leaked in error")
		}
	})

	t.Run("redirect loop is bounded", func(t *testing.T) {
		fakePortal(t, func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, r.URL.Path, http.StatusFound)
		})
		mods, _ := NewMods(env.ModsDir)
		if err := mods.DownloadMod("/download/m/abc", "m3_1.0.0.zip", "m3"); err == nil {
			t.Error("expected error")
		}
	})
}

func TestCreateModTraversal(t *testing.T) {
	env := testenv.New(t)
	setupServer(t)
	mods, _ := NewMods(env.ModsDir)
	data := makeModZip(t, "m")
	for _, name := range []string{"../../../../.bashrc", "../x.zip", "/tmp/x.zip", "a/b.zip", "..", "", "x.txt"} {
		if err := mods.createMod("m", name, bytes.NewReader(data)); err == nil {
			t.Errorf("createMod accepted %q", name)
		}
	}
	// an already installed mod must not be deleted by a rejected replacement
	if err := mods.createMod("m", "m_1.0.0.zip", bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	if err := mods.createMod("m", "../evil.zip", bytes.NewReader(data)); err == nil {
		t.Error("accepted")
	}
	if _, err := os.Stat(filepath.Join(env.ModsDir, "m_1.0.0.zip")); err != nil {
		t.Errorf("legit mod was removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(env.Dir, "evil.zip")); err == nil {
		t.Error("file written outside mods dir")
	}
}

func TestCreateModPackTraversal(t *testing.T) {
	env := testenv.New(t)
	setupServer(t)
	// a mod in the mods dir, as in the report's PoC
	if err := os.WriteFile(filepath.Join(env.ModsDir, "backup.zip"), makeModZip(t, "backup"), 0o644); err != nil {
		t.Fatal(err)
	}
	victim := filepath.Join(env.Dir, "important", "backups")
	os.MkdirAll(victim, 0o755)

	packs, err := NewModPackMap()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		"../../../../../important/backups", "../important/backups", "..", ".", "", "a/b", "/abs/path", "..\\x", victim,
	} {
		err := packs.CreateModPack(name)
		if err == nil || !errors.Is(err, safepath.ErrInvalidName) {
			t.Errorf("CreateModPack(%q) = %v", name, err)
		}
		if err := packs.CreateEmptyModPack(name); !errors.Is(err, safepath.ErrInvalidName) {
			t.Errorf("CreateEmptyModPack(%q) = %v", name, err)
		}
		if err := packs.DeleteModPack(name); !errors.Is(err, safepath.ErrInvalidName) {
			t.Errorf("DeleteModPack(%q) = %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(victim, "backup.zip")); err == nil {
		t.Error("mod files were copied outside the modpack dir")
	}
	if _, err := os.Stat(victim); err != nil {
		t.Error("DeleteModPack removed a directory outside the modpack dir")
	}

	// legitimate names still work
	for _, name := range []string{"test", "my pack", "pack-1.2"} {
		if err := packs.CreateModPack(name); err != nil {
			t.Errorf("CreateModPack(%q): %v", name, err)
		}
		if _, err := os.Stat(filepath.Join(env.ModPackDir, name, "backup.zip")); err != nil {
			t.Errorf("modpack %q has no copied mod: %v", name, err)
		}
	}
	if err := packs.DeleteModPack("test"); err != nil {
		t.Error(err)
	}
}

func TestMalformedModZipDoesNotKillProcess(t *testing.T) {
	env := testenv.New(t)
	setupServer(t)
	os.WriteFile(filepath.Join(env.ModsDir, "garbage.zip"), []byte("not a zip"), 0o644)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("x/info.json")
	w.Write([]byte("{not json"))
	zw.Close()
	os.WriteFile(filepath.Join(env.ModsDir, "badinfo.zip"), buf.Bytes(), 0o644)
	os.WriteFile(filepath.Join(env.ModsDir, "good_1.0.0.zip"), makeModZip(t, "good"), 0o644)

	mods, err := NewMods(env.ModsDir) // used to log.Fatal
	if err != nil {
		t.Fatal(err)
	}
	if got := len(mods.ModInfoList.Mods); got != 1 || mods.ModInfoList.Mods[0].Name != "good" {
		t.Errorf("mods: %+v", mods.ModInfoList.Mods)
	}
}

func TestSavePath(t *testing.T) {
	env := testenv.New(t)
	if p, err := SavePath("my save.zip"); err != nil || p != filepath.Join(env.SavesDir, "my save.zip") {
		t.Errorf("%q %v", p, err)
	}
	for _, n := range []string{"../../etc/passwd", "..", "a/b.zip", "/etc/passwd", ""} {
		if _, err := SavePath(n); !errors.Is(err, safepath.ErrInvalidName) {
			t.Errorf("SavePath(%q) = %v", n, err)
		}
	}
	if err := (&Save{Name: "../x"}).Remove(); !errors.Is(err, safepath.ErrInvalidName) {
		t.Errorf("Remove: %v", err)
	}
}

func parseIP(t *testing.T, s string) net.IP {
	t.Helper()
	ip := net.ParseIP(s)
	if ip == nil {
		t.Fatalf("bad ip %s", s)
	}
	return ip
}

func TestLimitedReader(t *testing.T) {
	ok, err := io.ReadAll(&limitedReader{R: strings.NewReader("12345"), N: 5})
	if err != nil || string(ok) != "12345" {
		t.Errorf("at the limit: %q %v", ok, err)
	}
	if _, err := io.ReadAll(&limitedReader{R: strings.NewReader("123456"), N: 5}); err == nil {
		t.Error("over the limit must be an error, not a silent truncation")
	}
}
