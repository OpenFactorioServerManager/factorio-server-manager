package factorio

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"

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
