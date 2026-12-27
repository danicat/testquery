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
	"runtime/debug"
	"testing"
)

func TestResolveVersion(t *testing.T) {
	tests := []struct {
		name     string
		injected string
		info     *debug.BuildInfo
		want     string
	}{
		{
			name:     "ldflags injected version takes precedence over build info",
			injected: "v0.4.0",
			info: &debug.BuildInfo{
				Main: debug.Module{Version: "v0.3.0"},
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: "906e1e95d48287a2450239b3057a7dea876419ab"},
				},
			},
			want: "v0.4.0",
		},
		{
			name:     "ldflags injected version trims surrounding whitespace",
			injected: "  v0.3.0-1-g906e1e9  ",
			info:     nil,
			want:     "v0.3.0-1-g906e1e9",
		},
		{
			name:     "go install module version used when ldflags unset",
			injected: "",
			info: &debug.BuildInfo{
				Main: debug.Module{Version: "v0.3.0"},
			},
			want: "v0.3.0",
		},
		{
			name:     "whitespace-only ldflags falls through to build info",
			injected: "   ",
			info: &debug.BuildInfo{
				Main: debug.Module{Version: "v0.3.1"},
			},
			want: "v0.3.1",
		},
		{
			name:     "devel build uses short vcs revision when clean",
			injected: "",
			info: &debug.BuildInfo{
				Main: debug.Module{Version: "(devel)"},
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: "906e1e95d48287a2450239b3057a7dea876419ab"},
					{Key: "vcs.modified", Value: "false"},
				},
			},
			want: "devel+906e1e9",
		},
		{
			name:     "devel build appends dirty suffix when modified",
			injected: "",
			info: &debug.BuildInfo{
				Main: debug.Module{Version: "(devel)"},
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: "906e1e95d48287a2450239b3057a7dea876419ab"},
					{Key: "vcs.modified", Value: "true"},
				},
			},
			want: "devel+906e1e9-dirty",
		},
		{
			name:     "nil build info returns devel",
			injected: "",
			info:     nil,
			want:     "devel",
		},
		{
			name:     "devel build info without vcs settings returns devel",
			injected: "",
			info: &debug.BuildInfo{
				Main: debug.Module{Version: "(devel)"},
			},
			want: "devel",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := resolveVersion(tc.injected, tc.info); got != tc.want {
				t.Errorf("resolveVersion(%q, %+v) = %q, want %q", tc.injected, tc.info, got, tc.want)
			}
		})
	}
}

func TestVersionCmdOutput(t *testing.T) {
	origVersion := Version
	defer func() { Version = origVersion }()

	Version = "v0.3.0-test"
	var buf bytes.Buffer
	versionCmd.SetOut(&buf)
	defer versionCmd.SetOut(nil)

	versionCmd.Run(versionCmd, nil)

	want := "tq version v0.3.0-test\n"
	if got := buf.String(); got != want {
		t.Errorf("versionCmd output = %q, want %q", got, want)
	}
}
