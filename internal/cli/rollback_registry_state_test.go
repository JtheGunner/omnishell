package cli_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JtheGunner/omnishell/internal/cli"
)

func TestRollbackLeavesRegistryStateUntouched(t *testing.T) {
	home, _ := setupModuleCLITest(t)
	configDir := filepath.Join(home, ".config", "omnishell")
	cli.SetLookPathForTest(zshPresentLookPath)

	var out, errb bytes.Buffer
	for _, args := range [][]string{{"init"}, {"enable", "completion"}, {"apply", "--yes"}} {
		out.Reset()
		errb.Reset()
		if code := cli.Execute(args, &out, &errb); code != 0 {
			t.Fatalf("%v exit %d: %s\n%s", args, code, errb.String(), out.String())
		}
	}

	state := filepath.Join(configDir, "registry-state.json")
	content := []byte("{\"version\":1,\"registries\":{\"https://registry.example.com\":{\"sequence\":42}}}")
	if err := os.WriteFile(state, content, 0o600); err != nil {
		t.Fatal(err)
	}

	out.Reset()
	errb.Reset()
	if code := cli.Execute([]string{"rollback"}, &out, &errb); code != 0 {
		t.Fatalf("rollback list exit %d: %s", code, errb.String())
	}
	target := strings.Fields(strings.Split(strings.TrimSpace(out.String()), "\n")[0])[0]
	out.Reset()
	errb.Reset()
	if code := cli.Execute([]string{"rollback", "--to", target, "--yes"}, &out, &errb); code != 0 {
		t.Fatalf("rollback exit %d: %s\n%s", code, errb.String(), out.String())
	}

	got, err := os.ReadFile(state)
	if err != nil {
		t.Fatalf("registry-state.json missing after rollback: %v", err)
	}
	if !bytes.Equal(got, content) {
		t.Fatalf("registry-state.json changed by rollback: %s", got)
	}
}
