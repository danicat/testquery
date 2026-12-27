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

package shell

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/danicat/testquery/internal/database"
	_ "github.com/mattn/go-sqlite3"
)

func TestPrompt(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")

	// Create an in-memory SQLite database
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatalf("Failed to open in-memory database: %v", err)
	}
	defer func() { _ = db.Close() }()

	// Create a table and insert some data
	schema := `CREATE TABLE test (id INTEGER, name TEXT);`
	if _, err := db.Exec(schema); err != nil {
		t.Fatalf("Failed to create schema: %v", err)
	}
	insert := `INSERT INTO test (id, name) VALUES (1, 'foo');`
	if _, err := db.Exec(insert); err != nil {
		t.Fatalf("Failed to insert data: %v", err)
	}

	// Use a pipe to simulate user input
	r, w := io.Pipe()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer func() { _ = w.Close() }()
		_, _ = io.WriteString(w, "SELECT * FROM test;\n")
	}()

	// Capture the output in a buffer
	var outBuf bytes.Buffer
	err = Prompt(context.Background(), db, r, &outBuf)
	if err != nil && err.Error() != "failed to read line: EOF" {
		t.Fatalf("Prompt failed: %v", err)
	}

	wg.Wait()

	// Define the expected output
	expected := `
+----+------+
| ID | NAME |
+----+------+
|  1 | foo  |
+----+------+
`
	// Trim whitespace for a more robust comparison
	got := strings.TrimSpace(outBuf.String())
	want := strings.TrimSpace(expected)

	if !strings.Contains(got, want) {
		t.Errorf("Prompt() got = %v, want %v", got, want)
	}
}

func TestHistoryFilePath(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")

	histPath, err := historyFilePath()
	if err != nil {
		t.Fatalf("historyFilePath() failed: %v", err)
	}

	configDir, err := os.UserConfigDir()
	if err != nil {
		t.Fatalf("os.UserConfigDir() failed: %v", err)
	}
	wantPath := filepath.Join(configDir, "testquery", "history")
	if histPath != wantPath {
		t.Fatalf("historyFilePath() = %q, want %q", histPath, wantPath)
	}
}

func TestPrompt_ReadOnlyBlocksAttachAndWrites(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")

	db, err := database.OpenInMemory()
	if err != nil {
		t.Fatalf("OpenInMemory failed: %v", err)
	}
	defer func() { _ = db.Close() }()

	if _, err := db.Exec(`CREATE TABLE test (id INTEGER, name TEXT); INSERT INTO test VALUES (1, 'safe');`); err != nil {
		t.Fatalf("seed failed: %v", err)
	}
	if err := database.LockDownReadOnly(context.Background(), db); err != nil {
		t.Fatalf("LockDownReadOnly failed: %v", err)
	}

	attachPath := filepath.Join(t.TempDir(), "shell-pwned.db")
	r, w := io.Pipe()
	go func() {
		defer func() { _ = w.Close() }()
		_, _ = fmt.Fprintf(w, "ATTACH DATABASE '%s' AS evil;\n", attachPath)
		_, _ = io.WriteString(w, "DROP TABLE test;\n")
		_, _ = io.WriteString(w, "SELECT name FROM test;\n")
	}()

	var outBuf bytes.Buffer
	if err := Prompt(context.Background(), db, r, &outBuf); err != nil {
		t.Fatalf("Prompt failed: %v", err)
	}

	out := outBuf.String()
	if strings.Count(out, "ERROR:") < 2 {
		t.Errorf("expected at least 2 ERROR responses for ATTACH and DROP, got:\n%s", out)
	}
	if !strings.Contains(out, "safe") {
		t.Errorf("expected surviving SELECT to return 'safe', got:\n%s", out)
	}
	if _, err := os.Stat(attachPath); !os.IsNotExist(err) {
		t.Errorf("expected %s not to be created by blocked shell ATTACH", attachPath)
	}
}
