package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/OpenFactorioServerManager/factorio-server-manager/factorio"
)

func TestModDLCHandlers(t *testing.T) {
	old := *factorio.GetFactorioServer()
	factorio.SetFactorioServer(factorio.Server{BaseModVersion: "2.0.55"})
	defer factorio.SetFactorioServer(old)

	SetupMods(t, true)
	defer CleanupMods(t)

	t.Run("default is space age", func(t *testing.T) {
		CallRoute(t, "GET", "/mods/dlc", "/mods/dlc", nil, ModDLCGetHandler, http.StatusOK, `{"supported":true,"space_age":true}`)
	})
	t.Run("switch to vanilla and back", func(t *testing.T) {
		CallRoute(t, "POST", "/mods/dlc", "/mods/dlc", strings.NewReader(`{"space_age":false}`), ModDLCSetHandler, http.StatusOK, `{"supported":true,"space_age":false}`)
		CallRoute(t, "GET", "/mods/dlc", "/mods/dlc", nil, ModDLCGetHandler, http.StatusOK, `{"supported":true,"space_age":false}`)
		CallRoute(t, "POST", "/mods/dlc", "/mods/dlc", strings.NewReader(`{"space_age":true}`), ModDLCSetHandler, http.StatusOK, `{"supported":true,"space_age":true}`)
	})
	t.Run("factorio 1.1 has no DLC", func(t *testing.T) {
		factorio.SetFactorioServer(factorio.Server{BaseModVersion: "1.1.110"})
		CallRoute(t, "POST", "/mods/dlc", "/mods/dlc", strings.NewReader(`{"space_age":true}`), ModDLCSetHandler, http.StatusBadRequest, "")
	})
}

// A save of a Space Age game lists the DLC mods: they are skipped (not looked up
// on the mod portal), reported as such, and the request still succeeds.
func TestModPortalInstallMultipleBuiltinSkipped(t *testing.T) {
	old := *factorio.GetFactorioServer()
	factorio.SetFactorioServer(factorio.Server{BaseModVersion: "2.0.55"})
	defer factorio.SetFactorioServer(old)

	SetupMods(t, true)
	defer CleanupMods(t)

	body := `[{"name":"base","version":"2.0.55"},{"name":"elevated-rails","version":"2.0.55"},{"name":"quality","version":"2.0.55"},{"name":"space-age","version":"2.0.55"}]`
	m := `"status":"skipped","message":"included with Factorio, not downloaded from the mod portal"`
	expected := `{"mods":[],"results":[` +
		`{"name":"base","version":"2.0.55",` + m + `},` +
		`{"name":"elevated-rails","version":"2.0.55",` + m + `},` +
		`{"name":"quality","version":"2.0.55",` + m + `},` +
		`{"name":"space-age","version":"2.0.55",` + m + `}]}`
	CallRoute(t, "POST", "/api/mods/portal/install/multiple", "/api/mods/portal/install/multiple", strings.NewReader(body), ModPortalInstallMultipleHandler, http.StatusOK, expected)

	// a save without the DLC turns it off
	CallRoute(t, "POST", "/api/mods/portal/install/multiple", "/api/mods/portal/install/multiple", strings.NewReader(`[{"name":"base","version":"2.0.55"}]`), ModPortalInstallMultipleHandler, http.StatusOK, "")
	CallRoute(t, "GET", "/mods/dlc", "/mods/dlc", nil, ModDLCGetHandler, http.StatusOK, `{"supported":true,"space_age":false}`)
}
