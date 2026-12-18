// Package safepath validates user supplied names that end up as a single
// element of a filesystem path (mod pack names, save names, upload file names,
// mod file names, ...) and joins them to a base directory safely.
//
// The check is purely lexical: it does not resolve symlinks that already exist
// inside the managed directories (the API never creates any).
//
// Names are rejected, not sanitized: a name that is not a single safe path
// element is an error, so callers can answer with a 4xx instead of silently
// writing somewhere the user did not ask for.
package safepath

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"
)

// ErrInvalidName is wrapped by every error returned for a rejected name, so
// handlers can map it to a 400 with errors.Is.
var ErrInvalidName = errors.New("invalid name")

// MaxNameLength is the maximum length in bytes of a single path element.
const MaxNameLength = 255

func invalid(format string, args ...interface{}) error {
	return fmt.Errorf("%w: %s", ErrInvalidName, fmt.Sprintf(format, args...))
}

// ValidateName checks that name is exactly one safe path element: not empty,
// not "." or "..", not absolute, no volume name, no path separators of either
// style, no NUL or other control characters, valid UTF-8 and of sane length.
func ValidateName(name string) error {
	switch {
	case name == "":
		return invalid("name is empty")
	case len(name) > MaxNameLength:
		return invalid("name is too long")
	case !utf8.ValidString(name):
		return invalid("name is not valid UTF-8")
	case name == "." || name == "..":
		return invalid("name must not be %q", name)
	case strings.ContainsAny(name, `/\`):
		return invalid("name must not contain path separators")
	case filepath.IsAbs(name) || filepath.VolumeName(name) != "":
		return invalid("name must not be absolute or contain a volume")
	}
	if runtime.GOOS == "windows" {
		if err := validateWindowsName(name); err != nil {
			return err
		}
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return invalid("name must not contain control characters")
		}
	}
	return nil
}

var windowsReserved = map[string]bool{"CON": true, "PRN": true, "AUX": true, "NUL": true}

// validateWindowsName rejects what Windows treats specially: drive/stream
// separators, device names, and names that silently lose trailing dots/spaces.
func validateWindowsName(name string) error {
	if strings.ContainsAny(name, `:<>"|?*`) {
		return invalid("name contains characters not allowed on Windows")
	}
	if strings.TrimRight(name, ". ") != name {
		return invalid("name must not end with a dot or space")
	}
	base := strings.ToUpper(name)
	if i := strings.IndexByte(base, '.'); i >= 0 {
		base = base[:i]
	}
	base = strings.TrimRight(base, " ")
	if windowsReserved[base] || (len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && base[3] >= '0' && base[3] <= '9') {
		return invalid("name is a reserved device name")
	}
	return nil
}

// ValidateFileName is ValidateName that additionally requires the given
// (case-sensitive) extension, e.g. ".zip".
func ValidateFileName(name, ext string) error {
	if err := ValidateName(name); err != nil {
		return err
	}
	if ext != "" && filepath.Ext(name) != ext {
		return invalid("file must have the extension %s", ext)
	}
	return nil
}

// Join validates name and returns filepath.Join(base, name), after verifying
// that the result is a direct child of base.
func Join(base, name string) (string, error) {
	if err := ValidateName(name); err != nil {
		return "", err
	}
	if base == "" {
		return "", errors.New("empty base directory")
	}
	absBase, err := filepath.Abs(base)
	if err != nil {
		return "", err
	}
	joined := filepath.Join(absBase, name)
	rel, err := filepath.Rel(absBase, joined)
	if err != nil || rel != name {
		return "", invalid("name resolves outside of the target directory")
	}
	// Return the path in the same form (relative/absolute) as base was given.
	return filepath.Join(base, name), nil
}

// JoinFile is Join plus the extension requirement of ValidateFileName.
func JoinFile(base, name, ext string) (string, error) {
	if err := ValidateFileName(name, ext); err != nil {
		return "", err
	}
	return Join(base, name)
}
