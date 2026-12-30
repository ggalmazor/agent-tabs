package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// The new-session form: pick an agent, then a folder, then confirm the name.
// Enter creates the session (through hct when hc is available, else as a
// plain tmux session), switches the client to it, and quits.

type step int

const (
	stepAgent step = iota
	stepDir
	stepName
)

type (
	dirsMsg    []string
	createdMsg struct{ err error }
)

type form struct {
	tmux   Tmux
	hc     HC
	useHC  bool
	agents []Agent
	cwd    string

	step   step
	agent  int
	picker dirPicker
	search textinput.Model
	name   textinput.Model
	dir    string // chosen folder, absolute
	busy   bool
	err    string
	width  int
}

func newForm(t Tmux, h HC, agents []Agent, cwd string, useHC bool) form {
	f := form{tmux: t, hc: h, useHC: useHC, agents: agents, cwd: cwd, width: 80}
	f.search = newInput("type to search folders")
	f.name = newInput("")
	f.picker.setCandidates([]string{tildePath(cwd)}, "")
	return f
}

func newInput(placeholder string) textinput.Model {
	in := textinput.New()
	in.Prompt = ""
	in.Placeholder = placeholder
	in.CharLimit = 256
	return in
}

func (f form) Init() tea.Cmd {
	cwd, h := f.cwd, f.hc
	return func() tea.Msg { return dirsMsg(loadDirs(cwd, h.Cwds())) }
}

func (f form) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		f.width = msg.Width
		return f, nil
	case dirsMsg:
		f.picker.setCandidates(msg, f.search.Value())
		return f, nil
	case createdMsg:
		f.busy = false
		if msg.err != nil {
			f.err = msg.err.Error()
			return f, nil
		}
		return f, tea.Quit
	case tea.KeyMsg:
		if f.busy {
			return f, nil
		}
		f.err = ""
		if msg.String() == "ctrl+c" {
			return f, tea.Quit
		}
		switch f.step {
		case stepAgent:
			return f.updateAgent(msg)
		case stepDir:
			return f.updateDir(msg)
		case stepName:
			return f.updateName(msg)
		}
	}
	return f, nil
}

func (f form) updateAgent(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "q":
		return f, tea.Quit
	case "up", "k", "ctrl+p", "shift+tab":
		f.agent = (f.agent - 1 + len(f.agents)) % len(f.agents)
	case "down", "j", "ctrl+n", "tab":
		f.agent = (f.agent + 1) % len(f.agents)
	case "enter":
		f.step = stepDir
		f.search.Focus()
		return f, textinput.Blink
	default:
		// digits pick directly
		if s := msg.String(); len(s) == 1 && s[0] >= '1' && s[0] <= '9' {
			if i := int(s[0] - '1'); i < len(f.agents) {
				f.agent = i
				f.step = stepDir
				f.search.Focus()
				return f, textinput.Blink
			}
		}
	}
	return f, nil
}

func (f form) updateDir(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		f.step = stepAgent
		f.search.Blur()
		return f, nil
	case "up", "ctrl+p":
		f.picker.move(-1)
		return f, nil
	case "down", "ctrl+n":
		f.picker.move(1)
		return f, nil
	case "enter":
		choice := strings.TrimSpace(f.search.Value())
		if d, ok := f.picker.selected(); ok {
			choice = d
		}
		dir := expandHome(choice)
		if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
			f.err = "not a folder: " + choice
			return f, nil
		}
		f.dir = dir
		taken := f.hc.Names()
		if sessions, err := f.tmux.Sessions(); err == nil {
			for _, s := range sessions {
				taken = append(taken, s.Name)
			}
		}
		f.name.SetValue(sessionName(dir, f.agents[f.agent].Tag, taken))
		f.name.CursorEnd()
		f.search.Blur()
		f.name.Focus()
		f.step = stepName
		return f, textinput.Blink
	}
	var cmd tea.Cmd
	before := f.search.Value()
	f.search, cmd = f.search.Update(msg)
	if f.search.Value() != before {
		f.picker.filter(f.search.Value())
	}
	return f, cmd
}

func (f form) updateName(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		f.step = stepDir
		f.name.Blur()
		f.search.Focus()
		return f, textinput.Blink
	case "enter":
		name := cleanName(f.name.Value())
		if name == "" {
			f.err = "the session needs a name"
			return f, nil
		}
		if f.tmux.HasSession(name) {
			f.err = "a session called " + name + " already exists"
			return f, nil
		}
		f.busy = true
		return f, f.create(name)
	}
	var cmd tea.Cmd
	f.name, cmd = f.name.Update(msg)
	return f, cmd
}

// create starts the session and switches the client to it.
func (f form) create(name string) tea.Cmd {
	a, dir, t, h, useHC := f.agents[f.agent], f.dir, f.tmux, f.hc, f.useHC
	return func() tea.Msg {
		var err error
		if useHC {
			command := a.Command
			if command == "" {
				command = loginShell()
			}
			err = h.Launch(name, dir, command)
		} else {
			err = t.NewShellSession(name, dir, a.Command)
		}
		if err != nil {
			return createdMsg{err}
		}
		// hct opens the view right away; give tmux a moment if it lags
		for i := 0; i < 20 && !t.HasSession(name); i++ {
			time.Sleep(100 * time.Millisecond)
		}
		if os.Getenv("TMUX") != "" {
			err = t.SwitchClient("", name)
		}
		return createdMsg{err}
	}
}

func loginShell() string {
	if sh := os.Getenv("SHELL"); sh != "" {
		return sh + " -l"
	}
	return "/bin/sh -l"
}

var (
	accent  = lipgloss.Color("4") // the terminal's blue
	titleSt = lipgloss.NewStyle().Foreground(accent).Bold(true)
	dim     = lipgloss.NewStyle().Faint(true)
	errSt   = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
	selSt   = lipgloss.NewStyle().Foreground(lipgloss.Color("0")).Background(accent).Bold(true)
	matchSt = lipgloss.NewStyle().Foreground(accent).Bold(true)
)

const dirListRows = 8

func (f form) View() string {
	w := max(20, f.width-2)
	a := f.agents[f.agent]
	var lines []string
	var help string
	switch f.step {
	case stepAgent:
		lines = append(lines, titleSt.Render("New session")+dim.Render(" · agent"), "")
		for i, ag := range f.agents {
			label := fmt.Sprintf(" %d  %s ", i+1, ag.Label)
			if i == f.agent {
				lines = append(lines, selSt.Render(label))
			} else {
				lines = append(lines, dim.Render(label))
			}
		}
		help = "↑↓ pick · 1-9 choose · enter next · esc cancel"
	case stepDir:
		lines = append(lines, titleSt.Render("New session")+dim.Render(" · "+a.Label+" · folder"), "")
		in := f.search
		in.Width = max(10, w-10)
		lines = append(lines, titleSt.Render("Folder ")+" "+in.View())
		lines = append(lines, f.viewDirList(w, dirListRows)...)
		help = "type to search · ↑↓ pick · enter next · esc back"
	case stepName:
		lines = append(lines, titleSt.Render("New session")+dim.Render(" · "+a.Label+" · name"), "")
		lines = append(lines, dim.Render("Folder  ")+tildePath(f.dir))
		in := f.name
		in.Width = max(10, w-10)
		lines = append(lines, titleSt.Render("Name   ")+" "+in.View())
		via := "tmux"
		if f.useHC {
			via = "hc"
		}
		help = "enter create (via " + via + ") · esc back"
	}
	lines = append(lines, "")
	switch {
	case f.busy:
		lines = append(lines, dim.Render("starting…"))
	case f.err != "":
		lines = append(lines, errSt.Render(ansi.Truncate(f.err, w, "…")))
	default:
		lines = append(lines, dim.Render(ansi.Truncate(help, w, "…")))
	}
	return lipgloss.NewStyle().Padding(0, 1).Render(strings.Join(lines, "\n"))
}

// viewDirList renders the picker's matches under the Folder field, with the
// matched characters highlighted and the highlighted row marked.
func (f form) viewDirList(w, rows int) []string {
	indent := strings.Repeat(" ", 8)
	ms := f.picker.matches
	if len(ms) == 0 {
		return []string{indent + dim.Render("no matching folder; enter uses the typed path")}
	}
	start := max(0, f.picker.sel-rows+1)
	var out []string
	for i := start; i < len(ms) && i < start+rows; i++ {
		out = append(out, indent+renderMatch(ms[i], i == f.picker.sel, w-len(indent)))
	}
	if more := len(ms) - (start + rows); more > 0 {
		out = append(out, indent+dim.Render(fmt.Sprintf("  … %d more", more)))
	}
	return out
}

func renderMatch(d dirMatch, selected bool, w int) string {
	hit := map[int]bool{}
	for _, i := range d.idx {
		hit[i] = true
	}
	base := dim
	marker := "  "
	if selected {
		base = lipgloss.NewStyle()
		marker = matchSt.Render("› ")
	}
	var b strings.Builder
	for i, r := range d.path {
		if hit[i] {
			b.WriteString(matchSt.Render(string(r)))
		} else {
			b.WriteString(base.Render(string(r)))
		}
	}
	return marker + ansi.Truncate(b.String(), max(1, w-2), "…")
}
