package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"time"

	"github.com/OpenFactorioServerManager/factorio-server-manager/api"
	"github.com/OpenFactorioServerManager/factorio-server-manager/bootstrap"
	"github.com/OpenFactorioServerManager/factorio-server-manager/factorio"
)

// shutdownTimeout is how long the manager waits on SIGTERM for Factorio to save
// and exit. Docker waits 10 seconds by default before it kills the container:
// give it more time with stop_grace_period (docker compose) or --stop-timeout.
const shutdownTimeout = 50 * time.Second

func main() {
	// get the all configs based on the flags
	config := bootstrap.NewConfig(os.Args[1:])

	// setup the required files for the mods
	factorio.ModStartUp()

	// Initialize Factorio Server struct
	err := factorio.NewFactorioServer()
	if err != nil {
		// keep the web UI up, so the problem is visible and fixable (e.g. a wrong
		// factorio dir or binary) instead of the process vanishing
		log.Printf("ERROR: could not initialize the Factorio server: %v", err)
		log.Printf("ERROR: check the factorio dir (%s) and binary (%s); starting the web UI without a usable Factorio server", config.FactorioDir, config.FactorioBinary)
	}

	// Initialize authentication system
	api.SetupAuth()

	// Initialize HTTP router -- also initializes websocket
	router := api.NewRouter()

	addr := config.ServerIP + ":" + config.ServerPort
	srv := &http.Server{Addr: addr, Handler: router}
	serveErr := make(chan error, 1)
	ln, err := listen(addr, config.TLSEnabled(), os.Getenv(listenURLFileEnv))
	if err != nil {
		log.Fatal(err)
	}
	go func() {
		if config.TLSEnabled() {
			log.Printf("Starting HTTPS server on: %s", addr)
			serveErr <- srv.ServeTLS(ln, config.TLSCert, config.TLSKey)
			return
		}
		log.Printf("Starting server on: %s", addr)
		serveErr <- srv.Serve(ln)
	}()

	stop := make(chan os.Signal, 1)
	if sigs := shutdownSignals(); len(sigs) > 0 {
		signal.Notify(stop, sigs...)
	}

	select {
	case err := <-serveErr:
		log.Fatal(err)
	case sig := <-stop:
		log.Printf("Received %s, shutting down", sig)
	}

	// stop Factorio first, so it saves the map before the process (or container) ends
	saved := factorio.GetFactorioServer().Shutdown(shutdownTimeout)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Printf("Error shutting down the web server: %s", err)
	}
	if !saved {
		os.Exit(1)
	}
}
