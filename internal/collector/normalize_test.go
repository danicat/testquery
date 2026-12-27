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
	"os"
	"path/filepath"
	"testing"
)

func TestResolveFileOnDisk_SkipsHiddenAndVendorAndStopsEarly(t *testing.T) {
	root := t.TempDir()
	for _, rel := range []string{".git", "vendor", "pkg_a", "pkg_z"} {
		if err := os.MkdirAll(filepath.Join(root, rel), 0755); err != nil {
			t.Fatalf("MkdirAll(%s) failed: %v", rel, err)
		}
	}
	for _, rel := range []string{".git/target.go", "vendor/target.go", "pkg_a/target.go", "pkg_z/target.go"} {
		if err := os.WriteFile(filepath.Join(root, rel), []byte("package p\n"), 0644); err != nil {
			t.Fatalf("WriteFile(%s) failed: %v", rel, err)
		}
	}

	mc := &moduleContext{projectRoot: evalSymlinksClean(root), modulePath: "example.com/mod"}
	got, err := mc.resolveFileOnDisk("target.go")
	if err != nil {
		t.Fatalf("resolveFileOnDisk failed: %v", err)
	}
	want := filepath.Join(mc.projectRoot, "pkg_a", "target.go")
	if got != want {
		t.Errorf("resolveFileOnDisk(\"target.go\") = %q, want first non-hidden/non-vendor match %q", got, want)
	}
}
