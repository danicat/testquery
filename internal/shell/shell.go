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
	"context"
	"database/sql"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/chzyer/readline"
	"github.com/danicat/testquery/internal/query"
)

func historyFilePath() (string, error) {
	configDir, err := os.UserConfigDir()
	if err != nil || configDir == "" {
		return "", fmt.Errorf("failed to resolve user config directory: %w", err)
	}

	dir := filepath.Join(configDir, "testquery")
	if info, err := os.Lstat(dir); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("refusing to use symlinked history directory %q", dir)
		}
		if !info.IsDir() {
			return "", fmt.Errorf("history directory path %q is not a directory", dir)
		}
	} else if !os.IsNotExist(err) {
		return "", fmt.Errorf("failed to stat history directory %q: %w", dir, err)
	}

	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("failed to create history directory %q: %w", dir, err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return "", fmt.Errorf("failed to secure history directory %q: %w", dir, err)
	}

	histPath := filepath.Join(dir, "history")
	if info, err := os.Lstat(histPath); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("refusing to use symlinked history file %q", histPath)
		}
		if info.IsDir() {
			return "", fmt.Errorf("history file path %q is a directory", histPath)
		}
	} else if !os.IsNotExist(err) {
		return "", fmt.Errorf("failed to stat history file %q: %w", histPath, err)
	}

	f, err := os.OpenFile(histPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return "", fmt.Errorf("failed to open history file %q: %w", histPath, err)
	}
	chmodErr := f.Chmod(0o600)
	closeErr := f.Close()
	if chmodErr != nil {
		return "", fmt.Errorf("failed to secure history file %q: %w", histPath, chmodErr)
	}
	if closeErr != nil {
		return "", fmt.Errorf("failed to close history file %q: %w", histPath, closeErr)
	}

	return histPath, nil
}

func Prompt(ctx context.Context, db *sql.DB, r io.Reader, w io.Writer) error {
	histPath, err := historyFilePath()
	if err != nil {
		return fmt.Errorf("failed to prepare shell history: %w", err)
	}

	rl, err := readline.NewEx(&readline.Config{
		Prompt:                 "> ",
		HistoryFile:            histPath,
		DisableAutoSaveHistory: true,
		Stdin:                  io.NopCloser(r),
		Stdout:                 w,
	})
	if err != nil {
		return fmt.Errorf("failed to create readline instance: %w", err)
	}
	defer func() { _ = rl.Close() }()

	var cmds []string
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		line, err := rl.Readline()
		if err != nil {
			if err == readline.ErrInterrupt {
				if len(cmds) == 0 {
					return nil
				}
				cmds = cmds[:0]
				continue
			} else if err == io.EOF {
				return nil
			}
			return fmt.Errorf("failed to read line: %w", err)
		}

		line = strings.TrimSpace(line)
		if len(line) == 0 {
			continue
		}

		cmds = append(cmds, line)
		if !strings.HasSuffix(line, ";") {
			rl.SetPrompt(">>> ")
			continue
		}

		cmd := strings.Join(cmds, " ")
		cmds = cmds[:0]
		rl.SetPrompt("> ")
		_ = rl.SaveHistory(cmd)
		_ = os.Chmod(histPath, 0o600)

		if err = query.Execute(w, db, cmd, "table"); err != nil {
			_, _ = fmt.Fprintf(w, "ERROR: %v\n", err)
		}

	}
}
