package cli

import (
	"strings"
)

const (
	// diffContext is the number of unchanged lines shown around a change.
	diffContext = 3
	// diffMaxCells bounds the line-diff table (old lines x new lines after the
	// common head and tail are trimmed). Beyond it a changed file is shown as
	// one removal and one addition instead of a minimal diff.
	diffMaxCells = 4_000_000
)

// diffOp is one row of a line diff.
type diffOp struct {
	kind  byte // ' ' unchanged, '-' removed, '+' added
	oldNo int  // 1-based line number in the old text (0 for '+')
	newNo int  // 1-based line number in the new text (0 for '-')
	text  string
}

// splitLines splits text into lines; one trailing newline does not add an
// empty last line, and an empty text has no lines.
func splitLines(text string) []string {
	if text == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}

// diffLines computes a line diff of a against b from a longest common
// subsequence. Identical head and tail lines are trimmed first, which keeps the
// table small for the usual small edit.
func diffLines(a, b []string) []diffOp {
	head := 0
	for head < len(a) && head < len(b) && a[head] == b[head] {
		head++
	}
	tail := 0
	for tail < len(a)-head && tail < len(b)-head && a[len(a)-1-tail] == b[len(b)-1-tail] {
		tail++
	}
	var ops []diffOp
	for i := 0; i < head; i++ {
		ops = append(ops, diffOp{' ', i + 1, i + 1, a[i]})
	}
	ma, mb := a[head:len(a)-tail], b[head:len(b)-tail]
	ops = append(ops, diffMiddle(ma, mb, head)...)
	for i := 0; i < tail; i++ {
		oi, ni := len(a)-tail+i, len(b)-tail+i
		ops = append(ops, diffOp{' ', oi + 1, ni + 1, a[oi]})
	}
	return ops
}

// diffMiddle diffs the part between the common head and tail; offset is the
// number of lines already consumed on both sides.
func diffMiddle(a, b []string, offset int) []diffOp {
	var ops []diffOp
	if len(a)*len(b) > diffMaxCells {
		for i, l := range a {
			ops = append(ops, diffOp{'-', offset + i + 1, 0, l})
		}
		for j, l := range b {
			ops = append(ops, diffOp{'+', 0, offset + j + 1, l})
		}
		return ops
	}
	// lcs[i][j] is the LCS length of a[i:] and b[j:].
	lcs := make([][]int, len(a)+1)
	for i := range lcs {
		lcs[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			switch {
			case a[i] == b[j]:
				lcs[i][j] = lcs[i+1][j+1] + 1
			case lcs[i+1][j] >= lcs[i][j+1]:
				lcs[i][j] = lcs[i+1][j]
			default:
				lcs[i][j] = lcs[i][j+1]
			}
		}
	}
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		switch {
		case i < len(a) && j < len(b) && a[i] == b[j]:
			ops = append(ops, diffOp{' ', offset + i + 1, offset + j + 1, a[i]})
			i++
			j++
		case i < len(a) && (j == len(b) || lcs[i+1][j] >= lcs[i][j+1]):
			ops = append(ops, diffOp{'-', offset + i + 1, 0, a[i]})
			i++
		default:
			ops = append(ops, diffOp{'+', 0, offset + j + 1, b[j]})
			j++
		}
	}
	return ops
}

// diffHunks groups ops into hunks of changes with diffContext lines around
// them. It returns nil when nothing changed.
func diffHunks(ops []diffOp) [][]diffOp {
	var hunks [][]diffOp
	lastChange := -1 << 30
	start := -1
	flush := func(end int) {
		if start >= 0 {
			hunks = append(hunks, ops[start:end])
			start = -1
		}
	}
	for i, op := range ops {
		if op.kind == ' ' {
			continue
		}
		if start >= 0 && i-lastChange > 2*diffContext {
			flush(lastChange + diffContext + 1)
		}
		if start < 0 {
			start = max(0, i-diffContext)
		}
		lastChange = i
	}
	flush(min(len(ops), lastChange+diffContext+1))
	return hunks
}

// printDiff prints the line diff of old against new for one file. Every row
// sits behind a gutter (`<line> <marker>| `) that content cannot forge and is
// hard-wrapped like a file row; line text is escaped. name is already escaped.
func printDiff(out previewWriter, name string, oldText, newText []byte) {
	hunks := diffHunks(diffLines(splitLines(string(oldText)), splitLines(string(newText))))
	for _, h := range hunks {
		var oldN, newN, oldStart, newStart int
		for _, op := range h {
			if op.kind != '+' {
				if oldN == 0 {
					oldStart = op.oldNo
				}
				oldN++
			}
			if op.kind != '-' {
				if newN == 0 {
					newStart = op.newNo
				}
				newN++
			}
		}
		out.raw("@@ -%d,%d +%d,%d @@\n", oldStart, oldN, newStart, newN)
		for _, op := range h {
			no := op.newNo
			if op.kind == '-' {
				no = op.oldNo
			}
			text := escapeInline(op.text)
			for j, row := range wrapRows(text, previewContentWidth) {
				if j == 0 {
					out.raw("%4d %c| %s\n", no, op.kind, row)
					continue
				}
				out.raw("%s%s\n", gutterCont, row)
			}
		}
	}
	out.wrapped("===== ", "end of changes in "+name+" =====")
}
