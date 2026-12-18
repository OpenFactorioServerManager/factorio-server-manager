package factorio

import (
	"crypto/tls"
	"net/http"
	"net/url"
)

// UseModPortalForTesting points all mod portal requests at the given host (e.g. an
// httptest TLS server), accepting its certificate and loopback addresses. The
// returned function restores the real portal. Only for tests.
func UseModPortalForTesting(host string) (restore func()) {
	oldBase, oldClient := modPortalBase, modPortalClient
	modPortalBase = url.URL{Scheme: "https", Host: host}
	c := newModPortalClient(true)
	c.Transport.(*http.Transport).TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	modPortalClient = c
	return func() { modPortalBase, modPortalClient = oldBase, oldClient }
}

// ResetInitErrorForTesting clears the recorded server init error. Only for tests.
func ResetInitErrorForTesting() { initErr = nil }
