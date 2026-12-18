// Package testenv sets up an isolated Factorio directory layout and manager
// configuration in a temp dir, for tests that must not depend on a real
// installation, a .env file or the real mod portal.
package testenv

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/OpenFactorioServerManager/factorio-server-manager/bootstrap"
)

type Env struct {
	Dir        string
	SavesDir   string
	ModsDir    string
	ModPackDir string
}

// Setup creates the layout below dir and initializes bootstrap's global config for it.
func Setup(dir string, extraArgs ...string) (*Env, error) {
	e := &Env{
		Dir:        dir,
		SavesDir:   filepath.Join(dir, "saves"),
		ModsDir:    filepath.Join(dir, "mods"),
		ModPackDir: filepath.Join(dir, "mod_packs"),
	}
	for _, d := range []string{e.SavesDir, e.ModsDir, e.ModPackDir, filepath.Join(dir, "config")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, err
		}
	}
	conf := filepath.Join(dir, "conf.json")
	// marshal, so Windows paths (backslashes) are escaped correctly
	confJSON, err := json.Marshal(map[string]interface{}{
		"sq_lite_database_file": filepath.Join(dir, "sqlite.db"),
		"rcon_port":             45000,
	})
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(conf, confJSON, 0o644); err != nil {
		return nil, err
	}
	bootstrap.NewConfig(append([]string{"--dir", dir, "--conf", conf, "--mod-pack-dir", e.ModPackDir}, extraArgs...))
	return e, nil
}

// Restore registers a cleanup that puts the global config back to what it is now,
// so a test that calls Setup does not leave later tests with a deleted temp dir.
func Restore(t *testing.T) {
	t.Helper()
	old := bootstrap.GetConfig()
	t.Cleanup(func() { bootstrap.SetConfig(old) })
}

// New is Setup in t.TempDir(), also changing into it for the test (the portal
// credentials file is cwd relative).
func New(t *testing.T) *Env {
	t.Helper()
	Restore(t)
	e, err := Setup(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	old, _ := os.Getwd()
	if err := os.Chdir(e.Dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chdir(old) })
	return e
}
