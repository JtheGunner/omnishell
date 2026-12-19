// Package pkgmgr abstracts the system package manager (brew/apt/dnf/pacman/
// zypper/apk) plus a git-clone fallback, behind a small interface.
package pkgmgr

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

// maxErrStderr caps how much captured stderr is appended to a failed command's error.
const maxErrStderr = 1024

// Runner executes external commands. Injectable for tests.
type Runner interface {
	Run(name string, args ...string) ([]byte, error)
	Look(name string) (string, error)
}

// ExecRunner runs real commands, streaming their output to the given writers
// while also capturing stdout for the caller.
type ExecRunner struct {
	Stdout io.Writer
	Stderr io.Writer
}

// Run executes name+args, returning the captured stdout. When the command
// fails, the tail of its stderr is appended to the error so callers can tell
// failure causes apart (for example git's "couldn't find remote ref"). git runs
// with LC_ALL=C so that message is not translated.
func (e ExecRunner) Run(name string, args ...string) ([]byte, error) {
	cmd := exec.Command(name, args...)
	if name == "git" {
		cmd.Env = append(os.Environ(), "LC_ALL=C")
	}
	var buf, errBuf bytes.Buffer
	if e.Stdout != nil {
		cmd.Stdout = io.MultiWriter(&buf, e.Stdout)
	} else {
		cmd.Stdout = &buf
	}
	if e.Stderr != nil {
		cmd.Stderr = io.MultiWriter(&errBuf, e.Stderr)
	} else {
		cmd.Stderr = &errBuf
	}
	err := cmd.Run()
	if err != nil {
		if tail := stderrTail(errBuf.String()); tail != "" {
			err = fmt.Errorf("%w: %s", err, tail)
		}
	}
	return buf.Bytes(), err
}

func stderrTail(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > maxErrStderr {
		s = s[len(s)-maxErrStderr:]
	}
	return s
}

// Look resolves a binary in PATH.
func (e ExecRunner) Look(name string) (string, error) { return exec.LookPath(name) }

// Manager is one package manager.
type Manager interface {
	Name() string
	Detect() bool
	IsInstalled(pkg string) (bool, error)
	// Available reports whether the manager's repositories can provide pkg,
	// using read-only commands. An error means availability is unknown (the
	// probe itself failed); callers must not treat that as "unavailable".
	Available(pkg string) (bool, error)
	Install(pkgs []string) error
	NeedsSudo() bool
}

var linuxOrder = []string{"apt", "dnf", "pacman", "zypper", "apk"}

// DetectManager returns the first available manager for the OS, using r for
// both queries and installs.
func DetectManager(goos string, r Runner) (Manager, bool) {
	return DetectManagerWith(goos, r, r)
}

// DetectManagerWith is DetectManager with separate runners: queries runs the
// read-only commands that ask whether a package is installed or available,
// installs runs the commands that change the system. A caller can silence the
// former without hiding the progress of the latter.
func DetectManagerWith(goos string, queries, installs Runner) (Manager, bool) {
	var names []string
	switch goos {
	case "darwin":
		names = []string{"brew"}
	case "linux":
		names = linuxOrder
	default:
		return nil, false
	}
	for _, n := range names {
		m := newManager(n, queries, installs)
		if m != nil && m.Detect() {
			return m, true
		}
	}
	return nil, false
}
