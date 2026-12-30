package main

import (
	"os"
	"os/exec"
	"strings"
	"syscall"
)

// launchTerminal replaces this process with the tmux client a new terminal
// window should run: attach to the most recent session when no terminal is
// showing tmux yet, otherwise start a fresh session, so a second window doesn't
// mirror the first.
func launchTerminal() error {
	tmuxPath, err := exec.LookPath("tmux")
	if err != nil {
		return err
	}
	sessions, _ := Tmux{}.Sessions()
	clients, _ := Tmux{}.run("list-clients", "-F", "#{client_name}")
	args := terminalArgs(len(sessions) > 0, strings.TrimSpace(clients) != "")
	return syscall.Exec(tmuxPath, append([]string{"tmux"}, args...), os.Environ())
}

func terminalArgs(haveSessions, clientsAttached bool) []string {
	if haveSessions && !clientsAttached {
		return []string{"attach-session"}
	}
	return []string{"new-session"}
}
