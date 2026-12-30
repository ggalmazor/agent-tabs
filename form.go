package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// The new-session form walks through: template (when the config has any),
// agent (when more than one fits the template), folder, the template's extra
// field (when it asks for one), and name (unless the template fixes it).
// Enter on the last step creates the session (through hct when hc is
// available, else as a plain tmux session), switches the client to it, and
// quits. A template with a fixed name makes one session of its kind: when it
// already exists, the form switches to it instead.

type step int

const (
	stepTemplate step = iota
	stepAgent
	stepDir
	stepRef
	stepName
)

type (
	dirsMsg    []string
	createdMsg struct{ err error }
)

type form struct {
	tmux  Tmux
	hc    HC
	useHC bool
	cfg   Config
	cwd   string

	step    step
	history []step // steps to go back to with Esc

	templates []Template
	tmplIdx   int
	agents    []Agent // those fitting the chosen template
	agentIdx  int
	picker    dirPicker
	allDirs   []string
	search    textinput.Model
	ref       textinput.Model
	name      textinput.Model
	dir       string // chosen folder, absolute

	busy  bool
	err   string
	width int
}

func newForm(t Tmux, h HC, cfg Config, cwd string, useHC bool) form {
	f := form{tmux: t, hc: h, useHC: useHC, cfg: cfg, cwd: cwd, width: 80, templates: cfg.templates()}
	f.search = newInput("type to search folders")
	f.ref = newInput("")
	f.name = newInput("")
	f.allDirs = []string{tildePath(cwd)}
	if len(f.templates) > 1 {
		f.step = stepTemplate
	} else {
		f = f.chooseTemplate(false)
	}
	return f
}

func newInput(placeholder string) textinput.Model {
	in := textinput.New()
	in.Prompt = ""
	in.Placeholder = placeholder
	in.CharLimit = 256
	return in
}

func (f form) tmpl() Template { return f.templates[f.tmplIdx] }

func (f form) agent() Agent { return f.agents[f.agentIdx] }

func (f form) Init() tea.Cmd {
	cwd, h := f.cwd, f.hc
	cmds := []tea.Cmd{func() tea.Msg { return dirsMsg(loadDirs(cwd, h.Cwds())) }}
	if f.step == stepDir {
		cmds = append(cmds, textinput.Blink)
	}
	return tea.Batch(cmds...)
}

func (f form) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		f.width = msg.Width
		return f, nil
	case dirsMsg:
		f.allDirs = msg
		f.setDirCandidates()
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
		switch msg.String() {
		case "ctrl+c":
			return f, tea.Quit
		case "esc":
			return f.back()
		}
		switch f.step {
		case stepTemplate:
			sel, chosen, quit := f.pick(msg, len(f.templates), f.tmplIdx)
			f.tmplIdx = sel
			switch {
			case quit:
				return f, tea.Quit
			case chosen:
				return f.chooseTemplate(true), textinput.Blink
			}
			return f, nil
		case stepAgent:
			sel, chosen, _ := f.pick(msg, len(f.agents), f.agentIdx)
			f.agentIdx = sel
			if chosen {
				return f.enterDir(true), textinput.Blink
			}
			return f, nil
		case stepDir:
			return f.updateDir(msg)
		case stepRef:
			return f.updateRef(msg)
		case stepName:
			return f.updateName(msg)
		}
	}
	return f, nil
}

// back returns to the previous step, or quits from the first.
func (f form) back() (tea.Model, tea.Cmd) {
	if len(f.history) == 0 {
		return f, tea.Quit
	}
	f.step = f.history[len(f.history)-1]
	f.history = f.history[:len(f.history)-1]
	f.search.Blur()
	f.ref.Blur()
	f.name.Blur()
	switch f.step {
	case stepDir:
		f.search.Focus()
	case stepRef:
		f.ref.Focus()
	case stepName:
		f.name.Focus()
	}
	return f, textinput.Blink
}

func (f form) goTo(s step, remember bool) form {
	if remember {
		f.history = append(f.history, f.step)
	}
	f.step = s
	return f
}

// pick handles a pick-one list of n items: arrows, digits, Enter. It returns
// the new selection, whether it was chosen, and whether q asked to quit.
func (f form) pick(msg tea.KeyMsg, n, sel int) (int, bool, bool) {
	switch msg.String() {
	case "q":
		return sel, false, len(f.history) == 0
	case "up", "k", "ctrl+p", "shift+tab":
		return (sel - 1 + n) % n, false, false
	case "down", "j", "ctrl+n", "tab":
		return (sel + 1) % n, false, false
	case "enter":
		return sel, true, false
	}
	if s := msg.String(); len(s) == 1 && s[0] >= '1' && s[0] <= '9' {
		if i := int(s[0] - '1'); i < n {
			return i, true, false
		}
	}
	return sel, false, false
}

// chooseTemplate moves on from the template: to the agent list when more than
// one agent fits, else straight to the folder.
func (f form) chooseTemplate(remember bool) form {
	f.agents = f.cfg.agentsFor(f.tmpl())
	f.agentIdx = 0
	if len(f.agents) == 0 {
		f.err = "no agent in the config works with " + f.tmpl().Label
		return f
	}
	if len(f.agents) == 1 {
		return f.enterDir(remember)
	}
	return f.goTo(stepAgent, remember)
}

func (f form) enterDir(remember bool) form {
	f = f.goTo(stepDir, remember)
	f.search.SetValue("")
	f.setDirCandidates()
	f.search.Focus()
	return f
}

// setDirCandidates offers the template's folder first, when it exists.
func (f *form) setDirCandidates() {
	dirs := f.allDirs
	if d := f.tmpl().Dir; d != "" {
		if fi, err := os.Stat(expandHome(d)); err == nil && fi.IsDir() {
			first := tildePath(filepath.Clean(expandHome(d)))
			dirs = []string{first}
			for _, x := range f.allDirs {
				if x != first {
					dirs = append(dirs, x)
				}
			}
		}
	}
	f.picker.setCandidates(dirs, f.search.Value())
}

func (f form) updateDir(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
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
		f.search.Blur()
		if f.tmpl().Ask != "" {
			f = f.goTo(stepRef, true)
			f.ref.Placeholder = f.tmpl().Hint
			f.ref.Focus()
			return f, textinput.Blink
		}
		return f.toName()
	}
	var cmd tea.Cmd
	before := f.search.Value()
	f.search, cmd = f.search.Update(msg)
	if f.search.Value() != before {
		f.picker.filter(f.search.Value())
	}
	return f, cmd
}

func (f form) updateRef(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "enter" {
		if strings.TrimSpace(f.ref.Value()) == "" {
			f.err = f.tmpl().Ask + " is needed"
			return f, nil
		}
		f.ref.Blur()
		return f.toName()
	}
	var cmd tea.Cmd
	f.ref, cmd = f.ref.Update(msg)
	return f, cmd
}

func (f form) vars(name string) vars {
	a := f.agent()
	return vars{agent: a.Command, name: name, folder: filepath.Base(f.dir), tag: a.Tag, ref: strings.TrimSpace(f.ref.Value())}
}

// toName proposes a name, or, for a template that fixes it, creates the
// session (or switches to the one that exists) right away.
func (f form) toName() (tea.Model, tea.Cmd) {
	if pattern := f.tmpl().Name; pattern != "" {
		name, err := expand(pattern, f.vars(""))
		if err != nil {
			f.err = err.Error()
			return f, nil
		}
		name = cleanName(name)
		if f.tmux.HasSession(name) {
			f.busy = true
			t := f.tmux
			return f, func() tea.Msg { return createdMsg{t.SwitchClient("", name)} }
		}
		return f.start(name)
	}
	taken := f.hc.Names()
	if sessions, err := f.tmux.Sessions(); err == nil {
		for _, s := range sessions {
			taken = append(taken, s.Name)
		}
	}
	f.name.SetValue(sessionName(f.dir, f.agent().Tag, taken))
	f.name.CursorEnd()
	f.name.Focus()
	return f.goTo(stepName, true), textinput.Blink
}

func (f form) updateName(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "enter" {
		name := cleanName(f.name.Value())
		if name == "" {
			f.err = "the session needs a name"
			return f, nil
		}
		if f.tmux.HasSession(name) {
			f.err = "a session called " + name + " already exists"
			return f, nil
		}
		return f.start(name)
	}
	var cmd tea.Cmd
	f.name, cmd = f.name.Update(msg)
	return f, cmd
}

// start builds the command line and creates the session.
func (f form) start(name string) (tea.Model, tea.Cmd) {
	pattern, _ := f.tmpl().command(f.agent())
	command, err := expand(pattern, f.vars(name))
	if err != nil {
		f.err = err.Error()
		return f, nil
	}
	f.busy = true
	return f, create(f.tmux, f.hc, f.useHC, name, f.dir, command)
}

// create starts the session and switches the client to it.
func create(t Tmux, h HC, useHC bool, name, dir, command string) tea.Cmd {
	return func() tea.Msg {
		var err error
		if useHC {
			if command == "" {
				command = loginShell()
			}
			err = h.Launch(name, dir, command)
		} else {
			err = t.NewShellSession(name, dir, command)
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

// crumbs is the header: what has been chosen so far.
func (f form) crumbs(stepName string) string {
	parts := []string{}
	if f.step > stepTemplate && len(f.templates) > 1 {
		parts = append(parts, f.tmpl().Label)
	}
	if f.step > stepAgent && len(f.agents) > 0 {
		parts = append(parts, f.agent().Label)
	}
	parts = append(parts, stepName)
	return titleSt.Render("New session") + dim.Render(" · "+strings.Join(parts, " · "))
}

func listLines(labels []string, sel int) []string {
	var out []string
	for i, l := range labels {
		label := fmt.Sprintf(" %d  %s ", i+1, l)
		if i == sel {
			out = append(out, selSt.Render(label))
		} else {
			out = append(out, dim.Render(label))
		}
	}
	return out
}

func (f form) View() string {
	w := max(20, f.width-2)
	var lines []string
	var help string
	back := "esc cancel"
	if len(f.history) > 0 {
		back = "esc back"
	}
	switch f.step {
	case stepTemplate:
		lines = append(lines, f.crumbs("template"), "")
		var labels []string
		for _, t := range f.templates {
			labels = append(labels, t.Label)
		}
		lines = append(lines, listLines(labels, f.tmplIdx)...)
		help = "↑↓ pick · 1-9 choose · enter next · " + back
	case stepAgent:
		lines = append(lines, f.crumbs("agent"), "")
		var labels []string
		for _, a := range f.agents {
			labels = append(labels, a.Label)
		}
		lines = append(lines, listLines(labels, f.agentIdx)...)
		help = "↑↓ pick · 1-9 choose · enter next · " + back
	case stepDir:
		lines = append(lines, f.crumbs("folder"), "")
		in := f.search
		in.Width = max(10, w-10)
		lines = append(lines, titleSt.Render("Folder ")+" "+in.View())
		lines = append(lines, f.viewDirList(w, dirListRows)...)
		help = "type to search · ↑↓ pick · enter next · " + back
	case stepRef:
		lines = append(lines, f.crumbs(strings.ToLower(f.tmpl().Ask)), "")
		lines = append(lines, dim.Render("Folder  ")+tildePath(f.dir))
		in := f.ref
		in.Width = max(10, w-10)
		lines = append(lines, titleSt.Render(fmt.Sprintf("%-7s", f.tmpl().Ask))+" "+in.View())
		help = "enter next · " + back
	case stepName:
		lines = append(lines, f.crumbs("name"), "")
		lines = append(lines, dim.Render("Folder  ")+tildePath(f.dir))
		in := f.name
		in.Width = max(10, w-10)
		lines = append(lines, titleSt.Render("Name   ")+" "+in.View())
		via := "tmux"
		if f.useHC {
			via = "hc"
		}
		help = "enter create (via " + via + ") · " + back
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
