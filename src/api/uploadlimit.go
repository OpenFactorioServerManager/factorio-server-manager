package api

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/OpenFactorioServerManager/factorio-server-manager/bootstrap"
)

// limitUpload caps the request body to the configured max upload size
// (max-upload / max_upload_size, in MB). It returns false and answers with
// when the declared Content-Length already exceeds the limit; the caller
// then answers via tooLarge. Otherwise
// the body is wrapped so reading past the limit fails with *http.MaxBytesError,
// which handlers should translate through uploadTooLarge.
func limitUpload(w http.ResponseWriter, r *http.Request) bool {
	max := bootstrap.GetConfig().MaxUploadSize
	if max <= 0 {
		return true
	}
	if r.ContentLength > max {
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, max)
	return true
}

// uploadTooLarge reports whether err was caused by exceeding the upload limit.
func uploadTooLarge(err error) bool {
	var tooLarge *http.MaxBytesError
	return errors.As(err, &tooLarge)
}

func tooLargeMessage(max int64) string {
	return fmt.Sprintf("Upload too large: the maximum upload size is %d MB (max_upload_size / --max-upload)", max>>20)
}

// tooLarge sets the 413 status and returns the message to use as response body.
func tooLarge(w http.ResponseWriter) string {
	w.Header().Set("Connection", "close")
	w.WriteHeader(http.StatusRequestEntityTooLarge)
	return tooLargeMessage(bootstrap.GetConfig().MaxUploadSize)
}
