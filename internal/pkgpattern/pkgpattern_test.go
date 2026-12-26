package pkgpattern

import (
	"strings"
	"testing"
)

func TestValidatePattern_RejectsFlagInjection(t *testing.T) {
	bad := []string{
		"-toolexec=/bin/sh",
		"-f",
		"--help",
		"-mod=readonly",
		"foo\x00bar",
		"foo\nbar",
	}
	for _, pat := range bad {
		if err := ValidatePattern(pat); err == nil {
			t.Errorf("ValidatePattern(%q) = nil, want error", pat)
		}
		if _, err := ListPackages(pat); err == nil {
			t.Errorf("ListPackages(%q) = nil, want error", pat)
		} else if !strings.Contains(err.Error(), "invalid package pattern") {
			t.Errorf("ListPackages(%q) error = %q, want invalid package pattern", pat, err.Error())
		}
	}
}

func TestValidatePattern_AllowsValidPatterns(t *testing.T) {
	good := []string{"", ".", "./...", "github.com/danicat/testquery/..."}
	for _, pat := range good {
		if err := ValidatePattern(pat); err != nil {
			t.Errorf("ValidatePattern(%q) unexpected error: %v", pat, err)
		}
	}
}
