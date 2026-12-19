package cli_test

import (
	"testing"

	"github.com/JtheGunner/omnishell/internal/cli"
)

func TestEscape(t *testing.T) {
	tests := []struct {
		name      string
		in        string
		want      string
		wantCount int
	}{
		{"plain text untouched", "echo hi\n\tdone", "echo hi\n\tdone", 0},
		{"umlauts and emoji untouched", "grüße 😀", "grüße 😀", 0},
		{"escape sequence", "a\x1b[31mb", `a\x1b[31mb`, 1},
		{"carriage return and nul", "a\rb\x00", `a\x0db\x00`, 2},
		{"delete", "\x7f", `\x7f`, 1},
		{"c1 control", "\u0085", `\u0085`, 1},
		{"bidi override", "a\u202eb", `a\u202eb`, 1},
		{"zero width space and joiner", "a\u200bb\u200d", `a\u200bb\u200d`, 2},
		{"byte order mark", "\ufeffx", `\ufeffx`, 1},
		{"no-break space", "a\u00a0b", `a\u00a0b`, 1},
		{"line separator", "\u2028", `\u2028`, 1},
		{"hangul filler", "\u3164", `\u3164`, 1},
		{"variation selector", "\ufe0f", `\ufe0f`, 1},
		{"tag character", "\U000e0001", `\U000e0001`, 1},
		{"combining grapheme joiner", "\u034f", `\u034f`, 1},
		{"mongolian free variation selectors", "\u180b\u180c\u180d\u180e\u180f", `\u180b\u180c\u180d\u180e\u180f`, 5},
		{"unassigned 2065", "\u2065", `\u2065`, 1},
		{"invisible operators", "\u2061\u2062\u2063\u2064", `\u2061\u2062\u2063\u2064`, 4},
		{"specials block", "\ufff0\ufff8", `\ufff0\ufff8`, 2},
		{"object replacement is graphic", "\ufffc", "\ufffc", 0},
		{"tag block start and end", "\U000e0000\U000e0fff", `\U000e0000\U000e0fff`, 2},
		{"supplementary variation selector", "\U000e0100", `\U000e0100`, 1},
		{"unassigned code point", "\u0378", `\u0378`, 1},
		{"unassigned supplementary", "\U0010fffe", `\U0010fffe`, 1},
		{"private use", "\ue000", `\ue000`, 1},
		{"braille blank", "\u2800", `\u2800`, 1},
		{"invalid utf-8 byte", "a\xffb", `a\xffb`, 1},
		{"truncated utf-8 sequence", "\xe2\x82", `\xe2\x82`, 2},
		{"overlong encoding", "\xc0\xaf", `\xc0\xaf`, 2},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, count := cli.Escape(tc.in)
			if got != tc.want || count != tc.wantCount {
				t.Fatalf("Escape(%q) = %q, %d; want %q, %d", tc.in, got, count, tc.want, tc.wantCount)
			}
		})
	}
}
