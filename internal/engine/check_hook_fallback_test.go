package engine_test

import (
	"strings"
	"testing"

	"github.com/JtheGunner/omnishell/internal/engine"
	"github.com/JtheGunner/omnishell/internal/pkgmgr"
)

// A module whose software comes only from a fallback can still be gated by a
// check hook: the clone is not the whole requirement (zsh-edit-select configures
// terminals after cloning it).
func TestComputePlanUsesCheckHookForFallbackOnlyModule(t *testing.T) {
	withManager := testEngine(t, &pkgmgr.MockManager{NameV: "apt", DetectV: true, Installed: map[string]bool{}})
	for name, e := range map[string]engine.Engine{
		"without a manager": noManagerEngine(t),
		"with a manager":    withManager,
	} {
		if mp := planNoManager(t, e, "fallback-hooked"); !mp.UsesCheckHook {
			t.Errorf("%s: UsesCheckHook = false, want true", name)
		}
	}
}

// A module without a check hook never gets one, whatever its packages are.
func TestComputePlanLeavesModuleWithoutCheckHookAlone(t *testing.T) {
	e := testEngine(t, &pkgmgr.MockManager{NameV: "apt", DetectV: true, Installed: map[string]bool{"fzf": true}})
	if mp := planNoManager(t, e, "fzf"); mp.UsesCheckHook {
		t.Error("fzf has no check hook and must not use one")
	}
	if mp := planNoManager(t, noManagerEngine(t), "cargo-built"); mp.UsesCheckHook {
		t.Error("cargo-built has no check hook and must not use one")
	}
}

func TestApplyRunsCheckHookForFallbackOnlyModule(t *testing.T) {
	runner := &pkgmgr.MockRunner{}
	mgr := &pkgmgr.MockManager{NameV: "apt", DetectV: true, Installed: map[string]bool{}}
	if _, err := applyModule(t, "fallback-hooked", mgr, runner); err != nil {
		t.Fatal(err)
	}
	var ran bool
	for _, c := range runner.Calls {
		if strings.Contains(c, "omnishell-check-") {
			ran = true
		}
	}
	if !ran {
		t.Fatalf("check hook was not run; calls: %v", runner.Calls)
	}
}
