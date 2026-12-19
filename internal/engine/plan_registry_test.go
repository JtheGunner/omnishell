package engine_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/JtheGunner/omnishell/internal/config"
	"github.com/JtheGunner/omnishell/internal/engine"
	"github.com/JtheGunner/omnishell/internal/lockfile"
	"github.com/JtheGunner/omnishell/internal/module"
	"github.com/JtheGunner/omnishell/internal/pkgmgr"
)

const registryHash = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func registryRecord(allowHooks string) string {
	return "registry_url = \"https://registry.example.com/omnishell\"\n" +
		"version = \"1.0.0\"\narchive_sha256 = \"" + registryHash + "\"\n\n" +
		"[decisions]\nallow_hooks = " + allowHooks + "\n\n" +
		"[[files]]\npath = \"manifest.toml\"\nsha256 = \"" + registryHash + "\"\nexecutable = false\n"
}

// planRegistryFallbackHooked copies the fallback-hooked fixture into a temp
// user dir with a .registry.toml and plans it without a package manager, which
// is the path that selects the fallback.
func planRegistryFallbackHooked(t *testing.T, allowHooks string) engine.ModulePlan {
	t.Helper()
	src := "testdata/modules/fallback-hooked"
	userDir := t.TempDir()
	dst := filepath.Join(userDir, "fallback-hooked")
	if err := os.MkdirAll(filepath.Join(dst, "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"manifest.toml", "zsh.tmpl", "bash.tmpl", "hooks/check.sh", "hooks/install.sh"} {
		b, err := os.ReadFile(filepath.Join(src, f))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dst, f), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dst, ".registry.toml"), []byte(registryRecord(allowHooks)), 0o644); err != nil {
		t.Fatal(err)
	}
	reg, err := module.LoadRegistry(nil, userDir)
	if err != nil {
		t.Fatal(err)
	}
	e := testEngine(t, &pkgmgr.MockManager{})
	e.Registry = reg
	e.Manager = nil
	e.ManagerOK = false
	cfg := config.Config{
		Omnishell: config.OmnishellSection{Version: 1, Shells: []string{"bash"}},
		Modules:   map[string]config.ModuleConfig{"fallback-hooked": {Enabled: true}},
	}
	p, err := engine.ComputePlan(e, cfg, lockfile.Lock{Modules: map[string]lockfile.ModuleState{}}, false)
	if err != nil {
		t.Fatal(err)
	}
	return p.Modules["fallback-hooked"]
}

func TestComputePlanRegistryModuleWithoutApprovalDropsHooksAndFallbacks(t *testing.T) {
	mp := planRegistryFallbackHooked(t, "false")
	if mp.UsesFallback || mp.UsesCheckHook || len(mp.Manifest.Packages.Fallback) != 0 || len(mp.MissingPackages) != 0 {
		t.Fatalf("gated plan must have no fallback or hook: %+v", mp)
	}
}

func TestComputePlanRegistryModuleWithApprovalKeepsHooksAndFallbacks(t *testing.T) {
	mp := planRegistryFallbackHooked(t, "true")
	if !mp.UsesFallback || !mp.UsesCheckHook {
		t.Fatalf("approved plan must behave like a local module: %+v", mp)
	}
}
