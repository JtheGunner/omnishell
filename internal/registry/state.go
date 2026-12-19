package registry

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"

	"github.com/JtheGunner/omnishell/internal/atomicfile"
)

// StateFileName is the file, inside the config directory, that remembers the
// last seen index sequence per registry URL. It is deliberately not part of any
// backup session, so a rollback can never lower a recorded sequence.
const StateFileName = "registry-state.json"

const stateVersion = 1

type stateEntry struct {
	Sequence int64 `json:"sequence"`
}

type stateFile struct {
	Version    int                   `json:"version"`
	Registries map[string]stateEntry `json:"registries"`
}

// State is the parsed registry-state.json.
type State struct {
	registries map[string]stateEntry
}

// LoadState reads the state file at path. A missing file is a first contact
// and yields an empty State; any other read or parse problem is an error and is
// never treated as empty.
func LoadState(path string) (State, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return State{registries: map[string]stateEntry{}}, nil
		}
		return State{}, fmt.Errorf("%w: %s", ErrState, err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var f stateFile
	if err := dec.Decode(&f); err != nil {
		return State{}, fmt.Errorf("%w: %s: %s", ErrState, path, err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return State{}, fmt.Errorf("%w: %s: trailing data", ErrState, path)
	}
	if f.Version != stateVersion {
		return State{}, fmt.Errorf("%w: %s: unsupported version %d", ErrState, path, f.Version)
	}
	if f.Registries == nil {
		f.Registries = map[string]stateEntry{}
	}
	for url, e := range f.Registries {
		if e.Sequence < 0 {
			return State{}, fmt.Errorf("%w: %s: negative sequence for %s", ErrState, path, url)
		}
	}
	return State{registries: f.Registries}, nil
}

// Sequence returns the last seen sequence for a registry URL, and false on
// first contact.
func (s State) Sequence(url string) (int64, bool) {
	e, ok := s.registries[url]
	return e.Sequence, ok
}

// withSequence returns a copy of the state in which url's stored sequence is
// at least seq. The stored value never goes down.
func (s State) withSequence(url string, seq int64) State {
	next := make(map[string]stateEntry, len(s.registries)+1)
	for k, v := range s.registries {
		next[k] = v
	}
	if cur, ok := next[url]; !ok || seq > cur.Sequence {
		next[url] = stateEntry{Sequence: seq}
	}
	return State{registries: next}
}

// save writes the state atomically.
func (s State) save(path string) error {
	data, err := json.MarshalIndent(stateFile{Version: stateVersion, Registries: s.registries}, "", "  ")
	if err != nil {
		return fmt.Errorf("%w: %s", ErrState, err)
	}
	if err := atomicfile.WriteFile(path, append(data, '\n'), 0o600); err != nil {
		return fmt.Errorf("%w: %s", ErrState, err)
	}
	return nil
}
