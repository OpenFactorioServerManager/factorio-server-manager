package factorio

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/ioutil"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/OpenFactorioServerManager/factorio-server-manager/api/websocket"
	"github.com/OpenFactorioServerManager/factorio-server-manager/bootstrap"
)

type Server struct {
	Cmd            *exec.Cmd              `json:"-"`
	Savefile       string                 `json:"savefile"`
	Latency        int                    `json:"latency"`
	BindIP         string                 `json:"bindip"`
	Port           int                    `json:"port"`
	Running        bool                   `json:"running"`
	Version        Version                `json:"fac_version"`
	BaseModVersion string                 `json:"base_mod_version"`
	StdOut         io.ReadCloser          `json:"-"`
	StdErr         io.ReadCloser          `json:"-"`
	StdIn          io.WriteCloser         `json:"-"`
	Settings       map[string]interface{} `json:"-"`
	Rcon           rconConn               `json:"-"`
	stopRequested  bool
	sessionGen     int
	restartCancel  chan struct{}
	startClaim     int
	launching      bool
	exiting        bool
	LogChan        chan []string `json:"-"`

	PortLock       bool   `json:"port_lock"`       // the game port is fixed by the configuration
	AutoRestart    bool   `json:"auto_restart"`    // restart after a crash is enabled
	RestartState   string `json:"restart_state"`   // "", "waiting" or "gave_up"
	RestartAttempt int    `json:"restart_attempt"` // number of the restart that is scheduled / was the last one
	RestartMax     int    `json:"restart_max"`     // restarts in a row before giving up
	RestartIn      int    `json:"restart_in"`      // seconds until the scheduled restart
}

var instantiated Server
var once sync.Once

func (server *Server) SetRunning(newState bool) {
	supMu.Lock()
	changed := server.Running != newState
	server.Running = newState
	if newState {
		server.startClaim = 0 // the start that claimed the server is done
		server.launching = false
	}
	supMu.Unlock()
	if changed {
		log.Println("new state, will also send to correct room")
		server.broadcastStatus()
	}
}

// broadcastStatus sends the server status to everybody watching it.
func (server *Server) broadcastStatus() {
	wsRoom := websocket.WebsocketHub.GetRoom("server_status")
	supMu.Lock()
	response, _ := json.Marshal(server)
	supMu.Unlock()
	wsRoom.Send(string(response))
}

func (server *Server) GetRunning() bool {
	supMu.Lock()
	defer supMu.Unlock()
	return server.Running
}

func (server *Server) autostart() {
	var err error
	if server.BindIP == "" {
		server.BindIP = "0.0.0.0"
	}
	if server.Port == 0 {
		server.Port = bootstrap.DefaultGamePort
	}
	server.Savefile = "Load Latest"

	claim, ok := server.ClaimStart()
	if !ok {
		log.Printf("Autostart skipped: the Factorio server is already running or starting")
		return
	}
	err = server.Run()
	server.ReleaseStart(claim)

	if err != nil {
		log.Printf("Error starting Factorio server: %+v", err)
		return
	}

}

// applyConfig takes the defaults shown in the UI from the configuration: the
// last used (or configured) bind address and port prefill the Controls form.
func (server *Server) applyConfig(config bootstrap.Config) {
	server.BindIP = config.FactorioIP
	server.Port = config.FactorioPort
	server.PortLock = bool(config.FactorioPortLock)
	server.AutoRestart = bool(config.AutoRestart)
	server.RestartMax = config.AutoRestartMaxAttempts
}

func SetFactorioServer(server Server) {
	supMu.Lock()
	defer supMu.Unlock()
	instantiated = server
}

var initErr error

// InitError returns why NewFactorioServer failed, nil if the server was set up.
func InitError() error {
	return initErr
}

// NewFactorioServer sets up the global server. On failure a usable, but not
// startable, placeholder server is registered so the web UI can still be served
// and handlers do not dereference nil settings; InitError() tells why.
func NewFactorioServer() (err error) {
	server := Server{}
	server.Settings = make(map[string]interface{})
	defer func() {
		initErr = err
		if err != nil {
			SetFactorioServer(Server{Settings: make(map[string]interface{})})
		}
	}()
	config := bootstrap.GetConfig()

	server.applyConfig(config)
	if err = os.MkdirAll(config.FactorioConfigDir, 0755); err != nil {
		log.Printf("failed to create config directory: %v", err)
		return
	}

	settingsPath := config.SettingsFile
	var settings *os.File

	if _, err = os.Stat(settingsPath); os.IsNotExist(err) {
		// copy example settings to supplied settings file, if not exists
		log.Printf("Server settings at %s not found, copying example server settings.\n", settingsPath)

		examplePath := filepath.Join(config.FactorioDir, "data", "server-settings.example.json")

		var example *os.File
		example, err = os.Open(examplePath)
		if err != nil {
			log.Printf("failed to open example server settings: %v", err)
			return
		}
		defer example.Close()

		settings, err = os.Create(settingsPath)
		if err != nil {
			log.Printf("failed to create server settings file: %v", err)
			return
		}
		defer settings.Close()

		_, err = io.Copy(settings, example)
		if err != nil {
			log.Printf("failed to copy example server settings: %v", err)
			return
		}

		err = example.Close()
		if err != nil {
			log.Printf("failed to close example server settings: %s", err)
			return
		}
	} else {
		// otherwise, open file normally
		settings, err = os.Open(settingsPath)
		if err != nil {
			log.Printf("failed to open server settings file: %v", err)
			return
		}
		defer settings.Close()
	}

	// before reading reset offset
	if _, err = settings.Seek(0, 0); err != nil {
		log.Printf("error while seeking in settings file: %v", err)
		return
	}

	if err = json.NewDecoder(settings).Decode(&server.Settings); err != nil {
		log.Printf("error reading %s: %v", settingsPath, err)
		return
	}

	log.Printf("Loaded Factorio settings from %s\n", settingsPath)

	out := []byte{}
	//Load factorio version
	if config.GlibcCustom == "true" {
		out, err = exec.Command(config.GlibcLocation, "--library-path", config.GlibcLibLoc, config.FactorioBinary, "--version").Output()
	} else {
		out, err = exec.Command(config.FactorioBinary, "--version").Output()
	}

	if err != nil {
		log.Printf("error on loading factorio version: %s", err)
		return
	}

	reg := regexp.MustCompile("Version.*?((\\d+\\.)?(\\d+\\.)?(\\*|\\d+)+)")
	found := reg.FindStringSubmatch(string(out))
	if len(found) < 2 {
		err = fmt.Errorf("unexpected output of %s --version: %q", config.FactorioBinary, strings.TrimSpace(string(out)))
		log.Printf("could not determine factorio version: %v", err)
		return
	}
	err = server.Version.UnmarshalText([]byte(found[1]))
	if err != nil {
		log.Printf("could not parse version: %v", err)
		return
	}

	//Load baseMod version
	baseModInfoFile := filepath.Join(config.FactorioBaseModDir, "info.json")
	bmifBa, err := ioutil.ReadFile(baseModInfoFile)
	if err != nil {
		log.Printf("couldn't open baseMods info.json: %s", err)
		return
	}
	var modInfo ModInfo
	err = json.Unmarshal(bmifBa, &modInfo)
	if err != nil {
		log.Printf("error unmarshalling baseMods info.json to a modInfo: %s", err)
		return
	}

	server.BaseModVersion = modInfo.Version

	// load admins from additional file
	if (server.Version.Greater(Version{0, 17, 0})) {
		if _, err = os.Stat(config.FactorioAdminFile); os.IsNotExist(err) {
			//save empty admins-file
			err = ioutil.WriteFile(config.FactorioAdminFile, []byte("[]"), 0664)
			server.Settings["admins"] = make([]string, 0)
		} else {
			var data []byte
			data, err = ioutil.ReadFile(config.FactorioAdminFile)
			if err != nil {
				log.Printf("Error loading FactorioAdminFile: %s", err)
				return
			}

			var jsonData interface{}
			err = json.Unmarshal(data, &jsonData)
			if err != nil {
				log.Printf("Error unmarshalling FactorioAdminFile: %s", err)
				return
			}

			server.Settings["admins"] = jsonData
		}
	}

	SetFactorioServer(server)

	// autostart factorio is configured to do so
	if bool(config.Autostart) {
		go instantiated.autostart()
	}

	return
}

func GetFactorioServer() (f *Server) {
	return &instantiated
}

// GamePort is the port the game server really uses: the configured one if it
// is locked, otherwise the requested one.
func GamePort(config bootstrap.Config, requested int) int {
	if bool(config.FactorioPortLock) && config.FactorioPort != 0 {
		return config.FactorioPort
	}
	return requested
}

// buildArgs assembles the command line of the game server.
// loadLatest forces loading the newest save (used for automatic restarts).
func (server *Server) buildArgs(config bootstrap.Config, loadLatest bool) ([]string, error) {
	args := []string{}

	//The factorio server refenences its executable-path, since we execute the ld.so file and pass the factorio binary as a parameter
	//the game would use the path to the ld.so file as it's executable path and crash, to prevent this the parameter "--executable-path" is added
	if config.GlibcCustom == "true" {
		log.Println("Custom glibc selected, glibc.so location:", config.GlibcLocation, " lib location:", config.GlibcLibLoc)
		args = append(args, "--library-path", config.GlibcLibLoc, config.FactorioBinary, "--executable-path", config.FactorioBinary)
	}

	args = append(args,
		"--bind", server.BindIP,
		"--port", strconv.Itoa(GamePort(config, server.Port)),
		"--server-settings", config.SettingsFile,
		"--rcon-port", strconv.Itoa(config.FactorioRconPort),
		"--rcon-password", config.FactorioRconPass)

	if config.FactorioModsDir != "" {
		// the mods the manager shows and edits must be the ones the game loads
		modsDir := config.FactorioModsDir
		if abs, err := filepath.Abs(modsDir); err == nil {
			modsDir = abs
		}
		args = append(args, "--mod-directory", modsDir)
	}

	if (server.Version.Greater(Version{0, 17, 0})) {
		args = append(args, "--server-adminlist", config.FactorioAdminFile)
	}

	if loadLatest || strings.HasPrefix(server.Savefile, "Load Latest") {
		args = append(args, "--start-server-load-latest")
	} else {
		savePath, err := SavePath(server.Savefile)
		if err != nil {
			log.Printf("rejected save file name %q: %s", server.Savefile, err)
			return nil, err
		}
		args = append(args, "--start-server", savePath)
	}

	// Write chat log to a different file if requested (if not it will be mixed-in with the default logfile)
	if config.ChatLogFile != "" {
		args = append(args, "--console-log", config.ChatLogFile)
	}

	return args, nil
}

// Run starts the game server and blocks until it is gone. With auto restart
// enabled a crashed server is started again (see supervise).
func (server *Server) Run() error {
	config := bootstrap.GetConfig()
	gen := server.beginSession()

	if !bool(config.AutoRestart) {
		return server.runOnce(false).Err
	}

	policy := defaultRestartPolicy
	if config.AutoRestartMaxAttempts > 0 {
		policy.MaxAttempts = config.AutoRestartMaxAttempts
	}
	return supervise(policy, superviseHooks{
		run: func(restart bool) runOutcome {
			if restart {
				// a Stop or Start by the user between the timer and now wins
				if server.sessionEnded(gen) {
					return runOutcome{UserStopped: true}
				}
				supMu.Lock()
				attempt := server.RestartAttempt
				supMu.Unlock()
				server.setRestartState(RestartNone, attempt, policy.MaxAttempts, 0)
			}
			return server.runOnce(restart)
		},
		wait: server.waitForRestart,
		state: func(state string, attempt int, delay time.Duration) {
			server.setRestartState(state, attempt, policy.MaxAttempts, delay)
		},
	})
}

// runOnce starts the process once and waits for it.
func (server *Server) runOnce(restart bool) runOutcome {
	var err error
	fail := func(err error) runOutcome { return runOutcome{Err: err, NotStarted: true} }
	if initErr != nil {
		return fail(fmt.Errorf("factorio server is not usable, initialization failed: %w", initErr))
	}
	config := bootstrap.GetConfig()

	data, err := json.MarshalIndent(server.Settings, "", "  ")
	if err != nil {
		log.Println("Failed to marshal FactorioServerSettings: ", err)
	} else {
		ioutil.WriteFile(config.SettingsFile, data, 0644)
	}

	saves, err := ListSaves()
	if err != nil {
		log.Println("Failed to get saves list: ", err)
	}

	if len(saves) == 0 {
		return fail(errors.New("No savefile exists on the server"))
	}

	if config.FactorioModsDir != "" {
		if err := os.MkdirAll(config.FactorioModsDir, 0755); err != nil {
			log.Printf("Cannot create mods directory %s: %s", config.FactorioModsDir, err)
		}
	}

	args, err := server.buildArgs(config, restart)
	if err != nil {
		return fail(err)
	}

	if config.GlibcCustom == "true" {
		log.Println("Starting server with command: ", config.GlibcLocation, args)
		server.Cmd = exec.Command(config.GlibcLocation, args...)
	} else {
		log.Println("Starting server with command: ", config.FactorioBinary, args)
		server.Cmd = exec.Command(config.FactorioBinary, args...)
	}
	setProcessGroup(server.Cmd)

	server.StdOut, err = server.Cmd.StdoutPipe()
	if err != nil {
		log.Printf("Error opening stdout pipe: %s", err)
		return fail(err)
	}

	server.StdIn, err = server.Cmd.StdinPipe()
	if err != nil {
		log.Printf("Error opening stdin pipe: %s", err)
		return fail(err)
	}

	server.StdErr, err = server.Cmd.StderrPipe()
	if err != nil {
		log.Printf("Error opening stderr pipe: %s", err)
		return fail(err)
	}

	if !server.beginLaunch() {
		return fail(errExiting)
	}
	if launchHook != nil {
		launchHook()
	}
	resetForcedExit()
	go server.parseRunningCommand(server.StdOut)
	go server.parseRunningCommand(server.StdErr)

	err = server.Cmd.Start()
	if err != nil {
		server.endLaunch()
		log.Printf("Factorio process failed to start: %s", err)
		return fail(err)
	}
	started := time.Now()
	server.SetRunning(true)

	if !restart {
		// remember what the server was started with, for the next start
		if err := bootstrap.SaveGameBind(server.BindIP, GamePort(config, server.Port)); err != nil {
			log.Printf("Could not remember bind address and port: %s", err)
		}
	}

	err = server.Cmd.Wait()
	log.Printf("Factorio process is closed")
	server.closeRcon()
	server.SetRunning(false)
	out := runOutcome{Err: err, Uptime: time.Since(started), UserStopped: server.stopWasRequested()}
	if err != nil {
		log.Printf("Factorio process exited with error: %s", err)
	}

	return out
}

func (server *Server) parseRunningCommand(std io.ReadCloser) (err error) {
	stdScanner := bufio.NewScanner(std)
	for stdScanner.Scan() {
		text := stdScanner.Text()

		log.Printf("Factorio Server: %s", text)
		shutdownSave.observe(text)
		if err := server.writeLog(text); err != nil {
			log.Printf("Error: %s", err)
		}

		// send the reported line per websocket
		wsRoom := websocket.WebsocketHub.GetRoom("gamelog")
		go wsRoom.Send(text)

		line := strings.Fields(text)
		// Ensure logline slice is in bounds
		if len(line) > 1 {
			// Check if Factorio Server reports any errors if so handle it
			if line[1] == "Error" {
				err := server.checkLogError(line)
				if err != nil {
					log.Printf("Error checking Factorio Server Error: %s", err)
				}
			}
			// If rcon port opens indicated in log connect to rcon
			rconLog := "Starting RCON interface at IP"
			// check if slice index is greater than 2 to prevent panic
			if len(line) > 2 {
				// log line for opened rcon connection
				if strings.Contains(text, rconLog) {
					log.Printf("Rcon running on Factorio Server")
					err = connectRC()
					if err != nil {
						log.Printf("Error: %s", err)
					}
				}

				server.checkProcessHealth(text)
			}
		}
	}
	if err := stdScanner.Err(); err != nil {
		log.Printf("Error reading std buffer: %s", err)
		return err
	}
	return nil
}

func (server *Server) writeLog(logline string) error {
	config := bootstrap.GetConfig()
	logfileName := config.ConsoleLogFile
	file, err := os.OpenFile(logfileName, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0644)
	if err != nil {
		log.Printf("Cannot open logfile %s for appending Factorio Server output: %s", logfileName, err)
		return err
	}
	defer file.Close()

	logline = logline + "\n"

	if _, err = file.WriteString(logline); err != nil {
		log.Printf("Error appending to %s: %s", logfileName, err)
		return err
	}

	return nil
}

func (server *Server) checkLogError(logline []string) error {
	// TODO Handle errors generated by running Factorio Server
	log.Println(logline)

	return nil
}

func init() {
	websocket.WebsocketHub.RegisterControlHandler <- serverWebsocketControl
}

// react to websocket control messages and run the command if it is requested
func serverWebsocketControl(controls websocket.WsControls) {
	if controls.Type == "command" {
		server := GetFactorioServer()
		if err := server.SendCommand(controls.Value); err != nil {
			log.Printf("Error sending rcon command: %s", err)
			consoleSend("Error: " + err.Error())
		}
	}
}
