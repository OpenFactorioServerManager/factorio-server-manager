package bootstrap

import "testing"

// The max upload size is configured in MB and stored in bytes.
func TestMaxUploadDefault(t *testing.T) {
	clearEnv(t)
	if got := defaultFlags().FactorioMaxUpload; got != 1024 {
		t.Fatalf("default flag = %d MB, want 1024", got)
	}
	cfg := load(t, `{}`)
	if want := int64(1024) << 20; cfg.MaxUploadSize != want {
		t.Fatalf("MaxUploadSize = %d, want %d (1024 MB)", cfg.MaxUploadSize, want)
	}
}

func TestMaxUploadOverrides(t *testing.T) {
	clearEnv(t)
	t.Setenv("FSM_MAX_UPLOAD", "7")
	if cfg := load(t, `{}`); cfg.MaxUploadSize != 7<<20 {
		t.Fatalf("env: MaxUploadSize = %d, want %d", cfg.MaxUploadSize, 7<<20)
	}
	// flags win over the environment
	if cfg := load(t, `{}`, "--max-upload", "3"); cfg.MaxUploadSize != 3<<20 {
		t.Fatalf("flag: MaxUploadSize = %d, want %d", cfg.MaxUploadSize, 3<<20)
	}
}
