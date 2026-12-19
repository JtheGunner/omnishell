package configsync_test

import (
	"strings"
	"testing"
)

func TestApplyKeepsRegistriesByteForByte(t *testing.T) {
	registries := "# pinned registry\n[registries.team]\nurl = \"https://registry.example.com/mods\"\n" +
		"keys = [\"AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQE=\"]\n"
	src := "[omnishell]\nversion = 1\n\n[modules.fzf]\nenabled = true\n\n[modules.gone]\nenabled = true\n\n" + registries
	out, _ := mustApply(t, src)
	if !strings.HasSuffix(out, registries) {
		t.Fatalf("[registries] changed:\n%s", out)
	}
	if strings.Contains(out, "[modules.gone]") {
		t.Fatalf("orphan module was not removed:\n%s", out)
	}

	between := "[omnishell]\nversion = 1\n\n" + registries + "\n[modules.fzf]\nenabled = true\n"
	out, _ = mustApply(t, between)
	if !strings.Contains(out, registries) {
		t.Fatalf("[registries] changed:\n%s", out)
	}
}
