// agent-tabs: tmux sessions as tabs, with each agent's status, for running
// many terminal agents side by side. Uses hc (herdr-core) when it is installed.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

const usage = `agent-tabs: tmux sessions as tabs, with each agent's status

Usage:
  agent-tabs status                     publish statuses for the tab bar (run by tmux)
  agent-tabs switch next|prev [-client NAME]
                                        switch to the next or previous tab
  agent-tabs new [-cwd DIR]             new-session form (run in a tmux popup)
  agent-tabs terminal                   for a new terminal window: attach to tmux,
                                        or start a new session if one is attached
  agent-tabs agents                     print the agents the form offers, and their file
`

func main() {
	extendPath()
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	cmd, args := os.Args[1], os.Args[2:]
	var err error
	switch cmd {
	case "status":
		err = publish(Tmux{}, HC{})
	case "switch":
		err = runSwitch(args)
	case "new":
		err = runNew(args)
	case "terminal":
		err = launchTerminal()
	case "agents":
		err = printAgents()
	case "-h", "--help", "help":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "agent-tabs: unknown command %q\n\n%s", cmd, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "agent-tabs:", err)
		os.Exit(1)
	}
}

func runSwitch(args []string) error {
	fs := flag.NewFlagSet("switch", flag.ExitOnError)
	client := fs.String("client", "", "tmux client to switch (defaults to the current one)")
	if len(args) == 0 {
		return fmt.Errorf("switch takes next or prev")
	}
	dir := args[0]
	_ = fs.Parse(args[1:])
	delta := map[string]int{"next": 1, "prev": -1}[dir]
	if delta == 0 {
		return fmt.Errorf("switch takes next or prev, not %q", dir)
	}
	return Tmux{}.Cycle(*client, delta)
}

func runNew(args []string) error {
	fs := flag.NewFlagSet("new", flag.ExitOnError)
	cwd := fs.String("cwd", "", "folder to offer first (defaults to the current one)")
	_ = fs.Parse(args)
	if *cwd == "" {
		*cwd, _ = os.Getwd()
	}
	agents, err := loadAgents(agentsPath())
	if err != nil {
		return err
	}
	h := HC{}
	f := newForm(Tmux{}, h, agents, *cwd, h.CanLaunch())
	_, err = tea.NewProgram(f, tea.WithAltScreen()).Run()
	return err
}

func printAgents() error {
	path := agentsPath()
	agents, err := loadAgents(path)
	if err != nil {
		return err
	}
	if _, err := os.Stat(path); err != nil {
		fmt.Printf("# %s not found; using the defaults\n", path)
	} else {
		fmt.Printf("# %s\n", path)
	}
	for _, a := range agents {
		command := a.Command
		if command == "" {
			command = "(plain shell)"
		}
		fmt.Printf("%-10s %-28s %s\n", a.Tag, a.Label, command)
	}
	return nil
}

// extendPath adds the usual install folders to PATH. A terminal app may start
// agent-tabs with a bare GUI environment, which lacks the folders tmux, hc and
// the agents live in.
func extendPath() {
	home, _ := os.UserHomeDir()
	have := map[string]bool{}
	parts := filepath.SplitList(os.Getenv("PATH"))
	for _, p := range parts {
		have[p] = true
	}
	for _, p := range []string{
		filepath.Join(home, ".local", "bin"),
		filepath.Join(home, ".local", "share", "mise", "shims"),
		"/opt/homebrew/bin",
		"/usr/local/bin",
		"/usr/bin",
		"/bin",
	} {
		if !have[p] {
			parts = append(parts, p)
		}
	}
	os.Setenv("PATH", strings.Join(parts, string(os.PathListSeparator)))
}
