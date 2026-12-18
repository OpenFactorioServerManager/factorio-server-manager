package factorio

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"
)

const (
	modPortalScheme = "https"
	modPortalHost   = "mods.factorio.com"

	// maxModDownloadSize caps how much of a mod download is written to disk.
	maxModDownloadSize = 2 << 30 // 2 GiB
	maxRedirects       = 5
)

// Overridable in tests only.
var (
	modPortalBase   = url.URL{Scheme: modPortalScheme, Host: modPortalHost}
	modPortalClient = newModPortalClient(false)
)

var ErrInvalidDownloadURL = errors.New("invalid mod download url")

// ModPortalModDetailsURL builds the API url of a single mod. modName is one path
// element and is escaped, never concatenated.
func modPortalDetailsURL(modName string) (string, error) {
	if modName == "" || modName == "." || modName == ".." || strings.ContainsAny(modName, "/\\?#%\x00") {
		return "", fmt.Errorf("%w: bad mod name", ErrInvalidDownloadURL)
	}
	u := modPortalBase
	u.Path = "/api/mods/" + modName
	return u.String(), nil // URL.String escapes Path
}

// BuildModDownloadURL turns the download url handed over by a client (or by the
// mod portal) into the url to fetch. The result always points to the mod portal
// host over https: the input has to be either an absolute path of the form
// /download/<mod>/<release-id>, or an absolute https url to exactly that host
// with such a path. Credentials are appended as properly encoded query values.
func BuildModDownloadURL(raw string, username string, token string) (string, error) {
	path, err := ValidateModDownloadURL(raw)
	if err != nil {
		return "", err
	}
	out := modPortalBase
	out.Path = path
	q := url.Values{}
	q.Set("username", username)
	q.Set("token", token)
	out.RawQuery = q.Encode()
	return out.String(), nil
}

// ValidateModDownloadURL checks a client supplied download url (see
// BuildModDownloadURL) and returns the normalized /download/<mod>/<id> path.
func ValidateModDownloadURL(raw string) (string, error) {
	if raw == "" || len(raw) > 2048 {
		return "", fmt.Errorf("%w: empty or too long", ErrInvalidDownloadURL)
	}
	if strings.ContainsAny(raw, "\\\x00\r\n\t ") {
		return "", fmt.Errorf("%w: illegal characters", ErrInvalidDownloadURL)
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalidDownloadURL, err)
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.Opaque != "" || raw[len(raw)-1] == '?' || strings.Contains(raw, "#") {
		return "", fmt.Errorf("%w: userinfo, query and fragment are not allowed", ErrInvalidDownloadURL)
	}
	if parsed.IsAbs() {
		if parsed.Scheme != modPortalBase.Scheme || parsed.Host != modPortalBase.Host {
			return "", fmt.Errorf("%w: only %s://%s is allowed", ErrInvalidDownloadURL, modPortalBase.Scheme, modPortalBase.Host)
		}
	} else if parsed.Host != "" || !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") {
		return "", fmt.Errorf("%w: must be an absolute path on the mod portal", ErrInvalidDownloadURL)
	}

	// expected shape: /download/<mod name>/<release id>
	segments := strings.Split(strings.TrimPrefix(parsed.Path, "/"), "/")
	if len(segments) != 3 || segments[0] != "download" {
		return "", fmt.Errorf("%w: unexpected path", ErrInvalidDownloadURL)
	}
	for _, s := range segments[1:] {
		if s == "" || s == "." || s == ".." || strings.ContainsAny(s, "\x00") {
			return "", fmt.Errorf("%w: unexpected path", ErrInvalidDownloadURL)
		}
	}
	if !isReleaseID(segments[2]) {
		return "", fmt.Errorf("%w: unexpected release id", ErrInvalidDownloadURL)
	}
	// parsed.Path is already decoded; reject encoded separators that would have
	// introduced additional segments.
	if strings.Contains(parsed.EscapedPath(), "%2F") || strings.Contains(parsed.EscapedPath(), "%2f") || strings.Contains(parsed.EscapedPath(), "%5C") || strings.Contains(parsed.EscapedPath(), "%5c") {
		return "", fmt.Errorf("%w: encoded separators", ErrInvalidDownloadURL)
	}

	return parsed.Path, nil
}

func isReleaseID(s string) bool {
	if s == "" || len(s) > 128 {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
		default:
			return false
		}
	}
	return true
}

// isDisallowedIP reports addresses the manager must never connect to on behalf
// of a mod download (loopback, private ranges, link local, metadata, ...).
func isDisallowedIP(ip net.IP) bool {
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() || ip.IsUnspecified() || ip.IsInterfaceLocalMulticast()
}

// newModPortalClient returns the http client used for mod downloads. Redirects
// (the portal redirects to its storage backend) must stay on https, are limited
// in number and the connection itself refuses non-public addresses, so neither
// the portal nor a redirect can be used to reach internal services. The
// credentials only live in the original request query, which Go does not
// forward to redirect targets. No environment proxy is used: it would make the
// address check above meaningless.
func newModPortalClient(allowPrivate bool) *http.Client {
	dialer := &net.Dialer{Timeout: 15 * time.Second}
	if !allowPrivate {
		dialer.Control = func(network, address string, c syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip := net.ParseIP(host)
			if ip == nil || isDisallowedIP(ip) {
				return fmt.Errorf("refusing to connect to %s", host)
			}
			return nil
		}
	}
	return &http.Client{
		Timeout: 30 * time.Minute,
		Transport: &http.Transport{
			DialContext:         dialer.DialContext,
			TLSHandshakeTimeout: 15 * time.Second,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return errors.New("too many redirects")
			}
			if req.URL.Scheme != "https" {
				return fmt.Errorf("refusing redirect to non-https url")
			}
			if req.URL.User != nil {
				return errors.New("refusing redirect with userinfo")
			}
			return nil
		},
	}
}
