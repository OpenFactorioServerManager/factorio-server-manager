package factorio

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/ioutil"
	"log"
	"mime/multipart"
	"net/http"
	neturl "net/url"

	"github.com/OpenFactorioServerManager/factorio-server-manager/lockfile"
	"github.com/OpenFactorioServerManager/factorio-server-manager/safepath"
)

type Mods struct {
	ModSimpleList ModSimpleList `json:"mod_simple_list"`
	ModInfoList   ModInfoList   `json:"mod_info_list"`
}
type ModsResult struct {
	ModInfo
	Enabled bool `json:"enabled"`
}
type ModsResultList struct {
	ModsResult []ModsResult `json:"mods"`
}

var FileLock lockfile.FileLock = lockfile.NewLock()

func NewMods(destination string) (Mods, error) {
	var err error
	var mods Mods

	mods.ModSimpleList, err = newModSimpleList(destination)
	if err != nil {
		log.Printf("error on creating newModSimpleList: %s", err)
		return mods, err
	}

	mods.ModInfoList, err = newModInfoList(destination)
	if err != nil {
		log.Printf("error on creating newModInfoList: %s", err)
		return mods, err
	}

	return mods, nil
}

func (mods *Mods) ListInstalledMods() ModsResultList {
	result := ModsResultList{make([]ModsResult, 0)}

	for _, modInfo := range mods.ModInfoList.Mods {
		var modsResult ModsResult
		modsResult.Name = modInfo.Name
		modsResult.FileName = modInfo.FileName
		modsResult.Author = modInfo.Author
		modsResult.Title = modInfo.Title
		modsResult.Version = modInfo.Version
		modsResult.FactorioVersion = modInfo.FactorioVersion
		modsResult.Compatibility = modInfo.Compatibility

		for _, simpleMod := range mods.ModSimpleList.Mods {
			if simpleMod.Name == modsResult.Name {
				modsResult.Enabled = simpleMod.Enabled
				break
			}
		}

		result.ModsResult = append(result.ModsResult, modsResult)
	}

	return result
}

func (mods *Mods) DeleteMod(modName string) error {
	var err error

	err = mods.ModInfoList.deleteMod(modName)
	if err != nil {
		log.Printf("error when deleting mod in ModInfoList: %s", err)
		return err
	}

	err = mods.ModSimpleList.deleteMod(modName)
	if err != nil {
		log.Printf("error when deleting mod in ModSimpleList: %s", err)
		return err
	}

	return nil
}

func (mods *Mods) createMod(modName string, fileName string, fileRc io.Reader) error {
	var err error

	// validate before anything is deleted or written
	if _, err = safepath.JoinFile(mods.ModInfoList.Destination, fileName, ".zip"); err != nil {
		log.Printf("rejected mod file name %q: %s", fileName, err)
		return err
	}

	//check if mod already exists and delete it
	if mods.ModSimpleList.CheckModExists(modName) {
		err = mods.ModInfoList.deleteMod(modName)
		if err != nil {
			log.Printf("error when deleting mod: %s", err)
			return err
		}
	}

	//create new mod
	err = mods.ModInfoList.createMod(modName, fileName, fileRc)
	if err != nil {
		log.Printf("error on creating mod-file: %s", err)

		// removing mod completely
		err2 := mods.ModSimpleList.deleteMod(modName)
		if err2 != nil {
			log.Printf("error deleting mod from modSimpleList: %s", err2)
		}

		return err
	}

	// also add to ModSimpleList if not there yet
	if !mods.ModSimpleList.CheckModExists(modName) {
		err = mods.ModSimpleList.createMod(modName)
		if err != nil {
			log.Printf("error creating mod in modSimpleList: %s", err)
			return err
		}
	}

	return nil
}

func (mods *Mods) DownloadMod(url string, filename string, modId string) error {
	var err error

	// validate everything user controlled before touching credentials or the network
	if err = safepath.ValidateFileName(filename, ".zip"); err != nil {
		log.Printf("rejected mod file name %q: %s", filename, err)
		return err
	}
	if _, err = ValidateModDownloadURL(url); err != nil {
		log.Printf("rejected mod download url: %s", err)
		return err
	}

	var credentials Credentials
	status, err := credentials.Load()
	if err != nil {
		log.Printf("error loading credentials: %s", err)
		return err
	}
	if status == false {
		log.Printf("error: credentials are invalid")
		return errors.New("error: credentials are invalid")
	}

	// never concatenate: the url is parsed, pinned to the mod portal host over https
	// and the credentials are only sent there
	completeUrl, err := BuildModDownloadURL(url, credentials.Username, credentials.Userkey)
	if err != nil {
		log.Printf("rejected mod download url: %s", err)
		return err
	}

	request, err := http.NewRequest(http.MethodGet, completeUrl, nil)
	if err != nil {
		return err
	}
	response, err := modPortalClient.Do(request)
	if err != nil {
		// the url contains the token, do not log or return it
		var urlErr *neturl.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		log.Printf("error on downloading mod: %s", err)
		return err
	}

	log.Printf("download complete\n StatusCode: %d\n Status: %s", response.StatusCode, response.Status)

	defer response.Body.Close()

	if response.StatusCode != 200 {
		log.Printf("StatusCode: %d", response.StatusCode)

		return errors.New("Statuscode not 200: " + fmt.Sprint(response.StatusCode))
	}

	err = mods.createMod(modId, filename, &limitedReader{R: response.Body, N: maxModDownloadSize})
	if err != nil {
		log.Printf("error when creating Mod: %s", err)
		return err
	}

	log.Printf("completed copying the response.Body")

	//done everything is made inside the createMod

	return nil
}

func (mods *Mods) UploadMod(file multipart.File, header *multipart.FileHeader) error {
	var err error

	if err = safepath.ValidateFileName(header.Filename, ".zip"); err != nil {
		log.Printf("rejected uploaded mod file name %q: %s", header.Filename, err)
		return err
	}

	fileByteArray, err := ioutil.ReadAll(file)
	if err != nil {
		log.Printf("error reading file: %s", err)
		return err
	}

	zipReader, err := zip.NewReader(bytes.NewReader(fileByteArray), int64(len(fileByteArray)))
	if err != nil {
		log.Printf("Uploaded file could not put into zip.Reader: %s", err)
		return err
	}

	var modInfo ModInfo
	err = modInfo.getModInfo(zipReader)
	if err != nil {
		log.Printf("Error in getModInfo: %s", err)
		return err
	}

	err = mods.createMod(modInfo.Name, header.Filename, bytes.NewReader(fileByteArray))
	if err != nil {
		log.Printf("error on creating Mod: %s", err)
		return err
	}

	return nil
}

func (mods *Mods) UpdateMod(modName string, url string, filename string) error {
	var err error

	err = mods.DownloadMod(url, filename, modName)
	if err != nil {
		log.Printf("updateMod ... error when downloading the new Mod: %s", err)
		return err
	}

	return nil
}

// ModUpdateRequest describes one mod to update.
type ModUpdateRequest struct {
	Name        string `json:"modName"`
	DownloadUrl string `json:"downloadUrl"`
	Filename    string `json:"fileName"`
}

// ModUpdateResult is the outcome of one update in UpdateMods.
type ModUpdateResult struct {
	Name    string `json:"modName"`
	Success bool   `json:"success"`
	Error   string `json:"error,omitempty"`
}

// UpdateMods updates the given mods one after another. A failing mod does not stop
// the others; every mod gets its own result. mod-list.json is updated after each
// step, so it is consistent even if a later update fails.
func (mods *Mods) UpdateMods(requests []ModUpdateRequest) []ModUpdateResult {
	results := make([]ModUpdateResult, 0, len(requests))
	for _, req := range requests {
		result := ModUpdateResult{Name: req.Name}
		if err := mods.UpdateMod(req.Name, req.DownloadUrl, req.Filename); err != nil {
			result.Error = err.Error()
		} else {
			result.Success = true
		}
		results = append(results, result)
	}
	return results
}

// limitedReader returns an error, instead of a silent EOF, when more than N bytes are read.
type limitedReader struct {
	R io.Reader
	N int64
}

func (l *limitedReader) Read(p []byte) (int, error) {
	if l.N < 0 {
		return 0, errors.New("download exceeds the maximum allowed size")
	}
	if int64(len(p)) > l.N+1 {
		p = p[:l.N+1]
	}
	n, err := l.R.Read(p)
	l.N -= int64(n)
	if l.N < 0 {
		return n, errors.New("download exceeds the maximum allowed size")
	}
	return n, err
}
