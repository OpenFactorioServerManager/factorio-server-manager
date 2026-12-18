package factorio

import (
	"errors"
	"io"
	"io/ioutil"
	"log"
	"os"
	"path/filepath"

	"github.com/OpenFactorioServerManager/factorio-server-manager/bootstrap"
	"github.com/OpenFactorioServerManager/factorio-server-manager/safepath"
)

type ModPackMap map[string]*ModPack
type ModPack struct {
	Mods Mods
}

type ModPackResult struct {
	Name string         `json:"name"`
	Mods ModsResultList `json:"mods"`
}

func NewModPackMap() (ModPackMap, error) {
	var err error
	modPackMap := make(ModPackMap)

	err = modPackMap.reload()
	if err != nil {
		log.Printf("error on loading the modpacks: %s", err)
		return modPackMap, err
	}

	return modPackMap, nil
}

func newModPack(modPackFolder string) (*ModPack, error) {
	var err error
	var modPack ModPack

	modPack.Mods, err = NewMods(modPackFolder)
	if err != nil {
		log.Printf("error on loading mods in mod_pack_dir: %s", err)
		return &modPack, err
	}

	return &modPack, err
}

func (modPackMap *ModPackMap) reload() error {
	var err error
	newModPackMap := make(ModPackMap)
	config := bootstrap.GetConfig()

	err = filepath.Walk(config.FactorioModPackDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if path == config.FactorioModPackDir || !info.IsDir() {
			return nil
		}

		modPackName := filepath.Base(path)

		newModPackMap[modPackName], err = newModPack(path)
		if err != nil {
			log.Printf("error on creating newModPack: %s", err)
			return err
		}

		return nil
	})
	if err != nil {
		log.Printf("error on walking over the ModDir: %s", err)
		return err
	}

	*modPackMap = newModPackMap

	return nil
}

func (modPackMap *ModPackMap) ListInstalledModPacks() []ModPackResult {
	list := make([]ModPackResult, 0)

	for modPackName, modPack := range *modPackMap {
		var modPackResult ModPackResult
		modPackResult.Name = modPackName
		modPackResult.Mods = modPack.Mods.ListInstalledMods()

		list = append(list, modPackResult)
	}

	return list
}

func (modPackMap *ModPackMap) CreateModPack(modPackName string) error {
	var err error
	config := bootstrap.GetConfig()
	modPackFolder, err := safepath.Join(config.FactorioModPackDir, modPackName)
	if err != nil {
		log.Printf("rejected modpack name %q: %s", modPackName, err)
		return err
	}

	if modPackMap.CheckModPackExists(modPackName) == true {
		log.Printf("ModPack %s already existis", modPackName)
		return errors.New("ModPack " + modPackName + " already exists, please choose a different name")
	}

	sourceFileInfo, err := os.Stat(config.FactorioModsDir)
	if err != nil {
		log.Printf("error when reading factorioModsDir. %s", err)
		return err
	}

	//Create the modPack-folder
	err = os.MkdirAll(modPackFolder, sourceFileInfo.Mode())
	if err != nil {
		log.Printf("error on creating the new ModPack directory: %s", err)
		return err
	}

	files, err := ioutil.ReadDir(config.FactorioModsDir)
	if err != nil {
		log.Printf("error on reading the factorio mods dir: %s", err)
		return err
	}

	for _, file := range files {
		if file.IsDir() == false {
			sourceFilepath := filepath.Join(config.FactorioModsDir, file.Name())
			destinationFilepath := filepath.Join(modPackFolder, file.Name())

			sourceFile, err := os.Open(sourceFilepath)
			if err != nil {
				log.Printf("error on opening sourceFilepath: %s", err)
				return err
			}
			defer sourceFile.Close()

			destinationFile, err := os.Create(destinationFilepath)
			if err != nil {
				log.Printf("error on creating destinationFilepath: %s", err)
				return err
			}
			defer destinationFile.Close()

			_, err = io.Copy(destinationFile, sourceFile)
			if err != nil {
				log.Printf("error on copying data from source to destination: %s", err)
				return err
			}

			sourceFile.Close()
			destinationFile.Close()
		}
	}

	//reload the ModPackList
	err = modPackMap.reload()
	if err != nil {
		log.Printf("error reloading ModPack: %s", err)
		return err
	}

	return nil
}

func (modPackMap *ModPackMap) CreateEmptyModPack(packName string) error {
	var err error
	config := bootstrap.GetConfig()
	modPackFolder, err := safepath.Join(config.FactorioModPackDir, packName)
	if err != nil {
		log.Printf("rejected modpack name %q: %s", packName, err)
		return err
	}

	if modPackMap.CheckModPackExists(packName) == true {
		log.Printf("ModPack %s already existis", packName)
		return errors.New("ModPack " + packName + " already exists, please choose a different name")
	}

	// Create the modPack-folder
	err = os.MkdirAll(modPackFolder, 0777)
	if err != nil {
		log.Printf("error creating the new ModPack directory: %s", err)
		return err
	}

	err = modPackMap.reload()
	if err != nil {
		log.Printf("error reloading ModPack: %s", err)
		return err
	}
	return nil
}

func (modPackMap *ModPackMap) CheckModPackExists(modPackName string) bool {
	for modPackId := range *modPackMap {
		if modPackId == modPackName {
			return true
		}
	}

	return false
}

func (modPackMap *ModPackMap) DeleteModPack(modPackName string) error {
	var err error
	config := bootstrap.GetConfig()
	// RemoveAll on an unchecked name could delete arbitrary directories
	modPackDir, err := safepath.Join(config.FactorioModPackDir, modPackName)
	if err != nil {
		log.Printf("rejected modpack name %q: %s", modPackName, err)
		return err
	}

	err = os.RemoveAll(modPackDir)
	if err != nil {
		log.Printf("error on removing the ModPack: %s", err)
		return err
	}

	err = modPackMap.reload()
	if err != nil {
		log.Printf("error on reloading the ModPackList: %s", err)
		return err
	}

	return nil
}

func (modPack *ModPack) LoadModPack() error {
	config := bootstrap.GetConfig()
	modsDir := config.FactorioModsDir

	if _, err := os.Stat(modsDir); err != nil {
		log.Printf("error on trying to read the mods folder: %s", err)
		return err
	}

	// Stage the new mods inside the mods dir (same filesystem, so the final move is a
	// rename). The mods dir itself is never removed, it may be a mount point, and the
	// old mods are only touched after every new file was copied successfully.
	stage, err := os.MkdirTemp(modsDir, ".modpack-load-")
	if err != nil {
		log.Printf("error on creating staging dir: %s", err)
		return err
	}
	defer os.RemoveAll(stage)

	var staged []string
	seen := map[string]bool{}
	err = filepath.Walk(modPack.Mods.ModInfoList.Destination, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		if err := copyFile(path, filepath.Join(stage, info.Name())); err != nil {
			return err
		}
		if !seen[info.Name()] {
			seen[info.Name()] = true
			staged = append(staged, info.Name())
		}
		return nil
	})
	if err != nil {
		log.Printf("error on copying the mod pack, existing mods are untouched: %s", err)
		return err
	}

	// everything is staged: replace the old content
	entries, err := os.ReadDir(modsDir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if filepath.Join(modsDir, entry.Name()) == stage {
			continue
		}
		if err := os.RemoveAll(filepath.Join(modsDir, entry.Name())); err != nil {
			log.Printf("error on removing old mod %s: %s", entry.Name(), err)
			return err
		}
	}
	for _, name := range staged {
		if err := os.Rename(filepath.Join(stage, name), filepath.Join(modsDir, name)); err != nil {
			log.Printf("error on moving %s into the mods dir: %s", name, err)
			return err
		}
	}

	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		log.Printf("error on opening modFile: %s", err)
		return err
	}
	defer in.Close()

	out, err := os.Create(dst)
	if err != nil {
		log.Printf("error on creating mod file: %s", err)
		return err
	}
	if _, err = io.Copy(out, in); err != nil {
		out.Close()
		log.Printf("error on copying data to the new file: %s", err)
		return err
	}
	return out.Close()
}
