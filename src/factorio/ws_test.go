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

func wsConnect(t *testing.T) *gws.Conn {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(websocket.ServeWs))
	t.Cleanup(srv.Close)
	c, _, err := gws.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func wsControl(t *testing.T, c *gws.Conn, typ, value string) {
	t.Helper()
	msg := map[string]interface{}{"room_name": "", "controls": map[string]string{"type": typ, "value": value}}
	if err := c.WriteJSON(msg); err != nil {
		t.Fatal(err)
	}
}

// wsWait reads messages until pred matches one (other rooms/lines are skipped).
func wsWait(t *testing.T, c *gws.Conn, pred func(wsMsg) bool) wsMsg {
	t.Helper()
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	for {
		var m wsMsg
		if err := c.ReadJSON(&m); err != nil {
			t.Fatalf("waiting for websocket message: %v", err)
		}
		if pred(m) {
			return m
		}
	}
}

func isLine(line string) func(wsMsg) bool {
	return func(m wsMsg) bool { return m.RoomName == "gamelog" && m.Message == line }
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
	wsControl(t, c, "subscribe", "gamelog")
	time.Sleep(100 * time.Millisecond) // subscription is processed asynchronously
	// unique, because the room replays its cache (earlier lines) to new subscribers
	cmd := fmt.Sprintf("/evolution %d", time.Now().UnixNano())
	wsControl(t, c, "command", cmd)

	wsWait(t, c, isLine("> "+cmd))
	wsWait(t, c, isLine("reply to "+cmd))
	wsWait(t, c, isLine("second line"))
	if cmds := f.commands(); len(cmds) != 1 || cmds[0] != cmd {
		t.Fatalf("game received %q", cmds)
	}
}

func TestConsoleCommandErrorReachesClientWhenNotRunning(t *testing.T) {
	SetFactorioServer(Server{})

	c := wsConnect(t)
	wsControl(t, c, "subscribe", "gamelog")
	time.Sleep(100 * time.Millisecond)
	wsControl(t, c, "command", "/time")
	wsWait(t, c, isLine("Error: "+ErrNotRunning.Error()))
}

// The restart state shown in the UI is pushed over the server_status room.
func TestRestartStateIsBroadcastToStatusRoom(t *testing.T) {
	c := wsConnect(t)
	wsControl(t, c, "subscribe", "server_status")
	time.Sleep(100 * time.Millisecond)

	s := &Server{AutoRestart: true}
	s.setRestartState(RestartWaiting, 2, 5, 10*time.Second)

	m := wsWait(t, c, func(m wsMsg) bool { return m.RoomName == "server_status" })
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
