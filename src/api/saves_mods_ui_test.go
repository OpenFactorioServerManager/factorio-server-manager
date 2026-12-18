package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	appwebsocket "github.com/OpenFactorioServerManager/factorio-server-manager/api/websocket"
	gwebsocket "github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func (s *secEnv) writeSave(t *testing.T, name, content string, mod time.Time) {
	t.Helper()
	p := filepath.Join(s.SavesDir, name)
	require.NoError(t, os.WriteFile(p, []byte(content), 0o644))
	require.NoError(t, os.Chtimes(p, mod, mod))
}

func (s *secEnv) uploadMany(t *testing.T, target, field string, files map[string][]byte, order []string) *testResponse {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for _, name := range order {
		h := textproto.MIMEHeader{}
		h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="%s"`, field, name))
		h.Set("Content-Type", "application/octet-stream")
		pw, err := mw.CreatePart(h)
		require.NoError(t, err)
		pw.Write(files[name])
	}
	mw.Close()
	rec := s.doReader(t, "POST", target, &buf, map[string]string{"Content-Type": mw.FormDataContentType()}, true)
	return &testResponse{Code: rec.Code, Body: rec.Body.String()}
}

type testResponse struct {
	Code int
	Body string
}

// #400: the saves list is newest first and carries the modified time
func TestSavesListNewestFirst(t *testing.T) {
	s := newSecEnv(t)
	now := time.Now().Truncate(time.Second)
	s.writeSave(t, "a-oldest.zip", "1", now.Add(-3*time.Hour))
	s.writeSave(t, "z-newest.zip", "2", now)
	s.writeSave(t, "m-middle.zip", "3", now.Add(-time.Hour))

	rec := s.do(t, "GET", "/api/saves/list", "", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var saves []struct {
		Name    string    `json:"name"`
		LastMod time.Time `json:"last_mod"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &saves))
	require.Len(t, saves, 3)
	assert.Equal(t, []string{"z-newest.zip", "m-middle.zip", "a-oldest.zip"},
		[]string{saves[0].Name, saves[1].Name, saves[2].Name})
	assert.True(t, saves[0].LastMod.Equal(now), "last_mod is the file modification time")

	// "Load Latest" still comes last and names the newest save
	rec = s.do(t, "GET", "/api/saves/list?latest=true", "", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &saves))
	require.Len(t, saves, 4)
	assert.Equal(t, "Load Latest (z-newest.zip)", saves[3].Name)
}

// #396: copy a save to a new name
func TestSaveCopy(t *testing.T) {
	s := newSecEnv(t)
	old := time.Now().Add(-48 * time.Hour)
	s.writeSave(t, "_autosave1.zip", "autosave-data", old)
	secret := s.sentinel(t, "secret.zip")
	s.writeSave(t, "taken.zip", "other", old)

	body := func(src, dst string) string {
		b, _ := json.Marshal(map[string]string{"source": src, "target": dst})
		return string(b)
	}

	rec := s.do(t, "POST", "/api/saves/copy", body("_autosave1.zip", "my-copy"), nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	b, err := os.ReadFile(filepath.Join(s.SavesDir, "my-copy.zip"))
	require.NoError(t, err, ".zip is appended")
	assert.Equal(t, "autosave-data", string(b))
	b, err = os.ReadFile(filepath.Join(s.SavesDir, "_autosave1.zip"))
	require.NoError(t, err, "source is kept")
	assert.Equal(t, "autosave-data", string(b))

	// the copy is new, so it is listed first
	rec = s.do(t, "GET", "/api/saves/list", "", nil)
	var saves []struct{ Name string }
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &saves))
	require.NotEmpty(t, saves)
	assert.Equal(t, "my-copy.zip", saves[0].Name)

	rec = s.do(t, "POST", "/api/saves/copy", body("_autosave1.zip", "weird.bak"), nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	_, err = os.Stat(filepath.Join(s.SavesDir, "weird.bak.zip"))
	assert.NoError(t, err, "always a .zip save")
	_, err = os.Stat(filepath.Join(s.SavesDir, "weird.bak"))
	assert.True(t, os.IsNotExist(err))
	entries, _ := os.ReadDir(s.SavesDir)
	for _, e := range entries {
		assert.NotContains(t, e.Name(), ".tmp", "no temp file is left behind")
	}

	// existing target is never overwritten
	rec = s.do(t, "POST", "/api/saves/copy", body("_autosave1.zip", "taken.zip"), nil)
	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	b, _ = os.ReadFile(filepath.Join(s.SavesDir, "taken.zip"))
	assert.Equal(t, "other", string(b))

	// unknown source
	rec = s.do(t, "POST", "/api/saves/copy", body("nope.zip", "x.zip"), nil)
	assert.Equal(t, http.StatusNotFound, rec.Code)

	// invalid names, on both sides
	for _, c := range [][2]string{
		{"_autosave1.zip", "../outside/new.zip"},
		{"_autosave1.zip", "..\\outside\\new.zip"},
		{"_autosave1.zip", ".."},
		{"_autosave1.zip", ""},
		{"_autosave1.zip", "/etc/x.zip"},
		{"../outside/secret.zip", "x.zip"},
		{"..", "x.zip"},
		{"", "x.zip"},
	} {
		rec = s.do(t, "POST", "/api/saves/copy", body(c[0], c[1]), nil)
		assert.Equal(t, http.StatusBadRequest, rec.Code, "%q -> %q: %s", c[0], c[1], rec.Body.String())
	}
	requireSentinel(t, secret)
	assertTreeHasNoFile(t, s.Dir, "new.zip")
	_, err = os.Stat(filepath.Join(s.SavesDir, "x.zip"))
	assert.True(t, os.IsNotExist(err))

	// needs authentication
	rec = s.doReader(t, "POST", "/api/saves/copy", bytes.NewBufferString(body("_autosave1.zip", "anon.zip")), nil, false)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	_, err = os.Stat(filepath.Join(s.SavesDir, "anon.zip"))
	assert.True(t, os.IsNotExist(err))
}

// #359: the installed mods list carries the author
func TestInstalledModsListHasAuthor(t *testing.T) {
	s := newSecEnv(t)
	rec := s.upload(t, "/api/mods/upload", "mod_file", "authored_1.0.0.zip", modZip(t, "authored"))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	rec = s.do(t, "GET", "/api/mods/list", "", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	var mods []struct {
		Name   string `json:"name"`
		Author string `json:"author"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &mods))
	require.Len(t, mods, 1)
	assert.Equal(t, "authored", mods[0].Name)
	assert.Equal(t, "a", mods[0].Author)
}

// #399: several mods in one upload, with a result per file
func TestModUploadMultiple(t *testing.T) {
	s := newSecEnv(t)
	files := map[string][]byte{
		"one_1.0.0.zip":  modZip(t, "one"),
		"two_1.0.0.zip":  modZip(t, "two"),
		"broken_1.0.zip": []byte("not a zip"),
		"notes.txt":      []byte("x"),
	}
	rec := s.uploadMany(t, "/api/mods/upload", "mod_file", files,
		[]string{"one_1.0.0.zip", "broken_1.0.zip", "two_1.0.0.zip", "notes.txt"})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body)

	var res struct {
		Mods    []struct{ Name string } `json:"mods"`
		Results []struct {
			FileName string `json:"file_name"`
			Success  bool   `json:"success"`
			Error    string `json:"error"`
		} `json:"results"`
	}
	require.NoError(t, json.Unmarshal([]byte(rec.Body), &res))
	require.Len(t, res.Results, 4)
	got := map[string]bool{}
	for _, r := range res.Results {
		got[r.FileName] = r.Success
		if !r.Success {
			assert.NotEmpty(t, r.Error, r.FileName)
		}
	}
	assert.Equal(t, map[string]bool{"one_1.0.0.zip": true, "two_1.0.0.zip": true, "broken_1.0.zip": false, "notes.txt": false}, got)
	names := []string{}
	for _, m := range res.Mods {
		names = append(names, m.Name)
	}
	assert.ElementsMatch(t, []string{"one", "two"}, names)
	for _, n := range []string{"one_1.0.0.zip", "two_1.0.0.zip"} {
		_, err := os.Stat(filepath.Join(s.ModsDir, n))
		assert.NoError(t, err, n)
	}

	// every file failing: still 200, the per-file errors are in results
	rec = s.uploadMany(t, "/api/mods/upload", "mod_file",
		map[string][]byte{"a.txt": []byte("x"), "b.txt": []byte("y")}, []string{"a.txt", "b.txt"})
	assert.Equal(t, http.StatusOK, rec.Code, rec.Body)
	assert.Contains(t, rec.Body, "b.txt")
	assert.Contains(t, rec.Body, "wasn't a zip-file")

	// a name that escapes the mods dir fails alone and writes nothing
	secret := s.sentinel(t, "evil.zip")
	if os.PathSeparator == '/' {
		rec = s.uploadMany(t, "/api/mods/upload", "mod_file",
			map[string][]byte{"..\\..\\outside\\evil.zip": modZip(t, "evil"), "three_1.0.0.zip": modZip(t, "three")},
			[]string{"..\\..\\outside\\evil.zip", "three_1.0.0.zip"})
		assert.Equal(t, http.StatusOK, rec.Code, rec.Body)
		requireSentinel(t, secret)
		_, err := os.Stat(filepath.Join(s.ModsDir, "three_1.0.0.zip"))
		assert.NoError(t, err)
	}
}

// Live status bug: the page opens the websocket before login (rejected with 401)
// and has to reconnect after login. The server side of that contract: /ws is
// refused without a session and upgrades with one, and then delivers messages.
func TestWebsocketNeedsLoginAndWorksAfterwards(t *testing.T) {
	s := newSecEnv(t)
	srv := httptest.NewServer(s.router)
	defer srv.Close()
	url := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"

	_, resp, err := gwebsocket.DefaultDialer.Dial(url, nil)
	require.Error(t, err, "before login the websocket is refused")
	require.NotNil(t, resp)
	assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)

	hdr := http.Header{}
	hdr.Add("Cookie", s.cookie.String())
	conn, _, err := gwebsocket.DefaultDialer.Dial(url, hdr)
	require.NoError(t, err, "after login the websocket connects")
	defer conn.Close()
	require.NoError(t, conn.WriteJSON(map[string]interface{}{
		"room_name": "",
		"controls":  map[string]string{"type": "subscribe", "value": "server_status"},
	}))

	// the hub registers the client asynchronously: broadcast until it arrives
	got := make(chan map[string]interface{}, 1)
	go func() {
		var m map[string]interface{}
		if conn.ReadJSON(&m) == nil {
			got <- m
		}
	}()
	deadline := time.After(5 * time.Second)
	for {
		appwebsocket.WebsocketHub.Broadcast("hello")
		select {
		case m := <-got:
			assert.Equal(t, "hello", m["message"])
			return
		case <-deadline:
			t.Fatal("no message received over the websocket")
		case <-time.After(50 * time.Millisecond):
		}
	}
}
