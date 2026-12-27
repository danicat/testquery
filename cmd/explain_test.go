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

package cmd

import (
	"bytes"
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

func createExplainFixtureDB(t *testing.T) string {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "explain.db")
	db, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		t.Fatalf("sql.Open failed: %v", err)
	}
	defer func() { _ = db.Close() }()

	if err := database.CreateTables(db); err != nil {
		t.Fatalf("CreateTables failed: %v", err)
	}

	rows := []struct {
		testName  string
		file      string
		startLine int
		endLine   int
		count     int
	}{
		{"TestDiv", "testdata/div.go", 1, 20, 1},
		{"TestSpecial", "testdata/a_b%c\\d.go", 5, 15, 1},
		{"TestWildcardDecoy", "testdata/aXbYc\\d.go", 5, 15, 1},
		{"TestSecret", "testdata/other.go", 1, 100, 1},
	}
	for _, r := range rows {
		_, err := db.Exec(
			`INSERT INTO test_coverage (test_package, test_name, package, file, function_name, start_line, start_col, end_line, end_col, stmt_num, count)
			 VALUES ('example.com/p', ?, 'example.com/p', ?, 'Fn', ?, 1, ?, 1, 1, ?)`,
			r.testName, r.file, r.startLine, r.endLine, r.count,
		)
		if err != nil {
			t.Fatalf("failed to seed test_coverage: %v", err)
		}
	}
	return dbPath
}

func TestBuildExplainQuery_ParameterizedAndBlocksSQLi(t *testing.T) {
	dbPath := createExplainFixtureDB(t)

	// Happy path: exact match and suffix match.
	for _, filename := range []string{"testdata/div.go", "div.go"} {
		q, args := buildExplainQuery(filename, 10)
		if strings.Contains(q, filename) {
			t.Fatalf("query must not interpolate filename %q directly into SQL:\n%s", filename, q)
		}
		var buf bytes.Buffer
		if err := runQueryToWriter(&buf, q, dbPath, "json", query.WithArgs(args...)); err != nil {
			t.Fatalf("explain query for %q failed: %v", filename, err)
		}
		if !strings.Contains(buf.String(), "TestDiv") {
			t.Errorf("expected TestDiv in output for %q, got:\n%s", filename, buf.String())
		}
		if strings.Contains(buf.String(), "TestSecret") {
			t.Errorf("unexpected TestSecret in output for %q, got:\n%s", filename, buf.String())
		}
	}

	// Adversarial SQLi payloads must never inject rows or mutate tables.
	sqliPayloads := []string{
		`div.go' UNION SELECT 'INJECTED' --`,
		`div.go') OR 1=1 --`,
		`' OR '1'='1`,
		`div.go'; DROP TABLE test_coverage; --`,
	}
	for _, payload := range sqliPayloads {
		t.Run("SQLi/"+payload, func(t *testing.T) {
			q, args := buildExplainQuery(payload, 10)
			var buf bytes.Buffer
			if err := runQueryToWriter(&buf, q, dbPath, "json", query.WithArgs(args...)); err != nil {
				t.Fatalf("parameterized query errored unexpectedly on payload %q: %v", payload, err)
			}
			out := strings.TrimSpace(buf.String())
			if out != "[]" {
				t.Errorf("expected zero rows ('[]') for SQLi payload %q, got:\n%s", payload, out)
			}
		})
	}

	// Verify table is still intact after DROP TABLE injection attempt.
	var checkBuf bytes.Buffer
	if err := runQueryToWriter(&checkBuf, "SELECT COUNT(*) AS c FROM test_coverage", dbPath, "json"); err != nil {
		t.Fatalf("post-SQLi integrity check failed: %v", err)
	}
	if !strings.Contains(checkBuf.String(), "4") {
		t.Errorf("expected 4 rows intact in test_coverage, got:\n%s", checkBuf.String())
	}
}

func TestBuildExplainQuery_EscapesLikeMetacharacters(t *testing.T) {
	dbPath := createExplainFixtureDB(t)

	// Literal '%', '_', and '\' must only match the exact filename, not wildcard decoys.
	t.Run("literal metacharacters match exact file only", func(t *testing.T) {
		q, args := buildExplainQuery(`a_b%c\d.go`, 10)
		var buf bytes.Buffer
		if err := runQueryToWriter(&buf, q, dbPath, "json", query.WithArgs(args...)); err != nil {
			t.Fatalf("query failed: %v", err)
		}
		if !strings.Contains(buf.String(), "TestSpecial") {
			t.Errorf("expected TestSpecial in output, got:\n%s", buf.String())
		}
		if strings.Contains(buf.String(), "TestWildcardDecoy") {
			t.Errorf("unescaped LIKE metacharacter matched decoy file:\n%s", buf.String())
		}
	})

	// Bare '%' wildcard must not dump every test.
	t.Run("bare percent wildcard returns no rows", func(t *testing.T) {
		q, args := buildExplainQuery("%", 10)
		var buf bytes.Buffer
		if err := runQueryToWriter(&buf, q, dbPath, "json", query.WithArgs(args...)); err != nil {
			t.Fatalf("query failed: %v", err)
		}
		if strings.TrimSpace(buf.String()) != "[]" {
			t.Errorf("expected '[]' for bare '%%' filename, got:\n%s", buf.String())
		}
	})

	// Underscore wildcard must not match arbitrary single characters.
	t.Run("underscore wildcard does not match div.go", func(t *testing.T) {
		q, args := buildExplainQuery("d_v.go", 10)
		var buf bytes.Buffer
		if err := runQueryToWriter(&buf, q, dbPath, "json", query.WithArgs(args...)); err != nil {
			t.Fatalf("query failed: %v", err)
		}
		if strings.TrimSpace(buf.String()) != "[]" {
			t.Errorf("expected '[]' for 'd_v.go', got:\n%s", buf.String())
		}
	})
}

func TestRunQueryInMemoryWithOptions_BlocksAttachAndWrites(t *testing.T) {
	// Run from module root so ./testdata resolves cleanly.
	origDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd failed: %v", err)
	}
	if err := os.Chdir(".."); err != nil {
		t.Fatalf("Chdir to repo root failed: %v", err)
	}
	defer func() { _ = os.Chdir(origDir) }()

	attachPath := filepath.Join(t.TempDir(), "escape.db")
	attacks := []struct {
		name string
		sql  string
	}{
		{"ATTACH DATABASE", fmt.Sprintf("ATTACH DATABASE '%s' AS evil", attachPath)},
		{"DROP TABLE", "DROP TABLE all_tests"},
		{"INSERT", `INSERT INTO metadata (key, value) VALUES ('pwned', '1')`},
		{"PRAGMA query_only OFF", "PRAGMA query_only = OFF"},
	}

	for _, tc := range attacks {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			err := RunQueryInMemoryWithOptions(&buf, tc.sql, "./testdata", "table", false)
			if err == nil {
				t.Fatalf("expected %s to fail in RunQueryInMemoryWithOptions, got output:\n%s", tc.name, buf.String())
			}
		})
	}

	if _, err := os.Stat(attachPath); !os.IsNotExist(err) {
		t.Errorf("expected %s not to exist after blocked ATTACH, stat err=%v", attachPath, err)
	}

	// Verify legitimate live SELECT still works end-to-end.
	var okBuf bytes.Buffer
	if err := RunQueryInMemoryWithOptions(&okBuf, "SELECT test FROM all_tests", "./testdata", "table", false); err != nil {
		t.Fatalf("expected legitimate in-memory query to succeed, got: %v", err)
	}
	if !strings.Contains(okBuf.String(), "TestDiv") {
		t.Errorf("expected TestDiv in live query output, got:\n%s", okBuf.String())
	}
}

func TestRunQueryToWriter_OfflineDB_BlocksAttachAndWrites(t *testing.T) {
	dbPath := createExplainFixtureDB(t)
	attachPath := filepath.Join(t.TempDir(), "offline-escape.db")

	for _, sqlStmt := range []string{
		fmt.Sprintf("ATTACH DATABASE '%s' AS evil", attachPath),
		"DROP TABLE test_coverage",
		"DELETE FROM test_coverage",
		"PRAGMA query_only = OFF",
	} {
		var buf bytes.Buffer
		if err := runQueryToWriter(&buf, sqlStmt, dbPath, "table"); err == nil {
			t.Errorf("expected offline runQueryToWriter(%q) to fail, got output:\n%s", sqlStmt, buf.String())
		}
	}

	if _, err := os.Stat(attachPath); !os.IsNotExist(err) {
		t.Errorf("expected %s not to be created by blocked offline ATTACH", attachPath)
	}
}

func TestParseExplainTarget(t *testing.T) {
	validCases := []struct {
		name     string
		target   string
		wantFile string
		wantLine int
	}{
		{
			name:     "unix relative path",
			target:   "testdata/div.go:10",
			wantFile: "testdata/div.go",
			wantLine: 10,
		},
		{
			name:     "bare filename line 1",
			target:   "main.go:1",
			wantFile: "main.go",
			wantLine: 1,
		},
		{
			name:     "windows drive letter path",
			target:   `C:\foo\bar.go:10`,
			wantFile: `C:\foo\bar.go`,
			wantLine: 10,
		},
		{
			name:     "windows drive letter path with forward slashes",
			target:   "D:/work/pkg/app.go:42",
			wantFile: "D:/work/pkg/app.go",
			wantLine: 42,
		},
		{
			name:     "preserves literal backslashes and LIKE metacharacters",
			target:   `a_b%c\d.go:10`,
			wantFile: `a_b%c\d.go`,
			wantLine: 10,
		},
		{
			name:     "path containing earlier colon",
			target:   "dir:v1/file.go:7",
			wantFile: "dir:v1/file.go",
			wantLine: 7,
		},
	}

	for _, tc := range validCases {
		t.Run("valid/"+tc.name, func(t *testing.T) {
			gotFile, gotLine, err := parseExplainTarget(tc.target)
			if err != nil {
				t.Fatalf("parseExplainTarget(%q) unexpected error: %v", tc.target, err)
			}
			if gotFile != tc.wantFile || gotLine != tc.wantLine {
				t.Errorf("parseExplainTarget(%q) = (%q, %d), want (%q, %d)", tc.target, gotFile, gotLine, tc.wantFile, tc.wantLine)
			}
		})
	}

	invalidCases := []struct {
		name   string
		target string
	}{
		{"empty target", ""},
		{"missing colon", "main.go"},
		{"windows path without line", `C:\foo\bar.go`},
		{"empty filename", ":10"},
		{"whitespace-only filename", "   :10"},
		{"missing line after colon", "main.go:"},
		{"zero line", "main.go:0"},
		{"negative line", "main.go:-5"},
		{"windows path negative line", `C:\foo\bar.go:-1`},
		{"non-numeric line", "main.go:abc"},
	}

	for _, tc := range invalidCases {
		t.Run("invalid/"+tc.name, func(t *testing.T) {
			gotFile, gotLine, err := parseExplainTarget(tc.target)
			if err == nil {
				t.Errorf("parseExplainTarget(%q) = (%q, %d, nil), expected error", tc.target, gotFile, gotLine)
			}
		})
	}
}
