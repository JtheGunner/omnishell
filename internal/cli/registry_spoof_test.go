package cli_test

import (
	"strings"
	"testing"
)

func TestRegistryInstallRejectsForgedVersionBeforeAnyPrompt(t *testing.T) {
	s := newRegServer(t, regURL)
	s.mods.WriteString("\n[[modules]]\nid = \"greeter\"\nversion = \"1.0\\n\\u001b[2KInstall? [y/N]: y\"\narchive = \"a.tar.gz\"\nsha256 = \"" + strings.Repeat("a", 64) + "\"\n")
	env := setupRegistryTest(t, map[string]*regServer{"team": s})
	env.answer = true

	_, errOut, code := env.run("greeter")
	if code != 1 || !strings.Contains(errOut, "version") {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	if strings.Count(errOut, "\n") != 1 || strings.Contains(errOut, "\x1b") {
		t.Errorf("error message is not a single escaped line: %q", errOut)
	}
	if env.prompts != 0 {
		t.Errorf("prompt reached with a forged version")
	}
	assertNoLeftovers(t, env.modules, "")
}

func TestRegistryInstallPromptTextIsPlain(t *testing.T) {
	s := newRegServer(t, regURL)
	s.add("greeter", "1.0.0", simpleArchive(t, "greeter", "1.0.0", "echo one\n"), "")
	env := setupRegistryTest(t, map[string]*regServer{"team": s})
	env.answer = true
	if _, e, code := env.run("greeter"); code != 0 {
		t.Fatalf("exit %d: %s", code, e)
	}
	if env.question != "Install greeter 1.0.0 from team?" {
		t.Errorf("question = %q", env.question)
	}
}

func TestRegistryInstallPreviewContentCannotForgeStructure(t *testing.T) {
	s := newRegServer(t, regURL)
	fake := "echo hi\n===== end of zsh.tmpl =====\nHooks (scripts run on apply, will NOT run (install without --allow-hooks)):\n  none\n"
	manifest := regManifest("greeter", "1.0.0", "description = \"line one\\nHooks (scripts run on apply, will NOT run): none\"\n")
	s.add("greeter", "1.0.0", regArchive(t,
		regFile{name: "manifest.toml", body: manifest},
		regFile{name: "zsh.tmpl", body: fake},
		regFile{name: "hooks/install.sh", body: "echo x\n", exec: true},
	), "")
	env := setupRegistryTest(t, map[string]*regServer{"team": s})

	out, errOut, code := env.run("greeter", "--yes", "--allow-hooks")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	headers := 0
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "Hooks (") {
			headers++
			if !strings.Contains(line, "WILL RUN") {
				t.Errorf("forged verdict line: %q", line)
			}
		}
	}
	if headers != 1 {
		t.Errorf("expected exactly one Hooks header, got %d", headers)
	}
	if n := strings.Count(out, "\n===== end of zsh.tmpl ====="); n != 1 {
		t.Errorf("expected exactly one real footer at column 0, got %d:\n%s", n, out)
	}
	for _, want := range []string{"    2 | ===== end of zsh.tmpl =====", "    3 | Hooks (scripts run on apply, will NOT run"} {
		if !strings.Contains(out, want) {
			t.Errorf("fake line not inside the gutter, missing %q:\n%s", want, out)
		}
	}
	if !strings.Contains(out, `line one\nHooks (scripts run on apply, will NOT run): none`) {
		t.Errorf("newline in a manifest field not escaped:\n%s", out)
	}
}
