package factorio

import (
	"fmt"
	"log"
	"net/http"
)

// Statuses of a ModInstallResult.
const (
	ModInstalled = "installed"
	ModFailed    = "failed"
	ModSkipped   = "skipped"
)

// WantedMod is a mod (and exact version) that should be installed.
type WantedMod struct {
	Name    string  `json:"name"`
	Version Version `json:"version"`
}

// ModInstallResult tells what happened to one wanted mod.
type ModInstallResult struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
}

// InstallModsFromPortal installs every wanted mod from the mod portal. It never
// stops at the first problem: each mod gets its own result, so a partial success
// can be reported. Built-in mods (base and the DLCs) are skipped.
func InstallModsFromPortal(mods *Mods, wanted []WantedMod) []ModInstallResult {
	results := make([]ModInstallResult, 0, len(wanted))

	for _, datum := range wanted {
		result := ModInstallResult{Name: datum.Name, Version: fmt.Sprintf("%d.%d.%d", datum.Version[0], datum.Version[1], datum.Version[2])}

		if IsBuiltinMod(datum.Name) {
			result.Status = ModSkipped
			result.Message = "included with Factorio, not downloaded from the mod portal"
			results = append(results, result)
			continue
		}

		fail := func(format string, args ...interface{}) {
			result.Status = ModFailed
			result.Message = fmt.Sprintf(format, args...)
			log.Printf("installing mod %s %s failed: %s", result.Name, result.Version, result.Message)
		}

		details, err, statusCode := ModPortalModDetails(datum.Name)
		switch {
		case err != nil && statusCode == http.StatusNotFound:
			fail("mod not found on the mod portal")
		case err != nil:
			fail("could not get mod details from the mod portal: %s", err)
		case statusCode != http.StatusOK:
			fail("mod portal answered with HTTP %d", statusCode)
		default:
			found := false
			for _, release := range details.Releases {
				if !release.Version.Equals(datum.Version) {
					continue
				}
				found = true
				if err := mods.DownloadMod(release.DownloadURL, release.FileName, details.Name); err != nil {
					fail("download failed: %s", err)
				} else {
					result.Status = ModInstalled
				}
				break
			}
			if !found {
				fail("version %s was not found on the mod portal", result.Version)
			}
		}

		results = append(results, result)
	}

	return results
}

// InstallResponse is what the install-multiple endpoints return.
type InstallResponse struct {
	ModsResult []ModsResult       `json:"mods"`
	Results    []ModInstallResult `json:"results"`
}
