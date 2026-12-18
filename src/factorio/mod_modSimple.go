package factorio

import (
	"encoding/json"
	"errors"
	"io/ioutil"
	"log"
	"os"
	"path/filepath"
	"sync"
)

// modListMu serializes read-modify-write cycles on mod-list.json. Every request
// builds its own ModSimpleList, so without it concurrent installs/updates overwrite
// each other's entries.
var modListMu sync.Mutex

// renameFile is os.Rename; a variable so tests can simulate a failing rename.
var renameFile = os.Rename

// dlcModNames are the Factorio 2.0 DLC mods that ship with the game.
var dlcModNames = []string{"space-age", "quality", "elevated-rails"}

// IsBuiltinMod reports whether name ships with Factorio itself and is therefore
// never downloaded from the mod portal.
func IsBuiltinMod(name string) bool {
	if name == "base" || name == "core" {
		return true
	}
	for _, dlc := range dlcModNames {
		if name == dlc {
			return true
		}
	}
	return false
}

// DLCSupported is true when the installed base version is known to be 2.0 or newer.
func DLCSupported() bool {
	var v Version
	if err := v.UnmarshalText([]byte(GetFactorioServer().BaseModVersion)); err != nil || v == NilVersion {
		// version not known (yet): do not write DLC entries, NewMods adds them later
		return false
	}
	return !v.Less(Version{2, 0, 0, 0})
}

// defaultBuiltinMods is what mod-list.json contains for a fresh install.
func defaultBuiltinMods() []ModSimple {
	mods := []ModSimple{{Name: "base", Enabled: true}}
	if DLCSupported() {
		for _, name := range dlcModNames {
			mods = append(mods, ModSimple{Name: name, Enabled: true})
		}
	}
	return mods
}

type ModSimple struct {
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
}

type ModSimpleList struct {
	Mods        []ModSimple `json:"mods"`
	Destination string      `json:"-"`
}

func newModSimpleList(destination string) (ModSimpleList, error) {
	var err error

	modSimpleList := ModSimpleList{
		Destination: destination,
	}

	modListMu.Lock()
	err = modSimpleList.listInstalledMods()
	modListMu.Unlock()
	if err != nil {
		log.Printf("ModSimpleList ... error list installed mods: %s", err)
		return modSimpleList, err
	}

	return modSimpleList, nil
}

// listInstalledMods must be called with modListMu held.
func (modSimpleList *ModSimpleList) listInstalledMods() error {
	var err error

	file, err := ioutil.ReadFile(modSimpleList.Destination + "/mod-list.json")
	if os.IsNotExist(err) {
		log.Println("no mod-list.json found ... create new one ...")

		//mod-list.json does not exist, create one
		modSimpleList.Mods = append(modSimpleList.Mods, defaultBuiltinMods()...)
		err = modSimpleList.saveModInfoJson()
		if err != nil {
			log.Printf("error saving mod-list.json: %s", err)
			return err
		}

		return nil
	}
	if err != nil {
		log.Printf("ModSimpleList ... error read or write the mod-info.json: %s", err)
		return err
	}

	err = json.Unmarshal(file, modSimpleList)
	if err != nil {
		log.Printf("ModSimpleList ... error while decode mod-info.json: %s", err)
		return err
	}

	// Factorio 2.0 lists the DLC mods explicitly; a list without them makes the
	// server complain that the active mods do not match, so add what is missing.
	if modSimpleList.ensureBuiltinMods() {
		if err = modSimpleList.saveModInfoJson(); err != nil {
			log.Printf("error saving mod-list.json: %s", err)
			return err
		}
	}

	return nil
}

func (modSimpleList *ModSimpleList) saveModInfoJson() error {
	var err error

	//build json of current state
	newJson, _ := json.MarshalIndent(modSimpleList, "", "    ")

	// write to a temp file and rename, so a crash never leaves a truncated mod-list.json
	target := filepath.Join(modSimpleList.Destination, "mod-list.json")
	tmp, err := ioutil.TempFile(modSimpleList.Destination, ".mod-list-*.tmp")
	if err != nil {
		log.Printf("error when writing new mod-list: %s", err)
		return err
	}
	tmpName := tmp.Name()
	_, err = tmp.Write(newJson)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmpName, 0664)
	}
	if err == nil {
		err = renameFile(tmpName, target)
		if err != nil {
			// e.g. mod-list.json is a bind-mounted file or symlink: write it in place
			err = ioutil.WriteFile(target, newJson, 0664)
		}
	}
	os.Remove(tmpName) // no-op after a successful rename
	if err != nil {
		os.Remove(tmpName)
		log.Printf("error when writing new mod-list: %s", err)
		return err
	}

	return nil
}

// ensureBuiltinMods adds the built-in mods that are missing in the list (enabled)
// and returns whether anything changed.
func (modSimpleList *ModSimpleList) ensureBuiltinMods() bool {
	changed := false
	for _, builtin := range defaultBuiltinMods() {
		if !modSimpleList.CheckModExists(builtin.Name) {
			modSimpleList.Mods = append(modSimpleList.Mods, builtin)
			changed = true
		}
	}
	return changed
}

// SpaceAgeEnabled reports whether the Space Age DLC mods are enabled.
func (modSimpleList *ModSimpleList) SpaceAgeEnabled() bool {
	for _, mod := range modSimpleList.Mods {
		if mod.Name == "space-age" {
			return mod.Enabled
		}
	}
	return false
}

// SetSpaceAge enables or disables the Space Age DLC (space-age, quality and
// elevated-rails) and persists it in mod-list.json. Disabled means vanilla.
func (modSimpleList *ModSimpleList) SetSpaceAge(enabled bool) error {
	if !DLCSupported() {
		return errors.New("the installed Factorio version has no Space Age DLC")
	}
	modListMu.Lock()
	defer modListMu.Unlock()
	if err := modSimpleList.refresh(); err != nil {
		return err
	}
	for _, name := range dlcModNames {
		modSimpleList.setBuiltin(name, enabled)
	}
	return modSimpleList.saveModInfoJson()
}

func (modSimpleList *ModSimpleList) setBuiltin(name string, enabled bool) {
	for i := range modSimpleList.Mods {
		if modSimpleList.Mods[i].Name == name {
			modSimpleList.Mods[i].Enabled = enabled
			return
		}
	}
	modSimpleList.Mods = append(modSimpleList.Mods, ModSimple{Name: name, Enabled: enabled})
}

// SetDLCFromModNames enables exactly the DLC mods contained in names (the mod
// list of a save) and disables the others. Does nothing for versions without DLC.
func (modSimpleList *ModSimpleList) SetDLCFromModNames(names []string) error {
	if !DLCSupported() {
		return nil
	}
	modListMu.Lock()
	defer modListMu.Unlock()
	if err := modSimpleList.refresh(); err != nil {
		return err
	}
	for _, dlc := range dlcModNames {
		enabled := false
		for _, name := range names {
			if name == dlc {
				enabled = true
			}
		}
		modSimpleList.setBuiltin(dlc, enabled)
	}
	return modSimpleList.saveModInfoJson()
}

// refresh re-reads mod-list.json so the change below is applied to what is on disk
// right now and not to a stale copy. Must be called with modListMu held.
func (modSimpleList *ModSimpleList) refresh() error {
	if _, err := os.Stat(filepath.Join(modSimpleList.Destination, "mod-list.json")); err != nil {
		// missing file: keep the in-memory list
		return nil
	}
	modSimpleList.Mods = nil
	return modSimpleList.listInstalledMods()
}

func (modSimpleList *ModSimpleList) deleteMod(modName string) error {
	var err error

	modListMu.Lock()
	defer modListMu.Unlock()
	if err = modSimpleList.refresh(); err != nil {
		return err
	}

	for index, mod := range modSimpleList.Mods {
		if mod.Name == modName {
			slice1 := modSimpleList.Mods[:index]
			slice2 := modSimpleList.Mods[index+1:]
			var newModList []ModSimple
			newModList = append(newModList, slice1...)
			newModList = append(newModList, slice2...)
			modSimpleList.Mods = newModList
			break
		}
	}

	err = modSimpleList.saveModInfoJson()
	if err != nil {
		log.Printf("error when saving new mod_list: %s", err)
		return err
	}

	return nil
}

func (modSimpleList *ModSimpleList) CheckModExists(modName string) bool {
	for _, singleMod := range modSimpleList.Mods {
		if singleMod.Name == modName {
			return true
		}
	}

	return false
}

func (modSimpleList *ModSimpleList) createMod(modName string) error {
	var err error

	modListMu.Lock()
	defer modListMu.Unlock()
	if err = modSimpleList.refresh(); err != nil {
		return err
	}
	for i := range modSimpleList.Mods {
		if modSimpleList.Mods[i].Name == modName {
			// added by a concurrent request; keep the user's enabled state
			return nil
		}
	}

	newModSimple := ModSimple{
		Name:    modName,
		Enabled: true,
	}

	modSimpleList.Mods = append(modSimpleList.Mods, newModSimple)

	err = modSimpleList.saveModInfoJson()
	if err != nil {
		log.Printf("error when saving new Info.json: %s", err)
		return err
	}

	//reloading not necessary, just changed it live xD

	return nil
}

func (modSimpleList *ModSimpleList) ToggleMod(modName string) (error, bool) {
	var err error
	var newEnabled bool

	modListMu.Lock()
	defer modListMu.Unlock()
	if err = modSimpleList.refresh(); err != nil {
		return err, newEnabled
	}

	var found bool
	for index, mod := range modSimpleList.Mods {
		if mod.Name == modName {
			newEnabled = !modSimpleList.Mods[index].Enabled
			modSimpleList.Mods[index].Enabled = newEnabled
			found = true
			break
		}
	}

	if !found {
		return errors.New("mod is not installed"), newEnabled
	}

	err = modSimpleList.saveModInfoJson()
	if err != nil {
		log.Printf("error on savin new ModSimpleList: %s", err)
		return err, newEnabled
	}

	//i changed it already don't need to reload it

	return nil, newEnabled
}
