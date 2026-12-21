package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"strings"

	"github.com/OpenFactorioServerManager/factorio-server-manager/bootstrap"
	"github.com/glebarez/sqlite"
	"github.com/gorilla/sessions"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

type User bootstrap.User

// ErrUserExists is returned when a user with the same username already exists.
var ErrUserExists = errors.New("a user with this username already exists")

// renameDuplicateUsers makes usernames unique before the unique index is
// created. Older versions had no working unique index, so duplicates may exist.
// For each duplicated username the oldest row keeps its name; later rows are
// renamed to "<name>_duplicate_<id>" (no user is deleted) and a warning is logged.
// Soft-deleted rows are purged, as they would otherwise block reuse of the name.
func renameDuplicateUsers(db *gorm.DB) error {
	if !db.Migrator().HasTable(&User{}) {
		return nil
	}
	if err := db.Unscoped().Where("deleted_at IS NOT NULL").Delete(&User{}).Error; err != nil {
		return err
	}
	var users []User
	if err := db.Order("id asc").Find(&users).Error; err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, u := range users {
		if !seen[u.Username] {
			seen[u.Username] = true
			continue
		}
		newName := fmt.Sprintf("%s_duplicate_%d", u.Username, u.ID)
		log.Printf("WARNING: duplicate username %q (user id %d) renamed to %q; please review or remove this user", u.Username, u.ID, newName)
		if err := db.Model(&User{}).Where("id = ?", u.ID).Update("username", newName).Error; err != nil {
			return err
		}
	}
	return nil
}

type Auth struct {
	db *gorm.DB
}

var (
	sessionStore *sessions.CookieStore
	auth         Auth
)

func SetupAuth() {
	var err error

	config := bootstrap.GetConfig()

	sessionStore, err = newSessionStore(config)
	if err != nil {
		log.Printf("Error decoding base64 cookie encryption key: %s", err)
		panic(err)
	}

	authCfg, err = newAuthSettings(config)
	if err != nil {
		log.Printf("Invalid authentication settings: %s", err)
		panic(err)
	}
	switch authCfg.mode {
	case bootstrap.AuthModeNone:
		log.Println("!!! WARNING: auth_mode is \"none\": ANYONE who can reach this server has full control (saves, mods, server, console). Only use this on a trusted network or behind another access control. !!!")
	case bootstrap.AuthModeProxy:
		log.Printf("Auth mode proxy: trusting header %q from %v", authCfg.header, config.ProxyTrustedCIDRs)
	}

	auth.db, err = gorm.Open(sqlite.Open(config.SQLiteDatabaseFile), nil)
	if err != nil {
		log.Printf("Error opening sqlite or gorm database: %s", err)
		panic(err)
	}

	err = renameDuplicateUsers(auth.db)
	if err != nil {
		log.Printf("Error resolving duplicate usernames: %s", err)
		panic(err)
	}

	err = auth.db.AutoMigrate(&User{})
	if err != nil {
		log.Printf("Error AutoMigrating gorm database: %s", err)
		panic(err)
	}

	if authCfg.isLocal() {
		if _, err := auth.ensureLocalAdmin(); err != nil {
			log.Printf("Error adding admin user to db: %s", err)
			panic(err)
		}
	}
}

// newSessionStore builds the cookie store; the Secure flag is set when
// configured or whenever the manager serves HTTPS itself.
func newSessionStore(config bootstrap.Config) (*sessions.CookieStore, error) {
	key, err := base64.StdEncoding.DecodeString(config.CookieEncryptionKey)
	if err != nil {
		return nil, err
	}
	store := sessions.NewCookieStore(key)
	store.Options = &sessions.Options{
		Path:     "/",
		Secure:   config.CookieSecure(),
		HttpOnly: true,                 // scripts in the page never need the session cookie
		SameSite: http.SameSiteLaxMode, // not sent on cross-site POSTs
	}
	return store, nil
}

// ensureLocalAdmin makes sure somebody can log in with a password and manage
// users. Users created from a proxy header have an empty password and never
// count: they cannot log in locally. It returns the generated password, or ""
// when no default admin had to be created.
func (a *Auth) ensureLocalAdmin() (string, error) {
	var loginUsers int64
	if err := a.db.Model(&User{}).Where("password <> ?", "").Count(&loginUsers).Error; err != nil {
		return "", err
	}
	if loginUsers > 0 {
		a.ensureAdminExists()
		return "", nil
	}

	password := bootstrap.GenerateRandomPassword()
	var err error
	if exists, _ := a.hasUser("admin"); exists {
		// left over from proxy mode: give it a password (and make sure it is an admin)
		if err = a.changePassword("admin", password); err == nil {
			err = a.db.Model(&User{}).Where("username = ?", "admin").Update("role", RoleAdmin).Error
		}
	} else {
		err = a.addUser(User{Username: "admin", Password: password, Role: RoleAdmin})
	}
	if err != nil {
		return "", err
	}

	log.Println("Created default admin user. Please change it's password as soon as possible.")
	log.Printf("Username: %s", "admin")
	log.Printf("Password: %s", password)
	return password, nil
}

func (a *Auth) checkPassword(username, password string) error {
	var user User
	result := a.db.Where(&User{Username: username}).Take(&user)
	if result.Error != nil {
		log.Printf("Error reading user from database: %s", result.Error)
		return result.Error
	}

	decodedHashPw, err := base64.StdEncoding.DecodeString(user.Password)
	if err != nil {
		log.Printf("Error decoding base64 password: %s", err)
		return err
	}

	err = bcrypt.CompareHashAndPassword(decodedHashPw, []byte(password))
	if err != nil {
		if err != bcrypt.ErrMismatchedHashAndPassword {
			log.Printf("Unexpected error comparing hash and pw: %s", err)
		}
		return err
	}

	// Password correct
	return nil
}

const (
	RoleAdmin = "admin"
	RoleUser  = "user"
)

var (
	errLastAdmin    = errors.New("cannot delete the last admin user")
	errUserNotFound = errors.New("user not found")
	errUserExists   = errors.New("user already exists")
)

// IsAdmin is the single place that decides whether a user may manage other users.
func (u User) IsAdmin() bool {
	return u.Role == RoleAdmin
}

// anonymousAdmin is the synthetic user of auth mode none: nobody logs in, so
// everybody acts as an administrator (decided by the same IsAdmin helper).
var anonymousAdmin = User{Username: "anonymous", Role: RoleAdmin}

// currentUser returns the user making the request: the synthetic admin in auth
// mode none, the user verified by AuthMiddleware (session or proxy header), or
// as a fallback the user of the session cookie (local mode only).
func currentUser(r *http.Request) (User, error) {
	if authCfg.mode == bootstrap.AuthModeNone {
		return anonymousAdmin, nil
	}
	if name := currentUsername(r); name != "" {
		return auth.getUser(name)
	}
	if !authCfg.isLocal() {
		return User{}, errors.New("not authenticated")
	}
	session, err := sessionStore.Get(r, "authentication")
	if err != nil {
		return User{}, err
	}
	username, ok := session.Values["username"].(string)
	if !ok {
		return User{}, errors.New("no username in session")
	}
	return auth.getUser(username)
}

// RequireAdmin wraps a handler so that only users with the admin role may call it.
func RequireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, err := currentUser(r)
		if err != nil {
			http.Error(w, "could not determine current user", http.StatusUnauthorized)
			return
		}
		if !user.IsAdmin() {
			log.Printf("User %s tried to access admin-only %s %s", user.Username, r.Method, r.URL.Path)
			http.Error(w, "this action requires the admin role", http.StatusForbidden)
			return
		}
		next(w, r)
	}
}

// deleteUser removes a user, refusing to remove the last remaining admin.
func (a *Auth) deleteUser(username string) error {
	return a.db.Transaction(func(tx *gorm.DB) error {
		var user User
		if err := tx.Where("username = ?", username).Take(&user).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errUserNotFound
			}
			log.Printf("Error reading user from database: %s", err)
			return err
		}

		// admins without a password (created from a proxy header) cannot log in, so
		// they do not count as remaining administrators
		if user.IsAdmin() && user.Password != "" {
			var admins int64
			if err := tx.Model(&User{}).Where("role = ? AND password <> ?", RoleAdmin, "").Count(&admins).Error; err != nil {
				log.Printf("Error counting admin users: %s", err)
				return err
			}
			if admins <= 1 {
				return errLastAdmin
			}
		}

		if err := tx.Unscoped().Delete(&user).Error; err != nil {
			log.Printf("Error deleting user from database: %s", err)
			return err
		}
		return nil
	})
}

// ensureAdminExists makes sure an install with users but no admin (e.g. migrated
// from an older version) does not end up locked out: the oldest user becomes admin.
// Only users that can log in with a password count and can be promoted; a
// passwordless proxy user must never be the only admin of a local install.
func (a *Auth) ensureAdminExists() {
	var admins, total int64
	a.db.Model(&User{}).Where("role = ? AND password <> ?", RoleAdmin, "").Count(&admins)
	a.db.Model(&User{}).Where("password <> ?", "").Count(&total)
	if admins > 0 || total == 0 {
		return
	}
	var first User
	if err := a.db.Where("password <> ?", "").Order("id asc").Take(&first).Error; err != nil {
		log.Printf("Error finding user to promote: %s", err)
		return
	}
	first.Role = RoleAdmin
	if err := a.db.Save(&first).Error; err != nil {
		log.Printf("Error promoting user %s to admin: %s", first.Username, err)
		return
	}
	log.Printf("No admin user existed; promoted %s to admin.", first.Username)
}

func (a *Auth) hasUser(username string) (bool, error) {
	var count int64
	result := a.db.Model(&User{}).Where(&User{Username: username}).Count(&count)
	if result.Error != nil {
		log.Printf("Error checking if user exists in database: %s", result.Error)
		return false, result.Error
	}
	return count == 1, nil
}

func (a *Auth) getUser(username string) (User, error) {
	var user User
	result := a.db.Model(&User{}).Where(&User{Username: username}).Take(&user)
	if result.Error != nil {
		log.Printf("Error reading user from database: %s", result.Error)
		return User{}, result.Error
	}

	return user, nil
}

func (a *Auth) listUsers() ([]User, error) {
	var users []User
	result := a.db.Find(&users)
	if result.Error != nil {
		log.Printf("Error listing all users in database: %s", result.Error)
		return nil, result.Error
	}
	return users, nil
}

func (a *Auth) addUser(user User) error {
	// encrypt password
	pwHash, err := bcrypt.GenerateFromPassword([]byte(user.Password), bcrypt.DefaultCost)
	if err != nil {
		log.Printf("Error generating bcrypt hash from password: %s", err)
		return err
	}

	user.Password = base64.StdEncoding.EncodeToString(pwHash)

	// add user to db
	result := a.db.Create(&user)
	if result.Error != nil {
		if errors.Is(result.Error, gorm.ErrDuplicatedKey) || strings.Contains(result.Error.Error(), "UNIQUE constraint failed") {
			return ErrUserExists
		}
		log.Printf("Error creating user in database: %s", result.Error)
		return result.Error
	}

	return nil
}

func (a *Auth) addUserWithHash(user User) error {
	// add user to db
	result := a.db.Create(&user)
	if result.Error != nil {
		log.Printf("Error creating user in database: %s", result.Error)
		return result.Error
	}

	return nil
}

func (a *Auth) changePassword(username, password string) error {
	var user User
	result := a.db.Model(&User{}).Where(&User{Username: username}).Take(&user)
	if result.Error != nil {
		log.Printf("Error reading user from database: %s", result.Error)
		return result.Error
	}

	hashPW, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		log.Printf("Error generatig bcrypt hash from new password: %s", err)
		return err
	}

	user.Password = base64.StdEncoding.EncodeToString(hashPW)

	result = a.db.Save(&user)
	if result.Error != nil {
		log.Printf("Error resaving user in database: %s", result.Error)
		return result.Error
	}

	return nil
}

type ctxKey int

const usernameCtxKey ctxKey = 0

// authSettings is the runtime authentication policy derived from the config.
type authSettings struct {
	mode    string
	header  string
	trusted []*net.IPNet
}

var authCfg = authSettings{mode: bootstrap.AuthModeLocal}

func newAuthSettings(config bootstrap.Config) (authSettings, error) {
	s := authSettings{mode: config.AuthMode, header: config.ProxyAuthHeader}
	if s.mode == "" {
		s.mode = bootstrap.AuthModeLocal
	}
	nets, err := bootstrap.ParseCIDRs(config.ProxyTrustedCIDRs)
	if err != nil {
		return s, err
	}
	s.trusted = nets
	if s.mode == bootstrap.AuthModeProxy && len(nets) == 0 {
		return s, errors.New("auth mode proxy requires proxy_trusted_cidrs")
	}
	return s, nil
}

// isLocal reports whether the login form / local user database is in use.
func (s authSettings) isLocal() bool { return s.mode == bootstrap.AuthModeLocal }

// fromTrustedProxy checks the direct peer address of the request. Forwarded
// headers are deliberately ignored: the peer itself must be the proxy.
func (s authSettings) fromTrustedProxy(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	for _, n := range s.trusted {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// validProxyUsername rejects empty, overlong and control-character names.
func validProxyUsername(name string) bool {
	if name == "" || len(name) > 128 {
		return false
	}
	for _, c := range name {
		if c < 0x20 || c == 0x7f {
			return false
		}
	}
	return true
}

// ensureProxyUser maps a proxy supplied username to a user record, creating
// it on first sight. Everybody the proxy lets through is trusted to manage the
// server, so new users get the admin role; their password is random and
// empty (unusable) password; local login is disabled in proxy mode anyway.
func (a *Auth) ensureProxyUser(username string) error {
	has, err := a.hasUser(username)
	if err != nil {
		return err
	}
	if has {
		return nil
	}
	// addUser would store a bcrypt hash of ""; keep the hash empty so no password works
	err = a.addUserWithHash(User{Username: username, Password: "", Role: RoleAdmin})
	if err != nil {
		// a concurrent request may have created it in the meantime
		if has, err2 := a.hasUser(username); err2 == nil && has {
			return nil
		}
		return err
	}
	log.Printf("Created user %q from proxy header", username)
	return nil
}

// currentUsername returns the authenticated username of a request that passed
// AuthMiddleware. It is empty in auth mode none.
func currentUsername(r *http.Request) string {
	name, _ := r.Context().Value(usernameCtxKey).(string)
	return name
}

// localOnly rejects handlers that only make sense with the local user database.
func localOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !authCfg.isLocal() {
			http.Error(w, "not available in auth mode "+authCfg.mode, http.StatusForbidden)
			return
		}
		next(w, r)
	}
}

// crossSite reports a state-changing browser request initiated by another site.
func crossSite(r *http.Request) bool {
	if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
		return false
	}
	return r.Header.Get("Sec-Fetch-Site") == "cross-site"
}

// proxyUnauthorized answers 401 with JSON telling the frontend that the
// reverse proxy did not authenticate this request.
func proxyUnauthorized(w http.ResponseWriter, reason string) {
	w.Header().Set("Content-Type", "application/json;charset=UTF-8")
	w.WriteHeader(http.StatusUnauthorized)
	_ = json.NewEncoder(w).Encode(map[string]string{
		"auth_mode": bootstrap.AuthModeProxy,
		"header":    authCfg.header,
		"reason":    reason,
	})
}

// middleware function, that will be called for every request, that has to be authorized
func AuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !authCfg.isLocal() && crossSite(r) {
			http.Error(w, "cross-site request rejected", http.StatusForbidden)
			return
		}
		switch authCfg.mode {
		case bootstrap.AuthModeNone:
			next.ServeHTTP(w, r)
			return
		case bootstrap.AuthModeProxy:
			if !authCfg.fromTrustedProxy(r) {
				// never honor the header from anybody else
				log.Printf("Rejected request %s %s from untrusted address %s (auth mode proxy)", r.Method, r.RequestURI, r.RemoteAddr)
				proxyUnauthorized(w, "untrusted_peer")
				return
			}
			username := strings.TrimSpace(r.Header.Get(authCfg.header))
			if !validProxyUsername(username) {
				proxyUnauthorized(w, "missing_header")
				return
			}
			if err := auth.ensureProxyUser(username); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), usernameCtxKey, username)))
			return
		}

		session, err := sessionStore.Get(r, "authentication")
		if err != nil {
			if session != nil {
				session.Options.MaxAge = -1
				err2 := session.Save(r, w)
				if err2 != nil {
					log.Printf("Error deleting cookie: %s", err2)
				}
			}
			http.Error(w, err.Error(), http.StatusUnauthorized)
			return
		}

		username, ok := session.Values["username"].(string)
		if !ok {
			http.Error(w, "Could not read username from sessioncookie", http.StatusUnauthorized)
			return
		}

		hasUser, err := auth.hasUser(username)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		if hasUser {
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), usernameCtxKey, username)))
		} else {
			log.Printf("Unauthenticated request %s %s %s", r.Method, r.Host, r.RequestURI)
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
	})
}
