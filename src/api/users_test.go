package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Tests for the admin-only user management (RequireAdmin, role validation,
// last-admin protection, migration). They run against the real router.

func (s *secEnv) loginAs(t *testing.T, username, password string) *http.Cookie {
	t.Helper()
	rec := s.doReader(t, "POST", "/api/login", strings.NewReader(`{"username":"`+username+`","password":"`+password+`"}`), nil, false)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	for _, c := range rec.Result().Cookies() {
		if c.Name == "authentication" {
			return c
		}
	}
	t.Fatal("login did not set a cookie")
	return nil
}

// resetUsers leaves only the admin "tester" (the auth db is global and shared by all tests).
func resetUsers(t *testing.T) {
	t.Helper()
	require.NoError(t, auth.db.Unscoped().Where("username <> ?", "tester").Delete(&User{}).Error)
	require.NoError(t, auth.db.Model(&User{}).Where("username = ?", "tester").Update("role", RoleAdmin).Error)
}

// userEnv returns an env with admin "tester" and a plain user "bob", plus both cookies.
func userEnv(t *testing.T) (s *secEnv, admin, bob *http.Cookie) {
	t.Helper()
	s = newSecEnv(t)
	resetUsers(t)
	admin = s.cookie
	require.NoError(t, auth.addUser(User{Username: "bob", Password: "bobpw", Role: RoleUser, Email: "bob@example.com"}))
	bob = s.loginAs(t, "bob", "bobpw")
	t.Cleanup(func() { resetUsers(t) })
	return
}

func userCount(t *testing.T) int64 {
	t.Helper()
	var n int64
	require.NoError(t, auth.db.Model(&User{}).Count(&n).Error)
	return n
}

func TestIsAdmin(t *testing.T) {
	assert.True(t, User{Role: "admin"}.IsAdmin())
	for _, role := range []string{"", "user", "Admin", "administrator"} {
		assert.False(t, User{Role: role}.IsAdmin(), role)
	}
}

// Every route below /api/user/ except the self-service ones must be admin-only.
// Iterating apiRoutes makes a future user route fail this test until it is protected.
func TestUserRoutesAdminOnly(t *testing.T) {
	selfService := map[string]bool{
		"/user/status":   true,
		"/user/password": true,
	}
	s, admin, bob := userEnv(t)

	bodies := map[string]string{
		"/user/add":    `{"username":"intruder","password":"pw","role":"admin"}`,
		"/user/remove": `{"username":"tester"}`,
	}
	checked := 0
	for _, route := range apiRoutes {
		if !strings.HasPrefix(route.Pattern, "/user/") || selfService[route.Pattern] {
			continue
		}
		checked++
		t.Run(route.Name, func(t *testing.T) {
			url := "/api" + route.Pattern
			body := bodies[route.Pattern]

			// not logged in
			rec := s.doReader(t, route.Method, url, strings.NewReader(body), nil, false)
			assert.Equal(t, http.StatusUnauthorized, rec.Code)

			// plain user
			s.cookie = bob
			before := userCount(t)
			rec = s.do(t, route.Method, url, body, nil)
			assert.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
			assert.Equal(t, before, userCount(t), "forbidden request must not change users")
			has, _ := auth.hasUser("intruder")
			assert.False(t, has)
			has, _ = auth.hasUser("tester")
			assert.True(t, has)

			// admin is let through (anything but 401/403)
			s.cookie = admin
			if route.Pattern == "/user/remove" {
				body = `{"username":"bob"}`
			}
			rec = s.do(t, route.Method, url, body, nil)
			assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			s.cookie = admin
			if route.Pattern == "/user/remove" { // restore bob for the next sub tests
				require.NoError(t, auth.addUser(User{Username: "bob", Password: "bobpw", Role: RoleUser}))
				bob = s.loginAs(t, "bob", "bobpw")
			}
			if route.Pattern == "/user/add" {
				require.NoError(t, auth.deleteUser("intruder"))
			}
		})
	}
	assert.GreaterOrEqual(t, checked, 3, "expected list, add and remove routes")
}

// What a non-admin can still do (these are the UI-facing parts: the Account page).
func TestNonAdminSelfService(t *testing.T) {
	s, _, bob := userEnv(t)
	s.cookie = bob

	rec := s.do(t, "GET", "/api/user/status", "", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	var u User
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &u))
	assert.Equal(t, "bob", u.Username)
	assert.Equal(t, "user", u.Role, "UI uses the role to hide admin panels")
	assert.Empty(t, u.Password)

	rec = s.do(t, "POST", "/api/user/password", `{"old_password":"wrong","new_password":"n","new_password_confirmation":"n"}`, nil)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	rec = s.do(t, "POST", "/api/user/password", `{"old_password":"bobpw","new_password":"bob2","new_password_confirmation":"bob2"}`, nil)
	assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	s.loginAs(t, "bob", "bob2")

	// other, non user routes stay available to non-admins
	assert.Equal(t, http.StatusOK, s.do(t, "GET", "/api/saves/list", "", nil).Code)
}

func TestLoginReturnsStoredRole(t *testing.T) {
	s, _, _ := userEnv(t)
	// the role in the login request must never be echoed back or trusted
	rec := s.doReader(t, "POST", "/api/login", strings.NewReader(`{"username":"bob","password":"bobpw","role":"admin"}`), nil, false)
	require.Equal(t, http.StatusOK, rec.Code)
	var u User
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &u))
	assert.Equal(t, "user", u.Role)
	assert.Empty(t, u.Password)
	assert.NotZero(t, u.ID)

	rec = s.doReader(t, "POST", "/api/login", strings.NewReader(`{"username":"tester","password":"pw-for-tests"}`), nil, false)
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &u))
	assert.Equal(t, "admin", u.Role)
}

func TestListUsersHasNoPasswordHashes(t *testing.T) {
	s, admin, _ := userEnv(t)
	s.cookie = admin
	rec := s.do(t, "GET", "/api/user/list", "", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.NotContains(t, rec.Body.String(), "$2a$")
	assert.NotContains(t, strings.ToLower(rec.Body.String()), "bobpw")
	var users []User
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &users))
	require.Len(t, users, 2)
	for _, u := range users {
		assert.Empty(t, u.Password, u.Username)
	}
	// but the hash is of course still stored
	stored, err := auth.getUser("bob")
	require.NoError(t, err)
	assert.NotEmpty(t, stored.Password)
}

func TestAddUserValidation(t *testing.T) {
	s, admin, _ := userEnv(t)
	s.cookie = admin

	cases := []struct {
		name, body string
		code       int
	}{
		{"admin role", `{"username":"a1","password":"pw","role":"admin"}`, http.StatusOK},
		{"user role", `{"username":"u1","password":"pw","role":"user"}`, http.StatusOK},
		{"empty role defaults to user", `{"username":"u2","password":"pw"}`, http.StatusOK},
		{"unknown role", `{"username":"x1","password":"pw","role":"superuser"}`, http.StatusBadRequest},
		{"role is case sensitive", `{"username":"x2","password":"pw","role":"Admin"}`, http.StatusBadRequest},
		{"no username", `{"password":"pw","role":"user"}`, http.StatusBadRequest},
		{"blank username", `{"username":"   ","password":"pw","role":"user"}`, http.StatusBadRequest},
		{"no password", `{"username":"x3","role":"user"}`, http.StatusBadRequest},
		{"duplicate", `{"username":"bob","password":"pw","role":"user"}`, http.StatusConflict},
		{"duplicate after trim", `{"username":" bob ","password":"pw","role":"user"}`, http.StatusConflict},
		{"invalid json", `{`, http.StatusBadRequest},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := s.do(t, "POST", "/api/user/add", c.body, nil)
			assert.Equal(t, c.code, rec.Code, rec.Body.String())
		})
	}

	a1, err := auth.getUser("a1")
	require.NoError(t, err)
	assert.Equal(t, RoleAdmin, a1.Role)
	u2, err := auth.getUser("u2")
	require.NoError(t, err)
	assert.Equal(t, RoleUser, u2.Role)
	for _, name := range []string{"x1", "x2", "x3"} {
		has, _ := auth.hasUser(name)
		assert.False(t, has, name)
	}
	assert.EqualValues(t, 5, userCount(t)) // tester, bob, a1, u1, u2

	// the stored password is hashed, and a created user can log in
	s.loginAs(t, "u1", "pw")
	u1, _ := auth.getUser("u1")
	assert.NotEqual(t, "pw", u1.Password)
}

func TestAddUserIgnoresClientSuppliedID(t *testing.T) {
	s, admin, _ := userEnv(t)
	s.cookie = admin
	rec := s.do(t, "POST", "/api/user/add", `{"ID":1,"username":"idtest","password":"pw","role":"user"}`, nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	u, err := auth.getUser("idtest")
	require.NoError(t, err)
	assert.NotEqual(t, uint(1), u.ID)
	tester, _ := auth.getUser("tester")
	assert.Equal(t, RoleAdmin, tester.Role)
}

func TestRemoveUser(t *testing.T) {
	s, admin, _ := userEnv(t)
	s.cookie = admin

	assert.Equal(t, http.StatusNotFound, s.do(t, "POST", "/api/user/remove", `{"username":"nobody"}`, nil).Code)
	assert.Equal(t, http.StatusOK, s.do(t, "POST", "/api/user/remove", `{"username":"bob"}`, nil).Code)
	has, _ := auth.hasUser("bob")
	assert.False(t, has)

	// hard delete: the name can be reused and the removed user cannot log in
	rec := s.doReader(t, "POST", "/api/login", strings.NewReader(`{"username":"bob","password":"bobpw"}`), nil, false)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Equal(t, http.StatusOK, s.do(t, "POST", "/api/user/add", `{"username":"bob","password":"again","role":"user"}`, nil).Code)
	s.loginAs(t, "bob", "again")
	var raw int64
	auth.db.Unscoped().Model(&User{}).Where("username = ?", "bob").Count(&raw)
	assert.EqualValues(t, 1, raw)
}

func TestCannotRemoveOwnUser(t *testing.T) {
	s, admin, _ := userEnv(t)
	// with a second admin around, removing yourself must still be refused
	require.NoError(t, auth.addUser(User{Username: "root2", Password: "pw2", Role: RoleAdmin}))
	s.cookie = admin
	rec := s.do(t, "POST", "/api/user/remove", `{"username":"tester"}`, nil)
	assert.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	has, _ := auth.hasUser("tester")
	assert.True(t, has)

	// but the other admin may remove it
	s.cookie = s.loginAs(t, "root2", "pw2")
	assert.Equal(t, http.StatusOK, s.do(t, "POST", "/api/user/remove", `{"username":"tester"}`, nil).Code)
	require.NoError(t, auth.addUser(User{Username: "tester", Password: "pw-for-tests", Role: RoleAdmin}))
}

func TestCannotRemoveLastAdmin(t *testing.T) {
	s, admin, _ := userEnv(t)
	s.cookie = admin

	// direct call: the DB level guard, independent of the self-removal check in the handler
	assert.ErrorIs(t, auth.deleteUser("tester"), errLastAdmin)
	has, _ := auth.hasUser("tester")
	assert.True(t, has)

	// removing a non-admin is fine even though only one admin exists
	require.NoError(t, auth.deleteUser("bob"))

	// with two admins one can go, then the survivor is protected
	require.NoError(t, auth.addUser(User{Username: "root2", Password: "pw2", Role: RoleAdmin}))
	require.NoError(t, auth.deleteUser("tester"))
	assert.ErrorIs(t, auth.deleteUser("root2"), errLastAdmin)

	// via the API: root2 is the only admin, a second admin session cannot exist, so check status mapping
	s.cookie = s.loginAs(t, "root2", "pw2")
	require.NoError(t, auth.addUser(User{Username: "helper", Password: "pw3", Role: RoleUser}))
	assert.Equal(t, http.StatusBadRequest, s.do(t, "POST", "/api/user/remove", `{"username":"root2"}`, nil).Code)
	require.NoError(t, auth.addUser(User{Username: "tester", Password: "pw-for-tests", Role: RoleAdmin}))
}

func TestEnsureAdminExists(t *testing.T) {
	newSecEnv(t)
	t.Cleanup(func() { resetUsers(t) })

	// no users at all: nothing happens, no panic
	resetUsers(t)
	require.NoError(t, auth.db.Unscoped().Where("1 = 1").Delete(&User{}).Error)
	auth.ensureAdminExists()
	assert.EqualValues(t, 0, userCount(t))

	// users but no admin: the oldest is promoted, the others stay
	require.NoError(t, auth.addUser(User{Username: "oldest", Password: "x", Role: "user"}))
	require.NoError(t, auth.addUser(User{Username: "newer", Password: "x", Role: ""}))
	auth.ensureAdminExists()
	oldest, _ := auth.getUser("oldest")
	newer, _ := auth.getUser("newer")
	assert.Equal(t, RoleAdmin, oldest.Role)
	assert.NotEqual(t, RoleAdmin, newer.Role)

	// an existing admin means no change
	auth.ensureAdminExists()
	newer, _ = auth.getUser("newer")
	assert.NotEqual(t, RoleAdmin, newer.Role)
	require.NoError(t, auth.db.Unscoped().Where("1 = 1").Delete(&User{}).Error)
	require.NoError(t, auth.addUser(User{Username: "tester", Password: "pw-for-tests", Role: RoleAdmin}))
}

func TestRequireAdminWithoutSession(t *testing.T) {
	s := newSecEnv(t)
	// a valid-looking but unsigned cookie is rejected before RequireAdmin
	s.cookie = &http.Cookie{Name: "authentication", Value: "garbage"}
	assert.Equal(t, http.StatusUnauthorized, s.do(t, "GET", "/api/user/list", "", nil).Code)
}
