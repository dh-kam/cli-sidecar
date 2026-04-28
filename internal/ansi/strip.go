package ansi

import (
	"regexp"
	"strings"
)

var (
	csiPattern = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]`)
	oscPattern = regexp.MustCompile(`\x1b\][^\x07]*(?:\x07|\x1b\\)`)
)

// Strip removes all ANSI escape sequences (CSI and OSC) from s.
func Strip(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = oscPattern.ReplaceAllString(s, "")
	return csiPattern.ReplaceAllString(s, "")
}
