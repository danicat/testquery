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
	"bytes"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
)

// ValidatePattern rejects package patterns that could be parsed as go list flags.
func ValidatePattern(specifier string) error {
	if specifier == "" {
		return nil
	}
	if strings.HasPrefix(specifier, "-") {
		return fmt.Errorf("invalid package pattern %q: package patterns must not start with '-'", specifier)
	}
	for _, r := range specifier {
		if r == 0 || r < 0x20 || r == 0x7f {
			return fmt.Errorf("invalid package pattern %q: contains control characters", specifier)
		}
	}
	return nil
}

// ListPackages returns a list of packages matching the given specifier.
func ListPackages(specifier string) ([]string, error) {
	if err := ValidatePattern(specifier); err != nil {
		return nil, err
	}
	args := []string{"list", "-json"}
	if specifier != "" {
		args = append(args, "--", specifier)
	}

	cmd := exec.Command("go", args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("failed to list packages: %w, stderr: %s", err, stderr.String())
	}

	var packages []string
	decoder := json.NewDecoder(&stdout)
	for decoder.More() {
		var pkg struct {
			Dir string
		}
		if err := decoder.Decode(&pkg); err != nil {
			return nil, fmt.Errorf("failed to decode package json: %w", err)
		}
		packages = append(packages, pkg.Dir)
	}

	return packages, nil
}
