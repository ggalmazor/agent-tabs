package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
)

// dirMatch is a candidate directory that matched the query, with the byte
// offsets of the matched characters for highlighting.
type dirMatch struct {
	path  string // display form, with ~ for $HOME
	idx   []int
	score int
}

// dirPicker fuzzy-filters a list of candidate directories.
type dirPicker struct {
	all     []string
	matches []dirMatch
	sel     int
}

func (p *dirPicker) setCandidates(dirs []string, query string) {
	p.all = dirs
	p.filter(query)
}

func (p *dirPicker) filter(query string) {
	p.matches = filterDirs(p.all, query)
	p.sel = 0
}

func (p *dirPicker) move(delta int) {
	if len(p.matches) == 0 {
		return
	}
	p.sel = max(0, min(p.sel+delta, len(p.matches)-1))
}

func (p dirPicker) selected() (string, bool) {
	if p.sel < len(p.matches) {
		return p.matches[p.sel].path, true
	}
	return "", false
}

// filterDirs ranks candidates against query. An empty query keeps the
// candidates' order. A query that is itself an existing path (starting with /
// or ~) is offered first.
func filterDirs(dirs []string, query string) []dirMatch {
	query = strings.TrimSpace(query)
	var out []dirMatch
	if query == "" {
		for _, d := range dirs {
			out = append(out, dirMatch{path: d})
		}
		return out
	}
	literal := ""
	if strings.HasPrefix(query, "/") || strings.HasPrefix(query, "~") {
		if fi, err := os.Stat(expandHome(query)); err == nil && fi.IsDir() {
			literal = tildePath(filepath.Clean(expandHome(query)))
			out = append(out, dirMatch{path: literal})
		}
	}
	var ranked []dirMatch
	for _, d := range dirs {
		if d == literal {
			continue
		}
		if score, idx, ok := fuzzyMatch(query, d); ok {
			ranked = append(ranked, dirMatch{path: d, idx: idx, score: score})
		}
	}
	sort.SliceStable(ranked, func(i, j int) bool { return ranked[i].score > ranked[j].score })
	return append(out, ranked...)
}

// fuzzyMatch reports whether every rune of query appears in target in order
// (case-insensitive), scoring consecutive runs, segment starts, and matches in
// the last path component higher. It matches against the last component first
// so "dash" prefers ~/src/tmux-dash over ~/src/x/dashboards/old.
func fuzzyMatch(query, target string) (int, []int, bool) {
	// spaces separate search words, fzf style; match them as one sequence
	q := []rune(strings.ToLower(strings.ReplaceAll(query, " ", "")))
	if len(q) == 0 {
		return 0, nil, true
	}
	base := strings.LastIndex(target, "/") + 1
	// try to fit the whole query inside the last component, else anywhere
	for _, from := range []int{base, 0} {
		if score, idx, ok := matchFrom(q, target, from); ok {
			if from == base && base > 0 {
				score += 20
			}
			return score - len(target)/8, idx, true
		}
	}
	return 0, nil, false
}

func matchFrom(q []rune, target string, from int) (int, []int, bool) {
	var idx []int
	score, qi, prev := 0, 0, -2
	runes := []rune(target)
	byteOff := make([]int, len(runes))
	off := 0
	for i, r := range runes {
		byteOff[i] = off
		off += len(string(r))
	}
	start := len([]rune(target[:from]))
	for i := start; i < len(runes) && qi < len(q); i++ {
		if unicode.ToLower(runes[i]) != q[qi] {
			continue
		}
		score++
		if i == prev+1 {
			score += 5
		}
		if i == 0 || strings.ContainsRune("/-_. ", runes[i-1]) {
			score += 8
		}
		idx = append(idx, byteOff[i])
		prev = i
		qi++
	}
	return score, idx, qi == len(q)
}

// loadDirs gathers candidate directories: cwd first, then the extra folders
// (those of running agents), then zoxide's frecent list, then folders under
// ~/src (two levels) and ~ (one level). Hidden folders are skipped. Paths are
// returned in ~ form, without duplicates.
func loadDirs(cwd string, extra []string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(p string) {
		if p == "" {
			return
		}
		p = tildePath(filepath.Clean(p))
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	add(cwd)
	for _, d := range extra {
		add(d)
	}
	if zo, err := exec.Command("zoxide", "query", "-l").Output(); err == nil {
		for _, l := range strings.Split(strings.TrimSpace(string(zo)), "\n") {
			add(l)
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return out
	}
	src := filepath.Join(home, "src")
	for _, d := range subdirs(src) {
		add(d)
		for _, dd := range subdirs(d) {
			add(dd)
		}
	}
	for _, d := range subdirs(home) {
		add(d)
	}
	return out
}

func subdirs(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") && e.Name() != "node_modules" {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	return out
}
