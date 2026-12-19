// Package registry fetches and verifies the signed index of a remote module
// registry (design: docs/design-decisions.md, "Remote module registry").
//
// An index is only returned when its Ed25519 signature matches a pinned key,
// it has not expired, its sequence is not lower than the last one seen for the
// registry URL, and its content is valid. The package never loads archives and
// imports neither cli nor engine.
package registry

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	maxIndexBytes     = 1 << 20
	maxSignatureBytes = 4 << 10
	maxRedirects      = 5

	indexName     = "index.toml"
	signatureName = "index.toml.sig"
)

// HTTPClient is the part of *http.Client the package needs. Tests inject fakes.
type HTTPClient interface {
	Do(req *http.Request) (*http.Response, error)
}

// Source is a configured registry: its HTTPS URL and the pinned public keys.
type Source struct {
	URL  string
	Keys []ed25519.PublicKey
}

// NewHTTPClient returns a client whose redirects stay on the registry host and
// on HTTPS.
func NewHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return errors.New("too many redirects")
			}
			return sameHostHTTPS(via[0].URL, req.URL)
		},
	}
}

func sameHostHTTPS(origin, target *url.URL) error {
	if target.Scheme != "https" || target.Host != origin.Host {
		return fmt.Errorf("redirect to %s leaves the registry host", target.Redacted())
	}
	return nil
}

// FetchIndex downloads index.toml and index.toml.sig below src.URL, verifies
// them and returns the index. statePath is the registry-state.json file. The
// stored sequence is raised only after every check passed. now is the clock for
// the expiry check.
func FetchIndex(ctx context.Context, client HTTPClient, src Source, statePath string, now time.Time) (Index, error) {
	base, err := url.Parse(src.URL)
	if err != nil || base.Scheme != "https" || base.Hostname() == "" || base.User != nil {
		return Index{}, fetchErr("registry URL %q must be an https URL without credentials", src.URL)
	}
	if len(src.Keys) == 0 {
		return Index{}, signatureErr("no public key pinned for %s", src.URL)
	}

	state, err := LoadState(statePath)
	if err != nil {
		return Index{}, err
	}

	root := *base
	if !strings.HasSuffix(root.Path, "/") {
		root.Path += "/"
	}
	indexData, err := get(ctx, client, &root, indexName, maxIndexBytes)
	if err != nil {
		return Index{}, err
	}
	sigData, err := get(ctx, client, &root, signatureName, maxSignatureBytes)
	if err != nil {
		return Index{}, err
	}

	if err := verify(src.Keys, indexData, sigData); err != nil {
		return Index{}, err
	}
	idx, err := parseIndex(indexData, base)
	if err != nil {
		return Index{}, err
	}
	if !now.Before(idx.Expires) {
		return Index{}, fmt.Errorf("%w: expired at %s", ErrExpired, idx.Expires.UTC().Format(time.RFC3339))
	}
	if last, ok := state.Sequence(src.URL); ok && idx.Sequence < last {
		return Index{}, fmt.Errorf("%w: sequence %d is lower than the last seen %d", ErrStale, idx.Sequence, last)
	}

	if last, ok := state.Sequence(src.URL); !ok || idx.Sequence > last {
		if err := state.withSequence(src.URL, idx.Sequence).save(statePath); err != nil {
			return Index{}, err
		}
	}
	return idx, nil
}

func verify(keys []ed25519.PublicKey, data, sigText []byte) error {
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sigText)))
	if err != nil {
		return signatureErr("%s is not standard base64", signatureName)
	}
	if len(sig) != ed25519.SignatureSize {
		return signatureErr("signature must be %d bytes, got %d", ed25519.SignatureSize, len(sig))
	}
	for _, key := range keys {
		if len(key) == ed25519.PublicKeySize && ed25519.Verify(key, data, sig) {
			return nil
		}
	}
	return signatureErr("no pinned key verifies the signature")
}

// get downloads name below root, refusing responses that are not 200, that
// ended up off the registry host, or that exceed limit bytes.
func get(ctx context.Context, client HTTPClient, root *url.URL, name string, limit int64) ([]byte, error) {
	target := root.ResolveReference(&url.URL{Path: name})
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, fetchErr("%s: %s", name, err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fetchErr("%s: %s", name, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.Request != nil && resp.Request.URL != nil {
		if err := sameHostHTTPS(root, resp.Request.URL); err != nil {
			return nil, fetchErr("%s: %s", name, err)
		}
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fetchErr("%s: HTTP %d", name, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fetchErr("%s: %s", name, err)
	}
	if int64(len(data)) > limit {
		return nil, fetchErr("%s: larger than %d bytes", name, limit)
	}
	return data, nil
}
