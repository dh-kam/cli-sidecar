package ansi

type OutputMode string

const (
	ModeStrip    OutputMode = ""
	ModeANSI     OutputMode = "ansi"
	ModeMarkdown OutputMode = "markdown"
)

// AttrState tracks active text attributes for streaming conversion.
type AttrState struct {
	Bold       bool
	Dim        bool
	Italic     bool
	Underline  bool
	Strike     bool
	Reverse    bool
	Hidden     bool
	Blink      bool
	FgColor    int // -1=default, 0-7=basic, 8=256-color, 9=truecolor
	BgColor    int
	Fg256      uint8
	Bg256      uint8
	FgRGB      [3]uint8
	BgRGB      [3]uint8
}

var zeroAttr AttrState

func (a *AttrState) reset()       { *a = zeroAttr }
func (a *AttrState) clone() AttrState { return *a }
