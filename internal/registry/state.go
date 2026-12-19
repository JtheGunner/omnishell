package registry

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"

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

// recordSequence raises the stored sequence for url to seq under an exclusive
// inter-process lock. The state is reloaded from disk while the lock is held,
// so a concurrent run that stored a higher value is never overwritten: a lower
// seq is refused with ErrStale, an equal one is accepted without a write.
func recordSequence(statePath, url string, seq int64) error {
	unlock, err := lockState(statePath)
	if err != nil {
		return err
	}
	defer unlock()

	state, err := LoadState(statePath)
	if err != nil {
		return err
	}
	last, seen := state.Sequence(url)
	if seen && seq < last {
		return fmt.Errorf("%w: sequence %d is lower than the last seen %d", ErrStale, seq, last)
	}
	if seen && seq == last {
		return nil
	}
	return state.withSequence(url, seq).save(statePath)
}

// lockState takes an exclusive flock on a lock file next to the state file and
// returns the function that releases it.
func lockState(statePath string) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(statePath), 0o755); err != nil {
		return nil, fmt.Errorf("%w: %s", ErrState, err)
	}
	f, err := os.OpenFile(statePath+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrState, err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("%w: lock: %s", ErrState, err)
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, nil
}
