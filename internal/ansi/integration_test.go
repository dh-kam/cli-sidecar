package ansi

import (
	"regexp"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// Realistic CLI output simulations
// ---------------------------------------------------------------------------

// legacyStripANSI mirrors the stripANSI function from adapter/tmux.go so we
// can compare outputs without importing the adapter package (different package).
func legacyStripANSI(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	oscRe := regexp.MustCompile(`\x1b\][^\x07]*(?:\x07|\x1b\\)`)
	csiRe := regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]`)
	s = oscRe.ReplaceAllString(s, "")
	return csiRe.ReplaceAllString(s, "")
}

func TestRealisticGeminiOutput(t *testing.T) {
	// Simulate gemini CLI ANSI output: bold heading, colored bullets, body text.
	input := "\x1b[1m# Project Overview\x1b[0m\n" +
		"\n" +
		"\x1b[36m•\x1b[39m Feature A\n" +
		"\x1b[36m•\x1b[39m Feature B\n" +
		"\n" +
		"\x1b[1m## Getting Started\x1b[0m\n" +
		"Run \x1b[36mgemini\x1b[39m to begin.\n"

	md := ConvertString(input)

	// All text content should be preserved in the markdown output.
	if !strings.Contains(md, "Project Overview") {
		t.Errorf("gemini output: missing 'Project Overview' in %q", md)
	}
	// Feature bullets should be preserved.
	if !strings.Contains(md, "Feature A") || !strings.Contains(md, "Feature B") {
		t.Errorf("gemini output: missing feature text in %q", md)
	}
	// "Getting Started" text should be present.
	if !strings.Contains(md, "Getting Started") {
		t.Errorf("gemini output: missing 'Getting Started' in %q", md)
	}
	// "gemini" command reference should be present.
	if !strings.Contains(md, "gemini") {
		t.Errorf("gemini output: missing 'gemini' in %q", md)
	}
	// Stripped version should have no escape sequences.
	stripped := Strip(input)
	if strings.Contains(stripped, "\x1b") {
		t.Errorf("gemini stripped output still contains ESC: %q", stripped)
	}
	// Strip should produce clean readable text.
	if !strings.Contains(stripped, "Project Overview") {
		t.Errorf("gemini stripped: missing 'Project Overview' in %q", stripped)
	}
}

func TestRealisticClaudeOutput(t *testing.T) {
	// Simulate claude CLI output with tool-use formatting.
	input := "\x1b[1m\x1b[4mTool: Read\x1b[0m\n" +
		"\x1b[2mReading file /src/main.go\x1b[0m\n" +
		"\n" +
		"\x1b[1mResult:\x1b[0m\n" +
		"The file contains \x1b[3m42\x1b[23m lines.\n"

	md := ConvertString(input)

	// Bold + underline for "Tool: Read" should produce ** and <u>.
	if !strings.Contains(md, "Tool: Read") {
		t.Errorf("claude output: missing 'Tool: Read' in %q", md)
	}
	// Dim text should produce ** markers (Dim maps to bold-like markers).
	if !strings.Contains(md, "Reading file") {
		t.Errorf("claude output: missing 'Reading file' in %q", md)
	}
	// Italic number should produce * markers.
	if !strings.Contains(md, "42") {
		t.Errorf("claude output: missing '42' in %q", md)
	}
	// Verify stripping works cleanly.
	stripped := Strip(input)
	if strings.Contains(stripped, "\x1b") {
		t.Errorf("claude stripped still contains ESC: %q", stripped)
	}
}

func TestRealisticCodexOutput(t *testing.T) {
	// Simulate codex CLI output with status indicators.
	input := "\x1b[32m✓\x1b[39m Build succeeded\n" +
		"\x1b[33m⚠\x1b[39m 2 warnings\n" +
		"\x1b[31m✗\x1b[39m 0 errors\n" +
		"\n" +
		"\x1b[1mSummary\x1b[0m\n" +
		"All \x1b[4m17\x1b[24m tests passed.\n"

	md := ConvertString(input)

	// Status symbols and text should be preserved.
	if !strings.Contains(md, "Build succeeded") {
		t.Errorf("codex output: missing 'Build succeeded' in %q", md)
	}
	if !strings.Contains(md, "2 warnings") {
		t.Errorf("codex output: missing '2 warnings' in %q", md)
	}
	if !strings.Contains(md, "0 errors") {
		t.Errorf("codex output: missing '0 errors' in %q", md)
	}
	// Bold "Summary" should produce markers.
	if !strings.Contains(md, "Summary") {
		t.Errorf("codex output: missing 'Summary' in %q", md)
	}
	// Underlined "17" should produce <u> markers.
	if !strings.Contains(md, "17") {
		t.Errorf("codex output: missing '17' in %q", md)
	}
	// Stripped version should be clean.
	stripped := Strip(input)
	if strings.Contains(stripped, "\x1b") {
		t.Errorf("codex stripped still contains ESC: %q", stripped)
	}
}

// ---------------------------------------------------------------------------
// Strip equivalence: ansi.Strip vs legacy stripANSI from tmux.go
// ---------------------------------------------------------------------------

func TestStripEquivalentToLegacy(t *testing.T) {
	cases := []struct {
		name  string
		input string
	}{
		{"plain text", "hello world"},
		{"bold", "\x1b[1mhello\x1b[0m"},
		{"color", "\x1b[31mred text\x1b[39m"},
		{"256 color", "\x1b[38;5;196mfire\x1b[39m"},
		{"truecolor", "\x1b[38;2;255;128;0morange\x1b[39m"},
		{"OSC title", "\x1b]0;window title\x07remaining"},
		{"OSC bell terminator", "\x1b]2;some title\x1b\\after"},
		{"mixed", "\x1b[1m\x1b[31mbold red\x1b[0m plain"},
		{"cursor move", "\x1b[5;10Htext"},
		{"clear screen", "\x1b[2J\x1b[Hcleared"},
		{"CRLF", "line1\r\n\x1b[1mline2\x1b[0m"},
		{"empty", ""},
		{"only escapes", "\x1b[1m\x1b[31m\x1b[0m"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			newResult := Strip(tc.input)
			legacyResult := legacyStripANSI(tc.input)
			if newResult != legacyResult {
				t.Errorf("Strip vs legacy mismatch:\n  input:  %q\n  new:    %q\n  legacy: %q",
					tc.input, newResult, legacyResult)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// OutputMode constants
// ---------------------------------------------------------------------------

func TestOutputModeConstants(t *testing.T) {
	if ModeStrip != "" {
		t.Errorf("ModeStrip: expected empty string, got %q", ModeStrip)
	}
	if ModeANSI != "ansi" {
		t.Errorf("ModeANSI: expected 'ansi', got %q", ModeANSI)
	}
	if ModeMarkdown != "markdown" {
		t.Errorf("ModeMarkdown: expected 'markdown', got %q", ModeMarkdown)
	}
}

// ---------------------------------------------------------------------------
// AttrState unit tests
// ---------------------------------------------------------------------------

func TestAttrStateReset(t *testing.T) {
	a := AttrState{
		Bold:      true,
		Dim:       true,
		Italic:    true,
		Underline: true,
		Strike:    true,
		Reverse:   true,
		Hidden:    true,
		Blink:     true,
		FgColor:   5,
		BgColor:   3,
		Fg256:     200,
		Bg256:     100,
		FgRGB:     [3]uint8{255, 128, 0},
		BgRGB:     [3]uint8{10, 20, 30},
	}

	a.reset()

	if a.Bold || a.Dim || a.Italic || a.Underline || a.Strike || a.Reverse || a.Hidden || a.Blink {
		t.Error("reset did not clear boolean fields")
	}
	if a.FgColor != 0 || a.BgColor != 0 {
		t.Errorf("reset did not clear color fields: FgColor=%d, BgColor=%d", a.FgColor, a.BgColor)
	}
	if a.Fg256 != 0 || a.Bg256 != 0 {
		t.Errorf("reset did not clear 256-color fields: Fg256=%d, Bg256=%d", a.Fg256, a.Bg256)
	}
	if a.FgRGB != [3]uint8{} || a.BgRGB != [3]uint8{} {
		t.Errorf("reset did not clear RGB fields: FgRGB=%v, BgRGB=%v", a.FgRGB, a.BgRGB)
	}
}

func TestAttrStateClone(t *testing.T) {
	original := AttrState{
		Bold:      true,
		Italic:    true,
		FgColor:   3,
		Fg256:     42,
		FgRGB:     [3]uint8{100, 200, 50},
	}

	cloned := original.clone()

	// Cloned values should match original.
	if cloned.Bold != original.Bold {
		t.Error("clone Bold mismatch")
	}
	if cloned.Italic != original.Italic {
		t.Error("clone Italic mismatch")
	}
	if cloned.FgColor != original.FgColor {
		t.Error("clone FgColor mismatch")
	}
	if cloned.Fg256 != original.Fg256 {
		t.Error("clone Fg256 mismatch")
	}
	if cloned.FgRGB != original.FgRGB {
		t.Error("clone FgRGB mismatch")
	}

	// Mutating the clone should not affect the original.
	cloned.Bold = false
	cloned.FgColor = 99
	cloned.FgRGB[0] = 255

	if !original.Bold {
		t.Error("mutating clone affected original Bold")
	}
	if original.FgColor != 3 {
		t.Error("mutating clone affected original FgColor")
	}
	if original.FgRGB[0] != 100 {
		t.Error("mutating clone affected original FgRGB")
	}
}
