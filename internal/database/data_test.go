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
	"os"
	"path/filepath"
	"testing"

	"github.com/danicat/testquery/internal/database"
)

func createSampleModule(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"go.mod": "module example.com/sample\n\ngo 1.24\n",
		"math.go": `package sample

func Double(x int) int {
	return x * 2
}
`,
		"math_test.go": `package sample

import "testing"

func TestDouble(t *testing.T) {
	if Double(3) != 6 {
		t.Fatalf("expected 6")
	}
}
`,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0644); err != nil {
			t.Fatalf("WriteFile(%s) failed: %v", name, err)
		}
	}
	return dir
}

func TestPopulateTablesWithOptions(t *testing.T) {
	modDir := createSampleModule(t)

	for _, perTestCov := range []bool{false, true} {
		name := "per_test_coverage_off"
		if perTestCov {
			name = "per_test_coverage_on"
		}
		t.Run(name, func(t *testing.T) {
			db, err := database.OpenInMemory()
			if err != nil {
				t.Fatalf("OpenInMemory failed: %v", err)
			}
			defer func() { _ = db.Close() }()

			if err := database.CreateTables(db); err != nil {
				t.Fatalf("CreateTables failed: %v", err)
			}

			if err := database.PopulateTablesWithOptions(db, []string{modDir}, database.PopulateOptions{
				PerTestCoverage: perTestCov,
			}); err != nil {
				t.Fatalf("PopulateTablesWithOptions failed: %v", err)
			}

			for _, tbl := range []string{"all_tests", "all_coverage", "all_code"} {
				var count int
				if err := db.QueryRow("SELECT COUNT(*) FROM " + tbl).Scan(&count); err != nil {
					t.Fatalf("count %s failed: %v", tbl, err)
				}
				if count == 0 {
					t.Errorf("expected non-zero rows in %s", tbl)
				}
			}

			var testCovCount int
			if err := db.QueryRow("SELECT COUNT(*) FROM test_coverage").Scan(&testCovCount); err != nil {
				t.Fatalf("count test_coverage failed: %v", err)
			}
			if perTestCov && testCovCount == 0 {
				t.Errorf("expected non-zero rows in test_coverage when PerTestCoverage=true")
			}
			if !perTestCov && testCovCount != 0 {
				t.Errorf("expected 0 rows in test_coverage when PerTestCoverage=false, got %d", testCovCount)
			}

			var metaVal string
			if err := db.QueryRow("SELECT value FROM metadata WHERE key = 'per_test_coverage'").Scan(&metaVal); err != nil {
				t.Fatalf("metadata lookup failed: %v", err)
			}
			wantMeta := "false"
			if perTestCov {
				wantMeta = "true"
			}
			if metaVal != wantMeta {
				t.Errorf("metadata per_test_coverage = %q, want %q", metaVal, wantMeta)
			}
		})
	}
}
