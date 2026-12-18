package factorio

import (
	"crypto/tls"
	"net/http"
	"net/url"
)

// SetPortalForTest points the mod portal api and downloads at host (a local
// TLS test server, host:port) and accepts its self signed certificate. The
// returned function restores the real portal. Only meant for tests of other
// packages; tests in this package set the variables directly.
func SetPortalForTest(host string) (restore func()) {
	oldBase, oldClient, oldHTTP := modPortalBase, modPortalClient, portalHTTPClient
	modPortalBase = url.URL{Scheme: "https", Host: host}
	c := newModPortalClient(true)
	c.Transport.(*http.Transport).TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	modPortalClient = c
	portalHTTPClient = &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	return func() { modPortalBase, modPortalClient, portalHTTPClient = oldBase, oldClient, oldHTTP }
}

// SetAuthURLForTest replaces the factorio login endpoint, see SetPortalForTest.
func SetAuthURLForTest(u string) (restore func()) {
	old := factorioAuthURL
	factorioAuthURL = u
	return func() { factorioAuthURL = old }
}
