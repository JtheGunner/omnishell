package registry

import (
	"errors"
	"fmt"
)

// Sentinel errors for the reasons an index is refused. Callers match them with
// errors.Is; the wrapped message carries the details.
var (
	// ErrFetch means the index or its signature could not be downloaded.
	ErrFetch = errors.New("registry fetch failed")
	// ErrSignature means the signature is missing, malformed or matches no pinned key.
	ErrSignature = errors.New("registry index signature invalid")
	// ErrIndex means the signed index has invalid content.
	ErrIndex = errors.New("registry index invalid")
	// ErrVersion means a module version in the index is not a safe version string.
	ErrVersion = errors.New("module version is not valid")
	// ErrExpired means the index is past its expires timestamp.
	ErrExpired = errors.New("registry index expired")
	// ErrStale means the index sequence is lower than the last one seen.
	ErrStale = errors.New("registry index is older than the last seen one")
	// ErrState means registry-state.json could not be read or written.
	ErrState = errors.New("registry state unusable")
)

func fetchErr(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrFetch, fmt.Sprintf(format, args...))
}

func signatureErr(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrSignature, fmt.Sprintf(format, args...))
}

func indexErr(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrIndex, fmt.Sprintf(format, args...))
}
