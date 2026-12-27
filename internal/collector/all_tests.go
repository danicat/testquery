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

package collector

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"
)

// TestEvent represents the structure of a test result event from `go test -json`.
type TestEvent struct {
	Time        time.Time `json:"time"`
	Action      string    `json:"action"`
	Package     string    `json:"package"`
	Test        string    `json:"test"`
	ParentTest  *string   `json:"parent_test,omitempty"`
	IsSubtest   int       `json:"is_subtest"`
	IsParent    int       `json:"is_parent"`
	Elapsed     *float64  `json:"elapsed,omitempty"`
	Output      *string   `json:"output,omitempty"`
	FailedBuild string    `json:"FailedBuild,omitempty"`
}

// collectTestResults runs `go test -json` and parses the output.
func collectTestResults(pkgDirs []string, coverProfile string) ([]TestEvent, error) {
	mc, err := resolveModuleContext(pkgDirs)
	if err != nil {
		return nil, err
	}

	args := []string{"test", "-json"}
	if coverProfile != "" {
		args = append(args, "-coverprofile="+coverProfile)
	}
	for _, dir := range pkgDirs {
		args = append(args, mc.relativePackageArg(dir))
	}

	cmd := exec.Command("go", args...)
	if mc.projectRoot != "" {
		cmd.Dir = mc.projectRoot
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	runErr := cmd.Run()

	tests, parseErr := parseTestOutput(stdout.Bytes())
	if parseErr != nil {
		return nil, fmt.Errorf("failed to parse test output: %w (stderr: %s)", parseErr, strings.TrimSpace(stderr.String()))
	}

	hasBuildFailure := false
	for _, ev := range tests {
		if ev.Action == "build-fail" || ev.FailedBuild != "" {
			hasBuildFailure = true
			break
		}
	}

	enriched := filterAndEnrichTestEvents(tests, mc)
	if runErr != nil {
		hasTestFailure := false
		for _, ev := range enriched {
			if ev.Action == "fail" {
				hasTestFailure = true
				break
			}
		}
		if hasBuildFailure || !hasTestFailure {
			detail := strings.TrimSpace(stderr.String())
			if detail == "" {
				var buildOut strings.Builder
				for _, ev := range tests {
					if ev.Output != nil && (ev.Action == "build-output" || ev.Test == "") {
						buildOut.WriteString(*ev.Output)
					}
				}
				detail = strings.TrimSpace(buildOut.String())
			}
			if detail != "" {
				return nil, fmt.Errorf("go test failed: %w: %s", runErr, detail)
			}
			return nil, fmt.Errorf("go test failed: %w", runErr)
		}
	}

	return enriched, nil
}

func filterAndEnrichTestEvents(tests []TestEvent, mc *moduleContext) []TestEvent {
	outputByTest := make(map[string]strings.Builder)
	var results []TestEvent

	for _, test := range tests {
		if test.Test == "" {
			continue
		}
		if mc != nil && test.Package != "" {
			test.Package = mc.normalizePackage(test.Package)
		}
		key := test.Package + "\x00" + test.Test
		if test.Action == "output" && test.Output != nil {
			b := outputByTest[key]
			b.WriteString(*test.Output)
			outputByTest[key] = b
			continue
		}
		if test.Action != "pass" && test.Action != "fail" {
			continue
		}
		if test.Output == nil {
			if b, ok := outputByTest[key]; ok && b.Len() > 0 {
				out := b.String()
				test.Output = &out
			}
		}
		if idx := strings.LastIndex(test.Test, "/"); idx != -1 {
			parent := test.Test[:idx]
			test.ParentTest = &parent
			test.IsSubtest = 1
		} else {
			test.ParentTest = nil
			test.IsSubtest = 0
		}
		results = append(results, test)
	}

	for i := range results {
		prefix := results[i].Test + "/"
		for j := range results {
			if i != j && results[i].Package == results[j].Package && strings.HasPrefix(results[j].Test, prefix) {
				results[i].IsParent = 1
				break
			}
		}
	}

	return results
}

func parseTestOutput(output []byte) ([]TestEvent, error) {
	var result []TestEvent
	decoder := json.NewDecoder(bytes.NewReader(output))
	for {
		var event TestEvent
		if err := decoder.Decode(&event); err == io.EOF {
			break
		} else if err != nil {
			return nil, err
		}
		result = append(result, event)
	}
	return result, nil
}

func PopulateTestResults(ctx context.Context, db *sql.DB, pkgDirs []string, coverProfile string) ([]TestEvent, error) {
	testResults, err := collectTestResults(pkgDirs, coverProfile)
	if err != nil {
		return nil, fmt.Errorf("failed to collect test results: %w", err)
	}

	stmt, err := db.Prepare(`INSERT OR REPLACE INTO all_tests ("time", "action", status, package, test, parent_test, is_subtest, is_parent, elapsed, "output") VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?);`)
	if err != nil {
		return nil, fmt.Errorf("failed to prepare statement: %w", err)
	}
	defer func() {
		_ = stmt.Close()
	}()

	for _, test := range testResults {
		_, err = stmt.Exec(test.Time, test.Action, test.Action, test.Package, test.Test, test.ParentTest, test.IsSubtest, test.IsParent, test.Elapsed, test.Output)
		if err != nil {
			return nil, fmt.Errorf("failed to insert test results: %w", err)
		}
	}

	return testResults, nil
}
