package adapter

import (
	"strings"
	"unicode/utf8"
)

// charsPerToken is the token estimate: OpenAI's rule of thumb for English
// text. Chinese and Japanese text is underestimated.
const charsPerToken = 4

// End says why Limits ended the answer.
type End int

// The ways an answer can end in Limits.
const (
	// EndNone means the answer goes on.
	EndNone End = iota
	// EndStopSequence means a stop sequence matched; Matched names it.
	EndStopSequence
	// EndMaxTokens means the token budget is used up.
	EndMaxTokens
)

// Limits emulates inferenceConfig.stopSequences, and maxTokens for a CLI
// without an output limit of its own, on the answer text before it is printed.
// Neither CLI can be given stop sequences.
type Limits struct {
	stops []string
	// hold is how many characters stay unprinted: a stop sequence can be
	// split between two pieces.
	hold int
	// budget is maxTokens in characters.
	budget  int
	pending string
	printed int
	matched string
}

// NewLimits returns Limits for stops and a budget of maxTokens estimated
// tokens.
func NewLimits(stops []string, maxTokens int) *Limits {
	l := &Limits{stops: stops, budget: maxTokens * charsPerToken}
	for _, s := range stops {
		l.hold = max(l.hold, utf8.RuneCountInString(s)-1)
	}
	return l
}

// Text takes one piece of answer text. It returns the text to print now and
// whether the answer ends here; after an end, Text must not be called again.
func (l *Limits) Text(piece string) (string, End) {
	l.pending += piece
	candidate, overBudget := l.pending, false
	// Reaching the budget exactly ends the answer too: Bedrock then reports
	// max_tokens with outputTokens equal to maxTokens.
	if left := l.budget - l.printed; utf8.RuneCountInString(candidate) >= left {
		candidate, overBudget = firstRunes(candidate, left), true
	}
	// Past the budget no more text comes, so a sequence still arriving
	// cannot win.
	if at, sequence := l.earliest(candidate, overBudget); at >= 0 {
		l.matched, l.pending = sequence, ""
		return l.take(candidate[:at]), EndStopSequence
	}
	if overBudget {
		l.pending = ""
		return l.take(candidate), EndMaxTokens
	}
	cut := len(l.pending)
	for i := 0; i < l.hold && cut > 0; i++ {
		_, size := utf8.DecodeLastRuneInString(l.pending[:cut])
		cut -= size
	}
	out := l.pending[:cut]
	l.pending = l.pending[cut:]
	return l.take(out), EndNone
}

// Flush is called where the answer text ends: before a tool call and at the
// end of the answer. It returns the held text to print, cut at a stop
// sequence that was waiting for a longer or earlier one that never completed.
func (l *Limits) Flush() (string, End) {
	out := l.pending
	l.pending = ""
	if at, sequence := l.earliest(out, true); at >= 0 {
		l.matched = sequence
		return l.take(out[:at]), EndStopSequence
	}
	return l.take(out), EndNone
}

// Spend counts a tool call's input against the budget, after Flush. It
// reports false when the input does not fit.
func (l *Limits) Spend(input string) bool {
	n := utf8.RuneCountInString(input)
	if l.printed+n > l.budget {
		return false
	}
	l.printed += n
	return true
}

// Matched returns the stop sequence that ended the answer.
func (l *Limits) Matched() string { return l.matched }

// PrintedTokens estimates the tokens of everything printed so far.
func (l *Limits) PrintedTokens() int {
	return (l.printed + charsPerToken - 1) / charsPerToken
}

// earliest returns the byte offset of the stop sequence that starts first in
// text, the longer one when two start at the same place, or -1. Bedrock picks
// the same one regardless of list order (measured 2026-12-23). Unless final,
// it also returns -1 while a sequence that would win could still complete in
// the text to come: the end of text from a position at or before the match is
// the start of that sequence.
func (l *Limits) earliest(text string, final bool) (int, string) {
	at, sequence := -1, ""
	for _, s := range l.stops {
		i := strings.Index(text, s)
		if i >= 0 && (at < 0 || i < at || (i == at && len(s) > len(sequence))) {
			at, sequence = i, s
		}
	}
	if at < 0 || final {
		return at, sequence
	}
	for _, s := range l.stops {
		for p := max(0, len(text)-len(s)+1); p <= at; p++ {
			if (p < at || len(s) > len(sequence)) && strings.HasPrefix(s, text[p:]) {
				return -1, ""
			}
		}
	}
	return at, sequence
}

func (l *Limits) take(out string) string {
	l.printed += utf8.RuneCountInString(out)
	return out
}

func firstRunes(s string, n int) string {
	for i := range s {
		if n == 0 {
			return s[:i]
		}
		n--
	}
	return s
}
