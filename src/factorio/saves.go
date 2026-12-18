package factorio

import (
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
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

// Lists save files in factorio/saves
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
	return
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
