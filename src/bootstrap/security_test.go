package bootstrap

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func writeCert(t *testing.T) (certPath, keyPath string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "localhost"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDer, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	certPath = filepath.Join(dir, "cert.pem")
	keyPath = filepath.Join(dir, "key.pem")
	os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600)
	os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDer}), 0o600)
	return
}

func loadErr(t *testing.T, conf string, args ...string) (Config, error) {
	t.Helper()
	p := writeConf(t, conf)
	return LoadConfig(append([]string{"--conf", p, "--dir", t.TempDir()}, args...))
}

// jsonKV builds a one-key JSON object; paths may contain backslashes on Windows.
func jsonKV(k, v string) string {
	b, _ := json.Marshal(map[string]string{k: v})
	return string(b)
}

func TestTLSValidation(t *testing.T) {
	clearEnv(t)
	cert, key := writeCert(t)

	cfg, err := loadErr(t, `{}`)
	if err != nil || cfg.TLSEnabled() {
		t.Fatalf("default must be plain http: %v %v", err, cfg.TLSEnabled())
	}

	if _, err := loadErr(t, `{}`, "--tls-cert", cert); err == nil || !strings.Contains(err.Error(), "tls_key is missing") {
		t.Fatalf("expected missing key error, got %v", err)
	}
	if _, err := loadErr(t, jsonKV("tls_key", key)); err == nil || !strings.Contains(err.Error(), "tls_cert is missing") {
		t.Fatalf("expected missing cert error, got %v", err)
	}
	if _, err := loadErr(t, `{}`, "--tls-cert", cert, "--tls-key", filepath.Join(t.TempDir(), "missing.pem")); err == nil || !strings.Contains(err.Error(), "cannot load") {
		t.Fatalf("expected load error, got %v", err)
	}

	// conf.json < env < flags
	t.Setenv("FSM_TLS_CERT", cert)
	t.Setenv("FSM_TLS_KEY", key)
	cfg, err = loadErr(t, `{}`)
	if err != nil || !cfg.TLSEnabled() || !cfg.CookieSecure() {
		t.Fatalf("env TLS: %v %+v", err, cfg)
	}
	cfg, err = loadErr(t, `{"secure": false}`)
	if err != nil || !cfg.CookieSecure() {
		t.Fatalf("TLS must force the Secure cookie flag: %v", err)
	}
}

func TestAuthModeValidation(t *testing.T) {
	clearEnv(t)

	cfg, err := loadErr(t, `{}`)
	if err != nil || cfg.AuthMode != AuthModeLocal {
		t.Fatalf("default must be local: %v %q", err, cfg.AuthMode)
	}
	if _, err := loadErr(t, `{"auth_mode": "bogus"}`); err == nil {
		t.Fatal("expected error for invalid mode")
	}
	if _, err := loadErr(t, `{"auth_mode": "proxy"}`); err == nil || !strings.Contains(err.Error(), "proxy_trusted_cidrs") {
		t.Fatalf("proxy without CIDRs must fail, got %v", err)
	}
	if _, err := loadErr(t, `{"auth_mode": "proxy", "proxy_trusted_cidrs": ["nope"]}`); err == nil {
		t.Fatal("expected error for invalid CIDR")
	}
	cfg, err = loadErr(t, `{"auth_mode": "proxy", "proxy_trusted_cidrs": ["10.0.0.0/8"]}`)
	if err != nil || cfg.ProxyAuthHeader != "Remote-User" {
		t.Fatalf("proxy conf: %v %q", err, cfg.ProxyAuthHeader)
	}
	cfg, err = loadErr(t, `{"auth_mode": "proxy", "proxy_trusted_cidrs": ["10.0.0.0/8"]}`,
		"--proxy-auth-header", "X-Auth-User", "--proxy-trusted-cidrs", "192.168.1.5,172.16.0.0/12")
	if err != nil || cfg.ProxyAuthHeader != "X-Auth-User" || len(cfg.ProxyTrustedCIDRs) != 2 {
		t.Fatalf("flags must override conf.json: %v %+v", err, cfg.ProxyTrustedCIDRs)
	}
	t.Setenv("FSM_AUTH_MODE", "NONE")
	cfg, err = loadErr(t, `{}`)
	if err != nil || cfg.AuthMode != AuthModeNone {
		t.Fatalf("env auth mode: %v %q", err, cfg.AuthMode)
	}
}

func TestParseCIDRs(t *testing.T) {
	nets, err := ParseCIDRs([]string{"10.0.0.0/8", " 192.168.1.5 ", "2001:db8::/32", "::1", ""})
	if err != nil || len(nets) != 4 {
		t.Fatalf("got %v %v", nets, err)
	}
	contains := map[string]bool{"10.9.9.9": true, "192.168.1.5": true, "192.168.1.6": false, "2001:db8::1": true, "::1": true, "::2": false, "11.0.0.1": false}
	for ip, want := range contains {
		got := false
		for _, n := range nets {
			if n.Contains(net.ParseIP(ip)) {
				got = true
			}
		}
		if got != want {
			t.Errorf("%s: got %v want %v", ip, got, want)
		}
	}
	for _, bad := range []string{"nope", "10.0.0.0/33", "10.0.0.0/", "1.2.3.4.5", "::g"} {
		if _, err := ParseCIDRs([]string{bad}); err == nil {
			t.Errorf("%q must be rejected", bad)
		}
	}
	if n, err := ParseCIDRs(nil); err != nil || len(n) != 0 {
		t.Errorf("empty list: %v %v", n, err)
	}
}

func TestTLSEnabledAndCookieSecure(t *testing.T) {
	cases := []struct {
		cfg    Config
		tls    bool
		secure bool
	}{
		{Config{}, false, false},
		{Config{Secure: true}, false, true},
		{Config{TLSCert: "c", TLSKey: "k"}, true, true},
		{Config{TLSCert: "c"}, false, false},
		{Config{TLSKey: "k"}, false, false},
		{Config{TLSCert: "c", TLSKey: "k", Secure: false}, true, true},
	}
	for i, c := range cases {
		if c.cfg.TLSEnabled() != c.tls || c.cfg.CookieSecure() != c.secure {
			t.Errorf("case %d: tls=%v secure=%v", i, c.cfg.TLSEnabled(), c.cfg.CookieSecure())
		}
	}
}

func TestNewSettingsPrecedence(t *testing.T) {
	clearEnv(t)
	cert, key := writeCert(t)
	cert2, key2 := writeCert(t)
	conf := `{"auth_mode":"proxy","proxy_auth_header":"X-Conf","proxy_trusted_cidrs":["10.0.0.0/8"]}`

	cfg, err := loadErr(t, conf)
	if err != nil || cfg.ProxyAuthHeader != "X-Conf" || len(cfg.ProxyTrustedCIDRs) != 1 {
		t.Fatalf("conf.json value must beat the default: %v %+v", err, cfg)
	}

	t.Setenv("FSM_PROXY_AUTH_HEADER", "X-Env")
	t.Setenv("FSM_PROXY_TRUSTED_CIDRS", "172.16.0.0/12,192.168.0.0/16")
	t.Setenv("FSM_TLS_CERT", cert)
	t.Setenv("FSM_TLS_KEY", key)
	cfg, err = loadErr(t, conf)
	if err != nil || cfg.ProxyAuthHeader != "X-Env" || len(cfg.ProxyTrustedCIDRs) != 2 || cfg.TLSCert != cert {
		t.Fatalf("env must beat conf.json: %v %+v", err, cfg)
	}

	cfg, err = loadErr(t, conf, "--proxy-auth-header", "X-Flag", "--proxy-trusted-cidrs", "1.2.3.4", "--proxy-trusted-cidrs", "5.6.7.0/24", "--tls-cert", cert2, "--tls-key", key2, "--auth-mode", "Proxy")
	if err != nil || cfg.ProxyAuthHeader != "X-Flag" || len(cfg.ProxyTrustedCIDRs) != 2 || cfg.TLSCert != cert2 || cfg.TLSKey != key2 || cfg.AuthMode != AuthModeProxy {
		t.Fatalf("flags must beat env (repeatable, case-insensitive mode): %v %+v", err, cfg)
	}
}

func TestAuthModeNormalizationAndHeaderValidation(t *testing.T) {
	clearEnv(t)
	cfg, err := loadErr(t, `{"auth_mode":"  PROXY ","proxy_trusted_cidrs":["10.0.0.0/8"],"proxy_auth_header":" X-User "}`)
	if err != nil || cfg.AuthMode != AuthModeProxy || cfg.ProxyAuthHeader != "X-User" {
		t.Fatalf("%v %+v", err, cfg)
	}
	cfg, err = loadErr(t, `{"auth_mode":"proxy","proxy_trusted_cidrs":["10.0.0.0/8"],"proxy_auth_header":""}`)
	if err != nil || cfg.ProxyAuthHeader != "Remote-User" {
		t.Fatalf("empty header falls back to Remote-User: %v %q", err, cfg.ProxyAuthHeader)
	}
	for _, h := range []string{"Bad Header", "Bad:Header", "Bad\\r\\nInjected: x", "Tab\\tHeader"} {
		if _, err := loadErr(t, `{"auth_mode":"proxy","proxy_trusted_cidrs":["10.0.0.0/8"],"proxy_auth_header":"`+h+`"}`); err == nil {
			t.Errorf("header %q must be rejected", h)
		}
	}
	// the CIDR list is only required for proxy mode
	for _, m := range []string{"local", "none"} {
		if _, err := loadErr(t, `{"auth_mode":"`+m+`"}`); err != nil {
			t.Errorf("%s: %v", m, err)
		}
	}
	if _, err := loadErr(t, `{"auth_mode":"proxy","proxy_trusted_cidrs":[]}`); err == nil {
		t.Error("an empty CIDR list must not mean 'trust everybody'")
	}
	if _, err := loadErr(t, `{"auth_mode":"proxy","proxy_trusted_cidrs":["0.0.0.0/0"]}`); err != nil {
		t.Errorf("an explicit 0.0.0.0/0 is the operator's choice: %v", err)
	}
}

func TestResavePreservesNewSettings(t *testing.T) {
	clearEnv(t)
	cert, key := writeCert(t)
	p := writeConf(t, jsonKV("tls_cert", cert)[:len(jsonKV("tls_cert", cert))-1]+`,"tls_key":`+strconv.Quote(key)+`,"auth_mode":"proxy","proxy_auth_header":"X-U","proxy_trusted_cidrs":["10.0.0.0/8"]}`)
	if _, err := LoadConfig([]string{"--conf", p, "--dir", t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	// loading generated secrets and rewrote conf.json; the new keys must survive
	raw, _ := os.ReadFile(p)
	var kv map[string]json.RawMessage
	if err := json.Unmarshal(raw, &kv); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"tls_cert", "tls_key", "auth_mode", "proxy_auth_header", "proxy_trusted_cidrs", "cookie_encryption_key"} {
		if _, ok := kv[k]; !ok {
			t.Errorf("key %s lost on resave: %s", k, raw)
		}
	}
	// env/flag values are not persisted
	t.Setenv("FSM_AUTH_MODE", "none")
	if _, err := LoadConfig([]string{"--conf", p, "--dir", t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(p)
	if !strings.Contains(string(raw), `"auth_mode": "proxy"`) {
		t.Errorf("env override was persisted: %s", raw)
	}
}

func TestSecurityDefaults(t *testing.T) {
	clearEnv(t)
	cfg, err := loadErr(t, `{}`)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AuthMode != AuthModeLocal || cfg.TLSEnabled() || cfg.TLSCert != "" || len(cfg.ProxyTrustedCIDRs) != 0 || cfg.CookieSecure() {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
}
