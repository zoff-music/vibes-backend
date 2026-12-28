package database

import (
	"os"
	"testing"

	"github.com/zoff-music/vibes-backend/config"
)

func TestPrepareStatements(t *testing.T) {
	url := os.Getenv("VIBES_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("VIBES_TEST_DATABASE_URL is required for Postgres integration tests")
	}
	type statementTest struct {
		name string
		cfg  config.Config
	}
	tests := []statementTest{
		{
			name: "current migrator schema",
			cfg:  config.Config{DatabaseURL: url, DatabaseMaxConns: 2, DatabaseMaxIdleConns: 1},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := Client{}
			t.Cleanup(func() {
				err := c.Close()
				if err != nil {
					t.Error(err)
				}
			})
			err := c.Init(t.Context(), &tt.cfg)
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}
