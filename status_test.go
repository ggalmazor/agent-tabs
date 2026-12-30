package main

import (
	"strings"
	"testing"
)

func TestDetectStatus(t *testing.T) {
	prompt := "────\n❯ \n────\n  api main\n  ⏵⏵ auto mode on (shift+tab to cycle)\n"
	cases := []struct {
		name, cmd, content string
		want               Status
	}{
		{"idle shell", "bash", "$ ", StatusShell},
		{"other program", "nvim", "", StatusRunning},
		{"claude working", "claude", "✶ Grooving… (2m 21s · ↓ 3.6k tokens)\n" + prompt, StatusWorking},
		{"claude esc hint", "claude", "· Thinking… (esc to interrupt)\n", StatusWorking},
		{"claude done", "claude", "✻ Cogitated for 4m 1s · done 5:19 PM\n" + prompt, StatusIdle},
		{"claude permission", "claude", "Do you want to proceed?\n❯ 1. Yes\n  2. No\n", StatusWaiting},
		{"old working line scrolled away", "claude", "✶ Grooving… (1s · ↓ 3 tokens)\n" + repeat("output\n", 40) + prompt, StatusIdle},
	}
	for _, c := range cases {
		if got := detectStatus(c.cmd, c.content); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestParseSessions(t *testing.T) {
	// list-sessions sorts by name ("20" before "PR"); we want creation order ($ id)
	row := func(f ...string) string { return strings.Join(f, fieldSep) + "\n" }
	out := row("20", "%21", "bash", "/home/u", "$20") + "bad line\n" + row("PR", "%19", "claude", "/home/u/src/api", "$18")
	got := parseSessions(out)
	if len(got) != 2 {
		t.Fatalf("got %d sessions, want 2", len(got))
	}
	want := Session{Name: "PR", PaneID: "%19", Command: "claude", Path: "/home/u/src/api", ID: 18}
	if got[0] != want {
		t.Errorf("got %+v, want %+v", got[0], want)
	}
	if got[1].Name != "20" || got[1].Command != "bash" {
		t.Errorf("second session parsed wrong: %+v", got[1])
	}
}

func repeat(s string, n int) string {
	out := ""
	for range n {
		out += s
	}
	return out
}

func TestCycle(t *testing.T) {
	tabs := []Session{{Name: "api"}, {Name: "web"}, {Name: "docs"}}
	cases := []struct {
		current string
		delta   int
		want    string
	}{
		{"api", 1, "web"},
		{"web", 1, "docs"},
		{"docs", 1, "api"},  // wraps to the leftmost tab
		{"api", -1, "docs"}, // wraps backwards
		{"web", -1, "api"},
		{"gone", 1, "api"},
	}
	for _, c := range cases {
		if got := cycle(tabs, c.current, c.delta); got != c.want {
			t.Errorf("cycle(%s, %d) = %s, want %s", c.current, c.delta, got, c.want)
		}
	}
	if cycle(nil, "x", 1) != "" {
		t.Error("empty list should give no target")
	}
}

func TestTerminalArgs(t *testing.T) {
	if got := terminalArgs(true, false); len(got) != 1 || got[0] != "attach-session" {
		t.Errorf("first terminal should attach, got %v", got)
	}
	if got := terminalArgs(true, true); len(got) != 1 || got[0] != "new-session" {
		t.Errorf("later terminals should start a new session, got %v", got)
	}
	if got := terminalArgs(false, false); len(got) != 1 || got[0] != "new-session" {
		t.Errorf("no sessions should start one, got %v", got)
	}
}

func TestStatusSummary(t *testing.T) {
	got := statusSummary(map[string]Status{"a": StatusWorking, "b": StatusWaiting, "c": StatusWorking, "d": StatusShell})
	if want := "#[fg=magenta]◆ 1  #[fg=yellow]● 2"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := statusSummary(map[string]Status{"a": StatusIdle}); got != "" {
		t.Errorf("nothing to report should be empty, got %q", got)
	}
}

func TestStatusSummaryCountsErrorsFirst(t *testing.T) {
	got := statusSummary(map[string]Status{"a": StatusError, "b": StatusWorking})
	if want := "#[fg=red]✗ 1  #[fg=yellow]● 1"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestFromHC(t *testing.T) {
	cases := map[string]Status{
		"working": StatusWorking, "blocked": StatusWaiting, "idle": StatusIdle,
		"done": StatusIdle, "error": StatusError, "": StatusRunning,
	}
	for in, want := range cases {
		if got := fromHC(in); got != want {
			t.Errorf("fromHC(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestSessionStatusesPrefersHC(t *testing.T) {
	sessions := []Session{
		{Name: "api-fc1", PaneID: "%1", Command: "hc"}, // an hct view
		{Name: "web", PaneID: "%2", Command: "claude"}, // a plain tmux agent
		{Name: "notes", PaneID: "%3", Command: "zsh"},  // a shell
		{Name: "orphan", PaneID: "%4", Command: "hc"},  // a view whose terminal is gone
	}
	captured := map[string]bool{}
	capture := func(pane string) string {
		captured[pane] = true
		return "Do you want to proceed?\n❯ 1. Yes\n"
	}
	got := sessionStatuses(sessions, map[string]string{"api-fc1": "blocked"}, capture)
	want := map[string]Status{"api-fc1": StatusWaiting, "web": StatusWaiting, "notes": StatusShell, "orphan": StatusRunning}
	for name, st := range want {
		if got[name] != st {
			t.Errorf("%s: got %v, want %v", name, got[name], st)
		}
	}
	if captured["%1"] || captured["%3"] || captured["%4"] {
		t.Errorf("only agent panes hc doesn't know should be read, read %v", captured)
	}
}

func TestBadge(t *testing.T) {
	if g, _ := StatusShell.Badge(); g != "" {
		t.Error("shells get no badge")
	}
	if g, c := StatusWaiting.Badge(); g != "◆" || c != "magenta" {
		t.Errorf("needs input badge: %s %s", g, c)
	}
}
