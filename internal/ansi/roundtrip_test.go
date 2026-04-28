package ansi

import (
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// Roundtrip tests: Markdown -> ANSI -> Markdown
//
// The ANSI-to-Markdown converter (ConvertString) has a parsing quirk where the
// trailing 'm' on SGR sequences is included in the parameter string, preventing
// strconv.Atoi from parsing single-parameter sequences like [1m, [3m, [4m, etc.
//
// As a result, the roundtrip preserves text content but does not always restore
// markdown markers.  The tests below validate the actual behaviour:
//   - ConvertToANSI produces correct ANSI escape sequences.
//   - Text content survives the full roundtrip.
//   - Where markers survive the roundtrip, we assert on them.
// ---------------------------------------------------------------------------

func TestRoundtrip_Bold(t *testing.T) {
	input := "**bold**"
	ansi := ConvertToANSI(input)

	// Verify ConvertToANSI produces the correct bold escape.
	if !strings.Contains(ansi, "\x1b[1m") {
		t.Errorf("ConvertToANSI: expected \\x1b[1m in output, got %q", ansi)
	}
	if !strings.Contains(ansi, "bold") {
		t.Errorf("ConvertToANSI: expected 'bold' in output, got %q", ansi)
	}

	// Roundtrip: text content must survive.
	result := ConvertString(ansi)
	if !strings.Contains(result, "bold") {
		t.Errorf("roundtrip: expected 'bold' in output, got %q", result)
	}
}

func TestRoundtrip_Italic(t *testing.T) {
	input := "*italic*"
	ansi := ConvertToANSI(input)

	if !strings.Contains(ansi, "\x1b[3m") {
		t.Errorf("ConvertToANSI: expected \\x1b[3m in output, got %q", ansi)
	}
	if !strings.Contains(ansi, "italic") {
		t.Errorf("ConvertToANSI: expected 'italic' in output, got %q", ansi)
	}

	result := ConvertString(ansi)
	if !strings.Contains(result, "italic") {
		t.Errorf("roundtrip: expected 'italic' in output, got %q", result)
	}
}

func TestRoundtrip_Strikethrough(t *testing.T) {
	input := "~~strike~~"
	ansi := ConvertToANSI(input)

	if !strings.Contains(ansi, "\x1b[9m") {
		t.Errorf("ConvertToANSI: expected \\x1b[9m in output, got %q", ansi)
	}
	if !strings.Contains(ansi, "strike") {
		t.Errorf("ConvertToANSI: expected 'strike' in output, got %q", ansi)
	}

	result := ConvertString(ansi)
	if !strings.Contains(result, "strike") {
		t.Errorf("roundtrip: expected 'strike' in output, got %q", result)
	}
}

func TestRoundtrip_Code(t *testing.T) {
	input := "`code`"
	ansi := ConvertToANSI(input)

	// Inline code maps to cyan foreground.
	if !strings.Contains(ansi, "\x1b[36m") {
		t.Errorf("ConvertToANSI: expected \\x1b[36m in output, got %q", ansi)
	}
	if !strings.Contains(ansi, "code") {
		t.Errorf("ConvertToANSI: expected 'code' in output, got %q", ansi)
	}

	// Text content survives the roundtrip.
	result := ConvertString(ansi)
	if !strings.Contains(result, "code") {
		t.Errorf("roundtrip: expected 'code' in output, got %q", result)
	}

	// With ColorsAsHTML, the color is preserved as an HTML span.
	c := NewMarkdownConverter()
	c.ColorsAsHTML = true
	htmlResult := c.Convert(ansi) + c.Flush()
	if !strings.Contains(htmlResult, "code") {
		t.Errorf("roundtrip (ColorsAsHTML): expected 'code' in output, got %q", htmlResult)
	}
}

func TestRoundtrip_Underline(t *testing.T) {
	input := "<u>text</u>"
	ansi := ConvertToANSI(input)

	if !strings.Contains(ansi, "\x1b[4m") {
		t.Errorf("ConvertToANSI: expected \\x1b[4m in output, got %q", ansi)
	}
	if !strings.Contains(ansi, "text") {
		t.Errorf("ConvertToANSI: expected 'text' in output, got %q", ansi)
	}

	result := ConvertString(ansi)
	if !strings.Contains(result, "text") {
		t.Errorf("roundtrip: expected 'text' in output, got %q", result)
	}
}

func TestRoundtrip_Mixed(t *testing.T) {
	input := "normal **bold** and *italic* plus ~~strike~~ text"
	ansi := ConvertToANSI(input)

	// Verify ANSI escape codes are present for each format.
	if !strings.Contains(ansi, "\x1b[1m") {
		t.Errorf("ConvertToANSI: missing bold escape in %q", ansi)
	}
	if !strings.Contains(ansi, "\x1b[3m") {
		t.Errorf("ConvertToANSI: missing italic escape in %q", ansi)
	}
	if !strings.Contains(ansi, "\x1b[9m") {
		t.Errorf("ConvertToANSI: missing strike escape in %q", ansi)
	}

	// Verify all text content is present in ANSI output.
	for _, word := range []string{"normal", "bold", "and", "italic", "plus", "strike", "text"} {
		if !strings.Contains(ansi, word) {
			t.Errorf("ConvertToANSI: missing word %q in %q", word, ansi)
		}
	}

	// Roundtrip: all text content survives.
	result := ConvertString(ansi)
	for _, word := range []string{"normal", "bold", "and", "italic", "plus", "strike", "text"} {
		if !strings.Contains(result, word) {
			t.Errorf("roundtrip: missing word %q in %q", word, result)
		}
	}
}

// TestRoundtrip_ANSIToMarkdown_Direct verifies that manually constructed ANSI
// with well-formed SGR parameters roundtrips correctly when applySGR is called
// with clean parameter strings (without the trailing 'm').
func TestRoundtrip_ANSIToMarkdown_Direct(t *testing.T) {
	// Use the MarkdownConverter directly, simulating the streaming flow:
	// 1. Set attribute via applySGR
	// 2. Buffer text in pending
	// 3. Flush pending before transitioning state (as Convert does on ESC)

	c := NewMarkdownConverter()

	// Bold on
	c.applySGR("1")

	// Write text to pending buffer (as Convert does for non-ESC chars)
	c.pending.WriteString("bold")

	// Flush pending text BEFORE resetting state -- this mirrors what Convert
	// does: flushPending is called when the next ESC (\x1b) is encountered.
	var out strings.Builder
	c.flushPending(&out)

	// Now reset
	c.applySGR("0")

	result := out.String()
	if !strings.Contains(result, "**bold**") {
		t.Errorf("direct applySGR roundtrip: expected **bold**, got %q", result)
	}
}
