package main

import (
	"log"
	"net/http"
	"os"

	"github.com/OpenFactorioServerManager/factorio-server-manager/api"
	"github.com/OpenFactorioServerManager/factorio-server-manager/bootstrap"
	"github.com/OpenFactorioServerManager/factorio-server-manager/factorio"
)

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
	if config.TLSEnabled() {
		log.Printf("Starting HTTPS server on: %s", addr)
		log.Fatal(http.ListenAndServeTLS(addr, config.TLSCert, config.TLSKey, router))
	}
	log.Printf("Starting server on: %s", addr)
	log.Fatal(http.ListenAndServe(addr, router))

}
