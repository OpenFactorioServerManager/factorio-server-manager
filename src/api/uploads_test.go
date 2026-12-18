package api

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/OpenFactorioServerManager/factorio-server-manager/bootstrap"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Tests for the max-upload enforcement on every upload route.

type uploadRoute struct {
	name, url, field, file string
	small, big             func(t *testing.T) []byte
	// check verifies the small upload really arrived (the handler got the file field)
	check func(t *testing.T, s *secEnv, content []byte)
}

func uploadRoutes() []uploadRoute {
	zipSmall := func(t *testing.T) []byte { return modZip(t, "smallmod_1.0.0") }
	zipBig := func(t *testing.T) []byte {
		return append(modZip(t, "bigmod_1.0.0"), bytes.Repeat([]byte("a"), 2<<20)...)
	}
	raw := func(n int) func(*testing.T) []byte {
		return func(*testing.T) []byte { return bytes.Repeat([]byte("a"), n) }
	}
	exists := func(dir func(s *secEnv) string, name string) func(*testing.T, *secEnv, []byte) {
		return func(t *testing.T, s *secEnv, content []byte) {
			got, err := os.ReadFile(filepath.Join(dir(s), name))
			require.NoError(t, err, "uploaded file did not arrive on disk")
			assert.Equal(t, content, got)
		}
	}
	return []uploadRoute{
		{"save", "/api/saves/upload", "savefile", "s.zip", zipSmall, zipBig,
			exists(func(s *secEnv) string { return s.SavesDir }, "s.zip")},
		{"mod", "/api/mods/upload", "mod_file", "smallmod_1.0.0.zip", zipSmall, zipBig,
			exists(func(s *secEnv) string { return s.ModsDir }, "smallmod_1.0.0.zip")},
		{"modpack mod", "/api/mods/packs/pack/mod/upload", "mod_file", "smallmod_1.0.0.zip", zipSmall, zipBig,
			exists(func(s *secEnv) string { return filepath.Join(s.ModPackDir, "pack") }, "smallmod_1.0.0.zip")},
		{"mod-settings", "/api/mods/upload", "mod_file", "mod-settings.dat", raw(1000), raw(2 << 20),
			exists(func(s *secEnv) string { return s.ModsDir }, "mod-settings.dat")},
		{"mod-list", "/api/mods/upload", "mod_file", "mod-list.json", func(*testing.T) []byte { return []byte(`{"mods":[]}`) }, raw(2 << 20),
			exists(func(s *secEnv) string { return s.ModsDir }, "mod-list.json")},
	}
}

func TestUploadSizeLimit(t *testing.T) {
	t.Setenv("FSM_MAX_UPLOAD", "1") // 1 MB
	s := newSecEnv(t)
	require.EqualValues(t, 1<<20, bootstrap.GetConfig().MaxUploadSize)
	createPack(t, s, "pack")

	for _, c := range uploadRoutes() {
		t.Run(c.name, func(t *testing.T) {
			small := c.small(t)
			rec := s.upload(t, c.url, c.field, c.file, small)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			c.check(t, s, small) // the handler really received the file field

			rec = s.upload(t, c.url, c.field, c.file, c.big(t))
			assert.Equal(t, http.StatusRequestEntityTooLarge, rec.Code, rec.Body.String())
			assert.Contains(t, rec.Body.String(), "maximum upload size is 1 MB")
			// the stored file is still the small one, an oversized upload must not replace it
			c.check(t, s, small)
		})
	}
}

// Without a Content-Length (chunked) the early check cannot fire, the body reader cap must.
func TestUploadSizeLimitUnknownLength(t *testing.T) {
	t.Setenv("FSM_MAX_UPLOAD", "1")
	s := newSecEnv(t)
	createPack(t, s, "pack")

	for _, c := range uploadRoutes() {
		t.Run(c.name, func(t *testing.T) {
			var buf bytes.Buffer
			mw := multipart.NewWriter(&buf)
			pw, err := mw.CreateFormFile(c.field, c.file)
			require.NoError(t, err)
			pw.Write(c.big(t))
			mw.Close()

			req := httptest.NewRequest("POST", c.url, struct{ io.Reader }{&buf})
			req.ContentLength = -1
			req.Header.Set("Content-Type", mw.FormDataContentType())
			req.AddCookie(s.cookie)
			rec := httptest.NewRecorder()
			s.router.ServeHTTP(rec, req)
			assert.Equal(t, http.StatusRequestEntityTooLarge, rec.Code, rec.Body.String())
		})
	}
}

func TestUploadSaveMultipleFilesCountTogether(t *testing.T) {
	t.Setenv("FSM_MAX_UPLOAD", "1")
	s := newSecEnv(t)
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for _, n := range []string{"a.zip", "b.zip"} {
		pw, err := mw.CreateFormFile("savefile", n)
		require.NoError(t, err)
		pw.Write(bytes.Repeat([]byte("a"), 700<<10)) // each below 1 MB, together above
	}
	mw.Close()
	rec := s.doReader(t, "POST", "/api/saves/upload", &buf, map[string]string{"Content-Type": mw.FormDataContentType()}, true)
	assert.Equal(t, http.StatusRequestEntityTooLarge, rec.Code)
	assert.NoFileExists(t, filepath.Join(s.SavesDir, "a.zip"))
}

// A request without the file field is a client error, not a limit error.
func TestUploadMissingFileField(t *testing.T) {
	s := newSecEnv(t)
	createPack(t, s, "pack")
	for _, url := range []string{"/api/mods/upload", "/api/mods/packs/pack/mod/upload"} {
		rec := s.upload(t, url, "wrong_field", "x.zip", modZip(t, "x_1.0.0"))
		assert.Equal(t, http.StatusBadRequest, rec.Code, url+": "+rec.Body.String())
	}
	rec := s.upload(t, "/api/saves/upload", "wrong_field", "x.zip", []byte("PK"))
	assert.Equal(t, http.StatusOK, rec.Code) // no savefile parts: nothing to store
	assert.NoFileExists(t, filepath.Join(s.SavesDir, "x.zip"))
}

// The default limit is 1024 MB: well above the old 20 MB, normal sized saves and mods work with no config.
func TestUploadSizeDefault(t *testing.T) {
	os.Unsetenv("FSM_MAX_UPLOAD")
	s := newSecEnv(t)
	require.EqualValues(t, 1024<<20, bootstrap.GetConfig().MaxUploadSize)
	createPack(t, s, "pack")

	big := bytes.Repeat([]byte("a"), 25<<20)
	rec := s.upload(t, "/api/mods/upload", "mod_file", "mod-settings.dat", big)
	assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	rec = s.upload(t, "/api/saves/upload", "savefile", "big.zip", big)
	assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	fi, err := os.Stat(filepath.Join(s.SavesDir, "big.zip"))
	require.NoError(t, err)
	assert.EqualValues(t, 25<<20, fi.Size())
}

func TestLimitUploadHelper(t *testing.T) {
	t.Setenv("FSM_MAX_UPLOAD", "1")
	newSecEnv(t)
	max := bootstrap.GetConfig().MaxUploadSize

	mk := func(n int64) (*httptest.ResponseRecorder, *http.Request) {
		r := httptest.NewRequest("POST", "/x", bytes.NewReader(nil))
		r.ContentLength = n
		return httptest.NewRecorder(), r
	}
	w, r := mk(max)
	assert.True(t, limitUpload(w, r), "exactly the limit is allowed")
	w, r = mk(max + 1)
	assert.False(t, limitUpload(w, r))
	assert.Equal(t, "Upload too large: the maximum upload size is 1 MB (max_upload_size / --max-upload)", tooLarge(w))
	assert.Equal(t, http.StatusRequestEntityTooLarge, w.Code)

	// reading beyond the cap yields an error recognized by uploadTooLarge
	w, r = mk(-1)
	r.Body = io.NopCloser(bytes.NewReader(make([]byte, max+10)))
	require.True(t, limitUpload(w, r))
	_, err := io.ReadAll(r.Body)
	assert.True(t, uploadTooLarge(err))
	assert.False(t, uploadTooLarge(io.EOF))
	assert.False(t, uploadTooLarge(nil))
}

// The multi-file mod upload counts all files against the limit together (whole request body).
func TestModUploadMultipleFilesCountTogether(t *testing.T) {
	t.Setenv("FSM_MAX_UPLOAD", "1") // 1 MB
	s := newSecEnv(t)
	pad := func(name string) []byte { return append(modZip(t, name), bytes.Repeat([]byte("a"), 700<<10)...) } // each below 1 MB, together above
	files := map[string][]byte{"one_1.0.0.zip": pad("one"), "two_1.0.0.zip": pad("two")}
	rec := s.uploadMany(t, "/api/mods/upload", "mod_file", files, []string{"one_1.0.0.zip", "two_1.0.0.zip"})
	assert.Equal(t, http.StatusRequestEntityTooLarge, rec.Code, rec.Body)
	assert.Contains(t, rec.Body, "maximum upload size is 1 MB")
	assert.NoFileExists(t, filepath.Join(s.ModsDir, "one_1.0.0.zip"))
	assert.NoFileExists(t, filepath.Join(s.ModsDir, "two_1.0.0.zip"))

	// the same without a Content-Length: the body reader cap has to fire
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for _, n := range []string{"one_1.0.0.zip", "two_1.0.0.zip"} {
		pw, err := mw.CreateFormFile("mod_file", n)
		require.NoError(t, err)
		pw.Write(files[n])
	}
	mw.Close()
	req := httptest.NewRequest("POST", "/api/mods/upload", struct{ io.Reader }{&buf})
	req.ContentLength = -1
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(s.cookie)
	rr := httptest.NewRecorder()
	s.router.ServeHTTP(rr, req)
	assert.Equal(t, http.StatusRequestEntityTooLarge, rr.Code, rr.Body.String())
	assert.NoFileExists(t, filepath.Join(s.ModsDir, "one_1.0.0.zip"))

	// within the limit, several files still give a result per file
	rec = s.uploadMany(t, "/api/mods/upload", "mod_file",
		map[string][]byte{"ok_1.0.0.zip": modZip(t, "ok"), "bad.txt": []byte("x")}, []string{"ok_1.0.0.zip", "bad.txt"})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body)
	assert.Contains(t, rec.Body, `"file_name":"ok_1.0.0.zip","success":true`)
	assert.Contains(t, rec.Body, `"file_name":"bad.txt","success":false`)
}

// Saves are not admin-only: a plain user can copy a save (and is still authenticated).
func TestSaveCopyAllowedForPlainUser(t *testing.T) {
	s, _, bob := userEnv(t)
	s.writeSave(t, "a.zip", "data", time.Now())
	s.cookie = bob
	rec := s.do(t, "POST", "/api/saves/copy", `{"source":"a.zip","target":"b"}`, nil)
	assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.FileExists(t, filepath.Join(s.SavesDir, "b.zip"))
}
