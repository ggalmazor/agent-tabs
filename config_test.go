package main

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseAgents(t *testing.T) {
	in := `# comment

fc1  | Claude (work) | claude-wrapper --flag
sh   | Plain shell   |
pipe | Pipe          | sh -c 'a | b'
bare | 
`
	got, err := parseAgents(bufio.NewScanner(strings.NewReader(in)))
	if err != nil {
		t.Fatal(err)
	}
	want := []Agent{
		{"fc1", "Claude (work)", "claude-wrapper --flag"},
		{"sh", "Plain shell", ""},
		{"pipe", "Pipe", "sh -c 'a | b'"},
		{"bare", "bare", ""},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d agents, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("agent %d: got %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestParseAgentsErrors(t *testing.T) {
	for _, in := range []string{"just a tag\n", "bad tag! | Label | cmd\n"} {
		if _, err := parseAgents(bufio.NewScanner(strings.NewReader(in))); err == nil {
			t.Errorf("%q should be an error", in)
		}
	}
}

func TestLoadAgentsDefaultsWhenMissing(t *testing.T) {
	got, err := loadAgents(filepath.Join(t.TempDir(), "nope"))
	if err != nil || len(got) != len(defaultAgents) {
		t.Errorf("missing file should give the defaults, got %v %v", got, err)
	}
	empty := filepath.Join(t.TempDir(), "agents")
	os.WriteFile(empty, []byte("# only comments\n"), 0o644)
	if got, _ := loadAgents(empty); len(got) != len(defaultAgents) {
		t.Errorf("file without agents should give the defaults, got %v", got)
	}
}

func TestAgentsPathUsesXDG(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/cfg")
	if got := agentsPath(); got != "/cfg/agent-tabs/agents" {
		t.Errorf("got %s", got)
	}
}

func TestSessionName(t *testing.T) {
	if got := sessionName("/src/my.app", "fc1", nil); got != "my-app-fc1" {
		t.Errorf("got %s", got)
	}
	if got := sessionName("/src/api", "fc1", []string{"api-fc1", "api-fc1-2"}); got != "api-fc1-3" {
		t.Errorf("got %s", got)
	}
	if got := cleanName("  my session!  "); got != "my-session" {
		t.Errorf("got %s", got)
	}
}
