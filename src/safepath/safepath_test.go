package safepath

import (
	"errors"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestValidateNameRejects(t *testing.T) {
	bad := []string{
		"", ".", "..", "../x", "../../../../.bashrc", "..\\x", "a/b", "a\\b", "/etc/passwd",
		"/", "a/..", "x/../..", "name\x00.zip", "a\nb", "a\tb",
		"../../../../../important/backups", "%2e%2e", // last one is fine literally; see below
		strings.Repeat("a", MaxNameLength+1), "bad\xff",
	}
	for _, n := range bad {
		if n == "%2e%2e" {
			continue // a literal percent string is a harmless single element
		}
		err := ValidateName(n)
		if err == nil || !errors.Is(err, ErrInvalidName) {
			t.Errorf("ValidateName(%q) = %v, want ErrInvalidName", n, err)
		}
	}
}

func TestValidateNameAccepts(t *testing.T) {
	names := []string{"test", "my pack", "Krastorio2_1.2.3.zip", "mod-list.json", "a.b", "ünï", ".hidden", "save (1).zip", "my..save.zip", "v1..2"}
	if runtime.GOOS != "windows" {
		// only valid on non-Windows file systems
		names = append(names, "Save: test.zip", "trail ", "dot.")
	}
	for _, n := range names {
		if err := ValidateName(n); err != nil {
			t.Errorf("ValidateName(%q) = %v", n, err)
		}
	}
}

func TestValidateWindowsNames(t *testing.T) {
	for _, n := range []string{"C:x", "a:b", "CON", "con.zip", "NUL", "com1.zip", "LPT9", "x.", "x ", "a?b"} {
		if err := validateWindowsName(n); err == nil {
			t.Errorf("%q accepted", n)
		}
	}
	for _, n := range []string{"my save.zip", "console", "com10.zip", "a.b"} {
		if err := validateWindowsName(n); err != nil {
			t.Errorf("%q rejected: %v", n, err)
		}
	}
}

func TestValidateFileName(t *testing.T) {
	if err := ValidateFileName("x.zip", ".zip"); err != nil {
		t.Error(err)
	}
	for _, n := range []string{"x.txt", "x.ZIP", "x", "../x.zip"} {
		if ValidateFileName(n, ".zip") == nil {
			t.Errorf("%q should be rejected", n)
		}
	}
}

func TestJoin(t *testing.T) {
	base := t.TempDir()
	got, err := Join(base, "pack")
	if err != nil || got != filepath.Join(base, "pack") {
		t.Fatalf("Join = %q, %v", got, err)
	}
	for _, n := range []string{"..", "../x", "/abs", "a/b", ""} {
		if _, err := Join(base, n); !errors.Is(err, ErrInvalidName) {
			t.Errorf("Join(%q) err = %v", n, err)
		}
	}
	if _, err := JoinFile(base, "a.txt", ".zip"); err == nil {
		t.Error("extension not enforced")
	}
}
