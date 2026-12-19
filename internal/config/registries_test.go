package config_test

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JtheGunner/omnishell/internal/config"
)

func keyText(fill byte, n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = fill
	}
	return base64.StdEncoding.EncodeToString(b)
}

func registryConfig(url string, keys ...string) string {
	quoted := make([]string, len(keys))
	for i, k := range keys {
		quoted[i] = `"` + k + `"`
	}
	return "[registries.team]\nurl = \"" + url + "\"\nkeys = [" + strings.Join(quoted, ", ") + "]\n"
}

func TestLoadRegistries(t *testing.T) {
	body := registryConfig("https://registry.example.com/mods", keyText(1, 32), keyText(2, 32)) +
		"[registries.other]\nurl = \"https://other.example.com\"\nkeys = [\"" + keyText(3, 32) + "\"]\n"
	c, err := config.Load(writeConfigFile(t, body))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	team, ok := c.Registries["team"]
	if !ok || team.URL != "https://registry.example.com/mods" || len(team.Keys) != 2 {
		t.Fatalf("team = %+v", team)
	}
	if len(team.Keys[0]) != ed25519.PublicKeySize || team.Keys[1][0] != 2 {
		t.Fatalf("keys not decoded: %v", team.Keys)
	}
	if len(c.Registries) != 2 {
		t.Fatalf("registries = %d, want 2", len(c.Registries))
	}
}

func TestLoadWithoutRegistries(t *testing.T) {
	c, err := config.Load(writeConfigFile(t, "[omnishell]\nversion = 1\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Registries) != 0 {
		t.Fatalf("registries = %v", c.Registries)
	}
}

func TestLoadRejectsInvalidRegistries(t *testing.T) {
	good := keyText(1, 32)
	// 0xfb 0xff yields "+" and "/" in standard base64, "-" and "_" in the URL-safe form.
	urlSafe := strings.NewReplacer("+", "-", "/", "_").Replace(base64.StdEncoding.EncodeToString(append(make([]byte, 0, 32), []byte{
		0xfb, 0xff, 0xfe, 0xfb, 0xff, 0xfe, 0xfb, 0xff, 0xfe, 0xfb, 0xff, 0xfe, 0xfb, 0xff, 0xfe, 0xfb,
		0xff, 0xfe, 0xfb, 0xff, 0xfe, 0xfb, 0xff, 0xfe, 0xfb, 0xff, 0xfe, 0xfb, 0xff, 0xfe, 0xfb, 0xff,
	}...)))
	tests := map[string]string{
		"http url":         registryConfig("http://registry.example.com", good),
		"no scheme":        registryConfig("registry.example.com", good),
		"ftp url":          registryConfig("ftp://registry.example.com", good),
		"userinfo":         registryConfig("https://user:pw@registry.example.com", good),
		"user only":        registryConfig("https://user@registry.example.com", good),
		"no host":          registryConfig("https:///path", good),
		"query":            registryConfig("https://registry.example.com/?a=b", good),
		"empty url":        registryConfig("", good),
		"missing url":      "[registries.team]\nkeys = [\"" + good + "\"]\n",
		"no keys":          registryConfig("https://registry.example.com"),
		"missing keys":     "[registries.team]\nurl = \"https://registry.example.com\"\n",
		"not base64":       registryConfig("https://registry.example.com", "%%%not-base64%%%"),
		"url-safe base64":  registryConfig("https://registry.example.com", urlSafe),
		"too short":        registryConfig("https://registry.example.com", keyText(1, 31)),
		"too long":         registryConfig("https://registry.example.com", keyText(1, 33)),
		"one bad of many":  registryConfig("https://registry.example.com", good, keyText(1, 16)),
		"unknown key":      registryConfig("https://registry.example.com", good) + "extra = 1\n",
		"duplicate url":    registryConfig("https://registry.example.com", good) + "[registries.second]\nurl = \"https://registry.example.com\"\nkeys = [\"" + good + "\"]\n",
		"wrong value type": "[registries.team]\nurl = 5\nkeys = []\n",
	}
	for name, body := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := config.Load(writeConfigFile(t, body))
			if err == nil {
				t.Fatal("expected a config error")
			}
			var cerr config.Error
			if !errors.As(err, &cerr) {
				t.Fatalf("error %T is not config.Error: %v", err, err)
			}
		})
	}
}

func TestEditsKeepRegistriesByteForByte(t *testing.T) {
	registries := "# my registry\n" + registryConfig("https://registry.example.com/mods", keyText(1, 32))
	initial := "[omnishell]\nversion = 1\n\n[modules.fzf]\nenabled = false\n\n[modules.fzf.options]\nctrl_r = true\n\n" + registries
	p := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(p, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}
	steps := []func() error{
		func() error { return config.SetEnabled(p, "fzf", true) },
		func() error { return config.SetEnabled(p, "newmod", true) },
		func() error { return config.SetOption(p, "fzf", "ctrl_r", false) },
		func() error { return config.SetEnabled(p, "newmod", false) },
	}
	for i, step := range steps {
		if err := step(); err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
		got, _ := os.ReadFile(p)
		if !strings.Contains(string(got), registries) {
			t.Fatalf("step %d changed [registries]:\n%s", i, got)
		}
		if _, err := config.Load(p); err != nil {
			t.Fatalf("step %d: result does not load: %v", i, err)
		}
	}
}
