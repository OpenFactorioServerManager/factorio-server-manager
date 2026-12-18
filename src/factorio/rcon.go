package factorio

import (
	"errors"
	"io"
	"log"
	"net"
	"strconv"
	"strings"
	"sync"

	"github.com/OpenFactorioServerManager/factorio-server-manager/api/websocket"
	"github.com/OpenFactorioServerManager/factorio-server-manager/bootstrap"
	"github.com/OpenFactorioServerManager/factorio-server-manager/safepath"

	"github.com/OpenFactorioServerManager/rcon"
)

// rconConn is what the server needs from an RCON connection. It is satisfied
// by *rcon.RemoteConsole, tests use a fake.
type rconConn interface {
	Write(cmd string) (requestId int, err error)
	Read() (response string, requestId int, err error)
	Close() error
}

var rconMu sync.RWMutex

func (server *Server) rconConn() rconConn {
	rconMu.RLock()
	defer rconMu.RUnlock()
	return server.Rcon
}

func (server *Server) setRcon(c rconConn) {
	rconMu.Lock()
	defer rconMu.Unlock()
	server.Rcon = c
}

// closeRcon closes the RCON connection, if there is one.
func (server *Server) closeRcon() {
	if c := server.rconConn(); c != nil {
		if err := c.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			log.Printf("Error close rcon connection: %s", err)
		}
	}
}

// consoleSendFn delivers a line to everybody who watches the console. Tests
// replace it (setConsoleSend) to capture what would be sent over the websocket.
var (
	consoleSendMu sync.RWMutex
	consoleSendFn = func(line string) {
		websocket.WebsocketHub.GetRoom("gamelog").Send(line)
	}
)

func consoleSend(line string) {
	consoleSendMu.RLock()
	f := consoleSendFn
	consoleSendMu.RUnlock()
	f(line)
}

// setConsoleSend replaces the console sink and returns the previous one.
func setConsoleSend(f func(string)) (old func(string)) {
	consoleSendMu.Lock()
	defer consoleSendMu.Unlock()
	old, consoleSendFn = consoleSendFn, f
	return old
}

func connectRC() error {
	config := bootstrap.GetConfig()
	rconAddr := config.ServerIP + ":" + strconv.Itoa(config.FactorioRconPort)
	return GetFactorioServer().dialRcon(rconAddr, config.FactorioRconPass)
}

// dialRcon connects to the RCON interface and starts forwarding replies.
func (server *Server) dialRcon(addr, password string) error {
	c, err := rcon.Dial(addr, password)
	if err != nil {
		log.Printf("Cannot create rcon session: %s", err)
		return err
	}
	log.Printf("rcon session established on %s", addr)

	// a reconnect (the game logs the RCON line again) replaces the old session
	if old := server.rconConn(); old != nil {
		old.Close()
	}
	server.setRcon(c)
	go pumpRconReplies(c, consoleSend)

	return nil
}

// pumpRconReplies reads the replies of the game to RCON commands and passes
// them, line by line, to send, until the connection is closed. The RCON
// library read has a long timeout: running into it is not an error.
func pumpRconReplies(c rconConn, send func(line string)) {
	for {
		response, _, err := c.Read()
		if err != nil {
			var netErr net.Error
			if errors.As(err, &netErr) && netErr.Timeout() {
				continue
			}
			if err != io.EOF && !errors.Is(err, net.ErrClosed) && !strings.Contains(err.Error(), "closed network connection") {
				log.Printf("Stopped reading rcon replies: %s", err)
			}
			return
		}

		response = strings.TrimRight(response, "\r\n")
		if response == "" {
			continue
		}
		for _, line := range strings.Split(response, "\n") {
			send(strings.TrimRight(line, "\r"))
		}
	}
}

var (
	ErrNotRunning = errors.New("factorio server is not running")
	ErrNoRcon     = errors.New("rcon connection to the factorio server is not established yet")
)

// SendCommand runs a command on the game over RCON. The command is echoed to
// the console, the reply of the game arrives there asynchronously.
func (server *Server) SendCommand(command string) error {
	command = strings.TrimSpace(command)
	if command == "" {
		return errors.New("empty command")
	}
	if !server.GetRunning() {
		return ErrNotRunning
	}
	c := server.rconConn()
	if c == nil {
		return ErrNoRcon
	}

	// echo first: the reply can arrive before Write returns
	consoleSend("> " + command)
	reqId, err := c.Write(command)
	if err != nil {
		return err
	}
	log.Printf("Command send to Factorio: %s, with rcon request id: %v", command, reqId)
	return nil
}

// SaveGameAs makes the running game save under the given name (RCON
// /server-save). The name is validated like every other save name.
func (server *Server) SaveGameAs(name string) (path string, err error) {
	name = strings.TrimSuffix(name, ".zip") // the game appends it itself
	if err = safepath.ValidateName(name); err != nil {
		return "", err
	}
	if path, err = SavePath(name + ".zip"); err != nil {
		return "", err
	}
	if err = server.SendCommand("/server-save " + name); err != nil {
		return "", err
	}
	return path, nil
}
