package pkgmgr

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
)

// maxCapturedStderr bounds the stderr kept by RunCapturingStderr; the rest is dropped.
const maxCapturedStderr = 4096

// StderrRunner is an optional Runner capability: it runs a command and hands
// back its stderr instead of forwarding it, so a caller can classify a failure.
// The stderr is for classification only and must never be shown to the user (a
// remote URL may carry a token).
type StderrRunner interface {
	RunCapturingStderr(name string, args ...string) (stdout []byte, stderr string, err error)
}

// boundedBuffer keeps at most max bytes and silently drops the rest.
type boundedBuffer struct {
	buf bytes.Buffer
	max int
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	if room := b.max - b.buf.Len(); room > 0 {
		if len(p) < room {
			room = len(p)
		}
		b.buf.Write(p[:room])
	}
	return len(p), nil
}

// RunCapturingStderr runs name+args with LC_ALL=C (so messages are not
// translated), captures stdout and a bounded amount of stderr, and forwards
// neither. Other ExecRunner calls are unaffected.
func (e ExecRunner) RunCapturingStderr(name string, args ...string) ([]byte, string, error) {
	cmd := exec.Command(name, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	var out bytes.Buffer
	errBuf := &boundedBuffer{max: maxCapturedStderr}
	cmd.Stdout = &out
	cmd.Stderr = errBuf
	err := cmd.Run()
	return out.Bytes(), strings.TrimSpace(errBuf.buf.String()), err
}

// stderrReportsMissingRef reports whether git's stderr says the remote has no such ref.
func stderrReportsMissingRef(stderr string) bool {
	return strings.Contains(stderr, "couldn't find remote ref")
}
