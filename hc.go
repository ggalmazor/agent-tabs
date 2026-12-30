package main

import (
	"context"
	"encoding/json"
	"os/exec"
	"strings"
	"time"
)

// HC talks to hc (herdr-core), when it is installed. hc keeps agents alive
// outside tmux and knows their status from the agents themselves; a tmux
// session made by hct is only a view of an hc terminal.
type HC struct{}

type hcTerminal struct {
	Address string `json:"address"`
	Name    string `json:"name"`
	State   string `json:"state"`
	Status  string `json:"status"`
	Cwd     string `json:"cwd"`
}

// terminals lists live hc terminals; none when hc is missing or not answering.
func (HC) terminals() []hcTerminal {
	if _, err := exec.LookPath("hc"); err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "hc", "ls").Output()
	if err != nil {
		return nil
	}
	return parseHCList(out)
}

func parseHCList(out []byte) []hcTerminal {
	var list struct {
		Terminals []hcTerminal `json:"terminals"`
	}
	if json.Unmarshal(out, &list) != nil {
		return nil
	}
	var live []hcTerminal
	for _, t := range list.Terminals {
		if t.State == "live" {
			live = append(live, t)
		}
	}
	return live
}

// viewName is the tmux session name hct gives the view of an hc terminal:
// tmux names may not contain '.' or ':'.
func viewName(t hcTerminal) string {
	name := t.Name
	if name == "" {
		name = t.Address
	}
	return strings.NewReplacer(".", "_", ":", "_", "/", "_").Replace(name)
}

// Statuses maps tmux session names to the status their hc terminal reports.
func (h HC) Statuses() map[string]string {
	out := map[string]string{}
	for _, t := range h.terminals() {
		out[viewName(t)] = t.Status
	}
	return out
}

// Names are the hc terminal names in use, as tmux session names.
func (h HC) Names() []string {
	var out []string
	for _, t := range h.terminals() {
		out = append(out, viewName(t))
	}
	return out
}

// Cwds are the folders live hc terminals were started in.
func (h HC) Cwds() []string {
	var out []string
	for _, t := range h.terminals() {
		if t.Cwd != "" {
			out = append(out, t.Cwd)
		}
	}
	return out
}

// CanLaunch reports whether new sessions can go through hct: both hc and hct
// are installed and hc answers.
func (h HC) CanLaunch() bool {
	if _, err := exec.LookPath("hct"); err != nil {
		return false
	}
	if _, err := exec.LookPath("hc"); err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "hc", "ls").Run() == nil
}

// Launch starts command in dir as the hc terminal name and opens its tmux view
// (hct does both). hc runs a single-string command through a shell.
func (HC) Launch(name, dir, command string) error {
	out, err := exec.Command("hct", name, dir, command).CombinedOutput()
	if err != nil {
		return &launchError{strings.TrimSpace(string(out)), err}
	}
	return nil
}

type launchError struct {
	output string
	err    error
}

func (e *launchError) Error() string {
	if e.output != "" {
		return "hct: " + e.output
	}
	return "hct: " + e.err.Error()
}
