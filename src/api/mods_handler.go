package api

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/OpenFactorioServerManager/factorio-server-manager/bootstrap"
	"github.com/OpenFactorioServerManager/factorio-server-manager/factorio"
	"github.com/OpenFactorioServerManager/factorio-server-manager/lockfile"
	"github.com/OpenFactorioServerManager/factorio-server-manager/safepath"
)

// statusForError maps validation errors (bad names, bad download urls) to 400
// and everything else to the given default status.
func statusForError(err error, def int) int {
	if errors.Is(err, safepath.ErrInvalidName) || errors.Is(err, factorio.ErrInvalidDownloadURL) {
		return http.StatusBadRequest
	}
	return def
}

func CreateNewMods(w http.ResponseWriter) (modList factorio.Mods, resp interface{}, err error) {
	config := bootstrap.GetConfig()
	modList, err = factorio.NewMods(config.FactorioModsDir)
	if err != nil {
		resp = fmt.Sprintf("Error creating mods object: %s", err)
		log.Println(resp)
		w.WriteHeader(http.StatusInternalServerError)
	}
	return
}

func ReadFromRequestBody(w http.ResponseWriter, r *http.Request, data interface{}) (resp interface{}, err error) {
	//Get Data out of the request
	body, resp, err := ReadRequestBody(w, r)
	if err != nil {
		return
	}

	err = json.Unmarshal(body, data)
	if err != nil {
		resp = fmt.Sprintf("Error unmarshalling requested struct JSON: %s", err)
		log.Println(resp)
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	return
}

// Returns JSON response of all mods installed in factorio/mods
func ListInstalledModsHandler(w http.ResponseWriter, r *http.Request) {
	var err error
	var resp interface{}

	defer func() {
		WriteResponse(w, resp)
	}()

	w.Header().Set("Content-Type", "application/json;charset=UTF-8")

	modList, resp, err := CreateNewMods(w)
	if err != nil {
		return
	}

	resp = modList.ListInstalledMods().ModsResult
}

func ModToggleHandler(w http.ResponseWriter, r *http.Request) {
	var err error
	var resp interface{}

	defer func() {
		WriteResponse(w, resp)
	}()

	w.Header().Set("Content-Type", "application/json;charset=UTF-8")

	var data struct {
		Name string `json:"name"`
	}

	resp, err = ReadFromRequestBody(w, r, &data)
	if err != nil {
		return
	}

	mods, resp, err := CreateNewMods(w)
	if err != nil {
		return
	}

	err, resp = mods.ModSimpleList.ToggleMod(data.Name)
	if err != nil {
		resp = fmt.Sprintf("Error in toggling mod in simple list: %s", err)
		log.Println(resp)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
}

func ModDeleteHandler(w http.ResponseWriter, r *http.Request) {
	var err error
	var resp interface{}

	defer func() {
		WriteResponse(w, resp)
	}()

	w.Header().Set("Content-Type", "application/json;charset=UTF-8")

	var data struct {
		Name string `json:"name"`
	}

	// Get Data out of the request
	resp, err = ReadFromRequestBody(w, r, &data)
	if err != nil {
		return
	}

	modList, resp, err := CreateNewMods(w)
	if err != nil {
		return
	}

	err = modList.DeleteMod(data.Name)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		resp = fmt.Sprintf("Error in deleting mod {%s}: %s", data.Name, err)
		log.Println(resp)
		return
	}

	resp = data.Name
}

func ModDeleteAllHandler(w http.ResponseWriter, r *http.Request) {
	var err error
	var resp interface{}

	defer func() {
		WriteResponse(w, resp)
	}()

	w.Header().Set("Content-Type", "application/json;charset=UTF-8")

	//delete mods folder
	err = factorio.DeleteAllMods()
	if err != nil {
		resp = fmt.Sprintf("Error deleting all mods: %s", err)
		log.Println(resp)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}

	resp = nil
}

func ModUpdateHandler(w http.ResponseWriter, r *http.Request) {
	var err error
	var resp interface{}

	defer func() {
		WriteResponse(w, resp)
	}()

	w.Header().Set("Content-Type", "application/json;charset=UTF-8")

	//Get Data out of the request
	var modData struct {
		Name        string `json:"modName"`
		DownloadUrl string `json:"downloadUrl"`
		Filename    string `json:"fileName"`
	}

	resp, err = ReadFromRequestBody(w, r, &modData)
	if err != nil {
		return
	}

	mods, resp, err := CreateNewMods(w)
	if err != nil {
		return
	}

	err = mods.UpdateMod(modData.Name, modData.DownloadUrl, modData.Filename)
	if err != nil {
		resp = fmt.Sprintf("Error updating mod {%s}: %s", modData.Name, err)
		w.WriteHeader(statusForError(err, http.StatusInternalServerError))
		return
	}

	installedMods := mods.ListInstalledMods().ModsResult
	for _, mod := range installedMods {
		if mod.Name == modData.Name {
			resp = mod
			return
		}
	}

	resp = fmt.Sprintf(`Could not find mod %s`, modData.Name)
	log.Println(resp)
	w.WriteHeader(http.StatusNotFound)
	return
}

// ModUpdateAllHandler updates several mods sequentially and answers with one result per mod.
func ModUpdateAllHandler(w http.ResponseWriter, r *http.Request) {
	var err error
	var resp interface{}

	defer func() {
		WriteResponse(w, resp)
	}()

	w.Header().Set("Content-Type", "application/json;charset=UTF-8")

	var requests []factorio.ModUpdateRequest
	resp, err = ReadFromRequestBody(w, r, &requests)
	if err != nil {
		return
	}

	mods, resp, err := CreateNewMods(w)
	if err != nil {
		return
	}

	resp = mods.UpdateMods(requests)
}

// modUploadResult is the outcome of one uploaded file.
type modUploadResult struct {
	FileName string `json:"file_name"`
	Success  bool   `json:"success"`
	Error    string `json:"error,omitempty"`
}

// modUploadResponse is the list of installed mods plus one result per uploaded file.
type modUploadResponse struct {
	factorio.ModsResultList
	Results []modUploadResult `json:"results"`
}

// storeUploadedModFile installs one uploaded file: a mod zip, or the fixed names
// mod-settings.dat / mod-list.json, which replace the files in the mods directory.
func storeUploadedModFile(mods *factorio.Mods, fileHeader *multipart.FileHeader) (status int, err error) {
	formFile, err := fileHeader.Open()
	if err != nil {
		return http.StatusBadRequest, fmt.Errorf("error getting uploaded file: %s", err)
	}
	defer formFile.Close()

	if filepath.Ext(fileHeader.Filename) == ".zip" {
		if err = mods.UploadMod(formFile, fileHeader); err != nil {
			return statusForError(err, http.StatusInternalServerError), fmt.Errorf("error saving file to mods: %s", err)
		}
		return http.StatusOK, nil
	}
	if fileHeader.Filename == "mod-settings.dat" || fileHeader.Filename == "mod-list.json" {
		// only the two fixed names above reach this point; still go through the shared check
		modsDir, err := safepath.Join(bootstrap.GetConfig().FactorioModsDir, fileHeader.Filename)
		if err != nil {
			return http.StatusBadRequest, fmt.Errorf("invalid file name: %s", err)
		}
		file, err := os.Create(modsDir)
		if err != nil {
			return http.StatusBadRequest, fmt.Errorf("error creating %s: %s", fileHeader.Filename, err)
		}
		defer file.Close()
		if _, err = io.Copy(file, formFile); err != nil {
			return http.StatusBadRequest, fmt.Errorf("error saving %s: %s", fileHeader.Filename, err)
		}
		return http.StatusOK, nil
	}
	return http.StatusBadRequest, errors.New("The uploaded file wasn't a zip-file, a mod-settings.dat or a mod-list.json")
}

// ModUploadHandler accepts one or several files in the form field "mod_file".
// Every file gets its own entry in "results". A single failing file answers with
// its error status; with several files the request answers 200 and
// every failure is listed in "results".
func ModUploadHandler(w http.ResponseWriter, r *http.Request) {
	var err error
	var resp interface{}

	defer func() {
		WriteResponse(w, resp)
	}()

	w.Header().Set("Content-Type", "application/json;charset=UTF-8")

	// the limit applies to the whole request body, all files together
	if !limitUpload(w, r) {
		resp = tooLarge(w)
		return
	}

	if err = r.ParseMultipartForm(32 << 20); err != nil || r.MultipartForm == nil {
		if uploadTooLarge(err) {
			resp = tooLarge(w)
			return
		}
		resp = fmt.Sprintf("error getting uploaded file: %v", err)
		log.Println(resp)
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	fileHeaders := r.MultipartForm.File["mod_file"]
	if len(fileHeaders) == 0 {
		resp = "error getting uploaded file: no file in field mod_file"
		log.Println(resp)
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	mods, resp, err := CreateNewMods(w)
	if err != nil {
		return
	}

	results := make([]modUploadResult, 0, len(fileHeaders))
	firstStatus := http.StatusOK
	var firstErr error
	for _, fileHeader := range fileHeaders {
		status, err := storeUploadedModFile(&mods, fileHeader)
		result := modUploadResult{FileName: fileHeader.Filename, Success: err == nil}
		if err != nil {
			log.Println(err)
			result.Error = err.Error()
			if firstErr == nil {
				firstErr, firstStatus = err, status
			}
		}
		results = append(results, result)
	}

	failed := 0
	for _, result := range results {
		if !result.Success {
			failed++
		}
	}

	if len(results) == 1 && failed == 1 {
		resp = firstErr.Error()
		w.WriteHeader(firstStatus)
		return
	}

	// the uploads changed the mods directory: list again
	mods, resp, err = CreateNewMods(w)
	if err != nil {
		return
	}
	resp = modUploadResponse{ModsResultList: mods.ListInstalledMods(), Results: results}
}

func ModDownloadHandler(w http.ResponseWriter, r *http.Request) {
	var err error

	zipWriter := zip.NewWriter(w)
	defer zipWriter.Close()
	config := bootstrap.GetConfig()
	//iterate over folder and create everything in the zip
	err = filepath.Walk(config.FactorioModsDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if strings.HasPrefix(info.Name(), ".modpack-load-") || strings.HasPrefix(info.Name(), ".mod-list-") {
			// internal staging/temp files
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if info.IsDir() == false {
			//Lock the file, that we are want to read
			err := factorio.FileLock.RLock(path)
			if err != nil {
				log.Printf("error locking file for reading, something else has locked it")
				return err
			}
			defer factorio.FileLock.RUnlock(path)

			writer, err := zipWriter.Create(info.Name())
			if err != nil {
				log.Printf("error on creating new file inside zip: %s", err)
				return err
			}

			file, err := os.Open(path)
			if err != nil {
				log.Printf("error on opening modfile: %s", err)
				return err
			}
			defer file.Close()

			_, err = io.Copy(writer, file)
			if err != nil {
				log.Printf("error on copying file into zip: %s", err)
				return err
			}

			err = file.Close()
			if err != nil {
				log.Printf("error closing file: %s", err)
				return err
			}
		}

		return nil
	})
	if err == lockfile.ErrorAlreadyLocked {
		w.WriteHeader(http.StatusLocked)
		return
	}
	if err != nil {
		log.Printf("error on walking over the mods: %s", err)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}

	writerHeader := w.Header()
	writerHeader.Set("Content-Type", "application/zip;charset=UTF-8")
	writerHeader.Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", "all_installed_mods.zip"))
}

// LoadModsFromSaveHandler returns JSON response with the found mods
func LoadModsFromSaveHandler(w http.ResponseWriter, r *http.Request) {
	var err error
	var resp interface{}

	defer func() {
		WriteResponse(w, resp)
	}()

	w.Header().Set("Content-Type", "application/json;charset=UTF-8")

	//Get Data out of the request
	var saveFileStruct struct {
		Name string `json:"saveFile"`
	}

	resp, err = ReadFromRequestBody(w, r, &saveFileStruct)
	if err != nil {
		return
	}

	path, err := factorio.SavePath(saveFileStruct.Name)
	if err != nil {
		resp = fmt.Sprintf("invalid save name: %v", err)
		log.Println(resp)
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	f, err := factorio.OpenArchiveFile(path, "level.dat", "level-init.dat")
	if err != nil {
		resp = fmt.Sprintf("cannot open save level file: %v", err)
		log.Println(resp)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	defer f.Close()

	var header factorio.SaveHeader
	err = header.ReadFrom(f)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		resp = fmt.Sprintf("cannot read save header: %v", err)
		log.Println(resp)
		return
	}

	resp = header
}

// dlcState is the vanilla / Space Age setting stored in mod-list.json.
type dlcState struct {
	// Supported is false when the installed Factorio has no DLC (before 2.0)
	Supported bool `json:"supported"`
	SpaceAge  bool `json:"space_age"`
}

func currentDLCState(mods *factorio.Mods) dlcState {
	return dlcState{
		Supported: factorio.DLCSupported(),
		SpaceAge:  mods.ModSimpleList.SpaceAgeEnabled(),
	}
}

// ModDLCGetHandler returns whether Space Age (true) or vanilla (false) is active.
func ModDLCGetHandler(w http.ResponseWriter, r *http.Request) {
	var resp interface{}
	defer func() { WriteResponse(w, resp) }()
	w.Header().Set("Content-Type", "application/json;charset=UTF-8")

	mods, resp, err := CreateNewMods(w)
	if err != nil {
		return
	}
	resp = currentDLCState(&mods)
}

// ModDLCSetHandler switches between vanilla and Space Age.
func ModDLCSetHandler(w http.ResponseWriter, r *http.Request) {
	var resp interface{}
	defer func() { WriteResponse(w, resp) }()
	w.Header().Set("Content-Type", "application/json;charset=UTF-8")

	var data struct {
		SpaceAge bool `json:"space_age"`
	}
	resp, err := ReadFromRequestBody(w, r, &data)
	if err != nil {
		return
	}

	mods, resp, err := CreateNewMods(w)
	if err != nil {
		return
	}

	if !factorio.DLCSupported() {
		resp = "the installed Factorio version has no Space Age DLC"
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	if err = mods.ModSimpleList.SetSpaceAge(data.SpaceAge); err != nil {
		resp = fmt.Sprintf("Error saving mod-list.json: %s", err)
		log.Println(resp)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	resp = currentDLCState(&mods)
}
