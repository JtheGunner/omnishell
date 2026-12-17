package modules_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JtheGunner/omnishell/internal/graph"
	"github.com/JtheGunner/omnishell/internal/module"
	"github.com/JtheGunner/omnishell/modules"
)

func TestDutixGolden(t *testing.T) {
	for _, shell := range []string{"zsh", "bash"} {
		assertGoldenNamed(t, "dutix", shell, renderModule(t, "dutix", shell, nil))
		sheet := renderCheatsheet(t, "dutix", shell, nil)
		if !strings.Contains(sheet, "`completion` module") {
			t.Errorf("%s cheatsheet must name the completion module:\n%s", shell, sheet)
		}
		assertGoldenNamed(t, "dutix", "cheatsheet-"+shell, sheet)
	}
}

func TestDutixManifest(t *testing.T) {
	reg, err := module.LoadRegistry(modules.FS(), "")
	if err != nil {
		t.Fatal(err)
	}
	m, ok := reg.Get("dutix")
	if !ok {
		t.Fatal("module dutix not embedded")
	}
	mf := m.Manifest
	if got := strings.Join(mf.Platforms, ","); got != "macos" {
		t.Errorf("platforms = %v, want [macos]", mf.Platforms)
	}
	if got := strings.Join(mf.Shells, ","); got != "zsh,bash" {
		t.Errorf("shells = %v, want [zsh bash]", mf.Shells)
	}
	if got, want := mf.Module.Homepage, "https://github.com/jackchuka/dutix"; got != want {
		t.Errorf("homepage = %q, want %q", got, want)
	}
	if got := mf.Packages.ForManager("brew"); len(got) != 1 || got[0] != "jackchuka/tap/dutix" {
		t.Errorf("brew packages = %v, want [jackchuka/tap/dutix]", got)
	}
	for _, mgr := range []string{"apt", "dnf", "pacman", "zypper", "apk"} {
		if got := mf.Packages.ForManager(mgr); len(got) != 0 {
			t.Errorf("%s packages = %v, want none (macOS only)", mgr, got)
		}
	}
	if len(mf.Packages.Fallback) != 0 {
		t.Errorf("fallback = %+v, want none", mf.Packages.Fallback)
	}
	if len(mf.Options) != 0 {
		t.Errorf("options = %v, want none", mf.Options)
	}
}

func TestDutixLoadOrder(t *testing.T) {
	reg, err := module.LoadRegistry(modules.FS(), "")
	if err != nil {
		t.Fatal(err)
	}
	active := map[string]module.Manifest{}
	for _, id := range []string{"completion", "dutix", "zsh-completions"} {
		m, ok := reg.Get(id)
		if !ok {
			t.Fatalf("module %q not embedded", id)
		}
		active[id] = m.Manifest
	}
	order, err := graph.Order(active)
	if err != nil {
		t.Fatalf("graph.Order: %v", err)
	}
	pos := map[string]int{}
	for i, id := range order {
		pos[id] = i
	}
	// zsh-completions pushes completion back, so the alphabetical tie-break
	// alone cannot satisfy this.
	if pos["dutix"] < pos["completion"] {
		t.Fatalf("dutix must load after completion: %v", order)
	}
}

// TestDutixSnippetGuards runs the rendered snippet in a real shell with a fake
// dutix: it must load the completion only when both the binary and the shell's
// completion system are there, and stay silent and successful otherwise.
func TestDutixSnippetGuards(t *testing.T) {
	completionSystem := map[string]string{
		"zsh":  "compdef() { :; }\n",
		"bash": "_get_comp_words_by_ref() { :; }\n",
	}
	withDutix, withoutDutix := t.TempDir(), t.TempDir()
	fake := "#!/bin/sh\necho \"echo loaded $1 $2\"\n"
	if err := os.WriteFile(filepath.Join(withDutix, "dutix"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	for shell, flags := range map[string][]string{
		"zsh":  {"-f"},
		"bash": {"--norc", "--noprofile"},
	} {
		snippet := renderModule(t, "dutix", shell, nil)
		for _, tc := range []struct {
			name, path, setup, want string
		}{
			{"binary and completion system", withDutix, completionSystem[shell], "loaded completion " + shell + "\n"},
			{"no completion system", withDutix, "", ""},
			{"no binary", withoutDutix, completionSystem[shell], ""},
			{"neither", withoutDutix, "", ""},
		} {
			t.Run(shell+"/"+tc.name, func(t *testing.T) {
				bin, err := exec.LookPath(shell)
				if err != nil {
					t.Skipf("%s not installed", shell)
				}
				args := append([]string{}, flags...)
				cmd := exec.Command(bin, append(args, "-c", tc.setup+snippet)...)
				cmd.Env = []string{"PATH=" + tc.path, "HOME=" + t.TempDir()}
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Errorf("snippet failed: %v", err)
				}
				if string(out) != tc.want {
					t.Errorf("output = %q, want %q", out, tc.want)
				}
			})
		}
	}
}
