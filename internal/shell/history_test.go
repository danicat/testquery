package shell

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestHistoryFilePath_PrivateLocationAndMode(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	t.Setenv("XDG_CONFIG_HOME", tmp)

	path, err := historyFilePath()
	if err != nil {
		t.Fatalf("historyFilePath: %v", err)
	}
	if strings.Contains(path, "/tmp/testquery-history") {
		t.Fatalf("history path must not use /tmp/testquery-history: %s", path)
	}
	if filepath.Base(path) != "history" {
		t.Fatalf("unexpected history filename: %s", path)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat history file: %v", err)
	}
	if runtime.GOOS != "windows" {
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("history file mode = %o, want 0600", perm)
		}
		dirInfo, err := os.Stat(filepath.Dir(path))
		if err != nil {
			t.Fatalf("stat history dir: %v", err)
		}
		if dirPerm := dirInfo.Mode().Perm(); dirPerm != 0o700 {
			t.Fatalf("history dir mode = %o, want 0700", dirPerm)
		}
	}
}
