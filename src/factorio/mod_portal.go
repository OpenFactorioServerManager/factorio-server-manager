package factorio

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/ioutil"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type ModPortalStruct struct {
	DownloadsCount int    `json:"downloads_count"`
	Name           string `json:"name"`
	Owner          string `json:"owner"`
	Releases       []struct {
		DownloadURL string `json:"download_url"`
		FileName    string `json:"file_name"`
		InfoJSON    struct {
			FactorioVersion Version `json:"factorio_version"`
		} `json:"info_json"`
		ReleasedAt    time.Time `json:"released_at"`
		Sha1          string    `json:"sha1"`
		Version       Version   `json:"version"`
		Compatibility bool      `json:"compatibility"`
	} `json:"releases"`
	Summary string `json:"summary"`
	Title   string `json:"title"`
}

// get all mods uploaded to the factorio modPortal
func ModPortalList() (interface{}, error, int) {
	req, err := http.NewRequest(http.MethodGet, "https://mods.factorio.com/api/mods?page_size=max", nil)
	if err != nil {
		return "error", err, http.StatusInternalServerError
	}

	resp, err := portalHTTPClient.Do(req)
	if err != nil {
		return "error", err, http.StatusInternalServerError
	}
	defer resp.Body.Close()

	text, err := ioutil.ReadAll(resp.Body)
	if err != nil {
		return "error", err, http.StatusInternalServerError
	}

	if resp.StatusCode != http.StatusOK {
		return nil, errors.New(string(text)), resp.StatusCode
	}

	var jsonVal interface{}
	err = json.Unmarshal(text, &jsonVal)
	if err != nil {
		return "error", err, http.StatusInternalServerError
	}

	return jsonVal, nil, resp.StatusCode
}

// get the details (mod-info, releases, etc.) from a specific mod from the modPortal
func ModPortalModDetails(modId string) (ModPortalStruct, error, int) {
	var mod ModPortalStruct

	detailsURL, err := modPortalDetailsURL(modId)
	if err != nil {
		return mod, err, http.StatusBadRequest
	}
	req, err := http.NewRequest(http.MethodGet, detailsURL, nil)
	if err != nil {
		return mod, err, http.StatusInternalServerError
	}

	resp, err := portalHTTPClient.Do(req)
	if err != nil {
		return mod, err, http.StatusInternalServerError
	}
	defer resp.Body.Close()

	text, err := ioutil.ReadAll(resp.Body)
	if err != nil {
		return mod, err, http.StatusInternalServerError
	}

	if resp.StatusCode != http.StatusOK {
		return ModPortalStruct{}, errors.New(string(text)), resp.StatusCode
	}

	err = json.Unmarshal(text, &mod)
	if err != nil {
		return mod, err, http.StatusInternalServerError
	}

	server := GetFactorioServer()

	installedBaseVersion := Version{}
	_ = installedBaseVersion.UnmarshalText([]byte(server.BaseModVersion))
	requiredVersion := NilVersion

	for key, release := range mod.Releases {
		requiredVersion = release.InfoJSON.FactorioVersion
		release.Compatibility = installedBaseVersion.Compatible(requiredVersion, ">=")
		mod.Releases[key] = release
	}

	return mod, nil, resp.StatusCode
}

// factorioAuthURL is the web authentication API, see
// https://wiki.factorio.com/Web_authentication_API. Overridable in tests only.
var factorioAuthURL = "https://auth.factorio.com/api-login"

// portalHTTPClient is used for all requests to the factorio web services; unlike
// http.DefaultClient it does not hang forever on an unreachable network.
var portalHTTPClient = &http.Client{Timeout: 2 * time.Minute}

// LoginError is a failed login, with the error code and message of auth.factorio.com.
type LoginError struct {
	Code    string `json:"error"`
	Message string `json:"message"`
}

func (e *LoginError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return e.Code
}

// Error codes of the authentication API the UI reacts to.
const (
	LoginEmailAuthRequired = "email-authentication-required"
	LoginFailed            = "login-failed"
)

// FactorioLogin logs the user into factorio, so mods can be downloaded.
// emailCode is the code mailed to the user when a previous login returned
// LoginEmailAuthRequired; leave empty otherwise.
// A *LoginError is returned when the service rejected the login.
func FactorioLogin(username string, password string, emailCode string) (error, int) {
	form := url.Values{
		"require_game_ownership": {"true"},
		"api_version":            {"6"},
		"username":               {username},
		"password":               {password},
	}
	if emailCode != "" {
		form.Set("email_authentication_code", emailCode)
	}

	resp, err := portalHTTPClient.PostForm(factorioAuthURL, form)
	if err != nil {
		return fmt.Errorf("could not reach auth.factorio.com: %w", err), http.StatusBadGateway
	}
	defer resp.Body.Close()

	bodyBytes, err := ioutil.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err, http.StatusInternalServerError
	}

	var parsed struct {
		Token    string `json:"token"`
		Username string `json:"username"`
		Error    string `json:"error"`
		Message  string `json:"message"`
	}
	jsonErr := json.Unmarshal(bodyBytes, &parsed)
	if jsonErr != nil {
		// api_version < 2 style success response: ["token"]
		var legacy []string
		if json.Unmarshal(bodyBytes, &legacy) == nil && len(legacy) > 0 && resp.StatusCode == http.StatusOK {
			parsed.Token = legacy[0]
			jsonErr = nil
		}
	}

	if parsed.Error != "" {
		status := http.StatusUnauthorized
		if parsed.Error == LoginEmailAuthRequired {
			status = http.StatusForbidden
		}
		return &LoginError{Code: parsed.Error, Message: parsed.Message}, status
	}

	if resp.StatusCode != http.StatusOK || jsonErr != nil || parsed.Token == "" {
		msg := strings.TrimSpace(string(bodyBytes))
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return fmt.Errorf("unexpected answer from auth.factorio.com (HTTP %d): %s", resp.StatusCode, msg), http.StatusBadGateway
	}

	if parsed.Username != "" {
		username = parsed.Username
	}
	credentials := Credentials{
		Username: username,
		Userkey:  parsed.Token,
	}

	err = credentials.Save()
	if err != nil {
		return err, http.StatusInternalServerError
	}

	return nil, http.StatusOK
}
