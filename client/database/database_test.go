package database

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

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

func closeFixtureDatabase(t *testing.T, db *sql.DB) {
	t.Helper()
	t.Cleanup(func() {
		err := db.Close()
		if err != nil {
			t.Errorf("error closing fixture database: %v", err)
		}
	})
}

func prepareFixture(t *testing.T, db *sql.DB, query string) *sql.Stmt {
	t.Helper()
	ctx := t.Context()
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	stmt, err := db.PrepareContext(cctx, query)
	if err != nil {
		t.Fatalf("error preparing fixture: %v", err)
	}
	t.Cleanup(func() {
		err := stmt.Close()
		if err != nil {
			t.Errorf("error closing fixture statement: %v", err)
		}
	})
	return stmt
}

// PostgreSQL prepares one statement at a time. Keep multi-step setup explicit.
func executeFixtures(t *testing.T, db *sql.DB, queries ...string) {
	t.Helper()
	ctx := t.Context()
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for _, query := range queries {
		stmt := prepareFixture(t, db, query)
		_, err := stmt.ExecContext(cctx)
		if err != nil {
			t.Fatalf("error executing fixture: %v", err)
		}
	}
}
