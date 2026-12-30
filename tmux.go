package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Session is one tmux session, described by its currently active pane.
type Session struct {
	Name    string
	PaneID  string
	Command string // pane_current_command of the active pane
	Path    string // pane_current_path of the active pane
	ID      int    // numeric part of session_id; increases with creation
}

// fieldSep separates the fields of sessionFormat. Not a tab: some tmux builds
// print control characters in format output as "_".
const fieldSep = "␞"

var sessionFormat = strings.Join([]string{"#{session_name}", "#{pane_id}", "#{pane_current_command}", "#{pane_current_path}", "#{session_id}"}, fieldSep)

// parseSessions parses `tmux list-sessions -F sessionFormat` output into tab
// order: creation order, which is also the order #{S:} loops in the status bar.
// list-sessions itself sorts by name.
func parseSessions(out string) []Session {
	var sessions []Session
	for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		f := strings.Split(line, fieldSep)
		if len(f) != 5 {
			continue
		}
		id, _ := strconv.Atoi(strings.TrimPrefix(f[4], "$"))
		sessions = append(sessions, Session{Name: f[0], PaneID: f[1], Command: f[2], Path: f[3], ID: id})
	}
	sort.SliceStable(sessions, func(i, j int) bool { return sessions[i].ID < sessions[j].ID })
	return sessions
}

// Tmux runs tmux commands against the default server.
type Tmux struct{}

func (Tmux) run(args ...string) (string, error) {
	var stdout, stderr bytes.Buffer
	// -u: treat the output as UTF-8 whatever the locale, or tmux may print
	// glyphs and separators as "_"
	cmd := exec.Command("tmux", append([]string{"-u"}, args...)...)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("tmux %s: %s", args[0], msg)
	}
	return stdout.String(), nil
}

// Sessions lists sessions in tab order; none when no server is running.
func (t Tmux) Sessions() ([]Session, error) {
	out, err := t.run("list-sessions", "-F", sessionFormat)
	if err != nil {
		if strings.Contains(err.Error(), "no server running") || strings.Contains(err.Error(), "error connecting") {
			return nil, nil
		}
		return nil, err
	}
	return parseSessions(out), nil
}

// Capture returns the visible text of a pane, without colors.
func (t Tmux) Capture(paneID string) (string, error) {
	return t.run("capture-pane", "-p", "-t", paneID)
}

// NewShellSession creates a detached session in dir and, if command is set,
// types it into the session's shell, so the shell survives when it exits.
func (t Tmux) NewShellSession(name, dir, command string) error {
	if _, err := t.run("new-session", "-d", "-s", name, "-c", dir); err != nil {
		return err
	}
	if command != "" {
		_, err := t.run("send-keys", "-t", "="+name+":", command, "Enter")
		return err
	}
	return nil
}

// HasSession reports whether a session with exactly this name exists.
func (t Tmux) HasSession(name string) bool {
	_, err := t.run("has-session", "-t", "="+name)
	return err == nil
}

// SetBadge stores a status glyph and color on a session as the user options
// @agent_glyph and @agent_color, which the status bar tabs render. An empty
// glyph removes them.
func (t Tmux) SetBadge(name, glyph, color string) error {
	target := "=" + name + ":"
	var err error
	if glyph == "" {
		_, err = t.run("set-option", "-q", "-u", "-t", target, "@agent_glyph", ";",
			"set-option", "-q", "-u", "-t", target, "@agent_color")
	} else {
		_, err = t.run("set-option", "-q", "-t", target, "@agent_glyph", glyph, ";",
			"set-option", "-q", "-t", target, "@agent_color", color)
	}
	return err
}

// ClientSession is the session a client is currently showing.
func (t Tmux) ClientSession(client string) (string, error) {
	args := []string{"display-message", "-p"}
	if client != "" {
		args = append(args, "-c", client)
	}
	out, err := t.run(append(args, "#{client_session}")...)
	return strings.TrimSpace(out), err
}

// SwitchClient moves a specific client (or the current one) to a session.
func (t Tmux) SwitchClient(client, name string) error {
	args := []string{"switch-client"}
	if client != "" {
		args = append(args, "-c", client)
	}
	_, err := t.run(append(args, "-t", "="+name)...)
	return err
}

// Cycle moves client to the next (delta 1) or previous (delta -1) session in
// tab order.
func (t Tmux) Cycle(client string, delta int) error {
	sessions, err := t.Sessions()
	if err != nil {
		return err
	}
	current, err := t.ClientSession(client)
	if err != nil {
		return err
	}
	target := cycle(sessions, current, delta)
	if target == "" || target == current {
		return nil
	}
	return t.SwitchClient(client, target)
}

// cycle returns the session delta steps from current, wrapping around.
func cycle(sessions []Session, current string, delta int) string {
	n := len(sessions)
	if n == 0 {
		return ""
	}
	for i, s := range sessions {
		if s.Name == current {
			return sessions[((i+delta)%n+n)%n].Name
		}
	}
	return sessions[0].Name
}

// SetGlobalIfChanged sets a global user option, skipping the write when the
// value is already current.
func (t Tmux) SetGlobalIfChanged(option, value string) error {
	cur, err := t.run("show-options", "-gqv", option)
	if err == nil && strings.TrimSuffix(cur, "\n") == value {
		return nil
	}
	_, err = t.run("set-option", "-g", option, value)
	return err
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, strings.TrimPrefix(p, "~"))
		}
	}
	return p
}

func tildePath(p string) string {
	if home, err := os.UserHomeDir(); err == nil && (p == home || strings.HasPrefix(p, home+"/")) {
		return "~" + strings.TrimPrefix(p, home)
	}
	return p
}
