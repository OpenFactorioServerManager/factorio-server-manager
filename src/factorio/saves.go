package factorio

import (
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/OpenFactorioServerManager/factorio-server-manager/bootstrap"
	"github.com/OpenFactorioServerManager/factorio-server-manager/safepath"
)

type Save struct {
	Name    string    `json:"name"`
	LastMod time.Time `json:"last_mod"`
	Size    int64     `json:"size"`
}

func (s *Save) String() string {
	return s.Name
}

// Lists save files in factorio/saves, newest (last modified) first
func ListSaves() (saves []Save, err error) {
	config := bootstrap.GetConfig()
	saves = []Save{}
	err = filepath.Walk(config.FactorioSavesDir, func(path string, info os.FileInfo, err error) error {
		if info == nil || (info.IsDir() && info.Name() == "saves") {
			return nil
		}
		saves = append(saves, Save{
			info.Name(),
			info.ModTime(),
			info.Size(),
		})
		return nil
	})
	// newest first; equal times fall back to the name so the order is stable
	sort.SliceStable(saves, func(i, j int) bool {
		if !saves[i].LastMod.Equal(saves[j].LastMod) {
			return saves[i].LastMod.After(saves[j].LastMod)
		}
		return saves[i].Name < saves[j].Name
	})
	return
}

// ErrSaveExists is returned by CopySave when the target name is already taken.
var ErrSaveExists = errors.New("a save with that name already exists")

// ErrSaveNotFound is returned by CopySave when the source does not exist.
var ErrSaveNotFound = errors.New("save not found")

// CopySave copies the save called source to a new save called target inside the
// saves directory. ".zip" is appended to target when it has no extension.
// Both names have to be a single safe path element; an existing save is never
// overwritten. The name of the new save is returned.
func CopySave(source, target string) (string, error) {
	if strings.TrimSpace(target) == "" {
		return "", fmt.Errorf("%w: name is empty", safepath.ErrInvalidName)
	}
	// validate the name as given, so ".." can not become a valid "...zip"
	if err := safepath.ValidateName(target); err != nil {
		return "", err
	}
	if !strings.EqualFold(filepath.Ext(target), ".zip") {
		target += ".zip"
	}
	srcPath, err := SavePath(source)
	if err != nil {
		return "", err
	}
	dstPath, err := SavePath(target)
	if err != nil {
		return "", err
	}

	in, err := os.Open(srcPath)
	if err != nil {
		if os.IsNotExist(err) {
			return "", ErrSaveNotFound
		}
		return "", err
	}
	defer in.Close()
	if info, err := in.Stat(); err != nil {
		return "", err
	} else if info.IsDir() {
		return "", ErrSaveNotFound
	}

	// write to a temp file first, so a half written copy is never listed or loaded;
	// os.Link fails when the target exists, so an existing save is never overwritten
	tmp, err := os.CreateTemp(filepath.Dir(dstPath), ".copy-*.tmp")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	if _, err = io.Copy(tmp, in); err != nil {
		tmp.Close()
		return "", err
	}
	if err = tmp.Close(); err != nil {
		return "", err
	}
	if err = os.Chmod(tmp.Name(), 0644); err != nil {
		return "", err
	}
	if err = os.Link(tmp.Name(), dstPath); err != nil {
		if os.IsExist(err) {
			return "", ErrSaveExists
		}
		return "", err
	}
	return target, nil
}

func FindSave(name string) (*Save, error) {
	saves, err := ListSaves()
	if err != nil {
		return nil, fmt.Errorf("error listing saves: %v", err)
	}

	for _, save := range saves {
		if save.Name == name {
			return &save, nil
		}
	}

	return nil, errors.New("save not found")
}

func (s *Save) Remove() error {
	if s.Name == "" {
		return errors.New("save name cannot be blank")
	}
	config := bootstrap.GetConfig()
	path, err := safepath.Join(config.FactorioSavesDir, s.Name)
	if err != nil {
		return err
	}
	return os.Remove(path)
}

// SavePath returns the path of the save with the given name inside the saves
// directory. The name has to be a single, safe path element.
func SavePath(name string) (string, error) {
	config := bootstrap.GetConfig()
	return safepath.Join(config.FactorioSavesDir, name)
}

// Create savefiles for Factorio
func CreateSave(filePath string) (string, error) {
	err := os.MkdirAll(filepath.Dir(filePath), 0755)
	if err != nil {
		log.Printf("Error in creating Factorio save: %s", err)
		return "", err
	}

	args := []string{"--create", filePath}
	config := bootstrap.GetConfig()
	cmdOutput, err := exec.Command(config.FactorioBinary, args...).Output()
	if err != nil {
		log.Printf("Error in creating Factorio save: %s", err)
		log.Println(string(cmdOutput))
		return "", err
	}

	result := string(cmdOutput)

	return result, nil
}

func GetLatestSave() (save Save, err error) {
	config := bootstrap.GetConfig()

	err = filepath.Walk(config.FactorioSavesDir, func(path string, info os.FileInfo, err error) error {
		if info == nil || (info.IsDir() && info.Name() == "saves") {
			return nil
		}

		if save.LastMod.Before(info.ModTime()) {
			save = Save{
				Name:    info.Name(),
				LastMod: info.ModTime(),
				Size:    info.Size(),
			}
		}
		return nil
	})

	return
}
