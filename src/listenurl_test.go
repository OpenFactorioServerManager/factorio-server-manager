package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OpenFactorioServerManager/factorio-server-manager/bootstrap"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLocalURL(t *testing.T) {
	cases := []struct {
		ip, zone string
		tls      bool
		want     string
	}{
		{"0.0.0.0", "", false, "http://127.0.0.1:8080/"},
		{"::", "", false, "http://127.0.0.1:8080/"},
		{"10.1.2.3", "", true, "https://10.1.2.3:8080/"},
		{"::1", "", false, "http://[::1]:8080/"},
		{"fe80::1", "eth0", false, "http://[fe80::1%25eth0]:8080/"},
	}
	for _, c := range cases {
		got, err := localURL(&net.TCPAddr{IP: net.ParseIP(c.ip), Port: 8080, Zone: c.zone}, c.tls)
		require.NoError(t, err)
		assert.Equal(t, c.want, got)
	}
}

// writeCert writes a self-signed certificate, the configuration checks it loads.
func writeCert(t *testing.T, certFile, keyFile string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	require.NoError(t, err)
	keyDER, err := x509.MarshalECPrivateKey(key)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600))
	require.NoError(t, os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600))
}

// The URL follows the configuration the manager loads, in every way a flag can
// be written, with flags over FSM_* variables over conf.json.
func TestListenURLFollowsConfiguration(t *testing.T) {
	// a free port for each source
	free := func() string {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		require.NoError(t, err)
		defer ln.Close()
		_, port, err := net.SplitHostPort(ln.Addr().String())
		require.NoError(t, err)
		return port
	}
	filePort, envPort, flagPort := free(), free(), free()

	cases := []struct {
		name string
		env  map[string]string
		args []string
		want string
	}{
		{"conf.json", nil, nil, "http://127.0.0.1:" + filePort + "/"},
		{"env over conf.json", map[string]string{"FSM_PORT": envPort}, nil, "http://127.0.0.1:" + envPort + "/"},
		{"--port value over env", map[string]string{"FSM_PORT": envPort}, []string{"--port", flagPort}, "http://127.0.0.1:" + flagPort + "/"},
		{"--port=value", nil, []string{"--port=" + flagPort}, "http://127.0.0.1:" + flagPort + "/"},
		{"last --port wins", nil, []string{"--port", envPort, "--port=" + flagPort}, "http://127.0.0.1:" + flagPort + "/"},
		{"--host", map[string]string{"FSM_SERVER_IP": "127.0.0.2"}, []string{"--host", "127.0.0.1"}, "http://127.0.0.1:" + filePort + "/"},
		{"--host=value", nil, []string{"--host=0.0.0.0"}, "http://127.0.0.1:" + filePort + "/"},
		{"TLS flags", nil, []string{"--tls-cert", "c.pem", "--tls-key=k.pem"}, "https://127.0.0.1:" + filePort + "/"},
	}
	for _, c := range cases {
		for _, confForm := range []string{"--conf value", "--conf=value"} {
			t.Run(c.name+" with "+confForm, func(t *testing.T) {
				for _, k := range []string{"FSM_PORT", "FSM_SERVER_IP", "FSM_TLS_CERT", "FSM_TLS_KEY"} {
					t.Setenv(k, "") // restores the value after the test
					os.Unsetenv(k)
				}
				for k, v := range c.env {
					t.Setenv(k, v)
				}
				dir := t.TempDir()
				conf := filepath.Join(dir, "other.json")
				require.NoError(t, os.WriteFile(conf, []byte(`{"server_ip":"127.0.0.1","server_port":"`+filePort+`"}`), 0o600))
				writeCert(t, filepath.Join(dir, "c.pem"), filepath.Join(dir, "k.pem"))
				t.Chdir(dir)
				args := []string{"--conf", conf, "--dir", dir}
				if strings.Contains(confForm, "=") {
					args = []string{"--conf=" + conf, "--dir", dir}
				}

				config, err := bootstrap.LoadConfig(append(args, c.args...))
				require.NoError(t, err)
				urlFile := filepath.Join(dir, "url")
				ln, err := listen(config.ServerIP+":"+config.ServerPort, config.TLSEnabled(), urlFile)
				require.NoError(t, err)
				defer ln.Close()

				data, err := os.ReadFile(urlFile)
				require.NoError(t, err)
				assert.Equal(t, c.want+"\n", string(data))
			})
		}
	}
}

// The file holds the URL only and replaces an older one.
func TestListenURLFileIsReplaced(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "url")
	require.NoError(t, writeListenURL(path, "http://127.0.0.1:1/"))
	require.NoError(t, writeListenURL(path, "http://127.0.0.1:2/"))
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "http://127.0.0.1:2/\n", string(data))
	left, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, left, 1, "temporary files left behind")
}

// A manager that cannot listen records nothing; one that cannot record still serves.
func TestListenURLFailures(t *testing.T) {
	path := filepath.Join(t.TempDir(), "url")
	_, err := listen("127.0.0.1:not-a-port", false, path)
	assert.Error(t, err)
	assert.NoFileExists(t, path)

	ln, err := listen("127.0.0.1:0", false, filepath.Join(path, "no", "dir"))
	require.NoError(t, err)
	ln.Close()
}
