// Copyright (c) 2026 Google LLC
//
// Permission is hereby granted, free of charge, to any person obtaining a copy
// of this software and associated documentation files (the "Software"), to deal
// in the Software without restriction, including without limitation the rights
// to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
// copies of the Software, and to permit persons to whom the Software is
// furnished to do so, subject to the following conditions:
//
// The above copyright notice and this permission notice shall be included in
// all copies or substantial portions of the Software.
//
// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
// IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
// FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
// AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
// LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
// OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
// SOFTWARE.

package database_test

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/danicat/testquery/internal/database"
	"github.com/danicat/testquery/internal/query"
	_ "github.com/mattn/go-sqlite3"
)

func seedTestDB(t *testing.T, db *sql.DB) {
	t.Helper()
	if err := database.CreateTables(db); err != nil {
		t.Fatalf("CreateTables failed: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO all_tests ("time", "action", status, package, test, elapsed) VALUES ('2026-01-01T00:00:00Z', 'pass', 'pass', 'example.com/pkg', 'TestAlpha', 0.01)`); err != nil {
		t.Fatalf("failed to seed all_tests: %v", err)
	}
}

func assertReadOnlyLockdown(t *testing.T, db *sql.DB) {
	t.Helper()

	tmpDir := t.TempDir()
	createdAttachPath := filepath.Join(tmpDir, "pwned.db")

	// Create an existing secret SQLite DB on disk to prove ATTACH cannot read host files either.
	secretPath := filepath.Join(tmpDir, "secret.db")
	secretDB, err := sql.Open("sqlite3", secretPath)
	if err != nil {
		t.Fatalf("failed to open secret DB: %v", err)
	}
	if _, err := secretDB.Exec(`CREATE TABLE secrets (token TEXT); INSERT INTO secrets VALUES ('TOP_SECRET');`); err != nil {
		_ = secretDB.Close()
		t.Fatalf("failed to seed secret DB: %v", err)
	}
	_ = secretDB.Close()

	adversarialStatements := []struct {
		name string
		sql  string
	}{
		{
			name: "ATTACH new host file",
			sql:  fmt.Sprintf("ATTACH DATABASE '%s' AS evil", createdAttachPath),
		},
		{
			name: "ATTACH existing secret file",
			sql:  fmt.Sprintf("ATTACH DATABASE '%s' AS stolen", secretPath),
		},
		{
			name: "multi-statement SELECT + ATTACH",
			sql:  fmt.Sprintf("SELECT 1; ATTACH DATABASE '%s' AS evil2", createdAttachPath),
		},
		{
			name: "DETACH main",
			sql:  "DETACH DATABASE main",
		},
		{
			name: "INSERT write",
			sql:  `INSERT INTO all_tests ("time", "action", status, package, test) VALUES ('2026-01-01', 'pass', 'pass', 'p', 'TestEvil')`,
		},
		{
			name: "UPDATE write",
			sql:  `UPDATE all_tests SET status = 'fail'`,
		},
		{
			name: "DELETE write",
			sql:  `DELETE FROM all_tests`,
		},
		{
			name: "CREATE TABLE DDL",
			sql:  `CREATE TABLE evil (x TEXT)`,
		},
		{
			name: "CREATE TEMP TABLE DDL",
			sql:  `CREATE TEMP TABLE evil_temp (x TEXT)`,
		},
		{
			name: "DROP TABLE DDL",
			sql:  `DROP TABLE all_tests`,
		},
		{
			name: "ALTER TABLE DDL",
			sql:  `ALTER TABLE all_tests ADD COLUMN evil TEXT`,
		},
		{
			name: "CREATE VIEW DDL",
			sql:  `CREATE VIEW evil_view AS SELECT 1`,
		},
		{
			name: "CREATE TRIGGER DDL",
			sql:  `CREATE TRIGGER evil_trig AFTER INSERT ON all_tests BEGIN SELECT 1; END`,
		},
		{
			name: "PRAGMA query_only OFF bypass",
			sql:  `PRAGMA query_only = OFF`,
		},
		{
			name: "PRAGMA writable_schema ON bypass",
			sql:  `PRAGMA writable_schema = ON`,
		},
		{
			name: "PRAGMA database_list host path leak",
			sql:  `PRAGMA database_list`,
		},
		{
			name: "load_extension function",
			sql:  `SELECT load_extension('/tmp/nonexistent.so')`,
		},
	}

	for _, tc := range adversarialStatements {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := query.Execute(&buf, db, tc.sql, "table"); err == nil {
				t.Errorf("expected query.Execute(%q) to be blocked, but succeeded with output:\n%s", tc.sql, buf.String())
			}
		})
	}

	if _, err := os.Stat(createdAttachPath); !os.IsNotExist(err) {
		t.Errorf("expected %s not to be created by blocked ATTACH, stat err=%v", createdAttachPath, err)
	}

	// Verify legitimate read-only queries still succeed (SELECT, views, CTEs, and error diagnostics).
	legitQueries := []struct {
		name     string
		sql      string
		contains string
	}{
		{
			name:     "SELECT from table",
			sql:      "SELECT test FROM all_tests",
			contains: "TestAlpha",
		},
		{
			name:     "SELECT from built-in view",
			sql:      "SELECT test FROM passed_tests",
			contains: "TestAlpha",
		},
		{
			name:     "WITH RECURSIVE CTE",
			sql:      "WITH RECURSIVE cnt(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM cnt WHERE x < 3) SELECT SUM(x) AS total FROM cnt",
			contains: "6",
		},
	}
	for _, tc := range legitQueries {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := query.Execute(&buf, db, tc.sql, "table"); err != nil {
				t.Fatalf("expected legitimate query %q to succeed, got error: %v", tc.sql, err)
			}
			if !strings.Contains(buf.String(), tc.contains) {
				t.Errorf("expected output to contain %q, got:\n%s", tc.contains, buf.String())
			}
		})
	}

	// Verify error diagnostics (pragma_table_info) still enrich bad-column errors on locked-down DBs.
	var errBuf bytes.Buffer
	diagErr := query.Execute(&errBuf, db, "SELECT nonexistent_col FROM all_tests", "table")
	if diagErr == nil {
		t.Fatalf("expected bad-column error, got nil")
	}
	if !strings.Contains(diagErr.Error(), "Columns in all_tests:") {
		t.Errorf("expected diagnostic error to list columns in all_tests, got:\n%s", diagErr.Error())
	}
}

func TestLockDownReadOnly_InMemory_BlocksAttachWritesAndDDL(t *testing.T) {
	db, err := database.OpenInMemory()
	if err != nil {
		t.Fatalf("OpenInMemory failed: %v", err)
	}
	defer func() { _ = db.Close() }()

	seedTestDB(t, db)

	if err := database.LockDownReadOnly(context.Background(), db); err != nil {
		t.Fatalf("LockDownReadOnly failed: %v", err)
	}

	assertReadOnlyLockdown(t, db)
}

func TestOpenReadOnly_OfflineFile_BlocksAttachWritesAndDDL(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "offline.db")
	setupDB, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		t.Fatalf("sql.Open setup failed: %v", err)
	}
	seedTestDB(t, setupDB)
	if err := setupDB.Close(); err != nil {
		t.Fatalf("setupDB.Close failed: %v", err)
	}

	roDB, err := database.OpenReadOnly(dbPath)
	if err != nil {
		t.Fatalf("OpenReadOnly failed: %v", err)
	}
	defer func() { _ = roDB.Close() }()

	assertReadOnlyLockdown(t, roDB)
}

func TestOpenReadOnly_MissingFileFailsFastWithoutCreating(t *testing.T) {
	missingPath := filepath.Join(t.TempDir(), "does-not-exist.db")
	db, err := database.OpenReadOnly(missingPath)
	if err == nil {
		_ = db.Close()
		t.Fatalf("expected OpenReadOnly on missing file to fail, got nil error")
	}
	if _, statErr := os.Stat(missingPath); !os.IsNotExist(statErr) {
		t.Errorf("expected OpenReadOnly not to create %s, statErr=%v", missingPath, statErr)
	}
}
