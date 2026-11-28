package modules_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// zesHookEnv is a sandbox for the zsh-edit-select hooks: a vendor dir whose
// plugin clone is a real git repo with a stub installer that records its
// arguments, and a config dir for the state file.
type zesHookEnv struct {
	t         *testing.T
	vendor    string
	configDir string
	argsLog   string
	options   map[string]string
}

func newZesHookEnv(t *testing.T) *zesHookEnv {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git not installed")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh not installed")
	}

	root := t.TempDir()
	env := &zesHookEnv{
		t:         t,
		vendor:    filepath.Join(root, "vendor"),
		configDir: filepath.Join(root, "config"),
		argsLog:   filepath.Join(root, "installer-args.log"),
		options:   map[string]string{},
	}
	plugin := filepath.Join(env.vendor, "zsh-edit-select")
	installerDir := filepath.Join(plugin, "assets", "auto-install")
	for _, dir := range []string{installerDir, env.configDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	env.writeStubInstaller(installerDir, 0)

	for _, args := range [][]string{
		{"init", "-q"},
		{"-c", "user.name=t", "-c", "user.email=t@example.com", "add", "-A"},
		{"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", "stub"},
	} {
		cmd := exec.Command(git, append([]string{"-C", plugin}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return env
}

// writeStubInstaller replaces the installer with one that logs its arguments
// and exits with code.
func (e *zesHookEnv) writeStubInstaller(installerDir string, code int) {
	e.t.Helper()
	script := "#!/bin/bash\necho \"$*\" >>" + e.argsLog + "\nexit " + string(rune('0'+code)) + "\n"
	if err := os.WriteFile(filepath.Join(installerDir, "install.sh"), []byte(script), 0o755); err != nil {
		e.t.Fatal(err)
	}
}

// run materialises the hook like the engine does and runs it with the module
// environment. It returns the exit code.
func (e *zesHookEnv) run(hook string) int {
	e.t.Helper()
	body, err := zesModule(e.t).ReadHook(hook)
	if err != nil {
		e.t.Fatalf("read %s hook: %v", hook, err)
	}
	script := filepath.Join(e.t.TempDir(), hook+".sh")
	if err := os.WriteFile(script, body, 0o700); err != nil {
		e.t.Fatal(err)
	}

	cmd := exec.Command("sh", script)
	cmd.Env = append(os.Environ(),
		"OMNISHELL_VENDOR_DIR="+e.vendor,
		"OMNISHELL_CONFIG_DIR="+e.configDir,
		"OMNISHELL_PLATFORM=macos",
		"OMNISHELL_SHELL=zsh",
	)
	for _, name := range []string{
		"ghostty", "kitty", "alacritty", "wezterm", "foot", "konsole", "iterm2", "vscode", "windows_terminal",
	} {
		value := e.options[name]
		if value == "" {
			value = "false"
		}
		cmd.Env = append(cmd.Env, "OMNISHELL_OPT_TERMINAL_"+strings.ToUpper(name)+"="+value)
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			return exit.ExitCode()
		}
		e.t.Fatalf("%s hook: %v\n%s", hook, err, out)
	}
	return 0
}

func (e *zesHookEnv) installerCalls() []string {
	data, err := os.ReadFile(e.argsLog)
	if err != nil {
		return nil
	}
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

func (e *zesHookEnv) stateFile() string {
	return filepath.Join(e.configDir, "zsh-edit-select.terminals")
}

func TestZshEditSelectHooksExist(t *testing.T) {
	m := zesModule(t)
	for _, hook := range []string{"check", "install"} {
		if !m.HasHook(hook) {
			t.Errorf("module has no %s hook", hook)
		}
	}
}

// With no terminal chosen nothing is configured and nothing is recorded.
func TestZshEditSelectHooksDoNothingWithoutTerminals(t *testing.T) {
	env := newZesHookEnv(t)
	if code := env.run("check"); code != 0 {
		t.Errorf("check = %d, want 0 (nothing to configure)", code)
	}
	if code := env.run("install"); code != 0 {
		t.Errorf("install = %d, want 0", code)
	}
	if calls := env.installerCalls(); len(calls) != 0 {
		t.Errorf("installer ran without a chosen terminal: %v", calls)
	}
	if _, err := os.Stat(env.stateFile()); err == nil {
		t.Error("a state file was written without a chosen terminal")
	}
}

func TestZshEditSelectHooksConfigureChosenTerminalsOnce(t *testing.T) {
	env := newZesHookEnv(t)
	env.options["ghostty"] = "true"
	env.options["kitty"] = "true"

	if code := env.run("check"); code != 1 {
		t.Fatalf("check before the first install = %d, want 1", code)
	}
	if code := env.run("install"); code != 0 {
		t.Fatalf("install = %d, want 0", code)
	}
	want := "--local --mode integrate --non-interactive --terminals ghostty,kitty"
	if calls := env.installerCalls(); len(calls) != 1 || calls[0] != want {
		t.Fatalf("installer calls = %v, want exactly [%q]", calls, want)
	}
	if code := env.run("check"); code != 0 {
		t.Errorf("check after install = %d, want 0 (so the installer is not run again)", code)
	}
}

func TestZshEditSelectHooksRerunWhenTheChoiceChanges(t *testing.T) {
	env := newZesHookEnv(t)
	env.options["ghostty"] = "true"
	if code := env.run("install"); code != 0 {
		t.Fatalf("install = %d", code)
	}

	env.options["kitty"] = "true"
	if code := env.run("check"); code != 1 {
		t.Errorf("check after adding a terminal = %d, want 1", code)
	}

	env.options["kitty"] = "false"
	if code := env.run("check"); code != 0 {
		t.Errorf("check with the original choice = %d, want 0", code)
	}
}

func TestZshEditSelectHooksRerunWhenThePluginChanges(t *testing.T) {
	env := newZesHookEnv(t)
	env.options["ghostty"] = "true"
	if code := env.run("install"); code != 0 {
		t.Fatalf("install = %d", code)
	}

	plugin := filepath.Join(env.vendor, "zsh-edit-select")
	cmd := exec.Command("git", "-C", plugin, "-c", "user.name=t", "-c", "user.email=t@example.com",
		"commit", "-q", "--allow-empty", "-m", "next")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v\n%s", err, out)
	}
	if code := env.run("check"); code != 1 {
		t.Errorf("check after the clone moved = %d, want 1", code)
	}
}

// A failing installer must fail the hook and leave no state, so the next
// apply tries again instead of believing the terminals are configured.
func TestZshEditSelectHookFailsAndKeepsNoStateWhenInstallerFails(t *testing.T) {
	env := newZesHookEnv(t)
	env.options["ghostty"] = "true"
	env.writeStubInstaller(filepath.Join(env.vendor, "zsh-edit-select", "assets", "auto-install"), 1)

	if code := env.run("install"); code == 0 {
		t.Fatal("install = 0, want a failure when the installer fails")
	}
	if _, err := os.Stat(env.stateFile()); err == nil {
		t.Error("a state file was written after a failed installer run")
	}
	if code := env.run("check"); code != 1 {
		t.Errorf("check after a failed run = %d, want 1", code)
	}
}

func TestZshEditSelectHookFailsWhenInstallerIsMissing(t *testing.T) {
	env := newZesHookEnv(t)
	env.options["ghostty"] = "true"
	installer := filepath.Join(env.vendor, "zsh-edit-select", "assets", "auto-install", "install.sh")
	if err := os.Remove(installer); err != nil {
		t.Fatal(err)
	}
	if code := env.run("install"); code == 0 {
		t.Error("install = 0, want a failure when the installer is missing")
	}
}
