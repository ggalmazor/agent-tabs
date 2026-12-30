package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sampleConfig = `# comment
[agent work]
label   = Claude (work)
command = CLAUDE_CONFIG_DIR=~/.claude-work claude --flag

[agent cx]
command = codex --no-daemon

[agent sh]
label = Plain shell

[template review]
label   = PR review
ask     = PR
hint    = 123 or a PR URL
name    = pr-{refnum}
command = {agent} 'Review PR #{refnum}'

[template planner]
label         = planner
dir           = ~/work
name          = planner
command.claude = {agent} -n {name} '/plan-week'
command.codex  = SKILL_DIR="$HOME/skills/plan-week" {agent} '$plan-week'
`

func TestParseConfig(t *testing.T) {
	c, err := parseConfig(strings.NewReader(sampleConfig))
	if err != nil {
		t.Fatal(err)
	}
	wantAgents := []Agent{
		{"work", "Claude (work)", "CLAUDE_CONFIG_DIR=~/.claude-work claude --flag", "claude"},
		{"cx", "cx", "codex --no-daemon", "codex"},
		{"sh", "Plain shell", "", ""},
	}
	if len(c.Agents) != len(wantAgents) {
		t.Fatalf("got %d agents: %+v", len(c.Agents), c.Agents)
	}
	for i, w := range wantAgents {
		if c.Agents[i] != w {
			t.Errorf("agent %d: got %+v, want %+v", i, c.Agents[i], w)
		}
	}
	if len(c.Templates) != 2 {
		t.Fatalf("got %d templates", len(c.Templates))
	}
	r := c.Templates[0]
	if r.Label != "PR review" || r.Ask != "PR" || r.Hint != "123 or a PR URL" || r.Name != "pr-{refnum}" || r.Commands[""] != "{agent} 'Review PR #{refnum}'" {
		t.Errorf("review template: %+v", r)
	}
	if s := c.Templates[1]; s.Dir != "~/work" || len(s.Commands) != 2 {
		t.Errorf("planner template: %+v", s)
	}
}

func TestParseConfigErrors(t *testing.T) {
	for _, in := range []string{
		"label = outside\n",
		"[agent bad tag!]\n",
		"[thing x]\n",
		"[agent a]\nnope\n",
		"[agent a]\ncolour = red\n",
		"[template t]\nlabel = no command\n",
	} {
		if _, err := parseConfig(strings.NewReader(in)); err == nil {
			t.Errorf("%q should be an error", in)
		}
	}
}

func TestTemplateCommandByKind(t *testing.T) {
	c, _ := parseConfig(strings.NewReader(sampleConfig))
	work, cx, sh := c.Agents[0], c.Agents[1], c.Agents[2]
	review, planner := c.Templates[0], c.Templates[1]
	if cmd, ok := planner.command(work); !ok || cmd != "{agent} -n {name} '/plan-week'" {
		t.Errorf("claude kind: %q %v", cmd, ok)
	}
	if cmd, ok := planner.command(cx); !ok || !strings.Contains(cmd, "'$plan-week'") {
		t.Errorf("codex kind: %q %v", cmd, ok)
	}
	if _, ok := review.command(sh); ok {
		t.Error("a plain shell only goes with the plain template")
	}
	if cmd, ok := plainTemplate.command(sh); !ok || cmd != "" {
		t.Errorf("plain template with a shell: %q %v", cmd, ok)
	}
	if got := c.agentsFor(review); len(got) != 2 {
		t.Errorf("review should offer the two agents, got %v", got)
	}
	if got := c.agentsFor(plainTemplate); len(got) != 3 {
		t.Errorf("the plain template offers every agent, got %v", got)
	}
	if got := c.templates(); got[0].Label != plainTemplate.Label || len(got) != 3 {
		t.Errorf("plain template should come first, got %v", got)
	}
}

func TestPlannerOnlyForKindsItKnows(t *testing.T) {
	c, _ := parseConfig(strings.NewReader("[agent o]\ncommand = opencode\n[template s]\ncommand.claude = {agent}\n"))
	if got := c.agentsFor(c.Templates[0]); len(got) != 0 {
		t.Errorf("opencode has no command in this template, got %v", got)
	}
}

func TestGuessKind(t *testing.T) {
	cases := map[string]string{
		"claude":                     "claude",
		"claude-work-one":            "claude",
		"/usr/bin/codex --no-daemon": "codex",
		"FOO=1 BAR=2 claude --x":     "claude",
		"opencode":                   "opencode",
		"my-agent run":               "my-agent",
		"":                           "",
	}
	for in, want := range cases {
		if got := guessKind(in); got != want {
			t.Errorf("guessKind(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestExpand(t *testing.T) {
	v := vars{agent: "claude", name: "pr-12", folder: "api", tag: "fc1", ref: "https://github.com/o/r/pull/12/files"}
	got, err := expand("{agent} -n {name} 'Review PR #{refnum} in {folder} ({tag}): {ref}'", v)
	if err != nil {
		t.Fatal(err)
	}
	if want := "claude -n pr-12 'Review PR #12 in api (fc1): https://github.com/o/r/pull/12/files'"; got != want {
		t.Errorf("got %q", got)
	}
	for _, ref := range []string{"12", "#12"} {
		if got, _ := expand("{refnum}", vars{ref: ref}); got != "12" {
			t.Errorf("%q: got %q", ref, got)
		}
	}
	if _, err := expand("{refnum}", vars{ref: "main"}); err == nil {
		t.Error("a ref without a number can't fill {refnum}")
	}
}

func TestLoadConfigDefaults(t *testing.T) {
	got, err := loadConfig(filepath.Join(t.TempDir(), "nope"))
	if err != nil || len(got.Agents) != len(defaultConfig.Agents) {
		t.Errorf("missing file should give the defaults, got %v %v", got, err)
	}
	only := filepath.Join(t.TempDir(), "config")
	os.WriteFile(only, []byte("[template t]\ncommand = {agent} x\n"), 0o644)
	got, err = loadConfig(only)
	if err != nil || len(got.Agents) != len(defaultConfig.Agents) || len(got.Templates) != 1 {
		t.Errorf("templates without agents should keep the default agents, got %+v %v", got, err)
	}
}

func TestConfigPathUsesXDG(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/cfg")
	if got := configPath(); got != "/cfg/agent-tabs/config" {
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
