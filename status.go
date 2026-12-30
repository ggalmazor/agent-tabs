package main

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

// Status is how a session is doing.
type Status int

const (
	StatusShell   Status = iota // an idle shell, or nothing known
	StatusRunning               // some non-agent program is running
	StatusIdle                  // an agent waiting for your next prompt
	StatusWorking               // an agent busy on a turn
	StatusWaiting               // an agent blocked on a question or permission
	StatusError                 // an agent reported an error
)

func (s Status) String() string {
	return [...]string{"shell", "running", "idle", "working", "needs input", "error"}[s]
}

// Badge is the glyph and tmux color the status bar shows for a status. Shells
// and plain programs get none, so the bar stays quiet for them.
func (s Status) Badge() (glyph, color string) {
	switch s {
	case StatusIdle:
		return "○", "green"
	case StatusWorking:
		return "●", "yellow"
	case StatusWaiting:
		return "◆", "magenta"
	case StatusError:
		return "✗", "red"
	}
	return "", ""
}

// fromHC maps the status an agent reports to hc (herdr-core) onto ours.
func fromHC(s string) Status {
	switch s {
	case "working":
		return StatusWorking
	case "blocked":
		return StatusWaiting
	case "idle", "done":
		return StatusIdle
	case "error":
		return StatusError
	}
	return StatusRunning
}

var shells = map[string]bool{"bash": true, "zsh": true, "fish": true, "sh": true, "nu": true}

var agents = map[string]bool{"claude": true, "codex": true, "opencode": true, "pi": true, "aider": true}

var (
	// "✶ Grooving… (2m 21s · ↓ 3.6k tokens)" or "... esc to interrupt"
	workingRe = regexp.MustCompile(`…\s*\(.*(tokens|esc to interrupt)|esc to interrupt`)
	// permission prompts and multiple choice questions
	waitingRe = regexp.MustCompile(`Do you want to|Would you like to|❯\s*1\.\s`)
)

// isAgent reports whether a pane's command is an agent whose screen is worth
// reading.
func isAgent(command string) bool {
	cmd := filepath.Base(command)
	return agents[cmd] || strings.HasPrefix(cmd, "claude")
}

// detectStatus guesses a pane's status from its current command and plain
// text. It is the fallback for sessions hc doesn't know about.
func detectStatus(command, content string) Status {
	cmd := filepath.Base(command)
	if shells[cmd] {
		return StatusShell
	}
	if !isAgent(cmd) {
		return StatusRunning
	}
	tail := lastLines(content, 30)
	switch {
	case waitingRe.MatchString(tail):
		return StatusWaiting
	case workingRe.MatchString(tail):
		return StatusWorking
	default:
		return StatusIdle
	}
}

// lastLines returns the last n non-blank lines of s.
func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n "), "\n")
	var kept []string
	for i := len(lines) - 1; i >= 0 && len(kept) < n; i-- {
		if strings.TrimSpace(lines[i]) != "" {
			kept = append(kept, lines[i])
		}
	}
	for i, j := 0, len(kept)-1; i < j; i, j = i+1, j-1 {
		kept[i], kept[j] = kept[j], kept[i]
	}
	return strings.Join(kept, "\n")
}

// statusSummary is the status bar's right-hand count of sessions that need
// attention, in tmux style syntax, e.g. "#[fg=magenta]◆ 1  #[fg=yellow]● 2".
// Empty when nothing is waiting, working or failing.
func statusSummary(statuses map[string]Status) string {
	var counts [StatusError + 1]int
	for _, st := range statuses {
		counts[st]++
	}
	var parts []string
	for _, st := range []Status{StatusError, StatusWaiting, StatusWorking} {
		if counts[st] > 0 {
			glyph, color := st.Badge()
			parts = append(parts, fmt.Sprintf("#[fg=%s]%s %d", color, glyph, counts[st]))
		}
	}
	return strings.Join(parts, "  ")
}

// sessionStatuses works out every session's status: from hc when the
// session views an hc terminal (hcStatus is keyed by tmux session name), from
// the screen otherwise.
func sessionStatuses(sessions []Session, hcStatus map[string]string, capture func(paneID string) string) map[string]Status {
	out := make(map[string]Status, len(sessions))
	for _, s := range sessions {
		if st, ok := hcStatus[s.Name]; ok {
			out[s.Name] = fromHC(st)
			continue
		}
		content := ""
		if isAgent(s.Command) {
			content = capture(s.PaneID)
		}
		out[s.Name] = detectStatus(s.Command, content)
	}
	return out
}

// publish computes every session's status and stores it in tmux for the
// status bar: a badge on each session and the global @agent_summary.
func publish(t Tmux, h HC) error {
	sessions, err := t.Sessions()
	if err != nil || len(sessions) == 0 {
		return err
	}
	capture := func(pane string) string {
		out, _ := t.Capture(pane)
		return out
	}
	statuses := sessionStatuses(sessions, h.Statuses(), capture)
	for _, s := range sessions {
		glyph, color := statuses[s.Name].Badge()
		_ = t.SetBadge(s.Name, glyph, color)
	}
	return t.SetGlobalIfChanged("@agent_summary", statusSummary(statuses))
}
