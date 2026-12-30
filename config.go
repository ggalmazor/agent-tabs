package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// The private config file lists the agents and templates the new-session form
// offers. It lives outside the repository ($XDG_CONFIG_HOME/agent-tabs/config
// or ~/.config/agent-tabs/config), so wrappers, accounts and workflows stay on
// your machine. Its format is INI-like:
//
//	[agent claude]
//	label   = Claude Code
//	command = claude
//
//	[template review]
//	label   = PR review
//	ask     = PR
//	hint    = 123, #123 or a PR URL
//	name    = pr-{refnum}
//	command = {agent} 'Review PR #{refnum}'

// Agent is a program the form can start.
type Agent struct {
	Tag     string // goes into generated session names: <folder>-<tag>
	Label   string // shown in the form
	Command string // the command line; empty starts a plain shell
	Kind    string // claude, codex, ...: picks a template's command.<kind>
}

// Template is a kind of session: what to run with the chosen agent, where,
// and under which name.
type Template struct {
	Tag      string
	Label    string
	Dir      string            // folder offered first; empty for the current one
	Name     string            // session name pattern; empty for <folder>-<tag>
	Ask      string            // label of an extra field (e.g. PR); empty for none
	Hint     string            // placeholder for that field
	Commands map[string]string // "" for any agent, else by agent kind
}

// Config is what the form offers.
type Config struct {
	Agents    []Agent
	Templates []Template
}

// plainTemplate is always offered first: the chosen agent in a chosen folder.
var plainTemplate = Template{Tag: "", Label: "Agent in a folder", Commands: map[string]string{"": "{agent}"}}

// defaultConfig is used when there is no config file.
var defaultConfig = Config{Agents: []Agent{
	{Tag: "claude", Label: "Claude Code", Command: "claude", Kind: "claude"},
	{Tag: "codex", Label: "Codex", Command: "codex", Kind: "codex"},
	{Tag: "sh", Label: "Shell"},
}}

func configPath() string {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "agent-tabs", "config")
}

// loadConfig reads the config file, falling back to defaultConfig when it is
// missing or lists no agents.
func loadConfig(path string) (Config, error) {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return defaultConfig, nil
	}
	if err != nil {
		return Config{}, err
	}
	defer f.Close()
	c, err := parseConfig(f)
	if err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	if len(c.Agents) == 0 {
		c.Agents = defaultConfig.Agents
	}
	return c, nil
}

var (
	tagRe     = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	sectionRe = regexp.MustCompile(`^\[\s*(agent|template)\s+([^\]\s]+)\s*\]$`)
)

func parseConfig(r io.Reader) (Config, error) {
	var c Config
	var agent *Agent
	var tmpl *Template
	sc := bufio.NewScanner(r)
	n := 0
	for sc.Scan() {
		n++
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			m := sectionRe.FindStringSubmatch(line)
			if m == nil {
				return c, fmt.Errorf("line %d: want [agent TAG] or [template TAG]", n)
			}
			if !tagRe.MatchString(m[2]) {
				return c, fmt.Errorf("line %d: tag %q may only use letters, digits, - and _", n, m[2])
			}
			agent, tmpl = nil, nil
			if m[1] == "agent" {
				c.Agents = append(c.Agents, Agent{Tag: m[2]})
				agent = &c.Agents[len(c.Agents)-1]
			} else {
				c.Templates = append(c.Templates, Template{Tag: m[2], Commands: map[string]string{}})
				tmpl = &c.Templates[len(c.Templates)-1]
			}
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			return c, fmt.Errorf("line %d: want key = value", n)
		}
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		switch {
		case agent != nil:
			switch key {
			case "label":
				agent.Label = value
			case "command":
				agent.Command = value
			case "kind":
				agent.Kind = value
			default:
				return c, fmt.Errorf("line %d: agents take label, command and kind, not %q", n, key)
			}
		case tmpl != nil:
			switch {
			case key == "label":
				tmpl.Label = value
			case key == "dir":
				tmpl.Dir = value
			case key == "name":
				tmpl.Name = value
			case key == "ask":
				tmpl.Ask = value
			case key == "hint":
				tmpl.Hint = value
			case key == "command":
				tmpl.Commands[""] = value
			case strings.HasPrefix(key, "command."):
				tmpl.Commands[strings.TrimPrefix(key, "command.")] = value
			default:
				return c, fmt.Errorf("line %d: templates take label, dir, name, ask, hint, command and command.<kind>, not %q", n, key)
			}
		default:
			return c, fmt.Errorf("line %d: %q is outside a section", n, key)
		}
	}
	for i := range c.Agents {
		a := &c.Agents[i]
		if a.Label == "" {
			a.Label = a.Tag
		}
		if a.Kind == "" {
			a.Kind = guessKind(a.Command)
		}
	}
	for _, t := range c.Templates {
		if len(t.Commands) == 0 {
			return c, fmt.Errorf("template %s has no command", t.Tag)
		}
	}
	for i := range c.Templates {
		if c.Templates[i].Label == "" {
			c.Templates[i].Label = c.Templates[i].Tag
		}
	}
	return c, sc.Err()
}

// guessKind names an agent's program from its command line: the first word
// that isn't an environment assignment, without its folder, with wrapper
// suffixes such as claude-work folded into claude.
func guessKind(command string) string {
	for _, w := range strings.Fields(command) {
		if strings.Contains(w, "=") && !strings.HasPrefix(w, "=") {
			continue
		}
		base := filepath.Base(w)
		for _, k := range []string{"claude", "codex", "opencode", "aider", "pi"} {
			if base == k || strings.HasPrefix(base, k+"-") {
				return k
			}
		}
		return base
	}
	return ""
}

// command returns the template's command line for an agent, and whether the
// template works with that agent at all. A plain shell only goes with the
// plain template.
func (t Template) command(a Agent) (string, bool) {
	if a.Command == "" {
		if t.Tag == plainTemplate.Tag {
			return "", true
		}
		return "", false
	}
	if c, ok := t.Commands[a.Kind]; ok {
		return c, true
	}
	c, ok := t.Commands[""]
	return c, ok
}

// agentsFor lists the agents a template works with.
func (c Config) agentsFor(t Template) []Agent {
	var out []Agent
	for _, a := range c.Agents {
		if _, ok := t.command(a); ok {
			out = append(out, a)
		}
	}
	return out
}

// templates is what the form's first step offers: the plain template, then
// the configured ones.
func (c Config) templates() []Template {
	return append([]Template{plainTemplate}, c.Templates...)
}

var lastNumber = regexp.MustCompile(`(\d+)\D*$`)

// vars are the values placeholders expand to.
type vars struct {
	agent, name, folder, tag, ref string
}

// expand fills in {agent}, {name}, {folder}, {tag}, {ref} and {refnum} (the
// last number in ref, so 123, #123 and .../pull/123 all give 123).
func expand(pattern string, v vars) (string, error) {
	if strings.Contains(pattern, "{refnum}") {
		m := lastNumber.FindStringSubmatch(v.ref)
		if m == nil {
			return "", fmt.Errorf("%q has no number in it", v.ref)
		}
		pattern = strings.ReplaceAll(pattern, "{refnum}", m[1])
	}
	return strings.NewReplacer(
		"{agent}", v.agent,
		"{name}", v.name,
		"{folder}", v.folder,
		"{tag}", v.tag,
		"{ref}", v.ref,
	).Replace(pattern), nil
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
