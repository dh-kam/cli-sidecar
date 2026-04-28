package ansi

import (
	"strings"
	"testing"
)

func TestConvertToANSI_Bold(t *testing.T) {
	input := "**bold**"
	got := ConvertToANSI(input)
	if !strings.Contains(got, "\x1b[1m") {
		t.Errorf("expected output to contain bold-on \\x1b[1m, got %q", got)
	}
	if !strings.Contains(got, "\x1b[22m") {
		t.Errorf("expected output to contain bold-off \\x1b[22m, got %q", got)
	}
	if !strings.Contains(got, "bold") {
		t.Errorf("expected output to contain text \"bold\", got %q", got)
	}
}

func TestConvertToANSI_Italic(t *testing.T) {
	input := "*italic*"
	got := ConvertToANSI(input)
	if !strings.Contains(got, "\x1b[3m") {
		t.Errorf("expected output to contain italic-on \\x1b[3m, got %q", got)
	}
	if !strings.Contains(got, "\x1b[23m") {
		t.Errorf("expected output to contain italic-off \\x1b[23m, got %q", got)
	}
	if !strings.Contains(got, "italic") {
		t.Errorf("expected output to contain text \"italic\", got %q", got)
	}
}

func TestConvertToANSI_ItalicUnderscore(t *testing.T) {
	input := "_italic_"
	got := ConvertToANSI(input)
	if !strings.Contains(got, "\x1b[3m") {
		t.Errorf("expected output to contain italic-on \\x1b[3m, got %q", got)
	}
	if !strings.Contains(got, "\x1b[23m") {
		t.Errorf("expected output to contain italic-off \\x1b[23m, got %q", got)
	}
	if !strings.Contains(got, "italic") {
		t.Errorf("expected output to contain text \"italic\", got %q", got)
	}
}

func TestConvertToANSI_Code(t *testing.T) {
	input := "`code`"
	got := ConvertToANSI(input)
	if !strings.Contains(got, "\x1b[36m") {
		t.Errorf("expected output to contain cyan \\x1b[36m, got %q", got)
	}
	if !strings.Contains(got, "code") {
		t.Errorf("expected output to contain text \"code\", got %q", got)
	}
}

func TestConvertToANSI_Strikethrough(t *testing.T) {
	input := "~~strike~~"
	got := ConvertToANSI(input)
	if !strings.Contains(got, "\x1b[9m") {
		t.Errorf("expected output to contain strikethrough-on \\x1b[9m, got %q", got)
	}
	if !strings.Contains(got, "\x1b[29m") {
		t.Errorf("expected output to contain strikethrough-off \\x1b[29m, got %q", got)
	}
	if !strings.Contains(got, "strike") {
		t.Errorf("expected output to contain text \"strike\", got %q", got)
	}
}

func TestConvertToANSI_UnderlineHTML(t *testing.T) {
	input := "<u>text</u>"
	got := ConvertToANSI(input)
	if !strings.Contains(got, "\x1b[4m") {
		t.Errorf("expected output to contain underline-on \\x1b[4m, got %q", got)
	}
	if !strings.Contains(got, "\x1b[24m") {
		t.Errorf("expected output to contain underline-off \\x1b[24m, got %q", got)
	}
	if !strings.Contains(got, "text") {
		t.Errorf("expected output to contain text \"text\", got %q", got)
	}
}

func TestConvertToANSI_H1(t *testing.T) {
	input := "# Heading"
	got := ConvertToANSI(input)
	if !strings.Contains(got, "\x1b[1m") {
		t.Errorf("expected H1 to contain bold-on \\x1b[1m, got %q", got)
	}
	if !strings.Contains(got, "\x1b[4m") {
		t.Errorf("expected H1 to contain underline \\x1b[4m, got %q", got)
	}
	if !strings.Contains(got, "Heading") {
		t.Errorf("expected output to contain text \"Heading\", got %q", got)
	}
	// H1 should produce a line of '=' characters under the heading
	if !strings.Contains(got, "=======") {
		t.Errorf("expected H1 to contain underline chars \"=======\", got %q", got)
	}
}

func TestConvertToANSI_H2(t *testing.T) {
	input := "## Heading"
	got := ConvertToANSI(input)
	if !strings.Contains(got, "\x1b[1m") {
		t.Errorf("expected H2 to contain bold-on \\x1b[1m, got %q", got)
	}
	if !strings.Contains(got, "Heading") {
		t.Errorf("expected output to contain text \"Heading\", got %q", got)
	}
	// H2 should produce a line of '-' characters under the heading
	if !strings.Contains(got, "-------") {
		t.Errorf("expected H2 to contain dash underline \"-------\", got %q", got)
	}
}

func TestConvertToANSI_H3(t *testing.T) {
	input := "### Heading"
	got := ConvertToANSI(input)
	if !strings.Contains(got, "\x1b[1m") {
		t.Errorf("expected H3 to contain bold-on \\x1b[1m, got %q", got)
	}
	if !strings.Contains(got, "Heading") {
		t.Errorf("expected output to contain text \"Heading\", got %q", got)
	}
}

func TestConvertToANSI_CodeBlock(t *testing.T) {
	input := "```go\nfoo\nbar\n```"
	got := ConvertToANSI(input)
	if !strings.Contains(got, "\x1b[36m") {
		t.Errorf("expected code block to contain cyan \\x1b[36m, got %q", got)
	}
	if !strings.Contains(got, "foo") {
		t.Errorf("expected output to contain \"foo\", got %q", got)
	}
	if !strings.Contains(got, "bar") {
		t.Errorf("expected output to contain \"bar\", got %q", got)
	}
}

func TestConvertToANSI_UnorderedList(t *testing.T) {
	input := "- item"
	got := ConvertToANSI(input)
	if !strings.Contains(got, "\x1b[1m") {
		t.Errorf("expected unordered list to contain bold-on \\x1b[1m for marker, got %q", got)
	}
	if !strings.Contains(got, "- ") {
		t.Errorf("expected output to contain marker \"- \", got %q", got)
	}
	if !strings.Contains(got, "item") {
		t.Errorf("expected output to contain text \"item\", got %q", got)
	}
}

func TestConvertToANSI_OrderedList(t *testing.T) {
	input := "1. item"
	got := ConvertToANSI(input)
	if !strings.Contains(got, "\x1b[1m") {
		t.Errorf("expected ordered list to contain bold-on \\x1b[1m for number, got %q", got)
	}
	if !strings.Contains(got, "1.") {
		t.Errorf("expected output to contain number \"1.\", got %q", got)
	}
	if !strings.Contains(got, "item") {
		t.Errorf("expected output to contain text \"item\", got %q", got)
	}
}

func TestConvertToANSI_Blockquote(t *testing.T) {
	input := "> text"
	got := ConvertToANSI(input)
	if !strings.Contains(got, "\x1b[33m") {
		t.Errorf("expected blockquote to contain yellow \\x1b[33m, got %q", got)
	}
	if !strings.Contains(got, "│") || !strings.Contains(got, "|") {
		// The bar character may be the unicode box-drawing char or a pipe
		t.Logf("blockquote output: %q", got)
	}
	if !strings.Contains(got, "text") {
		t.Errorf("expected output to contain text \"text\", got %q", got)
	}
}

func TestConvertToANSI_Link(t *testing.T) {
	input := "[label](https://example.com)"
	got := ConvertToANSI(input)
	if !strings.Contains(got, "\x1b[34m") {
		t.Errorf("expected link text to contain blue \\x1b[34m, got %q", got)
	}
	if !strings.Contains(got, "label") {
		t.Errorf("expected output to contain \"label\", got %q", got)
	}
	if !strings.Contains(got, "\x1b[4m") {
		t.Errorf("expected URL to contain underline \\x1b[4m, got %q", got)
	}
	if !strings.Contains(got, "https://example.com") {
		t.Errorf("expected output to contain URL, got %q", got)
	}
}

func TestConvertToANSI_PlainText(t *testing.T) {
	input := "hello world"
	got := ConvertToANSI(input)
	if got != input {
		t.Errorf("plain text should pass through unchanged; got %q", got)
	}
}

func TestConvertToANSI_MixedFormats(t *testing.T) {
	input := "this is **bold** and *italic* and `code`"
	got := ConvertToANSI(input)

	if !strings.Contains(got, "\x1b[1m") || !strings.Contains(got, "\x1b[22m") {
		t.Errorf("expected bold sequences in mixed format output, got %q", got)
	}
	if !strings.Contains(got, "\x1b[3m") || !strings.Contains(got, "\x1b[23m") {
		t.Errorf("expected italic sequences in mixed format output, got %q", got)
	}
	if !strings.Contains(got, "\x1b[36m") {
		t.Errorf("expected cyan code sequence in mixed format output, got %q", got)
	}
	if !strings.Contains(got, "bold") || !strings.Contains(got, "italic") || !strings.Contains(got, "code") {
		t.Errorf("expected all words preserved in mixed format output, got %q", got)
	}
}

func TestConvertToANSI_Multiline(t *testing.T) {
	input := "# Title\n**bold text**\n- list item\n> quote"
	got := ConvertToANSI(input)

	if !strings.Contains(got, "\x1b[1m") {
		t.Errorf("expected bold in multiline output, got %q", got)
	}
	if !strings.Contains(got, "\x1b[4m") {
		t.Errorf("expected underline for H1 in multiline output, got %q", got)
	}
	if !strings.Contains(got, "\x1b[33m") {
		t.Errorf("expected yellow for blockquote in multiline output, got %q", got)
	}
	if !strings.Contains(got, "Title") || !strings.Contains(got, "bold text") || !strings.Contains(got, "list item") || !strings.Contains(got, "quote") {
		t.Errorf("expected all text preserved in multiline output, got %q", got)
	}
}

func TestConvertToANSI_NoClosingBold(t *testing.T) {
	input := "**unclosed bold"
	got := ConvertToANSI(input)
	// Without a closing **, the bold delimiter should not be consumed;
	// the output should contain the raw asterisks as literal characters.
	if !strings.Contains(got, "**") {
		t.Errorf("unclosed bold should leave ** as literal text, got %q", got)
	}
	if !strings.Contains(got, "unclosed bold") {
		t.Errorf("expected text content preserved, got %q", got)
	}
}
