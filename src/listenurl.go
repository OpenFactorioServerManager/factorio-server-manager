package main

import (
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
)

// listenURLFileEnv names a file the manager writes the URL of its web UI to,
// once it listens. The Docker HEALTHCHECK reads it, so it checks what the
// manager really uses, however that was configured (flags, FSM_* variables or
// conf.json). Unset (the default outside Docker) writes nothing.
const listenURLFileEnv = "FSM_LISTEN_URL_FILE"

// localURL is the URL the web UI listening on addr answers on from this
// machine. A wildcard address is reached over loopback.
func localURL(addr net.Addr, tls bool) (string, error) {
	host, port, err := net.SplitHostPort(addr.String())
	if err != nil {
		return "", err
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsUnspecified() {
		host = "127.0.0.1"
	}
	scheme := "http"
	if tls {
		scheme = "https"
	}
	// the "%" before an IPv6 zone is escaped in a URL
	host = strings.ReplaceAll(host, "%", "%25")
	return scheme + "://" + net.JoinHostPort(host, port) + "/", nil
}

// writeListenURL writes url to path in one step, so a reader never sees a
// part of it.
func writeListenURL(path, url string) error {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // fails after a successful rename
	_, err = f.WriteString(url + "\n")
	if err == nil {
		err = f.Chmod(0o644)
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// listen opens the web server's address and, if urlFile is set, records its URL
// there. Failing to record it only warns: the web UI works without it.
func listen(addr string, tls bool, urlFile string) (net.Listener, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil || urlFile == "" {
		return ln, err
	}
	url, err := localURL(ln.Addr(), tls)
	if err == nil {
		err = writeListenURL(urlFile, url)
	}
	if err != nil {
		log.Printf("WARNING: could not write %s for the health check: %s", urlFile, err)
	}
	return ln, nil
}
