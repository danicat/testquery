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

package pkgpattern

import (
	"os"
	"reflect"
	"testing"
)

func TestValidatePattern_RejectsFlagAndControlInjection(t *testing.T) {
	malicious := []struct {
		name      string
		specifier string
	}{
		{"single dash", "-"},
		{"double dash", "--"},
		{"format flag injection", "-f={{.Dir}}"},
		{"toolexec RCE flag", "-toolexec=/bin/sh"},
		{"error suppression flag", "-e"},
		{"leading space before dash", " -toolexec=/bin/sh"},
		{"tab before dash", "\t-f={{.Dir}}"},
		{"newline control char", "./...\n-f={{.Dir}}"},
		{"carriage return control char", "./...\r"},
		{"NUL byte", "./...\x00"},
		{"DEL control char", "./...\x7f"},
		{"whitespace only", "   "},
	}

	for _, tc := range malicious {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidatePattern(tc.specifier); err == nil {
				t.Errorf("ValidatePattern(%q) = nil, expected error", tc.specifier)
			}
			if _, err := ListPackages(tc.specifier); err == nil {
				t.Errorf("ListPackages(%q) = nil error, expected rejection", tc.specifier)
			}
		})
	}
}

func TestBuildListArgs_UsesEndOfFlagsSeparator(t *testing.T) {
	gotEmpty, err := buildListArgs("")
	if err != nil {
		t.Fatalf("buildListArgs(\"\") failed: %v", err)
	}
	wantEmpty := []string{"list", "-json"}
	if !reflect.DeepEqual(gotEmpty, wantEmpty) {
		t.Errorf("buildListArgs(\"\") = %v, want %v", gotEmpty, wantEmpty)
	}

	gotPkg, err := buildListArgs("./...")
	if err != nil {
		t.Fatalf("buildListArgs(\"./...\") failed: %v", err)
	}
	wantPkg := []string{"list", "-json", "--", "./..."}
	if !reflect.DeepEqual(gotPkg, wantPkg) {
		t.Errorf("buildListArgs(\"./...\") = %v, want %v", gotPkg, wantPkg)
	}
}

func TestListPackages_ValidPatterns(t *testing.T) {
	origDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd failed: %v", err)
	}
	if err := os.Chdir("../.."); err != nil {
		t.Fatalf("Chdir to repo root failed: %v", err)
	}
	defer func() { _ = os.Chdir(origDir) }()

	for _, spec := range []string{"", ".", "./testdata/"} {
		pkgs, err := ListPackages(spec)
		if err != nil {
			t.Errorf("ListPackages(%q) failed: %v", spec, err)
			continue
		}
		if len(pkgs) == 0 {
			t.Errorf("ListPackages(%q) returned 0 packages", spec)
		}
	}
}
