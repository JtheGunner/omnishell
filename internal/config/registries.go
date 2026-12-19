package config

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"sort"
)

// rawRegistry mirrors one [registries.<name>] table on disk.
type rawRegistry struct {
	URL  string   `toml:"url"`
	Keys []string `toml:"keys"`
}

// RegistryConfig is one [registries.<name>] table: the HTTPS URL of a module
// registry and the Ed25519 public keys (decoded) that may sign its index.
type RegistryConfig struct {
	URL  string
	Keys []ed25519.PublicKey
}

// parseRegistries validates the [registries.<name>] tables: every URL is an
// absolute HTTPS URL without credentials, no URL appears twice, and every
// registry pins at least one standard-base64 Ed25519 public key (32 bytes).
func parseRegistries(in map[string]rawRegistry) (map[string]RegistryConfig, error) {
	names := make([]string, 0, len(in))
	for name := range in {
		names = append(names, name)
	}
	sort.Strings(names)

	out := make(map[string]RegistryConfig, len(in))
	seenURL := map[string]string{}
	for _, name := range names {
		r := in[name]
		if err := validateRegistryURL(r.URL); err != nil {
			return nil, fmt.Errorf("registries.%s.url: %w", name, err)
		}
		if other, dup := seenURL[r.URL]; dup {
			return nil, fmt.Errorf("registries.%s.url: duplicates registries.%s", name, other)
		}
		seenURL[r.URL] = name
		if len(r.Keys) == 0 {
			return nil, fmt.Errorf("registries.%s.keys: must list at least one Ed25519 public key", name)
		}
		keys := make([]ed25519.PublicKey, 0, len(r.Keys))
		for i, enc := range r.Keys {
			raw, err := base64.StdEncoding.DecodeString(enc)
			if err != nil {
				return nil, fmt.Errorf("registries.%s.keys[%d]: not standard base64", name, i)
			}
			if len(raw) != ed25519.PublicKeySize {
				return nil, fmt.Errorf("registries.%s.keys[%d]: must decode to %d bytes, got %d", name, i, ed25519.PublicKeySize, len(raw))
			}
			keys = append(keys, ed25519.PublicKey(raw))
		}
		out[name] = RegistryConfig{URL: r.URL, Keys: keys}
	}
	return out, nil
}

func validateRegistryURL(raw string) error {
	if raw == "" {
		return errors.New("must not be empty")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return errors.New("not a valid URL")
	}
	if u.Scheme != "https" {
		return errors.New("must use https")
	}
	if u.Hostname() == "" {
		return errors.New("must name a host")
	}
	if u.User != nil {
		return errors.New("must not contain credentials")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return errors.New("must not contain a query or fragment")
	}
	return nil
}
