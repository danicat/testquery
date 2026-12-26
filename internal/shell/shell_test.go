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

func TestHistoryFilePath_PrivateLocationAndMode(t *testing.T) {
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)
	t.Setenv("XDG_CONFIG_HOME", "")

	histPath, err := historyFilePath()
	if err != nil {
		t.Fatalf("historyFilePath() failed: %v", err)
	}

	if strings.HasPrefix(histPath, "/tmp/") || histPath == "/tmp/testquery-history" {
		t.Fatalf("historyFilePath() must never use /tmp, got %q", histPath)
	}

	configDir, err := os.UserConfigDir()
	if err != nil {
		t.Fatalf("os.UserConfigDir() failed: %v", err)
	}
	wantPath := filepath.Join(configDir, "testquery", "history")
	if histPath != wantPath {
		t.Fatalf("historyFilePath() = %q, want %q", histPath, wantPath)
	}

	dirInfo, err := os.Stat(filepath.Dir(histPath))
	if err != nil {
		t.Fatalf("os.Stat(dir) failed: %v", err)
	}
	if perm := dirInfo.Mode().Perm(); perm != 0o700 {
		t.Errorf("history dir perm = %04o, want 0700", perm)
	}

	fileInfo, err := os.Stat(histPath)
	if err != nil {
		t.Fatalf("os.Stat(file) failed: %v", err)
	}
	if perm := fileInfo.Mode().Perm(); perm != 0o600 {
		t.Errorf("history file perm = %04o, want 0600", perm)
	}

	// Adversarially loosen permissions and verify historyFilePath tightens them back.
	if err := os.Chmod(filepath.Dir(histPath), 0o755); err != nil {
		t.Fatalf("Chmod dir failed: %v", err)
	}
	if err := os.Chmod(histPath, 0o644); err != nil {
		t.Fatalf("Chmod file failed: %v", err)
	}
	if _, err := historyFilePath(); err != nil {
		t.Fatalf("historyFilePath() re-check failed: %v", err)
	}
	if dirInfo, _ = os.Stat(filepath.Dir(histPath)); dirInfo.Mode().Perm() != 0o700 {
		t.Errorf("expected dir perm tightened to 0700, got %04o", dirInfo.Mode().Perm())
	}
	if fileInfo, _ = os.Stat(histPath); fileInfo.Mode().Perm() != 0o600 {
		t.Errorf("expected file perm tightened to 0600, got %04o", fileInfo.Mode().Perm())
	}
}

func TestHistoryFilePath_RejectsSymlink(t *testing.T) {
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)
	t.Setenv("XDG_CONFIG_HOME", "")

	configDir, err := os.UserConfigDir()
	if err != nil {
		t.Fatalf("os.UserConfigDir() failed: %v", err)
	}
	dir := filepath.Join(configDir, "testquery")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}

	target := filepath.Join(t.TempDir(), "victim")
	if err := os.WriteFile(target, []byte("sensitive"), 0o600); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	histLink := filepath.Join(dir, "history")
	if err := os.Symlink(target, histLink); err != nil {
		t.Fatalf("Symlink failed: %v", err)
	}

	if path, err := historyFilePath(); err == nil {
		t.Fatalf("expected symlinked history file to be rejected, got path %q", path)
	}
}

func TestHistoryFilePath_FailsFastWithoutTmpFallback(t *testing.T) {
	t.Setenv("HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")

	if path, err := historyFilePath(); err == nil {
		t.Fatalf("expected error when user config dir cannot be resolved, got path %q", path)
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

	// Verify history file remains 0600 after SaveHistory writes.
	histPath, err := historyFilePath()
	if err != nil {
		t.Fatalf("historyFilePath failed: %v", err)
	}
	info, err := os.Stat(histPath)
	if err != nil {
		t.Fatalf("os.Stat(%s) failed: %v", histPath, err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("post-write history file perm = %04o, want 0600", perm)
	}
}
