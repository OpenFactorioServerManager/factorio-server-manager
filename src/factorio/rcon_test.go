package factorio

import (
	"encoding/json"
	"os"
	"path/filepath"

	"encoding/binary"
	"github.com/OpenFactorioServerManager/factorio-server-manager/bootstrap"
	"github.com/OpenFactorioServerManager/rcon"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeRcon is a minimal RCON server speaking the Source RCON protocol.
type fakeRcon struct {
	ln       net.Listener
	password string
	// reply produces the answer to a command
	reply func(cmd string) string
	mu    sync.Mutex
	got   []string
	conns []net.Conn
}

func newFakeRcon(t *testing.T, password string, reply func(string) string) *fakeRcon {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeRcon{ln: ln, password: password, reply: reply}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			f.mu.Lock()
			f.conns = append(f.conns, c)
			f.mu.Unlock()
			go f.serve(c)
		}
	}()
	return f
}

func (f *fakeRcon) addr() string { return f.ln.Addr().String() }

func (f *fakeRcon) commands() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.got...)
}

func (f *fakeRcon) dropConnections() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.conns {
		c.Close()
	}
}

func writePacket(c net.Conn, id, typ int32, body string) {
	buf := make([]byte, 0, 14+len(body))
	buf = binary.LittleEndian.AppendUint32(buf, uint32(10+len(body)))
	buf = binary.LittleEndian.AppendUint32(buf, uint32(id))
	buf = binary.LittleEndian.AppendUint32(buf, uint32(typ))
	buf = append(buf, body...)
	buf = append(buf, 0, 0)
	c.Write(buf)
}

func (f *fakeRcon) serve(c net.Conn) {
	defer c.Close()
	for {
		var size int32
		if err := binary.Read(c, binary.LittleEndian, &size); err != nil {
			return
		}
		data := make([]byte, size)
		if _, err := io.ReadFull(c, data); err != nil {
			return
		}
		id := int32(binary.LittleEndian.Uint32(data[0:4]))
		typ := int32(binary.LittleEndian.Uint32(data[4:8]))
		body := string(data[8 : len(data)-2])
		switch typ {
		case 3: // auth
			if body != f.password {
				id = -1
			}
			writePacket(c, id, 2, "")
		case 2: // exec
			f.mu.Lock()
			f.got = append(f.got, body)
			f.mu.Unlock()
			writePacket(c, id, 0, f.reply(body))
		}
	}
}

// capture replaces consoleSend for the duration of the test.
type capture struct {
	mu    sync.Mutex
	lines []string
}

func captureConsole(t *testing.T) *capture {
	t.Helper()
	c := &capture{}
	old := consoleSend
	consoleSend = func(line string) {
		c.mu.Lock()
		c.lines = append(c.lines, line)
		c.mu.Unlock()
	}
	t.Cleanup(func() { consoleSend = old })
	return c
}

func (c *capture) get() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.lines...)
}

func (c *capture) waitFor(t *testing.T, n int) []string {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if l := c.get(); len(l) >= n {
			return l
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("expected %d console lines, got %q", n, c.get())
	return nil
}

func runningServerWithRcon(t *testing.T, f *fakeRcon) *Server {
	t.Helper()
	s := &Server{Running: true}
	if err := s.dialRcon(f.addr(), f.password); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.closeRcon)
	return s
}

func TestRconReplyReachesConsole(t *testing.T) {
	out := captureConsole(t)
	f := newFakeRcon(t, "pw", func(cmd string) string { return "Reply to " + cmd })
	s := runningServerWithRcon(t, f)

	if err := s.SendCommand("  /time "); err != nil {
		t.Fatal(err)
	}
	got := out.waitFor(t, 2)
	if got[0] != "> /time" || got[1] != "Reply to /time" {
		t.Fatalf("console lines: %q", got)
	}
	if cmds := f.commands(); len(cmds) != 1 || cmds[0] != "/time" {
		t.Fatalf("commands received by the game: %q", cmds)
	}
}

func TestRconMultiLineAndEmptyReplies(t *testing.T) {
	out := captureConsole(t)
	f := newFakeRcon(t, "pw", func(cmd string) string {
		if cmd == "/silent" {
			return ""
		}
		return "Players (2):\r\n  alice\n  bob\n"
	})
	s := runningServerWithRcon(t, f)

	if err := s.SendCommand("/silent"); err != nil {
		t.Fatal(err)
	}
	if err := s.SendCommand("/players"); err != nil {
		t.Fatal(err)
	}
	got := out.waitFor(t, 5)
	want := []string{"> /silent", "> /players", "Players (2):", "  alice", "  bob"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestSendCommandErrors(t *testing.T) {
	captureConsole(t)
	if err := (&Server{}).SendCommand("/time"); err != ErrNotRunning {
		t.Fatalf("not running: %v", err)
	}
	if err := (&Server{Running: true}).SendCommand("/time"); err != ErrNoRcon {
		t.Fatalf("no rcon: %v", err)
	}
	if err := (&Server{Running: true}).SendCommand("   "); err == nil {
		t.Fatal("empty command accepted")
	}
}

func TestRconWrongPassword(t *testing.T) {
	f := newFakeRcon(t, "right", func(string) string { return "" })
	s := &Server{Running: true}
	if err := s.dialRcon(f.addr(), "wrong"); err == nil {
		t.Fatal("expected authentication failure")
	}
}

func TestPumpStopsWhenConnectionDrops(t *testing.T) {
	captureConsole(t)
	f := newFakeRcon(t, "pw", func(string) string { return "x" })
	c, err := rconDialForTest(f)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		pumpRconReplies(c, func(string) {})
		close(done)
	}()
	f.dropConnections()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("reply pump did not stop after the connection was closed")
	}
}

func TestSaveGameAsValidatesName(t *testing.T) {
	captureConsole(t)
	setupSavesDir(t)
	f := newFakeRcon(t, "pw", func(string) string { return "" })
	s := runningServerWithRcon(t, f)

	for _, bad := range []string{"", "../evil", "a/b", `a\b`, "line\nbreak", "/c game.print('x')\n/quit", ".."} {
		if _, err := s.SaveGameAs(bad); err == nil {
			t.Errorf("name %q was accepted", bad)
		}
	}
	if cmds := f.commands(); len(cmds) != 0 {
		t.Fatalf("invalid names reached the game: %q", cmds)
	}

	path, err := s.SaveGameAs("my save 1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(path, "my save 1.zip") {
		t.Fatalf("unexpected path %s", path)
	}
	deadline := time.Now().Add(2 * time.Second)
	for len(f.commands()) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if cmds := f.commands(); len(cmds) != 1 || cmds[0] != "/server-save my save 1" {
		t.Fatalf("commands: %q", cmds)
	}
}

func rconDialForTest(f *fakeRcon) (*rcon.RemoteConsole, error) {
	return rcon.Dial(f.addr(), f.password)
}

// setupSavesDir points the global config to a scratch factorio dir.
func setupSavesDir(t *testing.T, extra ...string) string {
	t.Helper()
	dir := t.TempDir()
	conf := filepath.Join(dir, "conf.json")
	if err := os.WriteFile(conf, []byte(`{"rcon_port": 45001}`), 0o600); err != nil {
		t.Fatal(err)
	}
	bootstrap.NewConfig(append([]string{"--dir", dir, "--conf", conf}, extra...))
	for _, d := range []string{"saves", "config"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func TestSaveGameAsStripsZipSuffix(t *testing.T) {
	captureConsole(t)
	setupSavesDir(t)
	f := newFakeRcon(t, "pw", func(string) string { return "" })
	s := runningServerWithRcon(t, f)
	path, err := s.SaveGameAs("foo.zip")
	if err != nil || !strings.HasSuffix(path, "foo.zip") || strings.HasSuffix(path, "foo.zip.zip") {
		t.Fatalf("path=%s err=%v", path, err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for len(f.commands()) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if cmds := f.commands(); len(cmds) != 1 || cmds[0] != "/server-save foo" {
		t.Fatalf("commands: %q", cmds)
	}
}
