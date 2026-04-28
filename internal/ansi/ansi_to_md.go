package ansi

import (
	"strconv"
	"strings"
)

// MarkdownConverter converts ANSI-escaped text to Markdown.
// It supports streaming: call Convert on successive chunks, then Flush at the end.
type MarkdownConverter struct {
	state    AttrState
	buf      strings.Builder
	pending  strings.Builder
	inEscape bool
	escBuf   strings.Builder

	// ColorsAsHTML emits <span style="color:..."> for colored text.
	ColorsAsHTML bool
}

// NewMarkdownConverter creates a streaming ANSI-to-Markdown converter.
func NewMarkdownConverter() *MarkdownConverter {
	return &MarkdownConverter{}
}

// ConvertString is a convenience function for one-shot conversion.
func ConvertString(s string) string {
	c := NewMarkdownConverter()
	out := c.Convert(s)
	return out + c.Flush()
}

// Convert processes a chunk of ANSI text and returns Markdown.
func (c *MarkdownConverter) Convert(chunk string) string {
	if strings.IndexByte(chunk, '\x1b') < 0 && !c.inEscape {
		return chunk
	}

	var out strings.Builder
	for i := 0; i < len(chunk); i++ {
		b := chunk[i]

		if c.inEscape {
			c.escBuf.WriteByte(b)
			esc := c.escBuf.String()
			if len(esc) == 1 {
				if b != '[' {
					c.inEscape = false
					c.escBuf.Reset()
					out.WriteString("\x1b")
					out.WriteByte(b)
				}
				continue
			}
			if (b >= '@' && b <= '~') || b == 'm' {
				c.inEscape = false
				c.escBuf.Reset()
				if esc[len(esc)-1] == 'm' {
					// Strip the leading '[' and trailing 'm' before parsing params.
					params := esc
					if len(params) > 0 && params[0] == '[' {
						params = params[1:]
					}
					if len(params) > 0 && params[len(params)-1] == 'm' {
						params = params[:len(params)-1]
					}
					c.applySGR(params)
				}
				continue
			}
			if !((b >= '0' && b <= '9') || b == ';' || b == '?' || (b >= ' ' && b <= '/')) {
				c.inEscape = false
				c.escBuf.Reset()
			}
			continue
		}

		if b == '\x1b' {
			c.flushPending(&out)
			c.inEscape = true
			c.escBuf.Reset()
			continue
		}

		c.pending.WriteByte(b)
	}
	return out.String()
}

// Flush returns any remaining buffered text and resets state.
func (c *MarkdownConverter) Flush() string {
	var out strings.Builder
	if c.inEscape {
		c.inEscape = false
		c.escBuf.Reset()
	}
	c.flushPending(&out)
	return out.String()
}

func (c *MarkdownConverter) flushPending(out *strings.Builder) {
	text := c.pending.String()
	c.pending.Reset()
	if text == "" {
		return
	}
	if c.state.Hidden {
		return
	}
	out.WriteString(c.openMarkers())
	out.WriteString(text)
	out.WriteString(c.closeMarkers())
}

func (c *MarkdownConverter) applySGR(params string) {
	params = strings.TrimPrefix(params, "[")
	if params == "" || params == "0" || params == "00" {
		newState := zeroAttr
		c.transitionTo(newState)
		return
	}

	newState := c.state.clone()
	parts := strings.Split(params, ";")
	for i := 0; i < len(parts); i++ {
		p := parts[i]
		if p == "" {
			continue
		}
		v, err := strconv.Atoi(p)
		if err != nil {
			continue
		}
		switch {
		case v == 0:
			newState = zeroAttr
		case v == 1:
			newState.Bold = true
		case v == 2:
			newState.Dim = true
		case v == 3:
			newState.Italic = true
		case v == 4:
			newState.Underline = true
		case v == 5, v == 6:
			newState.Blink = true
		case v == 7:
			newState.Reverse = true
		case v == 8:
			newState.Hidden = true
		case v == 9:
			newState.Strike = true
		case v == 22:
			newState.Bold = false
			newState.Dim = false
		case v == 23:
			newState.Italic = false
		case v == 24:
			newState.Underline = false
		case v == 25:
			newState.Blink = false
		case v == 27:
			newState.Reverse = false
		case v == 28:
			newState.Hidden = false
		case v == 29:
			newState.Strike = false
		case v >= 30 && v <= 37:
			newState.FgColor = v - 30
		case v == 38:
			if i+1 < len(parts) && parts[i+1] == "5" && i+2 < len(parts) {
				n, _ := strconv.Atoi(parts[i+2])
				newState.FgColor = 8
				newState.Fg256 = uint8(n)
				i += 2
			} else if i+1 < len(parts) && parts[i+1] == "2" && i+4 < len(parts) {
				r, _ := strconv.Atoi(parts[i+2])
				g, _ := strconv.Atoi(parts[i+3])
				b2, _ := strconv.Atoi(parts[i+4])
				newState.FgColor = 9
				newState.FgRGB = [3]uint8{uint8(r), uint8(g), uint8(b2)}
				i += 4
			}
		case v == 39:
			newState.FgColor = -1
		case v >= 40 && v <= 47:
			newState.BgColor = v - 40
		case v == 48:
			if i+1 < len(parts) && parts[i+1] == "5" && i+2 < len(parts) {
				n, _ := strconv.Atoi(parts[i+2])
				newState.BgColor = 8
				newState.Bg256 = uint8(n)
				i += 2
			} else if i+1 < len(parts) && parts[i+1] == "2" && i+4 < len(parts) {
				r, _ := strconv.Atoi(parts[i+2])
				g, _ := strconv.Atoi(parts[i+3])
				b2, _ := strconv.Atoi(parts[i+4])
				newState.BgColor = 9
				newState.BgRGB = [3]uint8{uint8(r), uint8(g), uint8(b2)}
				i += 4
			}
		case v == 49:
			newState.BgColor = -1
		}
	}
	c.transitionTo(newState)
}

func (c *MarkdownConverter) transitionTo(newState AttrState) {
	c.state = newState
}

func (c *MarkdownConverter) openMarkers() string {
	if c.state == zeroAttr {
		return ""
	}
	var markers string
	if c.state.Bold || c.state.Dim {
		markers += "**"
	}
	if c.state.Italic {
		markers += "*"
	}
	if c.state.Strike {
		markers += "~~"
	}
	if c.state.Underline {
		markers += "<u>"
	}
	if c.state.Reverse {
		markers += "`"
	}
	if c.ColorsAsHTML && c.state.FgColor >= 0 {
		markers += colorOpenTag(c.state)
	}
	return markers
}

func (c *MarkdownConverter) closeMarkers() string {
	if c.state == zeroAttr {
		return ""
	}
	var markers string
	if c.ColorsAsHTML && c.state.FgColor >= 0 {
		markers += "</span>"
	}
	if c.state.Reverse {
		markers += "`"
	}
	if c.state.Underline {
		markers += "</u>"
	}
	if c.state.Strike {
		markers += "~~"
	}
	if c.state.Italic {
		markers += "*"
	}
	if c.state.Bold || c.state.Dim {
		markers += "**"
	}
	return markers
}

var basicColorNames = [8]string{
	"black", "red", "green", "yellow", "blue", "magenta", "cyan", "white",
}

func colorOpenTag(s AttrState) string {
	switch {
	case s.FgColor >= 0 && s.FgColor <= 7:
		return `<span style="color:` + basicColorNames[s.FgColor] + `">`
	case s.FgColor == 8:
		return `<span style="color:color` + strconv.Itoa(int(s.Fg256)) + `">`
	case s.FgColor == 9:
		return `<span style="color:rgb(` +
			strconv.Itoa(int(s.FgRGB[0])) + "," +
			strconv.Itoa(int(s.FgRGB[1])) + "," +
			strconv.Itoa(int(s.FgRGB[2])) + `)">`
	default:
		return ""
	}
}
