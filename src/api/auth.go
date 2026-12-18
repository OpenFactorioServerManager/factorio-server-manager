package api

import (
	"encoding/base64"
	"errors"
	"fmt"
	"log"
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

	cookieEncryptionKey, err := base64.StdEncoding.DecodeString(config.CookieEncryptionKey)
	if err != nil {
		log.Printf("Error decoding base64 cookie encryption key: %s", err)
		panic(err)
	}
	sessionStore = sessions.NewCookieStore(cookieEncryptionKey)
	sessionStore.Options = &sessions.Options{
		Path:   "/",
		Secure: config.Secure,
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

	auth.ensureAdminExists()

	var userCount int64
	auth.db.Model(&User{}).Count(&userCount)

	if userCount == 0 {
		// no user created yet, create a default one
		var password = bootstrap.GenerateRandomPassword()

		var user User
		user.Username = "admin"
		user.Password = password
		user.Role = RoleAdmin

		err := auth.addUser(user)
		if err != nil {
			log.Printf("Error adding admin user to db: %s", err)
			panic(err)
		}

		log.Println("Created default admin user. Please change it's password as soon as possible.")
		log.Printf("Username: %s", user.Username)
		log.Printf("Password: %s", password)
	}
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

// currentUser returns the user belonging to the session of the request.
func currentUser(r *http.Request) (User, error) {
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

		if user.IsAdmin() {
			var admins int64
			if err := tx.Model(&User{}).Where("role = ?", RoleAdmin).Count(&admins).Error; err != nil {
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
func (a *Auth) ensureAdminExists() {
	var admins, total int64
	a.db.Model(&User{}).Where("role = ?", RoleAdmin).Count(&admins)
	a.db.Model(&User{}).Count(&total)
	if admins > 0 || total == 0 {
		return
	}
	var first User
	if err := a.db.Order("id asc").Take(&first).Error; err != nil {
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

// middleware function, that will be called for every request, that has to be authorized
func AuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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

		username, ok := session.Values["username"]
		if !ok {
			http.Error(w, "Could not read username from sessioncookie", http.StatusUnauthorized)
			return
		}

		hasUser, err := auth.hasUser(username.(string))
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		if hasUser {
			next.ServeHTTP(w, r)
		} else {
			log.Printf("Unauthenticated request %s %s %s", r.Method, r.Host, r.RequestURI)
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
	})
}
