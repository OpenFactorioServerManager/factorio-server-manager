package api

import (
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// closeOnCleanup closes the sqlite handle before TempDir removal (required on Windows).
func closeOnCleanup(t *testing.T, db *gorm.DB) {
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			sqlDB.Close()
		}
	})
}

func newTestAuth(t *testing.T) *Auth {
	db, err := gorm.Open(sqlite.Open(t.TempDir()+"/users.db"), nil)
	require.NoError(t, err)
	closeOnCleanup(t, db)
	require.NoError(t, renameDuplicateUsers(db))
	require.NoError(t, db.AutoMigrate(&User{}))
	return &Auth{db: db}
}

func TestAddUserRejectsDuplicate(t *testing.T) {
	a := newTestAuth(t)
	u := User{Username: "bob", Password: "pw", Role: "admin"}
	require.NoError(t, a.addUser(u))
	assert.ErrorIs(t, a.addUser(u), ErrUserExists)

	// deleting frees the name again
	require.NoError(t, a.addUser(User{Username: "alice", Password: "pw", Role: "admin"}))
	require.NoError(t, a.deleteUser("bob"))
	assert.NoError(t, a.addUser(u))
}

func TestRenameDuplicateUsers(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(t.TempDir()+"/users.db"), nil)
	require.NoError(t, err)
	closeOnCleanup(t, db)
	// old schema: no unique index
	type legacyUser struct {
		gorm.Model
		Username string `gorm:"uniqueIndex,not null"`
		Password string
		Role     string
		Email    string
	}
	require.NoError(t, db.Table("users").AutoMigrate(&legacyUser{}))
	for i := 0; i < 3; i++ {
		require.NoError(t, db.Table("users").Create(&legacyUser{Username: "dup", Password: "x", Role: "admin"}).Error)
	}
	require.NoError(t, renameDuplicateUsers(db))
	require.NoError(t, db.AutoMigrate(&User{}))

	var users []User
	require.NoError(t, db.Order("id").Find(&users).Error)
	require.Len(t, users, 3)
	assert.Equal(t, "dup", users[0].Username)
	assert.Equal(t, "dup_duplicate_2", users[1].Username)
	assert.Equal(t, "dup_duplicate_3", users[2].Username)
}
