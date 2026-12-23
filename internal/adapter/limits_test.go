// Tests for Limits on its own: holding back in characters rather than bytes,
// the budget, and the token estimate of what was printed. The conformance suite covers how each
// adapter prints what Limits returns.
package adapter

import (
	"strings"
	"testing"
)

func TestLimits(t *testing.T) {
	tests := []struct {
		name    string
		stops   []string
		budget  int
		pieces  []string
		flush   bool // the answer ends after the pieces
		printed []string
		end     End
		matched string
	}{
		{"no stop sequences", nil, 100, []string{"ab", "cd"}, false, []string{"ab", "cd"}, EndNone, ""},
		{"held in characters", []string{"停止了"}, 100, []string{"你好停", "止了嗎"}, false, []string{"你", "好"}, EndStopSequence, "停止了"},
		{"budget in characters", nil, 1, []string{"abc", "def"}, false, []string{"abc", "d"}, EndMaxTokens, ""},
		{"budget reached exactly", nil, 1, []string{"abcd"}, false, []string{"abcd"}, EndMaxTokens, ""},
		{"a sequence past the budget does not match", []string{"de"}, 1, []string{"abcde"}, false, []string{"abcd"}, EndMaxTokens, ""},
		{"an earlier sequence still arriving wins", []string{"xyz", "y"}, 100, []string{"xy", "z"}, false, nil, EndStopSequence, "xyz"},
		{"a longer sequence still arriving wins", []string{"ab", "abc"}, 100, []string{"ab", "c"}, false, nil, EndStopSequence, "abc"},
		{"the shorter one wins when the longer never completes", []string{"ab", "abc"}, 100, []string{"ab", "d"}, false, nil, EndStopSequence, "ab"},
		{"a waiting match is taken at the end", []string{"xyz", "y"}, 100, []string{"xy"}, true, []string{"x"}, EndStopSequence, "y"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := NewLimits(tt.stops, tt.budget)
			var printed []string
			end := EndNone
			for _, p := range tt.pieces {
				var out string
				out, end = l.Text(p)
				if out != "" {
					printed = append(printed, out)
				}
				if end != EndNone {
					break
				}
			}
			if tt.flush && end == EndNone {
				var out string
				out, end = l.Flush()
				if out != "" {
					printed = append(printed, out)
				}
			}
			if strings.Join(printed, "|") != strings.Join(tt.printed, "|") || end != tt.end || l.Matched() != tt.matched {
				t.Errorf("printed %q, end %v, matched %q; want %q, %v, %q", printed, end, l.Matched(), tt.printed, tt.end, tt.matched)
			}
		})
	}
}

func TestLimitsFlushAndSpend(t *testing.T) {
	l := NewLimits([]string{"STOP"}, 5)
	if out, end := l.Text("Let me check."); out != "Let me che" || end != EndNone {
		t.Fatalf("Text() = %q, %v", out, end)
	}
	if held, end := l.Flush(); held != "ck." || end != EndNone {
		t.Errorf("Flush() = %q, want ck.", held)
	}
	if !l.Spend("1234567") || l.Spend("8") {
		t.Errorf("Spend() did not stop at the 20-character budget")
	}
	if got := l.PrintedTokens(); got != 5 {
		t.Errorf("PrintedTokens() = %d, want 5", got)
	}
}
