package factorio

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/OpenFactorioServerManager/factorio-server-manager/api/websocket"
	"github.com/OpenFactorioServerManager/factorio-server-manager/bootstrap"
	gws "github.com/gorilla/websocket"
)

type wsMsg struct {
	RoomName string      `json:"room_name"`
	Message  interface{} `json:"message"`
}

// wsClient is a websocket client that reads in the background, so that tests
// can wait with timeouts (a read deadline would break the connection for good).
type wsClient struct {
	conn *gws.Conn
	in   chan wsMsg
}

func wsConnect(t *testing.T) *wsClient {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(websocket.ServeWs))
	t.Cleanup(srv.Close)
	conn, _, err := gws.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	c := &wsClient{conn: conn, in: make(chan wsMsg, 4096)}
	t.Cleanup(func() { conn.Close() })
	go func() {
		for {
			var m wsMsg
			if err := conn.ReadJSON(&m); err != nil {
				close(c.in)
				return
			}
			select {
			case c.in <- m:
			default:
			}
		}
	}()
	return c
}

func (c *wsClient) control(t *testing.T, typ, value string) {
	t.Helper()
	msg := map[string]interface{}{"room_name": "", "controls": map[string]string{"type": typ, "value": value}}
	if err := c.conn.WriteJSON(msg); err != nil {
		t.Fatal(err)
	}
}

// next returns the next message matching pred, or false after the timeout.
func (c *wsClient) next(pred func(wsMsg) bool, timeout time.Duration) (wsMsg, bool) {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case m, ok := <-c.in:
			if !ok {
				return wsMsg{}, false
			}
			if pred(m) {
				return m, true
			}
		case <-timer.C:
			return wsMsg{}, false
		}
	}
}

// wait is next with a failing timeout.
func (c *wsClient) wait(t *testing.T, pred func(wsMsg) bool) wsMsg {
	t.Helper()
	m, ok := c.next(pred, 5*time.Second)
	if !ok {
		t.Fatal("expected websocket message did not arrive")
	}
	return m
}

// subscribe subscribes to a room and returns once the hub really delivers to
// this client: subscribing is asynchronous, so a fixed sleep is not reliable.
// probe publishes something into the room.
func (c *wsClient) subscribe(t *testing.T, room string, probe func(), match func(wsMsg) bool) {
	t.Helper()
	c.control(t, "subscribe", room)
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		probe()
		if _, ok := c.next(match, 200*time.Millisecond); ok {
			return
		}
	}
	t.Fatalf("subscription to %s never became active", room)
}

func isLine(line string) func(wsMsg) bool {
	return func(m wsMsg) bool { return m.RoomName == "gamelog" && m.Message == line }
}

func subscribeGamelog(t *testing.T, c *wsClient) {
	t.Helper()
	c.subscribe(t, "gamelog", func() { consoleSend("probe") }, isLine("probe"))
}

// A command typed into the console travels client -> hub -> control handler ->
// RCON -> reply pump -> gamelog room -> client. This uses the real hub.
func TestConsoleCommandReplyReachesWebsocketClient(t *testing.T) {
	f := newFakeRcon(t, "pw", func(cmd string) string { return "reply to " + cmd + "\nsecond line" })
	s := &Server{Running: true}
	if err := s.dialRcon(f.addr(), "pw"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.closeRcon)
	// not restored afterwards: late control handler goroutines may still read it
	SetFactorioServer(*s)

	c := wsConnect(t)
	subscribeGamelog(t, c)
	// unique, because the room replays its cache (earlier lines) to new subscribers
	cmd := fmt.Sprintf("/evolution %d", time.Now().UnixNano())
	c.control(t, "command", cmd)

	c.wait(t, isLine("> "+cmd))
	c.wait(t, isLine("reply to "+cmd))
	c.wait(t, isLine("second line"))
	if cmds := f.commands(); len(cmds) != 1 || cmds[0] != cmd {
		t.Fatalf("game received %q", cmds)
	}
}

func TestConsoleCommandErrorReachesClientWhenNotRunning(t *testing.T) {
	SetFactorioServer(Server{})

	c := wsConnect(t)
	subscribeGamelog(t, c)
	c.control(t, "command", "/time")
	c.wait(t, isLine("Error: "+ErrNotRunning.Error()))
}

// The restart state shown in the UI is pushed over the server_status room.
func TestRestartStateIsBroadcastToStatusRoom(t *testing.T) {
	c := wsConnect(t)
	s := &Server{AutoRestart: true}
	c.subscribe(t, "server_status", s.broadcastStatus, func(m wsMsg) bool { return m.RoomName == "server_status" })
	s.setRestartState(RestartWaiting, 2, 5, 10*time.Second)

	// earlier probes are status messages too: wait for the one with the new state
	m := c.wait(t, func(m wsMsg) bool {
		return m.RoomName == "server_status" && strings.Contains(m.Message.(string), `"restart_state":"waiting"`)
	})
	var st map[string]interface{}
	if err := json.Unmarshal([]byte(m.Message.(string)), &st); err != nil {
		t.Fatal(err)
	}
	if st["restart_state"] != "waiting" || st["restart_attempt"] != float64(2) || st["restart_max"] != float64(5) ||
		st["restart_in"] != float64(10) || st["auto_restart"] != true {
		t.Fatalf("status = %v", st)
	}
}

func TestStatusJSONCarriesFormDefaults(t *testing.T) {
	setupSavesDir(t, "--game-port", "34100", "--game-port-lock", "1", "--auto-restart", "true")
	cfg := bootstrap.GetConfig()
	var s Server
	s.applyConfig(cfg)
	b, _ := json.Marshal(&s)
	var st map[string]interface{}
	json.Unmarshal(b, &st)
	if st["bindip"] != "0.0.0.0" || st["port"] != float64(34100) || st["port_lock"] != true ||
		st["auto_restart"] != true || st["restart_max"] != float64(5) {
		t.Fatalf("status = %s", b)
	}
}
