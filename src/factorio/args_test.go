package factorio

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/OpenFactorioServerManager/factorio-server-manager/bootstrap"
)

func argValue(args []string, name string) (string, bool) {
	for i, a := range args {
		if a == name && i+1 < len(args) {
			return args[i+1], true
		}
	}
	return "", false
}

func TestBuildArgsModDirectory(t *testing.T) {
	dir := setupSavesDir(t)
	s := &Server{BindIP: "10.0.0.2", Port: 34000, Savefile: "Load Latest"}
	args, err := s.buildArgs(bootstrap.GetConfig(), false)
	if err != nil {
		t.Fatal(err)
	}
	mods, ok := argValue(args, "--mod-directory")
	if !ok || mods != filepath.Join(dir, "mods") {
		t.Fatalf("--mod-directory = %q (%v), args: %v", mods, ok, args)
	}
	if v, _ := argValue(args, "--bind"); v != "10.0.0.2" {
		t.Fatalf("bind = %q", v)
	}
	if v, _ := argValue(args, "--port"); v != "34000" {
		t.Fatalf("port = %q", v)
	}
}

func TestBuildArgsCustomModsDir(t *testing.T) {
	custom := filepath.Join(t.TempDir(), "my mods")
	dir := setupSavesDir(t)
	// mods_dir from conf.json
	conf := filepath.Join(dir, "conf.json")
	writeFile(t, conf, `{"rcon_port": 45001, "mods_dir": `+jsonString(custom)+`}`)
	bootstrap.NewConfig([]string{"--dir", dir, "--conf", conf})

	s := &Server{Savefile: "Load Latest"}
	args, err := s.buildArgs(bootstrap.GetConfig(), false)
	if err != nil {
		t.Fatal(err)
	}
	if mods, _ := argValue(args, "--mod-directory"); mods != custom {
		t.Fatalf("--mod-directory = %q want %q", mods, custom)
	}
}

func TestBuildArgsSaves(t *testing.T) {
	dir := setupSavesDir(t)
	cfg := bootstrap.GetConfig()

	s := &Server{Savefile: "mysave.zip"}
	args, err := s.buildArgs(cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := argValue(args, "--start-server"); v != filepath.Join(dir, "saves", "mysave.zip") {
		t.Fatalf("--start-server = %q", v)
	}

	// an automatic restart always continues from the newest save
	args, _ = s.buildArgs(cfg, true)
	if !strings.Contains(strings.Join(args, " "), "--start-server-load-latest") {
		t.Fatalf("restart args: %v", args)
	}
	if _, ok := argValue(args, "--start-server"); ok {
		t.Fatalf("restart must not pin the old save: %v", args)
	}

	if _, err := (&Server{Savefile: "../../etc/passwd"}).buildArgs(cfg, false); err == nil {
		t.Fatal("path traversal accepted")
	}
}

func TestGamePortLock(t *testing.T) {
	setupSavesDir(t, "--game-port", "34100")
	cfg := bootstrap.GetConfig()
	if got := GamePort(cfg, 34500); got != 34500 {
		t.Fatalf("unlocked: %d", got)
	}
	setupSavesDir(t, "--game-port", "34100", "--game-port-lock", "true")
	cfg = bootstrap.GetConfig()
	if got := GamePort(cfg, 34500); got != 34100 {
		t.Fatalf("locked: %d", got)
	}
	s := &Server{Savefile: "Load Latest", Port: 34500}
	args, _ := s.buildArgs(cfg, false)
	if v, _ := argValue(args, "--port"); v != "34100" {
		t.Fatalf("--port = %s", v)
	}
}
