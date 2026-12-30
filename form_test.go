package main

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func key(s string) tea.KeyMsg {
	switch s {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func press(f form, keys ...string) form {
	for _, k := range keys {
		m, _ := f.Update(key(k))
		f = m.(form)
	}
	return f
}

func testForm(t *testing.T, config string) form {
	t.Helper()
	cfg, err := parseConfig(strings.NewReader(config))
	if err != nil {
		t.Fatal(err)
	}
	return newForm(Tmux{}, HC{}, cfg, t.TempDir(), false)
}

func TestFormWithoutTemplatesStartsAtAgent(t *testing.T) {
	f := testForm(t, "[agent a]\ncommand = claude\n[agent b]\ncommand = codex\n")
	if f.step != stepAgent {
		t.Fatalf("no templates: should start on the agent, got step %d", f.step)
	}
	f = press(f, "2")
	if f.step != stepDir || f.agent().Tag != "b" {
		t.Fatalf("digit should pick and move on: step %d agent %s", f.step, f.agent().Tag)
	}
	f = press(f, "esc")
	if f.step != stepAgent {
		t.Errorf("esc should go back to the agent, got step %d", f.step)
	}
}

func TestFormSkipsAgentWhenOnlyOneFits(t *testing.T) {
	f := testForm(t, "[agent a]\ncommand = claude\n[agent sh]\n[template r]\nask = PR\nname = pr-{refnum}\ncommand = {agent} review {refnum}\n")
	if f.step != stepTemplate {
		t.Fatalf("templates: should start on the template, got step %d", f.step)
	}
	f = press(f, "2") // the r template: only agent a fits (a shell doesn't)
	if f.step != stepDir || f.agent().Tag != "a" {
		t.Fatalf("one fitting agent should be chosen for you: step %d", f.step)
	}
	f = press(f, "enter") // the current folder
	if f.step != stepRef {
		t.Fatalf("a template that asks should show its field, got step %d", f.step)
	}
	f = press(f, "enter")
	if f.err == "" || f.step != stepRef {
		t.Errorf("an empty field should be refused")
	}
	f = press(f, "#", "4", "2", "enter")
	if !f.busy {
		t.Errorf("a fixed-name template should start right away, err %q", f.err)
	}
	pattern, _ := f.tmpl().command(f.agent())
	if got, _ := expand(pattern, f.vars("pr-42")); got != "claude review 42" {
		t.Errorf("command: got %q", got)
	}
}

func TestFormBackFromFirstStepQuits(t *testing.T) {
	f := testForm(t, "[agent a]\ncommand = claude\n[agent b]\ncommand = codex\n")
	if _, cmd := f.Update(key("esc")); cmd == nil {
		t.Error("esc on the first step should quit")
	}
}
