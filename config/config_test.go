package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/zoff-music/vibes-backend/internalerror"
)

func TestEnvironmentFiles(t *testing.T) {
	type fileTest struct {
		name, file, content string
		wantError           bool
	}
	tests := []fileTest{
		{name: "both absent"},
		{name: "local file preserves process values", file: ".env", content: "DATABASE_URL=local"},
		{name: "parent file preserves process values", file: "../.env", content: "DATABASE_URL=parent"},
		{name: "malformed local file", file: ".env", content: "!invalid=private-value", wantError: true},
		{name: "malformed parent file", file: "../.env", content: "!invalid=private-value", wantError: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "app")
			err := os.Mkdir(dir, 0700)
			if err != nil {
				t.Fatal(err)
			}
			t.Chdir(dir)
			t.Setenv("DATABASE_URL", "postgres://localhost/fixture")
			t.Setenv("DEBUG", "true")
			t.Setenv("REDIS_URL", "redis://localhost")
			t.Setenv("COOKIE_SECRET", uuid.NewString())
			if tt.file != "" {
				err = os.WriteFile(tt.file, []byte(tt.content), 0600)
				if err != nil {
					t.Fatal(err)
				}
			}
			cfg, err := LoadConfig()
			if tt.wantError {
				var fileError internalerror.ErrEnvironmentFile
				if cfg != nil || !errors.As(err, &fileError) || fileError.Path != tt.file || strings.Contains(err.Error(), "private-value") {
					t.Fatal("expected a redacted file error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !cfg.Debug || cfg.DatabaseURL != "postgres://localhost/fixture" {
				t.Fatal("process setting was overridden")
			}
		})
	}
}
