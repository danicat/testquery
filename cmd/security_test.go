package cmd

import (
	"bytes"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/danicat/testquery/internal/query"
)

func TestBuildExplainQuery_Parameterized(t *testing.T) {
	payload := `foo.go' OR '1'='1' --`
	q, args := buildExplainQuery(payload, 42)
	if strings.Contains(q, payload) || strings.Contains(q, "OR '1'='1'") {
		t.Fatalf("buildExplainQuery interpolated filename into SQL: %s", q)
	}
	if len(args) != 4 {
		t.Fatalf("got %d args, want 4", len(args))
	}
	if args[0] != payload {
		t.Fatalf("args[0] = %v, want %q", args[0], payload)
	}

	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = db.Close() }()

	if _, err := db.Exec(`CREATE TABLE test_coverage (test_name TEXT, file TEXT, start_line INT, end_line INT, count INT)`); err != nil {
		t.Fatalf("create table: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO test_coverage VALUES ('TestSecret', '/repo/secret.go', 1, 100, 1)`); err != nil {
		t.Fatalf("insert row: %v", err)
	}

	var buf bytes.Buffer
	if err := query.Execute(&buf, db, q, "json", query.WithArgs(args...)); err != nil {
		t.Fatalf("execute parameterized query: %v", err)
	}
	if strings.Contains(buf.String(), "TestSecret") {
		t.Fatalf("SQL injection leaked TestSecret: %s", buf.String())
	}
}

func TestLockDownReadOnly_BlocksAttachAndWrites(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)

	if _, err := db.Exec(`CREATE TABLE items (id INT, name TEXT); INSERT INTO items VALUES (1, 'ok');`); err != nil {
		t.Fatalf("seed db: %v", err)
	}
	if err := lockDownReadOnly(db); err != nil {
		t.Fatalf("lockDownReadOnly: %v", err)
	}

	var buf bytes.Buffer
	if err := query.Execute(&buf, db, `SELECT name FROM items`, "json"); err != nil {
		t.Fatalf("SELECT failed after lockDownReadOnly: %v", err)
	}
	if !strings.Contains(buf.String(), "ok") {
		t.Fatalf("SELECT output missing expected row: %s", buf.String())
	}

	tmpDB := filepath.Join(t.TempDir(), "escape.db")
	blocked := []string{
		`ATTACH DATABASE '` + tmpDB + `' AS ext`,
		`DETACH DATABASE main`,
		`INSERT INTO items VALUES (2, 'bad')`,
		`DELETE FROM items`,
		`CREATE TABLE evil (x INT)`,
	}
	for _, stmt := range blocked {
		buf.Reset()
		if err := query.Execute(&buf, db, stmt, "json"); err == nil {
			t.Errorf("expected %q to be blocked by read-only authorizer, got nil", stmt)
		}
	}
}
