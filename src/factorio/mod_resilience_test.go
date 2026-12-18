package factorio

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OpenFactorioServerManager/factorio-server-manager/bootstrap"
	"github.com/OpenFactorioServerManager/factorio-server-manager/internal/testenv"
)

func TestInvalidFixtureZipDoesNotBreakListing(t *testing.T) {
	data, err := os.ReadFile("../factorio_testfiles/invalid_mod.zip") // before testenv changes the cwd
	if err != nil {
		t.Fatal(err)
	}
	env := testenv.New(t)
	setupServer(t)
	os.WriteFile(filepath.Join(env.ModsDir, "invalid_mod.zip"), data, 0o644)
	os.WriteFile(filepath.Join(env.ModsDir, "good_1.0.0.zip"), makeModZip(t, "good"), 0o644)
	mods, err := NewMods(env.ModsDir)
	if err != nil {
		t.Fatal(err)
	}
	if got := mods.ListInstalledMods().ModsResult; len(got) != 1 || got[0].Name != "good" {
		t.Errorf("mods: %+v", got)
	}
}

func TestUnreadableEntryDoesNotBreakListing(t *testing.T) {
	if os.Geteuid() == 0 || runtime.GOOS == "windows" {
		t.Skip("permissions are not enforced for root")
	}
	env := testenv.New(t)
	setupServer(t)
	locked := filepath.Join(env.ModsDir, "locked")
	os.Mkdir(locked, 0o755)
	os.WriteFile(filepath.Join(env.ModsDir, "good_1.0.0.zip"), makeModZip(t, "good"), 0o644)
	os.Chmod(locked, 0)
	t.Cleanup(func() { os.Chmod(locked, 0o755) })
	mods, err := NewMods(env.ModsDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(mods.ModInfoList.Mods) != 1 {
		t.Errorf("mods: %+v", mods.ModInfoList.Mods)
	}
}

func TestListMissingDirNoPanic(t *testing.T) {
	env := testenv.New(t)
	setupServer(t)
	l := ModInfoList{Destination: filepath.Join(env.Dir, "nope")}
	// walk gets a nil FileInfo for the root; used to dereference it
	if err := l.listInstalledMods(); err != nil {
		t.Fatal(err)
	}
}

// the mods dir cannot be removed (parent not writable, like a mount point)
func TestDeleteAllModsKeepsDirectory(t *testing.T) {
	env := testenv.New(t)
	setupServer(t)
	os.WriteFile(filepath.Join(env.ModsDir, "a_1.0.0.zip"), makeModZip(t, "a"), 0o644)
	os.WriteFile(filepath.Join(env.ModsDir, ".hidden"), []byte("x"), 0o644)
	os.MkdirAll(filepath.Join(env.ModsDir, "sub", "deeper"), 0o755)
	os.WriteFile(filepath.Join(env.ModsDir, "sub", "deeper", "f"), []byte("x"), 0o644)
	before, _ := os.Stat(env.ModsDir)

	if os.Geteuid() != 0 {
		os.Chmod(env.Dir, 0o555) // parent read-only: RemoveAll(ModsDir)/Mkdir would fail
		t.Cleanup(func() { os.Chmod(env.Dir, 0o755) })
	}
	if err := DeleteAllMods(); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(env.ModsDir)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(before, after) {
		t.Error("mods dir was replaced")
	}
	entries, _ := os.ReadDir(env.ModsDir)
	if len(entries) != 0 {
		t.Errorf("not empty: %v", entries)
	}
}

func makePack(t *testing.T, env *testenv.Env, name string, mods ...string) *ModPack {
	t.Helper()
	dir := filepath.Join(env.ModPackDir, name)
	os.MkdirAll(dir, 0o755)
	for _, m := range mods {
		os.WriteFile(filepath.Join(dir, m+"_1.0.0.zip"), makeModZip(t, m), 0o644)
	}
	packs, err := NewModPackMap()
	if err != nil {
		t.Fatal(err)
	}
	return packs[name]
}

func dirNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return names
}

func TestLoadModPackReplacesMods(t *testing.T) {
	env := testenv.New(t)
	setupServer(t)
	os.WriteFile(filepath.Join(env.ModsDir, "old_1.0.0.zip"), makeModZip(t, "old"), 0o644)
	pack := makePack(t, env, "p", "new1", "new2")
	before, _ := os.Stat(env.ModsDir)
	if err := pack.LoadModPack(); err != nil {
		t.Fatal(err)
	}
	after, _ := os.Stat(env.ModsDir)
	if !os.SameFile(before, after) {
		t.Error("mods dir was replaced")
	}
	got := strings.Join(dirNames(t, env.ModsDir), ",")
	if got != "mod-list.json,new1_1.0.0.zip,new2_1.0.0.zip" {
		t.Errorf("mods dir: %s", got)
	}
}

func TestLoadModPackFailureKeepsOldMods(t *testing.T) {
	if os.Geteuid() == 0 || runtime.GOOS == "windows" {
		t.Skip("permissions are not enforced for root")
	}
	env := testenv.New(t)
	setupServer(t)
	os.WriteFile(filepath.Join(env.ModsDir, "old_1.0.0.zip"), makeModZip(t, "old"), 0o644)
	pack := makePack(t, env, "p", "new1", "new2")
	bad := filepath.Join(env.ModPackDir, "p", "new2_1.0.0.zip")
	os.Chmod(bad, 0) // unreadable: the copy fails halfway
	t.Cleanup(func() { os.Chmod(bad, 0o644) })

	if err := pack.LoadModPack(); err == nil {
		t.Fatal("expected an error")
	}
	got := strings.Join(dirNames(t, env.ModsDir), ",")
	if !strings.Contains(got, "old_1.0.0.zip") || strings.Contains(got, "new1") || strings.Contains(got, ".modpack-load") {
		t.Errorf("old mods lost or staging left behind: %s", got)
	}
}

// concurrent downloads (what "update all" used to trigger) must all end up in mod-list.json
func TestConcurrentInstallsKeepModListConsistent(t *testing.T) {
	env := testenv.New(t)
	setupServer(t)
	saveCredentials(t)
	fakePortal(t, func(w http.ResponseWriter, r *http.Request) {
		name := strings.Split(r.URL.Path, "/")[2]
		w.Write(makeModZip(t, name))
	})

	const n = 12
	const modID = "5fc1aca2bfe1b005c6943bf1"
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			mods, err := NewMods(env.ModsDir) // own instance per request, like the handlers
			if err != nil {
				t.Error(err)
				return
			}
			name := fmt.Sprintf("mod%d", i)
			if err := mods.DownloadMod("/download/"+name+"/"+modID, name+"_1.0.0.zip", name); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()

	mods, err := NewMods(env.ModsDir)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < n; i++ {
		if !mods.ModSimpleList.CheckModExists(fmt.Sprintf("mod%d", i)) {
			t.Errorf("mod%d missing from mod-list.json", i)
		}
	}
	if len(mods.ModInfoList.Mods) != n {
		t.Errorf("installed %d, want %d", len(mods.ModInfoList.Mods), n)
	}
}

func TestUpdateModsPerModResults(t *testing.T) {
	env := testenv.New(t)
	setupServer(t)
	saveCredentials(t)
	fakePortal(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "broken") {
			http.Error(w, "nope", http.StatusInternalServerError)
			return
		}
		w.Write(makeModZip(t, strings.Split(r.URL.Path, "/")[2]))
	})
	os.WriteFile(filepath.Join(env.ModsDir, "a_1.0.0.zip"), makeModZip(t, "a"), 0o644)
	mods, err := NewMods(env.ModsDir)
	if err != nil {
		t.Fatal(err)
	}
	mods.ModSimpleList.createMod("a")
	mods.ModSimpleList.ToggleMod("a") // disabled by the user, must stay so

	results := mods.UpdateMods([]ModUpdateRequest{
		{"a", "/download/a/5fc1aca2bfe1b005c6943bf1", "a_2.0.0.zip"},
		{"broken", "/download/broken/5fc1aca2bfe1b005c6943bf1", "broken_2.0.0.zip"},
		{"c", "/download/c/5fc1aca2bfe1b005c6943bf1", "c_2.0.0.zip"},
		{"bad", "/download/x/5fc1aca2bfe1b005c6943bf1", "../evil.zip"},
	})
	want := []bool{true, false, true, false}
	if len(results) != len(want) {
		t.Fatalf("results: %+v", results)
	}
	for i, r := range results {
		if r.Success != want[i] || (!r.Success && r.Error == "") {
			t.Errorf("result %d: %+v", i, r)
		}
	}
	fresh, _ := NewMods(env.ModsDir)
	if !fresh.ModSimpleList.CheckModExists("c") || fresh.ModSimpleList.CheckModExists("broken") {
		t.Errorf("mod-list: %+v", fresh.ModSimpleList.Mods)
	}
	for _, m := range fresh.ModSimpleList.Mods {
		if m.Name == "a" && m.Enabled {
			t.Error("update re-enabled a mod the user disabled")
		}
	}
	if got := strings.Join(dirNames(t, env.ModsDir), ","); got != "a_2.0.0.zip,c_2.0.0.zip,mod-list.json" {
		t.Errorf("files: %s", got)
	}
}

func TestNewFactorioServerBadBinary(t *testing.T) {
	testenv.New(t)
	err := NewFactorioServer() // no factorio install in the test env
	if err == nil {
		t.Fatal("expected an error")
	}
	if InitError() == nil || GetFactorioServer().Settings == nil {
		t.Error("placeholder server not usable")
	}
	if err := GetFactorioServer().Run(); err == nil || !strings.Contains(err.Error(), "initialization failed") {
		t.Errorf("Run: %v", err)
	}
	SetFactorioServer(Server{Settings: map[string]interface{}{}})
	initErr = nil
}

func skipUnlessPermsEnforced(t *testing.T) {
	t.Helper()
	if os.Geteuid() == 0 || runtime.GOOS == "windows" {
		t.Skip("file permissions are not enforced here")
	}
}

func TestLoadModPackDuplicateNamesInSubdirs(t *testing.T) {
	env := testenv.New(t)
	setupServer(t)
	os.WriteFile(filepath.Join(env.ModsDir, "old_1.0.0.zip"), makeModZip(t, "old"), 0o644)
	pack := makePack(t, env, "p", "new1")
	// same file name in a subdirectory: the walk flattens, the second copy wins
	sub := filepath.Join(env.ModPackDir, "p", "sub")
	os.MkdirAll(sub, 0o755)
	os.WriteFile(filepath.Join(sub, "new1_1.0.0.zip"), makeModZip(t, "new1"), 0o644)
	if err := pack.LoadModPack(); err != nil {
		t.Fatalf("duplicate names must not fail after the old mods were removed: %v", err)
	}
	if got := strings.Join(dirNames(t, env.ModsDir), ","); got != "mod-list.json,new1_1.0.0.zip" {
		t.Errorf("mods dir: %s", got)
	}
}

func TestLoadModPackKeepsModListJSON(t *testing.T) {
	env := testenv.New(t)
	setupServer(t)
	pack := makePack(t, env, "p", "a")
	// the pack's own mod-list.json (a disabled mod) must be what ends up in the mods dir
	os.WriteFile(filepath.Join(env.ModPackDir, "p", "mod-list.json"),
		[]byte(`{"mods":[{"name":"base","enabled":true},{"name":"a","enabled":false}]}`), 0o644)
	if err := pack.LoadModPack(); err != nil {
		t.Fatal(err)
	}
	mods, err := NewMods(env.ModsDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range mods.ListInstalledMods().ModsResult {
		if m.Name == "a" && m.Enabled {
			t.Error("mod-list.json of the pack was not loaded")
		}
	}
}

func TestLoadModPackMissingModsDir(t *testing.T) {
	env := testenv.New(t)
	setupServer(t)
	pack := makePack(t, env, "p", "a")
	os.RemoveAll(env.ModsDir)
	if err := pack.LoadModPack(); err == nil {
		t.Error("expected an error, and the mods dir must not be created")
	}
	if _, err := os.Stat(env.ModsDir); err == nil {
		t.Error("mods dir was recreated")
	}
}

func TestStagingAndTempFilesNotListed(t *testing.T) {
	env := testenv.New(t)
	setupServer(t)
	os.WriteFile(filepath.Join(env.ModsDir, "good_1.0.0.zip"), makeModZip(t, "good"), 0o644)
	stage := filepath.Join(env.ModsDir, ".modpack-load-123")
	os.MkdirAll(stage, 0o755)
	os.WriteFile(filepath.Join(stage, "staged_1.0.0.zip"), makeModZip(t, "staged"), 0o644)
	mods, err := NewMods(env.ModsDir)
	if err != nil {
		t.Fatal(err)
	}
	if got := mods.ModInfoList.Mods; len(got) != 1 || got[0].Name != "good" {
		t.Errorf("staged mods leaked into the listing: %+v", got)
	}
}

func TestDeleteAllModsPartialFailureRemovesTheRest(t *testing.T) {
	skipUnlessPermsEnforced(t)
	env := testenv.New(t)
	setupServer(t)
	os.WriteFile(filepath.Join(env.ModsDir, "a_1.0.0.zip"), makeModZip(t, "a"), 0o644)
	locked := filepath.Join(env.ModsDir, "locked")
	os.MkdirAll(locked, 0o755)
	os.WriteFile(filepath.Join(locked, "f"), []byte("x"), 0o644)
	os.Chmod(locked, 0o555) // cannot unlink the file inside
	t.Cleanup(func() { os.Chmod(locked, 0o755) })
	if err := DeleteAllMods(); err == nil {
		t.Error("expected the error to be reported")
	}
	if _, err := os.Stat(filepath.Join(env.ModsDir, "a_1.0.0.zip")); err == nil {
		t.Error("the other mods must still be removed")
	}
}

func TestDeleteAllModsMissingDir(t *testing.T) {
	env := testenv.New(t)
	os.RemoveAll(env.ModsDir)
	if err := DeleteAllMods(); err == nil {
		t.Error("expected an error")
	}
}

// ---- mod-list.json writing

func TestModListWriteIsAtomicAndLeavesNoTempFiles(t *testing.T) {
	env := testenv.New(t)
	l := ModSimpleList{Destination: env.ModsDir, Mods: []ModSimple{{"base", true}, {"a", false}}}
	if err := l.saveModInfoJson(); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(dirNames(t, env.ModsDir), ","); got != "mod-list.json" {
		t.Errorf("files: %s", got)
	}
	data, _ := os.ReadFile(filepath.Join(env.ModsDir, "mod-list.json"))
	if !strings.Contains(string(data), `"a"`) {
		t.Errorf("content: %s", data)
	}
}

func TestModListWriteFallsBackWhenRenameFails(t *testing.T) {
	env := testenv.New(t)
	old := renameFile
	renameFile = func(string, string) error { return errors.New("device or resource busy") }
	t.Cleanup(func() { renameFile = old })

	// existing file, e.g. a bind-mounted single file
	target := filepath.Join(env.ModsDir, "mod-list.json")
	os.WriteFile(target, []byte("old"), 0o644)
	l := ModSimpleList{Destination: env.ModsDir, Mods: []ModSimple{{"base", true}, {"b", true}}}
	if err := l.saveModInfoJson(); err != nil {
		t.Fatalf("fallback to a direct write failed: %v", err)
	}
	data, _ := os.ReadFile(target)
	if !strings.Contains(string(data), `"b"`) {
		t.Errorf("content: %s", data)
	}
	if got := strings.Join(dirNames(t, env.ModsDir), ","); got != "mod-list.json" {
		t.Errorf("temp file left behind: %s", got)
	}
}

func TestModListWriteErrorCleansUp(t *testing.T) {
	env := testenv.New(t)
	l := ModSimpleList{Destination: filepath.Join(env.Dir, "does-not-exist")}
	if err := l.saveModInfoJson(); err == nil {
		t.Error("expected an error")
	}
}

func TestModListConcurrentReadersAndWriters(t *testing.T) {
	env := testenv.New(t)
	setupServer(t)
	l, err := newModSimpleList(env.ModsDir)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		if err := l.createMod(fmt.Sprintf("m%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			own, err := newModSimpleList(env.ModsDir) // own copy, like each request
			if err != nil {
				t.Error(err)
				return
			}
			for j := 0; j < 20; j++ {
				if i%2 == 0 {
					if err, _ := own.ToggleMod(fmt.Sprintf("m%d", j%5)); err != nil {
						t.Error(err)
						return
					}
				} else if _, err := newModSimpleList(env.ModsDir); err != nil {
					t.Error(err)
					return
				}
			}
		}(i)
	}
	wg.Wait()
	final, err := newModSimpleList(env.ModsDir)
	if err != nil {
		t.Fatalf("mod-list.json corrupted: %v", err)
	}
	if len(final.Mods) != 6 { // base + m0..m4
		t.Errorf("entries lost: %+v", final.Mods)
	}
}

func TestSimpleListCreateKeepsDisabledState(t *testing.T) {
	env := testenv.New(t)
	stale, _ := newModSimpleList(env.ModsDir) // does not know "a" yet
	other, _ := newModSimpleList(env.ModsDir)
	other.createMod("a")
	other.ToggleMod("a") // user disables it
	if err := stale.createMod("a"); err != nil {
		t.Fatal(err)
	}
	fresh, _ := newModSimpleList(env.ModsDir)
	for _, m := range fresh.Mods {
		if m.Name == "a" && m.Enabled {
			t.Error("createMod re-enabled a disabled mod")
		}
	}
}

func TestToggleDeleteSeeConcurrentChanges(t *testing.T) {
	env := testenv.New(t)
	a, _ := newModSimpleList(env.ModsDir)
	b, _ := newModSimpleList(env.ModsDir)
	a.createMod("x")
	// b was loaded before "x" existed but must still find it
	if err, _ := b.ToggleMod("x"); err != nil {
		t.Errorf("stale list could not toggle: %v", err)
	}
	if err := b.deleteMod("x"); err != nil {
		t.Fatal(err)
	}
	fresh, _ := newModSimpleList(env.ModsDir)
	if fresh.CheckModExists("x") {
		t.Error("delete lost")
	}
}

type failingReader struct{ n int }

func (f *failingReader) Read(p []byte) (int, error) {
	if f.n > 0 {
		f.n--
		return copy(p, "partial"), nil
	}
	return 0, errors.New("connection reset")
}

func TestCreateModCopyFailureRemovesPartialFileAndUnlocks(t *testing.T) {
	env := testenv.New(t)
	setupServer(t)
	l := ModInfoList{Destination: env.ModsDir}
	if err := l.createMod("x", "x_1.0.0.zip", &failingReader{n: 1}); err == nil {
		t.Fatal("expected an error")
	}
	path := filepath.Join(env.ModsDir, "x_1.0.0.zip")
	if _, err := os.Stat(path); err == nil {
		t.Error("truncated zip left behind")
	}
	done := make(chan struct{})
	go func() { FileLock.LockW(path); FileLock.Unlock(path); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("file lock was never released")
	}
}

// ---- nil-safe walks

func TestModPackReloadWalkErrors(t *testing.T) {
	env := testenv.New(t)
	setupServer(t)
	os.RemoveAll(env.ModPackDir)
	if _, err := NewModPackMap(); err == nil { // root missing: used to dereference nil FileInfo
		t.Error("expected an error")
	}
}

func TestModPackReloadUnreadableSubdirNoPanic(t *testing.T) {
	skipUnlessPermsEnforced(t)
	env := testenv.New(t)
	setupServer(t)
	makePack(t, env, "good", "a")
	locked := filepath.Join(env.ModPackDir, "locked")
	os.MkdirAll(locked, 0o755)
	os.Chmod(locked, 0)
	t.Cleanup(func() { os.Chmod(locked, 0o755) })
	NewModPackMap() // must not panic; whether it errors is not important
}

func TestLegacyModpackMigrationWalkErrorNoPanic(t *testing.T) {
	skipUnlessPermsEnforced(t)
	env := testenv.New(t)
	old := filepath.Join(env.Dir, "modpacks")
	locked := filepath.Join(old, "locked")
	os.MkdirAll(locked, 0o755)
	os.Chmod(locked, 0)
	t.Cleanup(func() { os.Chmod(locked, 0o755) })
	ModStartUp() // the walk reports the unreadable dir with a non-nil error
	if _, err := os.Stat(old); err != nil {
		t.Error("the legacy dir must be kept when migration hit an error")
	}
}

func TestLegacyModpackMigration(t *testing.T) {
	env := testenv.New(t)
	setupServer(t)
	old := filepath.Join(env.Dir, "modpacks")
	os.MkdirAll(old, 0o755)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("good_1.0.0.zip")
	w.Write(makeModZip(t, "good"))
	zw.Close()
	os.WriteFile(filepath.Join(old, "legacy.zip"), buf.Bytes(), 0o644)
	os.RemoveAll(env.ModPackDir)
	ModStartUp()
	if _, err := os.Stat(filepath.Join(env.ModPackDir, "legacy", "good_1.0.0.zip")); err != nil {
		t.Errorf("legacy pack not migrated: %v", err)
	}
	if _, err := os.Stat(old); err == nil {
		t.Error("legacy dir not removed after success")
	}
}

// ---- server init

func TestNewFactorioServerUnexpectedVersionOutput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as the factorio binary")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "factorio-stub")
	os.WriteFile(bin, []byte("#!/bin/sh\necho 'not what we expect'\n"), 0o755)
	if _, err := testenv.Setup(t.TempDir(), "--bin", bin); err != nil {
		t.Fatal(err)
	}
	testenv.Restore(t)
	conf := bootstrap.GetConfig()
	os.MkdirAll(filepath.Join(conf.FactorioDir, "data"), 0o755)
	os.WriteFile(filepath.Join(conf.FactorioDir, "data", "server-settings.example.json"), []byte(`{}`), 0o644)
	t.Cleanup(func() { SetFactorioServer(Server{Settings: map[string]interface{}{}}); initErr = nil })

	err := NewFactorioServer() // used to index into a nil regexp match
	if err == nil || !strings.Contains(err.Error(), "unexpected output") {
		t.Fatalf("err = %v", err)
	}
	if InitError() == nil {
		t.Error("InitError not set")
	}
}

func TestNewFactorioServerSuccessClearsInitError(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as the factorio binary")
	}
	bin := filepath.Join(t.TempDir(), "factorio-stub")
	os.WriteFile(bin, []byte("#!/bin/sh\necho 'Version: 1.1.110 (build 1, linux64, headless)'\n"), 0o755)
	env, err := testenv.Setup(t.TempDir(), "--bin", bin)
	if err != nil {
		t.Fatal(err)
	}
	testenv.Restore(t)
	conf := bootstrap.GetConfig()
	os.MkdirAll(filepath.Join(conf.FactorioBaseModDir), 0o755)
	os.WriteFile(filepath.Join(conf.FactorioBaseModDir, "info.json"), []byte(`{"name":"base","version":"1.1.110"}`), 0o644)
	os.MkdirAll(filepath.Join(env.Dir, "data"), 0o755)
	os.WriteFile(filepath.Join(env.Dir, "data", "server-settings.example.json"), []byte(`{}`), 0o644)
	initErr = errors.New("stale")
	t.Cleanup(func() { SetFactorioServer(Server{Settings: map[string]interface{}{}}); initErr = nil })
	if err := NewFactorioServer(); err != nil {
		t.Fatal(err)
	}
	if InitError() != nil {
		t.Errorf("InitError = %v", InitError())
	}
	if GetFactorioServer().BaseModVersion != "1.1.110" {
		t.Errorf("server: %+v", GetFactorioServer())
	}
}
