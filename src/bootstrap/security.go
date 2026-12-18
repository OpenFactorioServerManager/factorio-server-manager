package bootstrap

import (
	"crypto/tls"
	"fmt"
	"net"
	"strings"
)

const (
	// AuthModeLocal is the classic login form backed by the user database.
	AuthModeLocal = "local"
	// AuthModeProxy trusts a header set by a reverse proxy (forward-auth).
	AuthModeProxy = "proxy"
	// AuthModeNone disables authentication completely.
	AuthModeNone = "none"
)

// TLSEnabled reports whether the built-in HTTPS server is configured.
func (config Config) TLSEnabled() bool {
	return config.TLSCert != "" && config.TLSKey != ""
}

// CookieSecure reports whether the session cookie gets the Secure flag.
// It is always set when the manager serves HTTPS itself.
func (config Config) CookieSecure() bool {
	return config.Secure || config.TLSEnabled()
}

// ParseCIDRs parses a list of CIDRs; plain IPs are accepted as /32 or /128.
func ParseCIDRs(values []string) ([]*net.IPNet, error) {
	var nets []*net.IPNet
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if !strings.Contains(v, "/") {
			ip := net.ParseIP(v)
			if ip == nil {
				return nil, fmt.Errorf("invalid IP or CIDR %q", v)
			}
			bits := 128
			if ip.To4() != nil {
				bits = 32
			}
			nets = append(nets, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
			continue
		}
		_, n, err := net.ParseCIDR(v)
		if err != nil {
			return nil, fmt.Errorf("invalid CIDR %q: %w", v, err)
		}
		nets = append(nets, n)
	}
	return nets, nil
}

// validate checks the security related settings after all sources are merged.
func (config *Config) validate() error {
	// TLS: both or none
	if (config.TLSCert == "") != (config.TLSKey == "") {
		missing, set := "tls_key", "tls_cert"
		if config.TLSCert == "" {
			missing, set = "tls_cert", "tls_key"
		}
		return fmt.Errorf("TLS: %s is set but %s is missing; set both (FSM_TLS_CERT/FSM_TLS_KEY, --tls-cert/--tls-key, conf.json) or neither", set, missing)
	}
	if config.TLSEnabled() {
		if _, err := tls.LoadX509KeyPair(config.TLSCert, config.TLSKey); err != nil {
			return fmt.Errorf("TLS: cannot load certificate %q and key %q: %w", config.TLSCert, config.TLSKey, err)
		}
	}

	// auth mode
	config.AuthMode = strings.ToLower(strings.TrimSpace(config.AuthMode))
	switch config.AuthMode {
	case "":
		config.AuthMode = AuthModeLocal
	case AuthModeLocal, AuthModeProxy, AuthModeNone:
	default:
		return fmt.Errorf("auth_mode: invalid value %q (use local, proxy or none)", config.AuthMode)
	}

	if config.AuthMode == AuthModeProxy {
		config.ProxyAuthHeader = strings.TrimSpace(config.ProxyAuthHeader)
		if config.ProxyAuthHeader == "" {
			config.ProxyAuthHeader = "Remote-User"
		}
		if strings.ContainsAny(config.ProxyAuthHeader, " :\t\r\n") {
			return fmt.Errorf("proxy_auth_header: invalid header name %q", config.ProxyAuthHeader)
		}
		nets, err := ParseCIDRs(config.ProxyTrustedCIDRs)
		if err != nil {
			return fmt.Errorf("proxy_trusted_cidrs: %w", err)
		}
		if len(nets) == 0 {
			return fmt.Errorf("auth_mode proxy requires proxy_trusted_cidrs (FSM_PROXY_TRUSTED_CIDRS / --proxy-trusted-cidrs) listing the reverse proxy addresses; there is no default")
		}
	}
	return nil
}
