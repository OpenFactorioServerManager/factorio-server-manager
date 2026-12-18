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

func TestUsernameHasUniqueIndex(t *testing.T) {
	a := newTestAuth(t)
	assert.True(t, a.db.Migrator().HasIndex(&User{}, "Username"),
		"the username column must have a (unique) index; the old `uniqueIndex,not null` tag created none")
	// raw insert bypasses addUser's error mapping: the DB itself must refuse
	require.NoError(t, a.db.Create(&User{Username: "x", Password: "p", Role: "admin"}).Error)
	assert.Error(t, a.db.Create(&User{Username: "x", Password: "p", Role: "admin"}).Error)
}

func TestRenameDuplicateUsersPurgesSoftDeletedAndKeepsOthers(t *testing.T) {
	a := newTestAuth(t)
	// can't use addUser for duplicates (index exists): drop it to simulate the legacy schema
	require.NoError(t, a.db.Migrator().DropIndex(&User{}, "Username"))
	for _, n := range []string{"keep", "dup", "dup", "other"} {
		require.NoError(t, a.db.Create(&User{Username: n, Password: "p", Role: "admin"}).Error)
	}
	// soft-deleted user (old removal behaviour) that also shares a name
	gone := User{Username: "dup", Password: "p", Role: "admin"}
	require.NoError(t, a.db.Create(&gone).Error)
	require.NoError(t, a.db.Delete(&gone).Error)

	require.NoError(t, renameDuplicateUsers(a.db))

	var all []User
	require.NoError(t, a.db.Unscoped().Order("id").Find(&all).Error)
	var names []string
	for _, u := range all {
		assert.False(t, u.DeletedAt.Valid, "soft-deleted rows must be purged")
		names = append(names, u.Username)
	}
	// oldest keeps the name, the later duplicate is renamed (ids 1..4), nobody is lost
	assert.Equal(t, []string{"keep", "dup", "dup_duplicate_3", "other"}, names)

	// idempotent: second run changes nothing
	require.NoError(t, renameDuplicateUsers(a.db))
	var again []User
	require.NoError(t, a.db.Order("id").Find(&again).Error)
	require.Len(t, again, 4)
	assert.Equal(t, "dup_duplicate_3", again[2].Username)
	// and the unique index can now be created
	require.NoError(t, a.db.AutoMigrate(&User{}))
}

func TestRenameDuplicateUsersWithoutTable(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(t.TempDir()+"/users.db"), nil)
	require.NoError(t, err)
	closeOnCleanup(t, db)
	assert.NoError(t, renameDuplicateUsers(db), "fresh install has no users table yet")
}

func TestDeleteUserIsHardDelete(t *testing.T) {
	a := newTestAuth(t)
	require.NoError(t, a.addUser(User{Username: "a1", Password: "p", Role: "admin"}))
	require.NoError(t, a.addUser(User{Username: "a2", Password: "p", Role: "admin"}))
	require.NoError(t, a.deleteUser("a1"))
	var n int64
	require.NoError(t, a.db.Unscoped().Model(&User{}).Where("username = ?", "a1").Count(&n).Error)
	assert.Zero(t, n, "row must be gone, not just soft-deleted")
	assert.NoError(t, a.addUser(User{Username: "a1", Password: "p", Role: "admin"}))
}
