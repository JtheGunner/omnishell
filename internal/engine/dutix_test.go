package engine_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JtheGunner/omnishell/internal/config"
	"github.com/JtheGunner/omnishell/internal/engine"
	"github.com/JtheGunner/omnishell/internal/lockfile"
	"github.com/JtheGunner/omnishell/internal/module"
	"github.com/JtheGunner/omnishell/internal/pkgmgr"
	"github.com/JtheGunner/omnishell/internal/platform"
	"github.com/JtheGunner/omnishell/modules"
)

func builtinRegistry(t *testing.T) module.Registry {
	t.Helper()
	reg, err := module.LoadRegistry(modules.FS(), "")
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

func TestComputePlanSkipsBuiltinDutixOnLinux(t *testing.T) {
	e := testEngine(t, &pkgmgr.MockManager{NameV: "apt", DetectV: true, Installed: map[string]bool{}})
	e.Registry = builtinRegistry(t)
	cfg := config.Config{
		Omnishell: config.OmnishellSection{Version: 1, Shells: []string{"bash"}},
		Modules:   map[string]config.ModuleConfig{"dutix": {Enabled: true}},
	}
	p, err := engine.ComputePlan(e, cfg, lockfile.Lock{Modules: map[string]lockfile.ModuleState{}}, false)
	if err != nil {
		t.Fatal(err)
	}
	mp, ok := p.Modules["dutix"]
	if !ok || mp.Action != engine.ActionSkip {
		t.Fatalf("dutix plan = %+v, want ActionSkip", mp)
	}
	if contains(p.Order, "dutix") {
		t.Errorf("Order = %v, must not contain dutix", p.Order)
	}
	if len(mp.MissingPackages) != 0 {
		t.Errorf("MissingPackages = %+v, want none", mp.MissingPackages)
	}
	text := engine.RenderPlan(p)
	if !strings.Contains(strings.Join(strings.Fields(text), " "), "skip dutix not supported on linux") {
		t.Errorf("plan output lacks the skip line:\n%s", text)
	}
}

func TestApplyOnLinuxIgnoresBuiltinDutix(t *testing.T) {
	home := t.TempDir()
	var out bytes.Buffer
	mgr := &pkgmgr.MockManager{NameV: "apt", DetectV: true, Installed: map[string]bool{}}
	e := applyEngine(t, home, mgr, &out)
	e.Platform.Shells[0].Present = true // zsh too, so both init files are written
	e.Registry = builtinRegistry(t)
	configDir := filepath.Join(home, ".config", "omnishell")
	cfgPath := filepath.Join(configDir, "config.toml")
	// history gives apply something to write, so the init files exist.
	writeConfig(t, cfgPath, `
[omnishell]
version = 1
shells = ["zsh", "bash"]
[modules.dutix]
enabled = true
[modules.history]
enabled = true
`)
	cfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Apply(cfg, cfgPath, filepath.Join(configDir, "state.lock.json"), engine.ApplyOptions{Yes: true}); err != nil {
		t.Fatalf("Apply: %v\n%s", err, out.String())
	}
	if len(mgr.InstallCalls) != 0 {
		t.Errorf("InstallCalls = %+v, want none", mgr.InstallCalls)
	}
	for _, name := range []string{"init.zsh", "init.bash"} {
		content, err := os.ReadFile(filepath.Join(configDir, name))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(content), "history") {
			t.Errorf("%s lacks the history section:\n%s", name, content)
		}
		if strings.Contains(string(content), "dutix") {
			t.Errorf("%s must not contain a dutix section:\n%s", name, content)
		}
	}
}

func TestComputePlanDegradesBuiltinDutixOnMacOSWithoutManager(t *testing.T) {
	e := noManagerEngine(t)
	e.Platform.OS = platform.MacOS
	e.Registry = builtinRegistry(t)
	mp := planNoManager(t, e, "dutix")
	if mp.DegradedReason != "no package manager detected" {
		t.Fatalf("DegradedReason = %q, want %q", mp.DegradedReason, "no package manager detected")
	}
	if len(mp.MissingPackages) != 0 {
		t.Errorf("MissingPackages = %+v, want none", mp.MissingPackages)
	}
}
