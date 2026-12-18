package bootstrap

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/securecookie"
	"github.com/jessevdk/go-flags"
)

// Flags holds the values given via CLI flags or FSM_* environment variables.
// There are deliberately no `default` tags: an empty value means "not set by
// the user", which lets conf.json values survive. The defaults are applied in
// defaultFlags(). Precedence: defaults < conf.json < env < CLI flags.
type Flags struct {
	ConfFile           string   `long:"conf" description:"Specify location of Factorio Server Manager config file. Default ./conf.json" env:"FSM_CONF"`
	FactorioDir        string   `long:"dir" description:"Specify location of Factorio directory. Default ./" env:"FSM_DIR"`
	ServerIP           string   `long:"host" description:"Specify IP for webserver to listen on. Default 0.0.0.0" env:"FSM_SERVER_IP"`
	FactorioIP         string   `long:"game-bind-address" description:"Specify IP for Factorio game server to listen on. Default 0.0.0.0" env:"FSM_FACTORIO_IP"`
	FactorioPort       string   `long:"port" description:"Specify a port for the server. Default 80" env:"FSM_PORT"`
	FactorioConfigFile string   `long:"config" description:"Specify location of Factorio config.ini file. Default config/config.ini" env:"FSM_FACTORIO_CONFIG_FILE"`
	FactorioMaxUpload  int64    `long:"max-upload" description:"Maximum filesize for uploaded files in MB. Default 1024" env:"FSM_MAX_UPLOAD"`
	FactorioBinary     string   `long:"bin" description:"Location of Factorio Server binary file. Default bin/x64/factorio" env:"FSM_BINARY"`
	FactorioRconPort   int      `long:"rcon-port" description:"Specify port for rcon admin console. Default random port" env:"FSM_RCON_PORT"`
	GlibcCustom        string   `long:"glibc-custom" description:"If custom glibc is required set this to true and add glibc-loc and glibc-lib-loc parameters. Default false" env:"FSM_GLIBC_CUSTOM"`
	GlibcLocation      string   `long:"glibc-loc" description:"Location glibc ld.so file if needed (ex. /opt/glibc-2.18/lib/ld-2.18.so). Default /opt/glibc-2.18/lib/ld-2.18.so" env:"FSM_GLIBC_LOCATION"`
	GlibcLibLoc        string   `long:"glibc-lib-loc" description:"Location of glibc lib folder (ex. /opt/glibc-2.18/lib). Default /opt/glibc-2.18/lib" env:"FSM_GLIBC_LIB"`
	Autostart          string   `long:"autostart" description:"Autostart factorio server on bootup of FSM [true/false/1/0]. Default false" env:"FSM_AUTOSTART"`
	FactorioGamePort   int      `long:"game-port" description:"Default port of the Factorio game server (UDP), prefilled in the Controls form. Default 34197" env:"FSM_FACTORIO_PORT"`
	GamePortLock       string   `long:"game-port-lock" description:"If true the game server always uses the configured game port, the port cannot be changed in the UI [true/false/1/0]. Default false" env:"FSM_FACTORIO_PORT_LOCK"`
	AutoRestart        string   `long:"auto-restart" description:"Restart the Factorio server with exponential backoff when it crashes [true/false/1/0]. Default false" env:"FSM_AUTO_RESTART"`
	ModPackDir         string   `long:"mod-pack-dir" description:"Directory to store mod packs. Default ./mod_packs" env:"FSM_MODPACK_DIR"`
	TLSCert            string   `long:"tls-cert" description:"Path to a PEM certificate; together with --tls-key enables built-in HTTPS. Default empty (plain HTTP)" env:"FSM_TLS_CERT"`
	TLSKey             string   `long:"tls-key" description:"Path to the PEM private key matching --tls-cert. Default empty (plain HTTP)" env:"FSM_TLS_KEY"`
	AuthMode           string   `long:"auth-mode" description:"Authentication mode: local (login form), proxy (trust a header set by a reverse proxy) or none (no login). Default local" env:"FSM_AUTH_MODE"`
	ProxyAuthHeader    string   `long:"proxy-auth-header" description:"Header carrying the username in auth mode proxy. Default Remote-User" env:"FSM_PROXY_AUTH_HEADER"`
	ProxyTrustedCIDRs  []string `long:"proxy-trusted-cidrs" description:"Comma separated CIDRs/IPs of reverse proxies allowed to set the proxy auth header (required in auth mode proxy)" env:"FSM_PROXY_TRUSTED_CIDRS" env-delim:","`
}

// Secrets that were shipped in public example configs (or are well known
// defaults). They give no protection, so they are replaced by random values.
var publicCookieKeys = map[string]bool{
	"topsecretkey": true,
	// conf.json.example of develop after #446 (committed by accident)
	"V0rAXMz3fNt6Bbu/bPoU1H5+mUf3lXswrn9HsTkCe3I=": true,
}

var publicRconPasswords = map[string]bool{
	"factorio_rcon": true,
	// conf.json.example of develop after #446 (committed by accident)
	"crUKEVEtEnhVOevRIjhruPEX": true,
}

// Game ports below MinGamePort are privileged ports, the game server must not use them.
const (
	MinGamePort     = 1024
	MaxGamePort     = 65535
	DefaultGamePort = 34197
)

// ValidateGamePort is the one check for every game port that is accepted:
// the start request, conf.json, the --game-port flag and the remembered port.
func ValidateGamePort(port int) error {
	if port < MinGamePort || port > MaxGamePort {
		return fmt.Errorf("invalid game port %d: it must be between %d and %d (ports below %d are privileged)", port, MinGamePort, MaxGamePort, MinGamePort)
	}
	return nil
}

// FlexBool is a bool that can be read from JSON as true/false, "true"/"false"
// or 1/0. It is always written as a plain JSON bool.
type FlexBool bool

func (b *FlexBool) UnmarshalJSON(data []byte) error {
	var raw interface{}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	switch v := raw.(type) {
	case bool:
		*b = FlexBool(v)
	case float64:
		*b = v != 0
	case string:
		parsed, err := ParseBool(v)
		if err != nil {
			return err
		}
		*b = FlexBool(parsed)
	case nil:
	default:
		return fmt.Errorf("cannot use %s as boolean", string(data))
	}
	return nil
}

// ParseBool accepts true/false/1/0 (case-insensitive, also yes/no/on/off).
func ParseBool(v string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "true", "1", "yes", "on":
		return true, nil
	case "false", "0", "no", "off", "":
		return false, nil
	}
	return false, fmt.Errorf("invalid boolean value %q (use true/false/1/0)", v)
}

type Config struct {
	FactorioDir             string   `json:"factorio_dir,omitempty"`
	FactorioSavesDir        string   `json:"saves_dir,omitempty"`
	FactorioBaseModDir      string   `json:"basemod_dir,omitempty"`
	FactorioModsDir         string   `json:"mods_dir,omitempty"`
	FactorioModPackDir      string   `json:"mod_pack_dir,omitempty"`
	FactorioConfigFile      string   `json:"config_file,omitempty"`
	FactorioConfigDir       string   `json:"config_directory,omitempty"`
	FactorioLog             string   `json:"logfile,omitempty"`
	FactorioBinary          string   `json:"factorio_binary,omitempty"`
	FactorioRconPort        int      `json:"rcon_port,omitempty"`
	FactorioRconPass        string   `json:"rcon_pass,omitempty"`
	FactorioCredentialsFile string   `json:"factorio_credentials_file,omitempty"`
	FactorioIP              string   `json:"factorio_ip,omitempty"`   // game bind address, remembered from the last start
	FactorioPort            int      `json:"factorio_port,omitempty"` // game port, remembered from the last start
	FactorioPortLock        FlexBool `json:"factorio_port_lock"`      // always use FactorioPort, ignore what the UI sends
	FactorioAdminFile       string   `json:"factorio_admin_file,omitempty"`
	ServerIP                string   `json:"server_ip,omitempty"`
	ServerPort              string   `json:"server_port,omitempty"`
	MaxUploadSize           int64    `json:"max_upload_size,omitempty"`
	DatabaseFile            string   `json:"database_file,omitempty"`
	SQLiteDatabaseFile      string   `json:"sq_lite_database_file,omitempty"`
	CookieEncryptionKey     string   `json:"cookie_encryption_key,omitempty"`
	SettingsFile            string   `json:"settings_file,omitempty"`
	LogFile                 string   `json:"log_file,omitempty"`
	ConfFile                string   `json:"-"`
	GlibcCustom             string   `json:"-"`
	GlibcLocation           string   `json:"-"`
	GlibcLibLoc             string   `json:"-"`
	Autostart               FlexBool `json:"autostart"`
	AutoRestart             FlexBool `json:"auto_restart"`                        // restart the game server after a crash
	AutoRestartMaxAttempts  int      `json:"auto_restart_max_attempts,omitempty"` // consecutive restarts before giving up. Default 5
	ConsoleCacheSize        int      `json:"console_cache_size,omitempty"`        // the amount of cached lines, inside the factorio output cache
	ConsoleLogFile          string   `json:"console_log_file,omitempty"`
	ChatLogFile             string   `json:"chat_log_file,omitempty"` // separate log file for chat (incl join/quit)
	Secure                  bool     `json:"secure"`                  // set to `true` to mark session cookies Secure (requires HTTPS). Default: `false`
	TLSCert                 string   `json:"tls_cert,omitempty"`
	TLSKey                  string   `json:"tls_key,omitempty"`
	AuthMode                string   `json:"auth_mode,omitempty"` // local (default), proxy or none
	ProxyAuthHeader         string   `json:"proxy_auth_header,omitempty"`
	ProxyTrustedCIDRs       []string `json:"proxy_trusted_cidrs,omitempty"`
}

// set Configs default values. JSON unmarshal will replace when it found something different
var instantiated = Config{
	ConsoleCacheSize: 25,
}

func defaultFlags() Flags {
	return Flags{
		ConfFile:           "./conf.json",
		FactorioDir:        "./",
		ServerIP:           "0.0.0.0",
		FactorioIP:         "0.0.0.0",
		FactorioPort:       "80",
		FactorioConfigFile: "config/config.ini",
		FactorioMaxUpload:  1024,
		FactorioBinary:     "bin/x64/factorio",
		GlibcCustom:        "false",
		GlibcLocation:      "/opt/glibc-2.18/lib/ld-2.18.so",
		GlibcLibLoc:        "/opt/glibc-2.18/lib",
		Autostart:          "false",
		FactorioGamePort:   DefaultGamePort,
		GamePortLock:       "false",
		AutoRestart:        "false",
		ModPackDir:         "./mod_packs",
		AuthMode:           AuthModeLocal,
		ProxyAuthHeader:    "Remote-User",
	}
}

// NewConfig builds the configuration with the precedence
// defaults < conf.json < environment (FSM_*) < CLI flags.
// A broken configuration terminates the program with a clear error message.
func NewConfig(args []string) Config {
	cfg, err := LoadConfig(args)
	if err != nil {
		log.Fatalf("Error loading configuration: %s", err)
	}
	configMu.Lock()
	instantiated = cfg
	configMu.Unlock()
	return cfg
}

// LoadConfig is like NewConfig but returns errors instead of exiting.
func LoadConfig(args []string) (Config, error) {
	var opts Flags
	parser := flags.NewParser(&opts, flags.Default|flags.IgnoreUnknown)

	_, err := parser.ParseArgs(args)
	if err != nil {
		switch flagsErr := err.(type) {
		case flags.ErrorType:
			if flagsErr == flags.ErrHelp {
				os.Exit(0)
			}
			return Config{}, err
		default:
			return Config{}, err
		}
	}

	// the flag may be repeated or comma separated (the env var is split by go-flags)
	var cidrs []string
	for _, v := range opts.ProxyTrustedCIDRs {
		for _, part := range strings.Split(v, ",") {
			if part = strings.TrimSpace(part); part != "" {
				cidrs = append(cidrs, part)
			}
		}
	}
	opts.ProxyTrustedCIDRs = cidrs

	for name, val := range map[string]string{"autostart": opts.Autostart, "game-port-lock": opts.GamePortLock, "auto-restart": opts.AutoRestart} {
		if val != "" {
			if _, err := ParseBool(val); err != nil {
				return Config{}, fmt.Errorf("%s: %w", name, err)
			}
		}
	}
	if opts.FactorioGamePort != 0 { // 0 = not set
		if err := ValidateGamePort(opts.FactorioGamePort); err != nil {
			return Config{}, fmt.Errorf("game-port: %w", err)
		}
	}

	config := Config{
		ConsoleCacheSize: 25,
	}

	confFile := opts.ConfFile
	if confFile == "" {
		confFile = defaultFlags().ConfFile
	}
	config.ConfFile = confFile

	// conf.json is loaded first, so that it can influence the derived paths
	fileKeys, err := config.updateConfigFile()
	if err != nil {
		return Config{}, err
	}
	var fileConf Config
	if err := readJSONFile(confFile, &fileConf); err != nil {
		return Config{}, err
	}

	// defaults < conf.json < env < flags (for the values that derive paths)
	eff := defaultFlags()
	if _, ok := fileKeys["factorio_dir"]; ok && fileConf.FactorioDir != "" {
		eff.FactorioDir = fileConf.FactorioDir
	}
	eff.overlay(opts)
	config.mapFlags(eff)

	// conf.json overrides defaults
	if err := readJSONFile(confFile, &config); err != nil {
		return Config{}, err
	}

	// env and CLI flags override conf.json
	config.applyExplicit(opts)

	if err := config.validate(); err != nil {
		return Config{}, err
	}

	config.finish()
	return config, nil
}

// overlay copies every explicitly set value of o into f.
func (f *Flags) overlay(o Flags) {
	if o.ConfFile != "" {
		f.ConfFile = o.ConfFile
	}
	if o.FactorioDir != "" {
		f.FactorioDir = o.FactorioDir
	}
	if o.ServerIP != "" {
		f.ServerIP = o.ServerIP
	}
	if o.FactorioIP != "" {
		f.FactorioIP = o.FactorioIP
	}
	if o.FactorioPort != "" {
		f.FactorioPort = o.FactorioPort
	}
	if o.FactorioConfigFile != "" {
		f.FactorioConfigFile = o.FactorioConfigFile
	}
	if o.FactorioMaxUpload != 0 {
		f.FactorioMaxUpload = o.FactorioMaxUpload
	}
	if o.FactorioBinary != "" {
		f.FactorioBinary = o.FactorioBinary
	}
	if o.FactorioRconPort != 0 {
		f.FactorioRconPort = o.FactorioRconPort
	}
	if o.GlibcCustom != "" {
		f.GlibcCustom = o.GlibcCustom
	}
	if o.GlibcLocation != "" {
		f.GlibcLocation = o.GlibcLocation
	}
	if o.GlibcLibLoc != "" {
		f.GlibcLibLoc = o.GlibcLibLoc
	}
	if o.Autostart != "" {
		f.Autostart = o.Autostart
	}
	if o.FactorioGamePort != 0 {
		f.FactorioGamePort = o.FactorioGamePort
	}
	if o.GamePortLock != "" {
		f.GamePortLock = o.GamePortLock
	}
	if o.AutoRestart != "" {
		f.AutoRestart = o.AutoRestart
	}
	if o.ModPackDir != "" {
		f.ModPackDir = o.ModPackDir
	}
	if o.TLSCert != "" {
		f.TLSCert = o.TLSCert
	}
	if o.TLSKey != "" {
		f.TLSKey = o.TLSKey
	}
	if o.AuthMode != "" {
		f.AuthMode = o.AuthMode
	}
	if o.ProxyAuthHeader != "" {
		f.ProxyAuthHeader = o.ProxyAuthHeader
	}
	if len(o.ProxyTrustedCIDRs) > 0 {
		f.ProxyTrustedCIDRs = o.ProxyTrustedCIDRs
	}
}

// applyExplicit re-applies the values the user explicitly set via env/flags on
// top of the values loaded from conf.json.
func (config *Config) applyExplicit(o Flags) {
	if o.FactorioDir != "" {
		config.FactorioDir = o.FactorioDir
	}
	if o.ServerIP != "" {
		config.ServerIP = o.ServerIP
	}
	if o.FactorioIP != "" {
		config.FactorioIP = o.FactorioIP
	}
	if o.FactorioPort != "" {
		config.ServerPort = o.FactorioPort
	}
	if o.FactorioConfigFile != "" {
		config.FactorioConfigFile = filepath.Join(config.FactorioDir, o.FactorioConfigFile)
	}
	if o.FactorioMaxUpload != 0 {
		config.MaxUploadSize = o.FactorioMaxUpload << 20
	}
	if o.FactorioBinary != "" {
		config.FactorioBinary = joinDir(config.FactorioDir, o.FactorioBinary)
	}
	if o.FactorioRconPort != 0 {
		config.FactorioRconPort = o.FactorioRconPort
	}
	if o.GlibcCustom != "" {
		config.GlibcCustom = o.GlibcCustom
	}
	if o.GlibcLocation != "" {
		config.GlibcLocation = o.GlibcLocation
	}
	if o.GlibcLibLoc != "" {
		config.GlibcLibLoc = o.GlibcLibLoc
	}
	if o.Autostart != "" {
		v, _ := ParseBool(o.Autostart) // validated before
		config.Autostart = FlexBool(v)
	}
	if o.FactorioGamePort != 0 {
		config.FactorioPort = o.FactorioGamePort
	}
	if o.GamePortLock != "" {
		v, _ := ParseBool(o.GamePortLock)
		config.FactorioPortLock = FlexBool(v)
	}
	if o.AutoRestart != "" {
		v, _ := ParseBool(o.AutoRestart)
		config.AutoRestart = FlexBool(v)
	}
	if o.ModPackDir != "" {
		config.FactorioModPackDir = o.ModPackDir
	}
	if o.TLSCert != "" {
		config.TLSCert = o.TLSCert
	}
	if o.TLSKey != "" {
		config.TLSKey = o.TLSKey
	}
	if o.AuthMode != "" {
		config.AuthMode = o.AuthMode
	}
	if o.ProxyAuthHeader != "" {
		config.ProxyAuthHeader = o.ProxyAuthHeader
	}
	if len(o.ProxyTrustedCIDRs) > 0 {
		config.ProxyTrustedCIDRs = o.ProxyTrustedCIDRs
	}
}

func joinDir(dir, p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(dir, p)
}

var configMu sync.RWMutex

func GetConfig() Config {
	configMu.RLock()
	defer configMu.RUnlock()
	return instantiated
}

// SetConfig replaces the global config. It exists so tests can restore the
// config they found after pointing it at a temporary directory.
func SetConfig(c Config) {
	configMu.Lock()
	defer configMu.Unlock()
	instantiated = c
}

// SaveGameBind remembers the bind address and port the game server was last
// started with, in memory and in conf.json, so that the Controls form is
// prefilled with them after a restart of the manager. Other keys of conf.json
// are kept untouched. Nothing is written when the values did not change.
func SaveGameBind(ip string, port int) error {
	if err := ValidateGamePort(port); err != nil {
		return err
	}
	configMu.Lock()
	defer configMu.Unlock()
	if instantiated.FactorioIP == ip && instantiated.FactorioPort == port {
		return nil
	}

	if instantiated.ConfFile != "" {
		if err := updateConfKeys(instantiated.ConfFile, map[string]interface{}{
			"factorio_ip":   ip,
			"factorio_port": port,
		}); err != nil {
			return err
		}
	}
	instantiated.FactorioIP = ip
	instantiated.FactorioPort = port
	return nil
}

// updateConfKeys sets the given top-level keys in a JSON config file. The file
// is replaced atomically and is never touched if it is not valid JSON.
func updateConfKeys(path string, values map[string]interface{}) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("reading config file %s: %w", path, err)
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(raw, &keys); err != nil {
		return fmt.Errorf("config file %s is not valid JSON, not updating it: %w", path, err)
	}
	for k, v := range values {
		enc, err := json.Marshal(v)
		if err != nil {
			return err
		}
		keys[k] = enc
	}
	out, err := json.MarshalIndent(keys, "", "\t")
	if err != nil {
		return err
	}

	mode := os.FileMode(0o600)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".conf-*.tmp")
	if err != nil {
		return fmt.Errorf("updating config file %s: %w", path, err)
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(append(out, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), mode); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func readJSONFile(path string, v interface{}) error {
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("opening config file %s: %w", path, err)
	}
	defer file.Close()

	if err := json.NewDecoder(file).Decode(v); err != nil {
		return fmt.Errorf("config file %s is not valid JSON, fix or remove it (it will not be overwritten): %w", path, err)
	}
	return nil
}

// updateConfigFile fills in missing secrets in conf.json. It returns the set
// of top-level keys present in the file. A malformed file is never overwritten.
func (config *Config) updateConfigFile() (map[string]json.RawMessage, error) {
	raw, err := os.ReadFile(config.ConfFile)
	if err != nil {
		return nil, fmt.Errorf("opening config file %s: %w", config.ConfFile, err)
	}

	// an empty (or whitespace-only) file is treated like {} and regenerated
	emptyFile := len(strings.TrimSpace(string(raw))) == 0
	if emptyFile {
		raw = []byte("{}")
	}

	var keys map[string]json.RawMessage
	if err := json.Unmarshal(raw, &keys); err != nil {
		return nil, fmt.Errorf("config file %s is not valid JSON, fix or remove it (it will not be overwritten): %w", config.ConfFile, err)
	}

	var conf Config
	if err := json.Unmarshal(raw, &conf); err != nil {
		return nil, fmt.Errorf("config file %s has an invalid value: %w", config.ConfFile, err)
	}

	resave := emptyFile

	// set cookie encryption key, if empty
	// also set it, if the base64 string is not valid
	_, base64Err := base64.StdEncoding.DecodeString(conf.CookieEncryptionKey)
	if conf.CookieEncryptionKey == "" || publicCookieKeys[conf.CookieEncryptionKey] || base64Err != nil {
		log.Println("CookieEncryptionKey invalid or empty, create new random one")
		randomKey := securecookie.GenerateRandomKey(32)
		conf.CookieEncryptionKey = base64.StdEncoding.EncodeToString(randomKey)

		resave = true
	}

	if conf.FactorioRconPass == "" || publicRconPasswords[conf.FactorioRconPass] {
		// password is "factorio" .. change it
		conf.FactorioRconPass = GenerateRandomPassword()

		log.Println("Rcon password default one or empty, generated new one:")
		log.Printf("Password: %s", conf.FactorioRconPass)

		resave = true
	}

	if conf.DatabaseFile != "" {
		// Migrate leveldb to sqlite
		// set new db name
		// just rename the file from the old path
		dbFileDir := filepath.Dir(conf.DatabaseFile)
		conf.SQLiteDatabaseFile = filepath.Join(dbFileDir, "sqlite.db")

		MigrateLevelDBToSqlite(conf.DatabaseFile, conf.SQLiteDatabaseFile)

		// remove old db name
		conf.DatabaseFile = ""
		resave = true
	}

	if resave {
		// save json file again
		file, err := os.Create(config.ConfFile)
		if err != nil {
			return nil, fmt.Errorf("opening config file %s for writing: %w", config.ConfFile, err)
		}
		defer file.Close()

		encoder := json.NewEncoder(file)
		encoder.SetIndent("", "\t")
		if err := encoder.Encode(conf); err != nil {
			return nil, fmt.Errorf("encoding JSON config file: %w", err)
		}

		// keys may have changed
		keys = nil
		raw, err = os.ReadFile(config.ConfFile)
		if err == nil {
			_ = json.Unmarshal(raw, &keys)
		}
	}

	return keys, nil
}

// finish derives the remaining values after all sources are merged.
func (config *Config) finish() {
	// a bad remembered/configured port must not break startup
	if err := ValidateGamePort(config.FactorioPort); err != nil {
		log.Printf("WARNING: ignoring factorio_port in the configuration, using %d instead: %s", DefaultGamePort, err)
		config.FactorioPort = DefaultGamePort
	}

	if !filepath.IsAbs(config.SettingsFile) {
		config.SettingsFile = filepath.Join(config.FactorioConfigDir, config.SettingsFile)
	}

	if config.FactorioBaseModDir == "" {
		config.FactorioBaseModDir = filepath.Join(config.FactorioDir, "data", "base")
	}

	if !filepath.IsAbs(config.FactorioAdminFile) {
		config.FactorioAdminFile = filepath.Join(config.FactorioConfigDir, config.FactorioAdminFile)
	}

	if config.FactorioRconPort == 0 {
		config.FactorioRconPort = randomPort()
		log.Println("Rcon port is empty, generated new one:", config.FactorioRconPort)
	}

	log.Printf("Max upload: %d MB (%d bytes)", config.MaxUploadSize>>20, config.MaxUploadSize)
	log.Printf("Conffile: %s", config.ConfFile)
}

// Returns random port to use for rcon connection
func randomPort() int {
	// rand needs to be initialized, else we always get the same number
	rand.Seed(time.Now().UnixNano())
	// get a random number between 40000 and 45000
	return rand.Intn(5000) + 40000
}

func (config *Config) mapFlags(flags Flags) {
	autostart, _ := ParseBool(flags.Autostart)
	config.Autostart = FlexBool(autostart)
	gamePortLock, _ := ParseBool(flags.GamePortLock)
	config.FactorioPortLock = FlexBool(gamePortLock)
	autoRestart, _ := ParseBool(flags.AutoRestart)
	config.AutoRestart = FlexBool(autoRestart)
	config.AutoRestartMaxAttempts = 5
	config.FactorioPort = flags.FactorioGamePort
	config.GlibcCustom = flags.GlibcCustom
	config.GlibcLocation = flags.GlibcLocation
	config.GlibcLibLoc = flags.GlibcLibLoc
	config.ConfFile = flags.ConfFile
	config.FactorioDir = flags.FactorioDir
	config.ServerIP = flags.ServerIP
	config.ServerPort = flags.FactorioPort
	config.FactorioIP = flags.FactorioIP
	config.FactorioSavesDir = filepath.Join(flags.FactorioDir, "saves")
	config.FactorioModsDir = filepath.Join(flags.FactorioDir, "mods")
	config.FactorioModPackDir = flags.ModPackDir
	config.FactorioConfigDir = filepath.Join(flags.FactorioDir, "config")
	config.FactorioConfigFile = filepath.Join(flags.FactorioDir, flags.FactorioConfigFile)
	config.FactorioCredentialsFile = "./factorio.auth"
	config.FactorioAdminFile = "server-adminlist.json"
	config.SettingsFile = "server-settings.json" // relative to the config directory
	config.ConsoleLogFile = filepath.Join(flags.FactorioDir, "factorio-server-console.log")
	config.FactorioRconPort = flags.FactorioRconPort
	config.TLSCert = flags.TLSCert
	config.TLSKey = flags.TLSKey
	config.AuthMode = flags.AuthMode
	config.ProxyAuthHeader = flags.ProxyAuthHeader
	config.ProxyTrustedCIDRs = flags.ProxyTrustedCIDRs

	config.MaxUploadSize = flags.FactorioMaxUpload << 20
	config.FactorioBinary = joinDir(flags.FactorioDir, flags.FactorioBinary)

	if runtime.GOOS == "windows" {
		appdata := os.Getenv("APPDATA")
		config.FactorioLog = filepath.Join(appdata, "Factorio", "factorio-current.log")
	} else {
		config.FactorioLog = filepath.Join(config.FactorioDir, "factorio-current.log")
	}
}

func failOnError(err error, msg string) {
	if err != nil {
		log.Printf("%s: %s", msg, err)
		panic(fmt.Sprintf("%s: %s", msg, err))
	}
}
