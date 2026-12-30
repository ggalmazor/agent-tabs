# agent-tabs

Your tmux sessions as tabs, each showing its agent's status. Made for running
many terminal agents (Claude Code, Codex, opencode, …) side by side, but works
with any kind of session.

```
 ◆ api-fc1    ● web     ○ docs     notes                    ◆ 1  ● 1  │  host
```

- **Tabs.** The tmux status bar shows every session as a tab. The current one
  is a rounded pill, and the others keep the same width so nothing shifts.
  Click a tab, or press `Ctrl+Tab` / `Ctrl+Shift+Tab`, to switch.
- **Status at a glance.** Each tab shows whether its agent is working, waiting
  for you or idle, and the right side counts what needs attention.
- **New sessions.** `Ctrl+n` opens a small form: pick a template and an agent
  from your own private config, fuzzy-search a folder, confirm the name.
- **Works with hc (herdr-core) when you have it.**
  With hc, agents live in hc rather than in tmux (closing tmux doesn't kill
  them), and their status comes from the agents themselves instead of from
  reading the screen.

## Requirements

- tmux 3.4 or newer
- Go 1.27 to build it (pinned in `mise.toml`)
- A font with Nerd Font symbols for the rounded tab edges. Ghostty has them
  built in; elsewhere, use a [Nerd Font](https://www.nerdfonts.com/).
- Optional: [zoxide](https://github.com/ajeetdsouza/zoxide), whose frequent
  folders the form offers first; hc and its `hct` helper (see below).

## Install

```bash
mise install        # Go toolchain
mise run install    # builds ~/.local/bin/agent-tabs
```

Without mise: `go build -o ~/.local/bin/agent-tabs .`

The binary must be on the PATH of your tmux server. Then source the tmux
integration from your tmux config:

```tmux
source-file ~/src/agent-tabs/tmux/agent-tabs.conf
```

## Keys

| Key | Action |
|---|---|
| `Ctrl+Tab` / `Ctrl+Shift+Tab` | Next / previous tab |
| `Ctrl+n` | New-session form, starting from the current pane's folder |
| Click a tab | Switch to it |

These are root bindings, so tmux takes these keys from every program running
inside it. Closing a tab's last program moves you to another tab instead of
detaching (`detach-on-destroy off`).

## Your agents and templates

The form reads `~/.config/agent-tabs/config` (or
`$XDG_CONFIG_HOME/agent-tabs/config`). That file is yours: it lives outside
this repository, so wrappers, accounts and workflows stay private. Start from
[`config.example`](config.example), which documents every key.

**Agents** are the programs a session can run:

```ini
[agent claude]
label   = Claude Code
command = claude

[agent sh]
label = Plain shell
```

The tag (`claude`) goes into generated session names, `<folder>-<tag>`, made
unique with `-2`, `-3`, …. Leave `command` out for a plain shell. Each agent
has a `kind` (claude, codex, …), guessed from its command when left out, so
`claude-work` and `CLAUDE_CONFIG_DIR=… claude` both count as claude.

**Templates** are kinds of session beyond "an agent in a folder", which is
always offered first:

```ini
[template review]
label   = PR review
ask     = PR
hint    = 123, #123 or a PR URL
name    = pr-{refnum}
command = {agent} 'Review PR #{refnum}'

[template planner]
label          = planner
dir            = ~/src
name           = planner
command.claude = {agent} -n {name} '/plan-week'
command.codex  = {agent} '$plan-week'
```

A template can offer a folder first (`dir`), ask for one more value (`ask`,
with `hint` as its placeholder) and fix the session's name (`name`). A template
with a fixed name makes one session of its kind: when it already exists, the
form switches to it. `command` works with any agent; `command.<kind>` gives the
line for one kind, and agents of a kind with no line aren't offered. A plain
shell only goes with "an agent in a folder".

Placeholders: `{agent}` (the agent's command), `{name}`, `{folder}` (the
folder's name), `{tag}`, `{ref}` (the extra value as typed) and `{refnum}` (its
last number, so `123`, `#123` and a PR URL all give `123`).

Without the file, the form offers Claude Code, Codex and a shell, and no
templates. `agent-tabs config` prints what the form will offer and which file
it read.

## The new-session form

1. **Template**, when the config has any. `↑`/`↓` and `Enter`, or a digit.
2. **Agent**, when more than one fits the template.
3. **Folder.** Type to fuzzy-search (spaces are ignored), `↑`/`↓` to pick. The
   candidates are the template's folder, the current folder, the folders
   running agents were started in, zoxide's frequent folders, then folders
   under `~/src` (two levels) and in `~`. A typed path starting with `/` or `~`
   is offered first if it exists.
4. **The template's extra value**, when it asks for one.
5. **Name**, unless the template fixes it. Edit the proposed name if you like.

`Enter` moves on; `Esc` goes back a step, and cancels from the first one. The
session is created and the client switches to it:

- **With hc**, through `hct NAME DIR COMMAND`: hc runs the agent and a tmux
  session of the same name views it.
- **Without hc**, as a tmux session whose shell gets the command typed into it,
  so the shell survives when the command exits.

## Status

| Glyph | Status | Meaning |
|---|---|---|
| ◆ | needs input | An agent is waiting on a permission prompt or question |
| ● | working | An agent is mid-turn |
| ○ | idle | An agent is waiting for your next prompt |
| ✗ | error | An agent reported an error (hc only) |
| | | Shells and other programs get no glyph |

`agent-tabs status` runs from the status line on every refresh
(`status-interval 2`). For each session it uses, in order:

1. **hc**, when the session is the view of an hc terminal (as `hct` names
   them). The agents report their own status to hc, so this works for every
   agent hc supports and doesn't depend on what is on screen.
2. **The screen** otherwise. Agents are recognized by command name (`claude`,
   `codex`, `opencode`, `pi`, `aider`); working and waiting are read from
   Claude Code's spinner line and prompts. Other agents show as idle unless
   their screens use the same cues. Patterns are in `status.go`.

It stores each status as the session options `@agent_glyph` and
`@agent_color`, and the attention count as the global `@agent_summary`, for the
bar to render. Colors are terminal palette names, so the bar follows your
theme.

## Customizing the bar

The right side ends with `@agent_tabs_right`, the host name by default. Set it
before sourcing `agent-tabs.conf`, for example for the time:

```tmux
set -g @agent_tabs_right "#[fg=brightblack]%H:%M "
source-file ~/src/agent-tabs/tmux/agent-tabs.conf
```

The window list appears only for sessions with more than one window.

## Opening terminals into tmux

Have your terminal run `agent-tabs terminal` instead of `tmux`. The first
window attaches to your most recent session; every later window starts a new
session, so two windows don't mirror each other. It adds `~/.local/bin`, mise's
shims and Homebrew's folders to `PATH`, since terminal apps often start it with
a bare environment.

## Terminal key setup

tmux tells `Ctrl+Tab` and `Ctrl+Shift+Tab` apart only if your terminal sends
distinct codes for them. Have it send the CSI u codes `ESC [ 9 ; 5 u` and
`ESC [ 9 ; 6 u`, which tmux reads as `C-Tab` and `C-BTab` with no extra
settings.

**Ghostty** (`config`):

```
keybind = ctrl+tab=csi:9;5u
keybind = ctrl+shift+tab=csi:9;6u
command = direct:/path/to/home/.local/bin/agent-tabs terminal
```

**foot** (`foot.ini`, under `[text-bindings]`):

```ini
\x1b[9;5u=Control+Tab
\x1b[9;6u=Control+Shift+Tab
```

## Commands

| Command | What it does |
|---|---|
| `agent-tabs status` | Publishes statuses for the bar; prints nothing (run by tmux) |
| `agent-tabs switch next\|prev [-client NAME]` | Switches a client to the next or previous tab |
| `agent-tabs new [-cwd DIR]` | The new-session form (run in a tmux popup) |
| `agent-tabs terminal` | For a new terminal window, as above |
| `agent-tabs config` | Prints the agents and templates the form offers |

## Development

```bash
mise run test       # gofmt check, go vet, unit tests
mise run build      # ./agent-tabs
```

## License

[MIT](LICENSE)
