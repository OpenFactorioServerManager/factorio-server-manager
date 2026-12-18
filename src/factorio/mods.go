package factorio

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"io/ioutil"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/OpenFactorioServerManager/factorio-server-manager/bootstrap"
)

type LoginErrorResponse struct {
	Message string `json:"message"`
	Status  int    `json:"status"`
}
type LoginSuccessResponse struct {
	UserKey []string `json:""`
}

// emptyDir removes everything inside dir but keeps dir itself. The directory can
// be a mount point (e.g. a Docker volume) that cannot be removed or recreated.
func emptyDir(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var firstErr error
	for _, entry := range entries {
		if err := os.RemoveAll(filepath.Join(dir, entry.Name())); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func DeleteAllMods() error {
	config := bootstrap.GetConfig()
	if _, err := os.Stat(config.FactorioModsDir); err != nil {
		log.Printf("error getting stats of FactorioModsDir: %s", err)
		return err
	}

	// remember the state of the built-in mods (vanilla / Space Age)
	modListMu.Lock()
	var keep []ModSimple
	if old, err := ioutil.ReadFile(filepath.Join(config.FactorioModsDir, "mod-list.json")); err == nil {
		var oldList ModSimpleList
		if json.Unmarshal(old, &oldList) == nil {
			for _, mod := range oldList.Mods {
				if IsBuiltinMod(mod.Name) {
					keep = append(keep, mod)
				}
			}
		}
	}
	modListMu.Unlock()

	if err := emptyDir(config.FactorioModsDir); err != nil {
		log.Printf("emptying FactorioModsDir failed: %s", err)
		return err
	}

	if len(keep) > 0 {
		list := ModSimpleList{Destination: config.FactorioModsDir, Mods: keep}
		list.ensureBuiltinMods()
		modListMu.Lock()
		defer modListMu.Unlock()
		return list.saveModInfoJson()
	}

	return nil
}

func ModStartUp() {
	config := bootstrap.GetConfig()
	//get main-folder info
	factorioDirInfo, err := os.Stat(config.FactorioDir)
	if err != nil {
		log.Printf("error getting stats from FactorioDir %s with error %s", config.FactorioDir, err)
		return
	}
	factorioDirPerm := factorioDirInfo.Mode().Perm()

	//create mods dir
	if _, err = os.Stat(config.FactorioModsDir); os.IsNotExist(err) {
		log.Println("no mods dir found ... creating one ...")
		os.Mkdir(config.FactorioModsDir, factorioDirPerm)
	}

	//crate mod_pack dir
	if _, err = os.Stat(config.FactorioModPackDir); os.IsNotExist(err) {
		log.Println("no ModPackDir found ... creating one ...")
		_ = os.Mkdir(config.FactorioModPackDir, factorioDirPerm)
	}

	oldModpackDir := filepath.Join(config.FactorioDir, "modpacks")
	if _, err := os.Stat(filepath.Join(oldModpackDir)); !os.IsNotExist(err) {
		log.Printf("found old modpack files, rebuild into new system...")

		err = filepath.Walk(oldModpackDir, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if info.IsDir() {
				return nil
			}
			if filepath.Ext(info.Name()) != ".zip" {
				log.Printf("file is not a zip or a directory -> skip")
				return nil
			}

			filename := info.Name()
			n := strings.LastIndexByte(info.Name(), '.')
			modPackName := filename[:n]

			log.Printf("loading modPack %s into new system ...", modPackName)

			modPackDir := filepath.Join(config.FactorioModPackDir, modPackName)

			if _, err := os.Stat(modPackDir); !os.IsNotExist(err) {
				log.Printf("modPack already exists")
				return errors.New("modPack already exists")
			}

			err = os.Mkdir(modPackDir, factorioDirPerm)
			if err != nil {
				log.Printf("error creating newModPackDir: %s", err)
				return err
			}

			//create mod-info.json
			modSimpleList := ModSimpleList{
				Destination: modPackDir,
				Mods:        defaultBuiltinMods(),
			}
			newJson, _ := json.Marshal(modSimpleList)

			err = ioutil.WriteFile(filepath.Join(modSimpleList.Destination, "mod-list.json"), newJson, 0664)
			if err != nil {
				log.Printf("error when writing new mod-list: %s", err)
				return err
			}

			modPackFile, err := zip.OpenReader(path)
			if err != nil {
				return err
			}
			defer modPackFile.Close()

			mods, err := NewMods(modPackDir)
			if err != nil {
				log.Printf("error reading mods: %s", err)
				return err
			}

			for _, modFile := range modPackFile.File {
				if modFile.FileInfo().IsDir() || filepath.Ext(modFile.Name) != ".zip" {
					log.Printf("skipping non-mod entry %q in old modpack", modFile.Name)
					continue
				}
				modFileRc, err := modFile.Open()
				if err != nil {
					log.Printf("error opening mod_file: %s", err)
					return err
				}
				defer modFileRc.Close()

				modFileBuffer, err := ioutil.ReadAll(modFileRc)
				if err != nil {
					log.Printf("error reading mod_file_rc: %s", err)
					return err
				}

				err = modFileRc.Close()
				if err != nil {
					log.Printf("error closing mod_file_rc: %s", err)
					return err
				}

				modFileByteReader := bytes.NewReader(modFileBuffer)
				modFileZipReader, err := zip.NewReader(modFileByteReader, int64(len(modFileBuffer)))
				if err != nil {
					log.Printf("error creating Reader on byte_array: %s", err)
					return err
				}

				var modInfo ModInfo
				err = modInfo.getModInfo(modFileZipReader)
				if err != nil {
					log.Printf("error loading the ModInfo: %s", err)
					return err
				}

				err = mods.createMod(modInfo.Name, modFile.Name, bytes.NewReader(modFileBuffer))
				if err != nil {
					log.Printf("error on creating mod: %s", err)
					return err
				}
			}

			log.Printf("loading modPack %s successful", modPackName)

			return nil
		})

		if err != nil {
			log.Printf("error on loading old modpacks into the new system: %s\n please check if empty modPacks are creating and delete them", err)
		} else {
			log.Printf("all modPacks are loaded into the new system successfully")
			log.Printf("deleting old modPackDir")
			os.RemoveAll(oldModpackDir)
		}
	}
}
