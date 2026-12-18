package bootstrap

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func writeConf(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "conf.json")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// clearEnv makes sure no FSM_* variable of the host leaks into a test.
func clearEnv(t *testing.T) {
	t.Helper()
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "FSM_") {
			t.Setenv(strings.SplitN(kv, "=", 2)[0], "")
			os.Unsetenv(strings.SplitN(kv, "=", 2)[0])
		}
	}
}

func load(t *testing.T, conf string, args ...string) Config {
	t.Helper()
	p := writeConf(t, conf)
	cfg, err := LoadConfig(append([]string{"--conf", p, "--dir", t.TempDir()}, args...))
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestDefaults(t *testing.T) {
	clearEnv(t)
	cfg := load(t, `{}`)
	if cfg.Autostart || cfg.ServerPort != "80" || cfg.FactorioRconPort < 40000 {
		t.Fatalf("unexpected defaults: autostart=%v port=%s rcon=%d", cfg.Autostart, cfg.ServerPort, cfg.FactorioRconPort)
	}
}

func TestAutostartPrecedence(t *testing.T) {
	clearEnv(t)
	cases := []struct {
		name string
		conf string
		env  string
		args []string
		want bool
	}{
		{"conf bool", `{"autostart": true}`, "", nil, true},
		{"conf string", `{"autostart": "true"}`, "", nil, true},
		{"conf missing", `{}`, "", nil, false},
		{"env", `{}`, "true", nil, true},
		{"env 1", `{}`, "1", nil, true},
		{"env overrides conf", `{"autostart": true}`, "false", nil, false},
		{"flag", `{}`, "", []string{"--autostart", "true"}, true},
		{"flag overrides conf", `{"autostart": true}`, "", []string{"--autostart", "false"}, false},
		{"flag overrides env", `{}`, "false", []string{"--autostart", "1"}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.env != "" {
				t.Setenv("FSM_AUTOSTART", c.env)
			}
			if got := bool(load(t, c.conf, c.args...).Autostart); got != c.want {
				t.Fatalf("got %v want %v", got, c.want)
			}
		})
	}
}

func TestPortPrecedence(t *testing.T) {
	clearEnv(t)
	if got := load(t, `{"server_port": "8080"}`).ServerPort; got != "8080" {
		t.Fatalf("conf: got %s", got)
	}
	t.Setenv("FSM_PORT", "9000")
	if got := load(t, `{"server_port": "8080"}`).ServerPort; got != "9000" {
		t.Fatalf("env: got %s", got)
	}
	if got := load(t, `{"server_port": "8080"}`, "--port", "7000").ServerPort; got != "7000" {
		t.Fatalf("flag: got %s", got)
	}
}

func TestRconPortPrecedence(t *testing.T) {
	clearEnv(t)
	if got := load(t, `{"rcon_port": 1111}`).FactorioRconPort; got != 1111 {
		t.Fatalf("conf: got %d", got)
	}
	t.Setenv("FSM_RCON_PORT", "2222")
	if got := load(t, `{"rcon_port": 1111}`).FactorioRconPort; got != 2222 {
		t.Fatalf("env: got %d", got)
	}
	if got := load(t, `{"rcon_port": 1111}`, "--rcon-port", "3333").FactorioRconPort; got != 3333 {
		t.Fatalf("flag: got %d", got)
	}
}

func TestInvalidAutostart(t *testing.T) {
	clearEnv(t)
	p := writeConf(t, `{}`)
	if _, err := LoadConfig([]string{"--conf", p, "--autostart", "maybe"}); err == nil {
		t.Fatal("expected error")
	}
}

func TestMalformedConfNotOverwritten(t *testing.T) {
	clearEnv(t)
	bad := `{"autostart": true,`
	p := writeConf(t, bad)
	if _, err := LoadConfig([]string{"--conf", p, "--dir", t.TempDir()}); err == nil {
		t.Fatal("expected error for malformed conf.json")
	}
	got, _ := os.ReadFile(p)
	if string(got) != bad {
		t.Fatalf("malformed conf.json was overwritten: %s", got)
	}
}

func TestAutostartSurvivesResave(t *testing.T) {
	clearEnv(t)
	// empty cookie key / rcon pass force a resave of conf.json
	p := writeConf(t, `{"autostart": true, "cookie_encryption_key": ""}`)
	cfg, err := LoadConfig([]string{"--conf", p, "--dir", t.TempDir()})
	if err != nil || !bool(cfg.Autostart) {
		t.Fatalf("err=%v autostart=%v", err, cfg.Autostart)
	}
	data, _ := os.ReadFile(p)
	if !strings.Contains(string(data), `"autostart": true`) {
		t.Fatalf("autostart lost on resave: %s", data)
	}
}

func TestSettingsFileDefault(t *testing.T) {
	clearEnv(t)
	cfg := load(t, `{}`)
	if filepath.Base(cfg.SettingsFile) != "server-settings.json" {
		t.Fatalf("settings file defaulted to directory: %s", cfg.SettingsFile)
	}
}

func TestFreshInstallSecureFalse(t *testing.T) {
	clearEnv(t)
	// no secure key, fresh install: resave happens, secure must end up false
	if cfg := load(t, `{}`); cfg.Secure {
		t.Fatal("secure must default to false")
	}
	if cfg := load(t, `{"secure": true}`); !cfg.Secure {
		t.Fatal("explicit secure:true must be kept")
	}
	// conf.json.example ships secure:false
	ex, err := os.ReadFile("../../conf.json.example")
	if err != nil {
		t.Fatal(err)
	}
	if cfg := load(t, string(ex)); cfg.Secure {
		t.Fatal("conf.json.example must not enable secure cookies")
	}
}

func TestEmptyConfIsRegenerated(t *testing.T) {
	clearEnv(t)
	for _, content := range []string{"", "  \n\t\n"} {
		cfg := load(t, content)
		if cfg.CookieEncryptionKey == "" || cfg.FactorioRconPass == "" || cfg.Secure {
			t.Fatalf("empty conf.json not regenerated properly: %+v", cfg)
		}
	}
}

func TestPublicSecretsAreReplaced(t *testing.T) {
	clearEnv(t)
	const oldKey = "V0rAXMz3fNt6Bbu/bPoU1H5+mUf3lXswrn9HsTkCe3I="
	const oldPass = "crUKEVEtEnhVOevRIjhruPEX"
	// two fresh installs from the old (public) example must get distinct secrets
	var keys, passes []string
	for i := 0; i < 2; i++ {
		p := writeConf(t, `{"rcon_pass":"`+oldPass+`","cookie_encryption_key":"`+oldKey+`"}`)
		if _, err := LoadConfig([]string{"--conf", p, "--dir", t.TempDir()}); err != nil {
			t.Fatal(err)
		}
		var saved Config
		if err := readJSONFile(p, &saved); err != nil {
			t.Fatal(err)
		}
		keys = append(keys, saved.CookieEncryptionKey)
		passes = append(passes, saved.FactorioRconPass)
	}
	for i := range keys {
		if keys[i] == oldKey || keys[i] == "" || passes[i] == oldPass || passes[i] == "" {
			t.Fatalf("public secret kept: %q %q", keys[i], passes[i])
		}
	}
	if keys[0] == keys[1] || passes[0] == passes[1] {
		t.Fatal("secrets are not unique per install")
	}
}

// The Docker entrypoint stores factorio.auth and mod_packs in the data volume by writing these
// two keys into conf.json; they must override the defaults (./factorio.auth, ./mod_packs).
func TestDataPathsFromConfJSON(t *testing.T) {
	clearEnv(t)
	cfg := load(t, `{"factorio_credentials_file":"/data/factorio.auth","mod_pack_dir":"/data/mod_packs"}`)
	if cfg.FactorioCredentialsFile != "/data/factorio.auth" {
		t.Errorf("credentials file = %q", cfg.FactorioCredentialsFile)
	}
	if cfg.FactorioModPackDir != "/data/mod_packs" {
		t.Errorf("mod pack dir = %q", cfg.FactorioModPackDir)
	}
}

func TestDataPathDefaultsWithoutConfJSONKeys(t *testing.T) {
	clearEnv(t)
	cfg := load(t, `{}`)
	if cfg.FactorioCredentialsFile != "./factorio.auth" || cfg.FactorioModPackDir != "./mod_packs" {
		t.Errorf("defaults changed: %q %q", cfg.FactorioCredentialsFile, cfg.FactorioModPackDir)
	}
}

// conf.json is rewritten by the manager (e.g. to store generated secrets); the entrypoint's
// data paths must not be lost by that.
func TestDataPathsSurviveResave(t *testing.T) {
	clearEnv(t)
	p := writeConf(t, `{"factorio_credentials_file":"/data/factorio.auth","mod_pack_dir":"/data/mod_packs","cookie_encryption_key":""}`)
	args := []string{"--conf", p, "--dir", t.TempDir()}
	if _, err := LoadConfig(args); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(args)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.FactorioCredentialsFile != "/data/factorio.auth" || cfg.FactorioModPackDir != "/data/mod_packs" {
		t.Errorf("paths lost after resave: %q %q", cfg.FactorioCredentialsFile, cfg.FactorioModPackDir)
	}
}

func TestAutoRestartPrecedence(t *testing.T) {
	clearEnv(t)
	cases := []struct {
		name string
		conf string
		env  string
		args []string
		want bool
	}{
		{"default", `{}`, "", nil, false},
		{"conf", `{"auto_restart": true}`, "", nil, true},
		{"env overrides conf", `{"auto_restart": true}`, "false", nil, false},
		{"flag overrides env", `{}`, "false", []string{"--auto-restart", "true"}, true},
		{"flag overrides conf", `{"auto_restart": true}`, "", []string{"--auto-restart", "0"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.env != "" {
				t.Setenv("FSM_AUTO_RESTART", c.env)
			}
			cfg := load(t, c.conf, c.args...)
			if bool(cfg.AutoRestart) != c.want {
				t.Fatalf("got %v want %v", cfg.AutoRestart, c.want)
			}
			if cfg.AutoRestartMaxAttempts != 5 {
				t.Fatalf("default max attempts = %d", cfg.AutoRestartMaxAttempts)
			}
		})
	}
	if _, err := LoadConfig([]string{"--conf", writeConf(t, `{}`), "--auto-restart", "maybe"}); err == nil {
		t.Fatal("invalid --auto-restart accepted")
	}
}

func TestAutoRestartMaxAttemptsFromConf(t *testing.T) {
	clearEnv(t)
	if got := load(t, `{"auto_restart_max_attempts": 2}`).AutoRestartMaxAttempts; got != 2 {
		t.Fatalf("got %d", got)
	}
}

func TestGamePortPrecedence(t *testing.T) {
	clearEnv(t)
	if cfg := load(t, `{}`); cfg.FactorioPort != 34197 || cfg.FactorioPortLock || cfg.FactorioIP != "0.0.0.0" {
		t.Fatalf("defaults: %+v", cfg)
	}
	if got := load(t, `{"factorio_port": 34000, "factorio_ip": "10.0.0.2"}`); got.FactorioPort != 34000 || got.FactorioIP != "10.0.0.2" {
		t.Fatalf("conf: %d %s", got.FactorioPort, got.FactorioIP)
	}
	t.Setenv("FSM_FACTORIO_PORT", "35000")
	if got := load(t, `{"factorio_port": 34000}`).FactorioPort; got != 35000 {
		t.Fatalf("env: %d", got)
	}
	if got := load(t, `{"factorio_port": 34000}`, "--game-port", "36000").FactorioPort; got != 36000 {
		t.Fatalf("flag: %d", got)
	}
	os.Unsetenv("FSM_FACTORIO_PORT")
	if !load(t, `{"factorio_port_lock": true}`).FactorioPortLock {
		t.Fatal("lock from conf")
	}
	if !load(t, `{}`, "--game-port-lock", "1").FactorioPortLock {
		t.Fatal("lock from flag")
	}
	if _, err := LoadConfig([]string{"--conf", writeConf(t, `{}`), "--game-port", "70000"}); err == nil {
		t.Fatal("invalid port accepted")
	}
}

func TestSaveGameBindPersists(t *testing.T) {
	clearEnv(t)
	p := writeConf(t, `{"custom_key": {"a": 1}, "server_port": "8080"}`)
	cfg, err := LoadConfig([]string{"--conf", p, "--dir", t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	configMu.Lock()
	instantiated = cfg
	configMu.Unlock()
	// the first load re-saved generated secrets; add a key the struct does not know
	if err := updateConfKeys(p, map[string]interface{}{"custom_key": 1}); err != nil {
		t.Fatal(err)
	}

	if err := SaveGameBind("192.168.1.5", 34000); err != nil {
		t.Fatal(err)
	}
	if got := GetConfig(); got.FactorioIP != "192.168.1.5" || got.FactorioPort != 34000 {
		t.Fatalf("in-memory config not updated: %s %d", got.FactorioIP, got.FactorioPort)
	}

	// a fresh start of the manager sees the remembered values; unknown keys survive
	again, err := LoadConfig([]string{"--conf", p, "--dir", t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if again.FactorioIP != "192.168.1.5" || again.FactorioPort != 34000 || again.ServerPort != "8080" {
		t.Fatalf("not persisted: %+v", again)
	}
	raw, _ := os.ReadFile(p)
	if !strings.Contains(string(raw), `"custom_key"`) {
		t.Fatalf("unknown key lost: %s", raw)
	}

	// unchanged values do not rewrite the file
	st1, _ := os.Stat(p)
	if err := SaveGameBind("192.168.1.5", 34000); err != nil {
		t.Fatal(err)
	}
	st2, _ := os.Stat(p)
	if !st1.ModTime().Equal(st2.ModTime()) {
		t.Fatal("file rewritten although nothing changed")
	}
}

func TestSaveGameBindKeepsBrokenConf(t *testing.T) {
	p := writeConf(t, `{not json`)
	if err := updateConfKeys(p, map[string]interface{}{"factorio_port": 1}); err == nil {
		t.Fatal("expected error")
	}
	if raw, _ := os.ReadFile(p); string(raw) != `{not json` {
		t.Fatalf("broken file was modified: %s", raw)
	}
}

// the shipped example must load and carry the documented defaults
func TestConfExampleLoads(t *testing.T) {
	clearEnv(t)
	raw, err := os.ReadFile(filepath.Join("..", "..", "conf.json.example"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := load(t, string(raw)) // load works on a copy in a temp dir
	if cfg.FactorioPort != 34197 || bool(cfg.FactorioPortLock) || bool(cfg.AutoRestart) || cfg.FactorioIP != "0.0.0.0" {
		t.Fatalf("example values: %+v", cfg)
	}
}

func TestValidateGamePort(t *testing.T) {
	for _, p := range []int{-1, 0, 80, 1023, 65536, 70000} {
		if err := ValidateGamePort(p); err == nil {
			t.Errorf("port %d accepted", p)
		} else if !strings.Contains(err.Error(), "between 1024 and 65535") {
			t.Errorf("unclear message for %d: %v", p, err)
		}
	}
	for _, p := range []int{1024, 34197, 65535} {
		if err := ValidateGamePort(p); err != nil {
			t.Errorf("port %d rejected: %v", p, err)
		}
	}
}

func TestGamePortFlagAndEnvRejectPrivilegedPorts(t *testing.T) {
	clearEnv(t)
	for _, p := range []string{"80", "1023", "65536"} {
		if _, err := LoadConfig([]string{"--conf", writeConf(t, `{}`), "--dir", t.TempDir(), "--game-port", p}); err == nil {
			t.Errorf("--game-port %s accepted", p)
		}
		t.Setenv("FSM_FACTORIO_PORT", p)
		if _, err := LoadConfig([]string{"--conf", writeConf(t, `{}`), "--dir", t.TempDir()}); err == nil {
			t.Errorf("FSM_FACTORIO_PORT=%s accepted", p)
		}
		os.Unsetenv("FSM_FACTORIO_PORT")
	}
	for _, p := range []string{"1024", "34197", "65535"} {
		cfg, err := LoadConfig([]string{"--conf", writeConf(t, `{}`), "--dir", t.TempDir(), "--game-port", p, "--game-port-lock", "true"})
		if err != nil || strconv.Itoa(cfg.FactorioPort) != p {
			t.Errorf("--game-port %s: %v %d", p, err, cfg.FactorioPort)
		}
	}
}

// an invalid port in conf.json must not break startup: default plus a warning
func TestInvalidConfPortFallsBackToDefault(t *testing.T) {
	clearEnv(t)
	for _, p := range []string{"80", "1023", "65536", "-5"} {
		cfg := load(t, `{"factorio_port": `+p+`}`)
		if cfg.FactorioPort != 34197 {
			t.Errorf("factorio_port %s -> %d", p, cfg.FactorioPort)
		}
		locked := load(t, `{"factorio_port": `+p+`, "factorio_port_lock": true}`)
		if locked.FactorioPort != 34197 {
			t.Errorf("locked factorio_port %s -> %d", p, locked.FactorioPort)
		}
	}
	for _, p := range []string{"1024", "34000", "65535"} {
		if got := load(t, `{"factorio_port": `+p+`}`).FactorioPort; strconv.Itoa(got) != p {
			t.Errorf("factorio_port %s -> %d", p, got)
		}
	}
}

func TestSaveGameBindRejectsInvalidPort(t *testing.T) {
	clearEnv(t)
	p := writeConf(t, `{}`)
	cfg, err := LoadConfig([]string{"--conf", p, "--dir", t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	configMu.Lock()
	instantiated = cfg
	configMu.Unlock()
	before, _ := os.ReadFile(p)
	for _, port := range []int{0, 80, 1023, 65536} {
		if err := SaveGameBind("127.0.0.1", port); err == nil {
			t.Errorf("port %d was remembered", port)
		}
	}
	after, _ := os.ReadFile(p)
	if string(before) != string(after) || GetConfig().FactorioPort != 34197 {
		t.Fatal("conf.json or config changed by rejected ports")
	}
}
