package conformance

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// RunPieces runs the Pieces fake with the given pieces and inferenceConfig.
// ending is "finish", "fail" or "" (the fake runs until it is stopped).
func (s Suite) RunPieces(t *testing.T, pieces []string, ending string, inferenceConfig map[string]any, operation string) Result {
	t.Helper()
	home := t.TempDir()
	if err := os.Mkdir(filepath.Join(home, ".codex"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "pieces"), []byte(strings.Join(pieces, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if ending != "" {
		if err := os.WriteFile(filepath.Join(home, ending), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	body := UserText("", "Say hello.")
	if inferenceConfig != nil {
		body["inferenceConfig"] = inferenceConfig
	}
	call := Call(s.ModelID, body)
	if operation != "" {
		call = strings.Replace(call, `"operation":"ConverseStream"`, `"operation":"`+operation+`"`, 1)
	}
	return Exec(t, Invocation{Args: s.args(Pieces), Stdin: call, Home: home})
}

// TextPieces returns the text of each contentBlockDelta, as printed.
func (r Result) TextPieces(t *testing.T) []string {
	t.Helper()
	var pieces []string
	for _, e := range r.Events(t) {
		var d struct{ Delta struct{ Text *string } }
		if raw, ok := e["contentBlockDelta"]; ok && json.Unmarshal(raw, &d) == nil && d.Delta.Text != nil {
			pieces = append(pieces, *d.Delta.Text)
		}
	}
	return pieces
}

// Tail returns the last n lines of stdout.
func (r Result) Tail(n int) string {
	lines := strings.SplitAfter(strings.TrimSuffix(r.Stdout, "\n"), "\n")
	return strings.Join(lines[max(0, len(lines)-n):], "") + "\n"
}

func stops(sequences ...string) map[string]any {
	list := make([]any, len(sequences))
	for i, s := range sequences {
		list[i] = s
	}
	return map[string]any{"stopSequences": list}
}

func cutEnd(sequence string, inputTokens, outputTokens int) string {
	quoted, err := json.Marshal(sequence)
	if err != nil {
		panic(err)
	}
	return `{"messageStop":{"stopReason":"stop_sequence","additionalModelResponseFields":{"stop_sequence":` + string(quoted) + `}}}
{"metadata":{"usage":{"inputTokens":` + strconv.Itoa(inputTokens) + `,"outputTokens":` + strconv.Itoa(outputTokens) +
		`,"totalTokens":` + strconv.Itoa(inputTokens+outputTokens) + `}}}
`
}

func testStopSequences(t *testing.T, s Suite) {
	tests := []struct {
		name      string
		pieces    []string
		sequences []string
		text      string
		matched   string
	}{
		{"split between pieces", []string{"Hello, world. ST", "OP here", "more"}, []string{"STOP"}, "Hello, world. ", "STOP"},
		{"earliest in the text wins", []string{"an earlier and a later"}, []string{"later", "earlier"}, "an ", "earlier"},
		{"earliest start beats a shorter one", []string{"alpha ### beta"}, []string{"a ###", "###"}, "alph", "a ###"},
		{"same start, longer wins", []string{"alpha ### beta"}, []string{"##", "###"}, "alpha ", "###"},
		{"same start, longer wins in any order", []string{"alpha ### beta"}, []string{"###", "##"}, "alpha ", "###"},
		{"same start, one character", []string{"alpha ### beta"}, []string{"#", "###"}, "alpha ", "###"},
		{"match at the start", []string{"STOP now"}, []string{"STOP"}, "", "STOP"},
		{"an earlier sequence still arriving wins", []string{"xy", "z and more"}, []string{"xyz", "y"}, "", "xyz"},
		{"a longer sequence still arriving wins", []string{"ab", "c and more"}, []string{"ab", "abc"}, "", "abc"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := s.RunPieces(t, tt.pieces, "", stops(tt.sequences...), "")
			text, printed := r.Text(t), r.TextPieces(t)
			if r.Code != 0 || text != tt.text {
				t.Fatalf("exit code %d, text %q, want 0 and %q; stdout:\n%s", r.Code, text, tt.text, r.Stdout)
			}
			for _, p := range printed {
				if p == "" {
					t.Errorf("an empty piece was printed; stdout:\n%s", r.Stdout)
				}
			}
			outputTokens := (len([]rune(tt.text)) + 3) / 4
			if want := cutEnd(tt.matched, s.CutInputTokens, outputTokens); r.Tail(2) != want {
				t.Errorf("stdout ends with\n%s\nwant\n%s", r.Tail(2), want)
			}
			AssertStopped(t, r.Home)
		})
	}

	t.Run("a sequence is held back until it can be told apart", func(t *testing.T) {
		r := s.RunPieces(t, []string{"Hello, world. ST", "OP here"}, "", stops("STOP"), "")
		for _, p := range r.TextPieces(t) {
			if strings.Contains(p, "ST") {
				t.Errorf("printed %q, which holds part of the stop sequence", p)
			}
		}
	})

	t.Run("no match ends as usual", func(t *testing.T) {
		r := s.RunPieces(t, []string{"Hello, ", "world"}, "finish", stops("zzz"), "")
		text := r.Text(t)
		want := `{"messageStop":{"stopReason":"end_turn"}}
{"metadata":{"usage":{"inputTokens":` + strconv.Itoa(s.Usage[0]) + `,"outputTokens":` + strconv.Itoa(s.Usage[1]) +
			`,"totalTokens":` + strconv.Itoa(s.Usage[0]+s.Usage[1]) + `}}}
`
		if r.Code != 0 || text != "Hello, world" || r.Tail(2) != want {
			t.Errorf("exit code %d, text %q; stdout:\n%s", r.Code, text, r.Stdout)
		}
	})

	t.Run("a waiting match is taken when the answer ends", func(t *testing.T) {
		r := s.RunPieces(t, []string{"xy"}, "finish", stops("xyz", "y"), "")
		if text := r.Text(t); r.Code != 0 || text != "x" || !strings.Contains(r.Stdout, `"additionalModelResponseFields":{"stop_sequence":"y"}`) {
			t.Errorf("exit code %d, text %q; stdout:\n%s", r.Code, text, r.Stdout)
		}
	})

	t.Run("a failure drops the held text", func(t *testing.T) {
		const answer, sequence = "Hello, world", "STOP"
		r := s.RunPieces(t, []string{answer}, "fail", stops(sequence), "")
		text := r.Text(t)
		events := r.Events(t)
		if r.Code != 1 || text != answer[:len(answer)-(len(sequence)-1)] || events[len(events)-1]["error"] == nil {
			t.Errorf("exit code %d, text %q; stdout:\n%s", r.Code, text, r.Stdout)
		}
	})

	t.Run("maxTokens cuts the answer", func(t *testing.T) {
		// maxTokens 3 is 12 characters.
		r := s.RunPieces(t, []string{"Hello, world. ", "More text"}, "", map[string]any{"maxTokens": 3}, "")
		want := `{"contentBlockDelta":{"contentBlockIndex":0,"delta":{"text":"Hello, world"}}}
{"messageStop":{"stopReason":"max_tokens"}}
{"metadata":{"usage":{"inputTokens":` + strconv.Itoa(s.CutInputTokens) + `,"outputTokens":3,"totalTokens":` + strconv.Itoa(s.CutInputTokens+3) + `}}}
`
		if r.Code != 0 || r.Stdout != want {
			t.Errorf("exit code = %d, stdout =\n%s\nwant\n%s", r.Code, r.Stdout, want)
		}
		AssertStopped(t, r.Home)
	})

	t.Run("maxTokens comes before a later stop sequence", func(t *testing.T) {
		r := s.RunPieces(t, []string{"Hello, world. STOP"}, "", map[string]any{"maxTokens": 3, "stopSequences": []any{"STOP"}}, "")
		if text := r.Text(t); r.Code != 0 || text != "Hello, world" || !strings.Contains(r.Stdout, `{"messageStop":{"stopReason":"max_tokens"}}`) {
			t.Errorf("exit code = %d, stdout =\n%s", r.Code, r.Stdout)
		}
	})

	t.Run("Converse and ConverseStream print the same events", func(t *testing.T) {
		pieces := []string{"Hello, world. ST", "OP here"}
		stream := s.RunPieces(t, pieces, "", stops("STOP"), "ConverseStream")
		converse := s.RunPieces(t, pieces, "", stops("STOP"), "Converse")
		if stream.Stdout != converse.Stdout {
			t.Errorf("ConverseStream printed\n%s\nConverse printed\n%s", stream.Stdout, converse.Stdout)
		}
	})
}
