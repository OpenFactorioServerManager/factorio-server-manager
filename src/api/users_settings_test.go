package api

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/OpenFactorioServerManager/factorio-server-manager/bootstrap"
	"github.com/OpenFactorioServerManager/factorio-server-manager/factorio"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func (s *secEnv) userNames(t *testing.T) []string {
	t.Helper()
	rec := s.do(t, "GET", "/api/user/list", "", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var users []User
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &users))
	var names []string
	for _, u := range users {
		names = append(names, u.Username)
	}
	return names
}

func TestUserAddDuplicateReturnsConflict(t *testing.T) {
	s := newSecEnv(t)
	const body = `{"username":"api-dup-user","password":"pw","role":"admin","email":"a@b.c"}`

	rec := s.do(t, "POST", "/api/user/add", body, nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	rec = s.do(t, "POST", "/api/user/add", body, nil)
	assert.Equal(t, http.StatusConflict, rec.Code)
	assert.Contains(t, rec.Body.String(), "already exists")

	count := 0
	for _, n := range s.userNames(t) {
		if n == "api-dup-user" {
			count++
		}
	}
	assert.Equal(t, 1, count, "duplicate must not be stored")

	// removing frees the name again
	rec = s.do(t, "POST", "/api/user/remove", `{"username":"api-dup-user"}`, nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	rec = s.do(t, "POST", "/api/user/add", body, nil)
	assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	s.do(t, "POST", "/api/user/remove", `{"username":"api-dup-user"}`, nil)
}

func TestUserAddMalformedBody(t *testing.T) {
	s := newSecEnv(t)
	rec := s.do(t, "POST", "/api/user/add", `{not json`, nil)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestServerSettingsRoundTrip(t *testing.T) {
	s := newSecEnv(t)
	srv := factorio.GetFactorioServer()
	srv.Settings = map[string]interface{}{
		"name":        "old",
		"description": "old",
		"visibility":  map[string]interface{}{"public": true, "lan": true},
		"max_players": float64(0),
		"admins":      []interface{}{},
	}

	// what the form posts: multi-line description, nested visibility, numbers, lists
	payload := map[string]interface{}{
		"name":        "Test Server",
		"description": "line one\nline two\r\nline three",
		"tags":        []string{"a", "b"},
		"max_players": 7,
		"visibility":  map[string]bool{"public": true, "lan": false},
		"admins":      []string{"alice"},
	}
	b, err := json.Marshal(payload)
	require.NoError(t, err)
	rec := s.do(t, "POST", "/api/settings/update", string(b), nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	// persisted file
	raw, err := os.ReadFile(bootstrap.GetConfig().SettingsFile)
	require.NoError(t, err)
	var onDisk map[string]interface{}
	require.NoError(t, json.Unmarshal(raw, &onDisk))
	assert.Equal(t, "line one\nline two\r\nline three", onDisk["description"], "newlines must be kept in server-settings.json")
	assert.Equal(t, "Test Server", onDisk["name"])
	assert.EqualValues(t, 7, onDisk["max_players"])
	assert.Equal(t, map[string]interface{}{"public": true, "lan": false}, onDisk["visibility"])
	assert.False(t, strings.Contains(string(raw), "\r\n  \"description\""), "file must stay valid, escaped JSON")

	// read back through the API
	rec = s.do(t, "GET", "/api/settings", "", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	var got map[string]interface{}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
	assert.Equal(t, onDisk["description"], got["description"])
	assert.Equal(t, onDisk["visibility"], got["visibility"])
	assert.Equal(t, []interface{}{"a", "b"}, got["tags"])

	// partial update merges: unspecified keys keep their values, visibility.lan can flip back
	rec = s.do(t, "POST", "/api/settings/update", `{"visibility":{"public":true,"lan":true},"description":"single"}`, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	raw, err = os.ReadFile(bootstrap.GetConfig().SettingsFile)
	require.NoError(t, err)
	onDisk = nil
	require.NoError(t, json.Unmarshal(raw, &onDisk))
	assert.Equal(t, "single", onDisk["description"])
	assert.Equal(t, "Test Server", onDisk["name"])
	assert.Equal(t, true, onDisk["visibility"].(map[string]interface{})["lan"])
}

func TestServerSettingsInvalidJSON(t *testing.T) {
	s := newSecEnv(t)
	rec := s.do(t, "POST", "/api/settings/update", `{"name":`, nil)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
}
