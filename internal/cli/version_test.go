package cli

import (
	"bytes"
	"runtime/debug"
	"testing"

	"progress-bar-3000/internal/config"
)

func TestVersionFlagPrintsVersionWithoutRunning(t *testing.T) {
	previous := version
	version = "v1.2.3"
	t.Cleanup(func() { version = previous })

	for _, flag := range []string{"--version", "-v"} {
		t.Run(flag, func(t *testing.T) {
			ran := false
			var stdout bytes.Buffer
			cmd := NewRootCommand(func(config.Config) error {
				ran = true
				return nil
			})
			cmd.SetOut(&stdout)
			cmd.SetErr(&bytes.Buffer{})
			cmd.SetArgs([]string{flag})

			if err := cmd.Execute(); err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if ran {
				t.Fatal("expected --version not to start the renderer")
			}
			if got, want := stdout.String(), "progress-bar-3000 v1.2.3\n"; got != want {
				t.Fatalf("expected %q, got %q", want, got)
			}
		})
	}
}

func TestResolveVersion(t *testing.T) {
	vcs := func(revision, modified string) *debug.BuildInfo {
		return &debug.BuildInfo{
			Main: debug.Module{Version: "(devel)"},
			Settings: []debug.BuildSetting{
				{Key: "vcs.revision", Value: revision},
				{Key: "vcs.modified", Value: modified},
			},
		}
	}

	tests := []struct {
		name     string
		injected string
		info     *debug.BuildInfo
		want     string
	}{
		{name: "release build stamps the tag", injected: "v0.6.3", info: vcs("a3f37d6dd8769dbb7265a686b050219d9074a63a", "false"), want: "v0.6.3"},
		{name: "go install of a tagged module", info: &debug.BuildInfo{Main: debug.Module{Version: "v0.6.3"}}, want: "v0.6.3"},
		{name: "checkout build names its commit", info: vcs("a3f37d6dd8769dbb7265a686b050219d9074a63a", "false"), want: "devel a3f37d6dd876"},
		{name: "dirty checkout build says so", info: vcs("a3f37d6dd8769dbb7265a686b050219d9074a63a", "true"), want: "devel a3f37d6dd876-dirty"},
		{name: "no build info at all", info: nil, want: "devel"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := resolveVersion(tc.injected, tc.info); got != tc.want {
				t.Fatalf("expected %q, got %q", tc.want, got)
			}
		})
	}
}
