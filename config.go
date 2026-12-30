package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Agent is one choice in the new-session form.
type Agent struct {
	Tag     string // goes into session names: <folder>-<tag>
	Label   string // shown in the form
	Command string // run in the chosen folder; empty starts a plain shell
}

// defaultAgents are used when there is no agents file.
var defaultAgents = []Agent{
	{Tag: "claude", Label: "Claude Code", Command: "claude"},
	{Tag: "codex", Label: "Codex", Command: "codex"},
	{Tag: "sh", Label: "Shell"},
}

// agentsPath is the private agents file: $XDG_CONFIG_HOME/agent-tabs/agents,
// or ~/.config/agent-tabs/agents. It lives outside the repository.
func agentsPath() string {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "agent-tabs", "agents")
}

// loadAgents reads the agents file, falling back to defaultAgents when it is
// missing. A file that exists but has a bad line is an error.
func loadAgents(path string) ([]Agent, error) {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return defaultAgents, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	agents, err := parseAgents(bufio.NewScanner(f))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(agents) == 0 {
		return defaultAgents, nil
	}
	return agents, nil
}

var tagRe = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// parseAgents reads lines of "TAG | LABEL | COMMAND". Blank lines and lines
// starting with # are skipped. COMMAND may be empty (a plain shell) and may
// itself contain "|", since it is everything after the second separator.
func parseAgents(sc *bufio.Scanner) ([]Agent, error) {
	var out []Agent
	n := 0
	for sc.Scan() {
		n++
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.SplitN(line, "|", 3)
		if len(f) < 2 {
			return nil, fmt.Errorf("line %d: want TAG | LABEL | COMMAND", n)
		}
		a := Agent{Tag: strings.TrimSpace(f[0]), Label: strings.TrimSpace(f[1])}
		if len(f) == 3 {
			a.Command = strings.TrimSpace(f[2])
		}
		if !tagRe.MatchString(a.Tag) {
			return nil, fmt.Errorf("line %d: tag %q may only use letters, digits, - and _", n, a.Tag)
		}
		if a.Label == "" {
			a.Label = a.Tag
		}
		out = append(out, a)
	}
	return out, sc.Err()
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

// sessionName proposes "<folder>-<tag>", made unique against taken names by
// adding -2, -3, ...
func sessionName(dir, tag string, taken []string) string {
	base := unsafeName.ReplaceAllString(filepath.Base(dir)+"-"+tag, "-")
	used := map[string]bool{}
	for _, t := range taken {
		used[t] = true
	}
	name := base
	for i := 2; used[name]; i++ {
		name = fmt.Sprintf("%s-%d", base, i)
	}
	return name
}

// cleanName turns typed text into a valid session name.
func cleanName(s string) string {
	return strings.Trim(unsafeName.ReplaceAllString(strings.TrimSpace(s), "-"), "-")
}
