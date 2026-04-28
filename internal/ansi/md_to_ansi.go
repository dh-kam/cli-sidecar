package ansi

import (
	"strings"
)

const (
	boldOn     = "\x1b[1m"
	boldOff    = "\x1b[22m"
	italicOn   = "\x1b[3m"
	italicOff  = "\x1b[23m"
	underline  = "\x1b[4m"
	underlineOff = "\x1b[24m"
	strikeOn   = "\x1b[9m"
	strikeOff  = "\x1b[29m"
	reverseOn  = "\x1b[7m"
	reverseOff = "\x1b[27m"
	cyan       = "\x1b[36m"
	yellow     = "\x1b[33m"
	blue       = "\x1b[34m"
	fgReset    = "\x1b[39m"
	resetAll   = "\x1b[0m"
)

// ConvertToANSI converts Markdown-formatted text to ANSI-escaped terminal output.
func ConvertToANSI(s string) string {
	var out strings.Builder
	i := 0
	inCodeBlock := false

	for i < len(s) {
		// Code block: ``` ... ```
		if strings.HasPrefix(s[i:], "```") {
			if inCodeBlock {
				out.WriteString(fgReset)
				inCodeBlock = false
				i += 3
				// skip trailing newline
				if i < len(s) && s[i] == '\n' {
					i++
				}
				continue
			}
			end := strings.Index(s[i+3:], "```")
			if end >= 0 {
				// skip optional language tag on first line
				langEnd := strings.IndexByte(s[i+3:], '\n')
				start := i + 3
				if langEnd >= 0 && langEnd < end {
					start += langEnd + 1
				}
				codeEnd := i + 3 + end
				out.WriteString(cyan)
				out.WriteString(s[start:codeEnd])
				out.WriteString(fgReset)
				i = codeEnd + 3
				if i < len(s) && s[i] == '\n' {
					i++
				}
				continue
			}
			// Unclosed code fence → treat as open
			out.WriteString(cyan)
			out.WriteString(s[i+3:])
			out.WriteString(fgReset)
			inCodeBlock = true
			break
		}

		if inCodeBlock {
			out.WriteByte(s[i])
			i++
			continue
		}

		// Headings
		if (i == 0 || s[i-1] == '\n') && s[i] == '#' {
			level := 0
			for i < len(s) && s[i] == '#' && level < 6 {
				level++
				i++
			}
			// skip space
			if i < len(s) && s[i] == ' ' {
				i++
			}
			end := strings.IndexByte(s[i:], '\n')
			heading := ""
			if end >= 0 {
				heading = s[i : i+end]
			} else {
				heading = s[i:]
			}
			heading = strings.TrimSpace(heading)
			if level == 1 {
				out.WriteString(boldOn)
				out.WriteString(underline)
				out.WriteString(heading)
				out.WriteString(resetAll)
				out.WriteString("\n" + boldOn + strings.Repeat("=", len(heading)) + resetAll + "\n")
			} else if level == 2 {
				out.WriteString(boldOn)
				out.WriteString(heading)
				out.WriteString(resetAll)
				out.WriteString("\n" + boldOn + strings.Repeat("-", len(heading)) + resetAll + "\n")
			} else {
				out.WriteString(boldOn)
				out.WriteString(heading)
				out.WriteString(resetAll)
				out.WriteString("\n")
			}
			if end >= 0 {
				i += end + 1
			} else {
				break
			}
			continue
		}

		// Blockquote
		if (i == 0 || s[i-1] == '\n') && strings.HasPrefix(s[i:], "> ") {
			end := strings.IndexByte(s[i:], '\n')
			var line string
			if end >= 0 {
				line = s[i+2 : i+end]
			} else {
				line = s[i+2:]
			}
			out.WriteString(yellow + "│ " + fgReset)
			out.WriteString(line)
			out.WriteString("\n")
			if end >= 0 {
				i += end + 1
			} else {
				break
			}
			continue
		}

		// Unordered list
		if (i == 0 || s[i-1] == '\n') && (strings.HasPrefix(s[i:], "- ") || strings.HasPrefix(s[i:], "* ")) {
			marker := string(s[i])
			end := strings.IndexByte(s[i:], '\n')
			var item string
			if end >= 0 {
				item = s[i+2 : i+end]
			} else {
				item = s[i+2:]
			}
			out.WriteString(boldOn + marker + " " + resetAll)
			out.WriteString(item)
			out.WriteString("\n")
			if end >= 0 {
				i += end + 1
			} else {
				break
			}
			continue
		}

		// Ordered list
		if (i == 0 || s[i-1] == '\n') && isOrderedListItem(s[i:]) {
			dotIdx := strings.IndexByte(s[i:], '.')
			if dotIdx >= 0 && dotIdx < 5 {
				num := s[i : i+dotIdx]
				end := strings.IndexByte(s[i:], '\n')
				var item string
				if end >= 0 {
					item = s[i+dotIdx+2 : i+end]
				} else {
					item = s[i+dotIdx+2:]
				}
				out.WriteString(boldOn + num + ". " + resetAll)
				out.WriteString(item)
				out.WriteString("\n")
				if end >= 0 {
					i += end + 1
				} else {
					break
				}
				continue
			}
		}

		// Bold: **text**
		if strings.HasPrefix(s[i:], "**") {
			end := strings.Index(s[i+2:], "**")
			if end >= 0 {
				out.WriteString(boldOn)
				out.WriteString(s[i+2 : i+2+end])
				out.WriteString(boldOff)
				i += 2 + end + 2
				continue
			}
		}

		// Strikethrough: ~~text~~
		if strings.HasPrefix(s[i:], "~~") {
			end := strings.Index(s[i+2:], "~~")
			if end >= 0 {
				out.WriteString(strikeOn)
				out.WriteString(s[i+2 : i+2+end])
				out.WriteString(strikeOff)
				i += 2 + end + 2
				continue
			}
		}

		// Inline code: `text`
		if s[i] == '`' {
			end := strings.IndexByte(s[i+1:], '`')
			if end >= 0 {
				out.WriteString(cyan)
				out.WriteString(s[i+1 : i+1+end])
				out.WriteString(fgReset)
				i += 1 + end + 1
				continue
			}
		}

		// Italic: *text* or _text_
		if s[i] == '*' || s[i] == '_' {
			delim := s[i]
			if i+1 < len(s) && s[i+1] != delim {
				end := strings.IndexByte(s[i+1:], delim)
				if end >= 0 {
					out.WriteString(italicOn)
					out.WriteString(s[i+1 : i+1+end])
					out.WriteString(italicOff)
					i += 1 + end + 1
					continue
				}
			}
		}

		// Link: [text](url)
		if s[i] == '[' {
			closeBracket := strings.IndexByte(s[i:], ']')
			if closeBracket >= 0 && i+closeBracket+1 < len(s) && s[i+closeBracket+1] == '(' {
				closeParen := strings.IndexByte(s[i+closeBracket+2:], ')')
				if closeParen >= 0 {
					text := s[i+1 : i+closeBracket]
					url := s[i+closeBracket+2 : i+closeBracket+2+closeParen]
					out.WriteString(blue)
					out.WriteString(text)
					out.WriteString(fgReset)
					out.WriteString(" (")
					out.WriteString(underline)
					out.WriteString(url)
					out.WriteString(underlineOff)
					out.WriteString(")")
					i += closeBracket + 2 + closeParen + 1
					continue
				}
			}
		}

		// Underline HTML: <u>text</u>
		if strings.HasPrefix(s[i:], "<u>") {
			end := strings.Index(s[i+3:], "</u>")
			if end >= 0 {
				out.WriteString(underline)
				out.WriteString(s[i+3 : i+3+end])
				out.WriteString(underlineOff)
				i += 3 + end + 4
				continue
			}
		}

		out.WriteByte(s[i])
		i++
	}

	return out.String()
}

func isOrderedListItem(s string) bool {
	if len(s) == 0 || s[0] < '0' || s[0] > '9' {
		return false
	}
	dot := strings.IndexByte(s, '.')
	if dot < 1 || dot > 4 {
		return false
	}
	if dot+1 < len(s) && s[dot+1] == ' ' {
		return true
	}
	return false
}
