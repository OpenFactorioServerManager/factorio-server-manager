package api

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/OpenFactorioServerManager/factorio-server-manager/bootstrap"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func (s *secEnv) loginAs(t *testing.T, username, password string) *http.Cookie {
	t.Helper()
	rec := s.doReader(t, "POST", "/api/login", strings.NewReader(`{"username":"`+username+`","password":"`+password+`"}`), nil, false)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	for _, c := range rec.Result().Cookies() {
		if c.Name == "authentication" {
			return c
		}
	}
	t.Fatal("no cookie")
	return nil
}

func resetUsers(t *testing.T) {
	t.Helper()
	require.NoError(t, auth.db.Unscoped().Where("username <> ?", "tester").Delete(&User{}).Error)
	require.NoError(t, auth.db.Model(&User{}).Where("username = ?", "tester").Update("role", RoleAdmin).Error)
}

func TestUserManagementRoles(t *testing.T) {
	s := newSecEnv(t)
	resetUsers(t)
	adminCookie := s.cookie

	// admin can add users (user + admin), invalid role is rejected
	rec := s.do(t, "POST", "/api/user/add", `{"username":"bob","password":"bobpw","role":"user","email":"b@x"}`, nil)
	assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	rec = s.do(t, "POST", "/api/user/add", `{"username":"bob","password":"bobpw","role":"user"}`, nil)
	assert.Equal(t, http.StatusConflict, rec.Code)
	rec = s.do(t, "POST", "/api/user/add", `{"username":"evil","password":"pw","role":"superuser"}`, nil)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	rec = s.do(t, "POST", "/api/user/add", `{"username":"","password":"pw","role":"user"}`, nil)
	assert.Equal(t, http.StatusBadRequest, rec.Code)

	// list never contains password hashes
	rec = s.do(t, "GET", "/api/user/list", "", nil)
	assert.Equal(t, http.StatusOK, rec.Code)
	var users []User
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &users))
	assert.Len(t, users, 2)
	for _, u := range users {
		assert.Empty(t, u.Password)
	}

	// non admin: 403 on list/add/remove, but may change own password and see status
	bob := s.loginAs(t, "bob", "bobpw")
	s.cookie = bob
	rec = s.do(t, "GET", "/api/user/status", "", nil)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"role":"user"`)
	assert.NotContains(t, rec.Body.String(), "bobpw")
	assert.Equal(t, http.StatusForbidden, s.do(t, "GET", "/api/user/list", "", nil).Code)
	assert.Equal(t, http.StatusForbidden, s.do(t, "POST", "/api/user/add", `{"username":"x","password":"y","role":"admin"}`, nil).Code)
	assert.Equal(t, http.StatusForbidden, s.do(t, "POST", "/api/user/remove", `{"username":"tester"}`, nil).Code)
	has, _ := auth.hasUser("x")
	assert.False(t, has)
	has, _ = auth.hasUser("tester")
	assert.True(t, has)
	rec = s.do(t, "POST", "/api/user/password", `{"old_password":"bobpw","new_password":"bob2","new_password_confirmation":"bob2"}`, nil)
	assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	s.loginAs(t, "bob", "bob2")

	// admin: self removal and last admin are protected
	s.cookie = adminCookie
	rec = s.do(t, "POST", "/api/user/remove", `{"username":"tester"}`, nil)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Equal(t, errLastAdmin, auth.deleteUser("tester"))
	has, _ = auth.hasUser("tester")
	assert.True(t, has)

	// a second admin: now the first can be removed by it, but not by itself
	assert.Equal(t, http.StatusOK, s.do(t, "POST", "/api/user/add", `{"username":"root2","password":"pw2","role":"admin"}`, nil).Code)
	assert.Equal(t, http.StatusNotFound, s.do(t, "POST", "/api/user/remove", `{"username":"nobody"}`, nil).Code)
	assert.Equal(t, http.StatusOK, s.do(t, "POST", "/api/user/remove", `{"username":"bob"}`, nil).Code)
	// a removed username can be created again
	assert.Equal(t, http.StatusOK, s.do(t, "POST", "/api/user/add", `{"username":"bob","password":"again","role":"user"}`, nil).Code)
	assert.Equal(t, http.StatusOK, s.do(t, "POST", "/api/user/remove", `{"username":"bob"}`, nil).Code)
	s.cookie = s.loginAs(t, "root2", "pw2")
	assert.Equal(t, http.StatusOK, s.do(t, "POST", "/api/user/remove", `{"username":"tester"}`, nil).Code)
	// root2 is now the only admin
	assert.Equal(t, http.StatusBadRequest, s.do(t, "POST", "/api/user/remove", `{"username":"root2"}`, nil).Code)
	assert.Equal(t, errLastAdmin, auth.deleteUser("root2"))

	// restore for other tests
	require.NoError(t, auth.addUser(User{Username: "tester", Password: "pw-for-tests", Role: RoleAdmin}))
}

func TestEnsureAdminExists(t *testing.T) {
	s := newSecEnv(t)
	_ = s
	resetUsers(t)
	require.NoError(t, auth.addUser(User{Username: "legacy", Password: "x", Role: "user"}))
	require.NoError(t, auth.db.Model(&User{}).Where("username = ?", "tester").Update("role", "user").Error)
	auth.ensureAdminExists()
	u, err := auth.getUser("tester") // oldest
	require.NoError(t, err)
	assert.Equal(t, RoleAdmin, u.Role)
	u, _ = auth.getUser("legacy")
	assert.Equal(t, RoleUser, u.Role)
}

func TestUploadSizeLimit(t *testing.T) {
	t.Setenv("FSM_MAX_UPLOAD", "1") // 1 MB
	s := newSecEnv(t)
	require.EqualValues(t, 1<<20, bootstrap.GetConfig().MaxUploadSize)

	big := bytes.Repeat([]byte("a"), 2<<20)
	small := bytes.Repeat([]byte("a"), 1000)
	smallZip := modZip(t, "smallmod_1.0.0")
	bigZip := append(modZip(t, "bigmod_1.0.0"), big...) // trailing garbage keeps it big

	createPack(t, s, "pack")

	cases := []struct {
		name, url, field, file string
		small, big             []byte
	}{
		{"save", "/api/saves/upload", "savefile", "s.zip", smallZip, bigZip},
		{"mod", "/api/mods/upload", "mod_file", "smallmod_1.0.0.zip", smallZip, bigZip},
		{"modpack mod", "/api/mods/packs/pack/mod/upload", "mod_file", "smallmod_1.0.0.zip", smallZip, bigZip},
		{"mod-settings", "/api/mods/upload", "mod_file", "mod-settings.dat", small, big},
		{"mod-list", "/api/mods/upload", "mod_file", "mod-list.json", []byte(`{"mods":[]}`), big},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := s.upload(t, c.url, c.field, c.file, c.small)
			assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

			rec = s.upload(t, c.url, c.field, c.file, c.big)
			assert.Equal(t, http.StatusRequestEntityTooLarge, rec.Code, rec.Body.String())
			assert.Contains(t, rec.Body.String(), "maximum upload size is 1 MB")
		})
	}

	// unknown length (chunked, no Content-Length) bypasses the early check, the reader cap must still hold
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	pw, err := mw.CreateFormFile("mod_file", "mod-settings.dat")
	require.NoError(t, err)
	pw.Write(big)
	mw.Close()
	req := httptest.NewRequest("POST", "/api/mods/upload", struct{ io.Reader }{&buf})
	req.ContentLength = -1
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(s.cookie)
	rec := httptest.NewRecorder()
	s.router.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusRequestEntityTooLarge, rec.Code, rec.Body.String())
}

func TestUploadSizeDefault(t *testing.T) {
	s := newSecEnv(t) // no FSM_MAX_UPLOAD configured
	require.EqualValues(t, 1024<<20, bootstrap.GetConfig().MaxUploadSize)
	// well above the old 20 MB default
	rec := s.upload(t, "/api/mods/upload", "mod_file", "mod-settings.dat", bytes.Repeat([]byte("a"), 25<<20))
	assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
}
