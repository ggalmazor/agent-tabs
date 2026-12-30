package main

import (
	"os"
	"testing"
)

func paths(ms []dirMatch) []string {
	var out []string
	for _, m := range ms {
		out = append(out, m.path)
	}
	return out
}

func TestFilterDirsEmptyQueryKeepsOrder(t *testing.T) {
	dirs := []string{"~/src/b", "~/src/a"}
	got := paths(filterDirs(dirs, " "))
	if len(got) != 2 || got[0] != "~/src/b" || got[1] != "~/src/a" {
		t.Errorf("got %v", got)
	}
}

func TestFilterDirsPrefersLastComponent(t *testing.T) {
	dirs := []string{
		"~/src/dashboards/old",
		"~/src/tmux-dash",
		"~/Downloads",
	}
	got := paths(filterDirs(dirs, "dash"))
	if len(got) < 2 || got[0] != "~/src/tmux-dash" {
		t.Errorf("tmux-dash should rank first for \"dash\", got %v", got)
	}
}

func TestFilterDirsFuzzy(t *testing.T) {
	dirs := []string{"~/src/acme/api", "~/src/shop-web", "~/Projects/notes"}
	got := paths(filterDirs(dirs, "spweb"))
	if len(got) != 1 || got[0] != "~/src/shop-web" {
		t.Errorf("got %v", got)
	}
	if got := paths(filterDirs(dirs, "shop web")); len(got) != 1 || got[0] != "~/src/shop-web" {
		t.Errorf("spaces should be ignored, got %v", got)
	}
	if got := filterDirs(dirs, "zzz"); len(got) != 0 {
		t.Errorf("no match should be empty, got %v", paths(got))
	}
}

func TestFilterDirsLiteralPathFirst(t *testing.T) {
	tmp := t.TempDir()
	got := filterDirs([]string{"~/src/x"}, tmp+"/")
	if len(got) == 0 || got[0].path != tmp {
		t.Errorf("existing typed path should be first, got %v", paths(got))
	}
	if got := filterDirs(nil, tmp+"/missing"); len(got) != 0 {
		t.Errorf("missing typed path should not be offered, got %v", paths(got))
	}
}

func TestFuzzyMatchHighlightsBytes(t *testing.T) {
	_, idx, ok := fuzzyMatch("cd", "~/src/tmux-dash")
	if !ok || len(idx) != 2 || "~/src/tmux-dash"[idx[0]] != 'c' || "~/src/tmux-dash"[idx[1]] != 'd' {
		t.Errorf("got idx %v ok %v", idx, ok)
	}
}

func TestLoadDirsStartsWithCwd(t *testing.T) {
	cwd, _ := os.Getwd()
	got := loadDirs(cwd, nil)
	if len(got) == 0 || got[0] != tildePath(cwd) {
		t.Errorf("cwd should be first, got %v", got[:min(3, len(got))])
	}
	seen := map[string]bool{}
	for _, d := range got {
		if seen[d] {
			t.Errorf("duplicate %s", d)
		}
		seen[d] = true
	}
}
