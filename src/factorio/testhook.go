package factorio

import (
	"crypto/tls"
	"net/http"
	"net/url"
)

// UseModPortalForTesting points all mod portal requests at the given host (e.g. an
// httptest TLS server), accepting its certificate and loopback addresses (api, downloads and details). The
// returned function restores the real portal. Only for tests.
func UseModPortalForTesting(host string) (restore func()) {
	oldBase, oldClient, oldHTTP := modPortalBase, modPortalClient, portalHTTPClient
	modPortalBase = url.URL{Scheme: "https", Host: host}
	c := newModPortalClient(true)
	c.Transport.(*http.Transport).TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	modPortalClient = c
	portalHTTPClient = &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	return func() { modPortalBase, modPortalClient, portalHTTPClient = oldBase, oldClient, oldHTTP }
}

// UseFactorioAuthForTesting replaces the factorio login endpoint (auth.factorio.com
// api-login) with u. The returned function restores it. Only for tests.
func UseFactorioAuthForTesting(u string) (restore func()) {
	old := factorioAuthURL
	factorioAuthURL = u
	return func() { factorioAuthURL = old }
}

// ResetInitErrorForTesting clears the recorded server init error. Only for tests.
func ResetInitErrorForTesting() { initErr = nil }
