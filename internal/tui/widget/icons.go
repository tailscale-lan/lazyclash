package widget

import (
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
)

// Icons is a per-view choice. Only explicitly identified UI glyphs go through
// Glyph: user text (including YAML, names and logs) is never substituted.
type Icons bool

const (
	BasicIcons Icons = false
	NerdIcons  Icons = true
)

const (
	IconFocus        = "›"
	IconLink         = "›"
	IconTest         = "⚡︎"
	IconRefresh      = "↻"
	IconMore         = "⋯"
	IconCopy         = "⧉"
	IconPaste        = "⎘"
	IconPause        = "Ⅱ"
	IconResume       = "▶"
	IconClose        = "×"
	IconClear        = "x"
	IconStop         = "■"
	IconAlert        = "!"
	IconInfo         = "i"
	IconExpand       = "⌄"
	IconCollapse     = "⌃"
	IconDescending   = "▼"
	IconAscending    = "▲"
	IconAdd          = "＋"
	IconCheck        = "✓"
	IconDetail       = "❯"
	IconReturn       = "‹"
	IconConfig       = "▤"
	IconCollection   = "▦"
	IconGrip         = "⠿"
	IconLocate       = "⌖"
	IconSort         = "≡"
	IconSortName     = "A-Z"
	IconSortDelay    = "ms"
	IconBack         = "←"
	IconEnter        = "→"
	IconPrepend      = "⤒"
	IconAppend       = "⤓"
	IconUndo         = "↶"
	IconZoom         = "⛶"
	IconRestore      = "❐"
	IconFormat       = "✧"
	IconFormatActive = "✦"
	IconExternal     = "⍈"
	IconAdjust       = "⚙︎"
	IconTune         = "≋"
	IconOn           = "●"
	IconOff          = "○"
	IconUnavailable  = "⊘"
	IconWaiting      = "◌"

	IconSelectClosed = "▾"
	IconSelectOpen   = "▴"
	// Solid triangles are the basic fallbacks for the Nerd select glyphs. They
	// remain separate from disclosure arrows because the same visual direction
	// is used in both contexts.
	IconSelectNerdClosed = "▼"
	IconSelectNerdOpen   = "▲"

	IconDisclosureClosed = "▸"
	IconDisclosureOpen   = "▾"

	IconScrollUp   = "↑"
	IconScrollDown = "↓"
	IconScrollBoth = "↕"
)

const mdiSpeedometer = 0xf04c5

const (
	mdiSelectDown rune = 0xf035d // menu-down
	mdiSelectUp   rune = 0xf0360 // menu-up
)

// Material Design Icons from Nerd Fonts v3.
var nerdGlyphs = map[string]rune{
	IconTest:             0xf0241, // flash
	IconRefresh:          0xf0450,
	IconMore:             0xf01d8,
	IconCopy:             0xf018f,
	IconPaste:            0xf0192,
	IconPause:            0xf03e4,
	IconResume:           0xf040a,
	IconClose:            0xf0156,
	IconClear:            0xf0156,
	IconAdd:              0xf0415,
	IconCheck:            0xf012c,
	IconLocate:           0xf01a4, // crosshairs-gps
	IconSort:             0xf04bf, // sort-variant
	IconSortName:         0xf1148, // sort-alphabetical-ascending-variant
	IconSortDelay:        mdiSpeedometer,
	IconBack:             0xf004d,
	IconEnter:            0xf19b0, // arrow-right-thin
	IconGrip:             0xf01db,
	IconPrepend:          0xf0795,
	IconAppend:           0xf0792,
	IconUndo:             0xf099b,
	IconDisclosureClosed: 0xf0142, // chevron-right
	IconDisclosureOpen:   0xf0140, // chevron-down
	IconDetail:           0xf0142,
	IconLink:             0xf0142,
	IconReturn:           0xf0141,
	IconScrollUp:         0xf005d,
	IconScrollDown:       0xf0045,
	IconScrollBoth:       0xf0e79,
	TooltipIcon:          0xf02fd,
	IconExpand:           0xf0140,
	IconCollapse:         0xf0143,
	IconDescending:       0xf1a09, // triangle-small-down
	IconAscending:        0xf1a0a, // triangle-small-up
	IconStop:             0xf04db,
	IconAlert:            0xf002a,
	IconInfo:             0xf02fd,
	IconConfig:           0xf102b, // file-code-outline
	IconCollection:       0xf0328, // layers
	IconZoom:             0xf0293, // fullscreen
	IconRestore:          0xf0294, // fullscreen-exit
	IconFormat:           0xf0ae3, // star-four-points-outline
	IconFormatActive:     0xf0ae2, // star-four-points
	IconExternal:         0xf03cc, // open-in-new
	IconAdjust:           0xf0493, // cog
	IconTune:             0xf1542, // tune-variant
	IconOn:               0xf012f, // circle
	IconOff:              0xf0130, // circle-outline
	IconUnavailable:      0xf073a, // cancel
	IconWaiting:          0xf0150, // clock-outline
}

func (icons Icons) Glyph(basic string) string {
	if icons == NerdIcons {
		if cp, ok := nerdGlyphs[basic]; ok {
			return string(cp)
		}
	}
	return basic
}

// SelectGlyph keeps dropdown indicators readable in Nerd Fonts mode without
// changing the same Unicode character when it is used for disclosure details.
func (icons Icons) SelectGlyph(basic string) string {
	if icons == NerdIcons {
		switch basic {
		case IconSelectClosed:
			return string(mdiSelectDown)
		case IconSelectOpen:
			return string(mdiSelectUp)
		}
	}
	return icons.Glyph(basic)
}

// LeadingGap separates a leading icon from its label. Some terminals paint
// Nerd Fonts into the first space even though the cursor advances one cell.
func (icons Icons) LeadingGap() string {
	if icons == NerdIcons {
		return "  "
	}
	return " "
}

// Prefix includes the label gap. Use Glyph when a button or row already
// provides right padding, and Slot for icons at the end of a hit target.
func (icons Icons) Prefix(basic string) string {
	return icons.Glyph(basic) + icons.LeadingGap()
}

// NerdIconSlotWidth includes the cell some terminals use to paint the
// right half of an icon, even though its code point advances only one cell.
const NerdIconSlotWidth = 2

// SlotWidth preserves the budget of a wide basic icon such as lightning.
func (icons Icons) SlotWidth(basic string) int {
	width := ansi.StringWidth(basic)
	if icons == NerdIcons {
		width = max(NerdIconSlotWidth, width)
	}
	return width
}

// Slot reserves both the visible icon and its pointer area.
func (icons Icons) Slot(basic string) string {
	if icons == BasicIcons {
		return basic
	}
	return layout.Pad(icons.Glyph(basic), icons.SlotWidth(basic))
}

// SelectSlot reserves the pointer area without remapping the already chosen
// select glyph through the general Nerd Font table.
func (icons Icons) SelectSlot(basic string) string {
	if icons == BasicIcons {
		return basic
	}
	return layout.Pad(icons.SelectGlyph(basic), icons.SlotWidth(basic))
}

// CardIcon identifies a decorative heading glyph with no basic counterpart.
type CardIcon rune

const (
	CardCore    CardIcon = 0xf035b // memory
	CardProfile CardIcon = 0xf1518 // file-document-multiple-outline
	CardNetwork CardIcon = 0xf1542 // tune-variant
	CardRoute   CardIcon = 0xf046a // routes
	CardLatency CardIcon = mdiSpeedometer
	CardIP      CardIcon = 0xf01e7 // earth
	CardTraffic CardIcon = 0xf012a // chart-line
)

// CardTitle uses only space left after reserving the heading's details and controls.
func (icons Icons) CardTitle(icon CardIcon, title string, width int) string {
	if icons == NerdIcons {
		label := string(icon) + icons.LeadingGap() + title
		if ansi.StringWidth(label) <= width {
			return label
		}
	}
	return title
}

// CardLink returns the glyph for a padded navigation button, even without color.
func (icons Icons) CardLink(emphasized bool) string {
	if !emphasized {
		return icons.Glyph(IconLink)
	}
	if icons == NerdIcons {
		return "\U000f013e" // chevron-double-right
	}
	return IconDetail
}

// Navigation keeps the full page title in both modes. Use a filled variant
// for the current page where the icon family has one.
var pageGlyphs = map[string][2]rune{
	"overview":    {0xf0a1d, 0xf056e}, // view-dashboard
	"proxies":     {0xf059f, 0xf059f}, // web
	"profiles":    {0xf1518, 0xf1517}, // file-document-multiple
	"connections": {0xf04e1, 0xf0bcd}, // swap-horizontal
	"rules":       {0xf09be, 0xf09bb}, // arrow-decision-outline / arrow-decision
	"logs":        {0xf018d, 0xf018d}, // console
	"settings":    {0xf08bb, 0xf0493}, // cog
}

func (icons Icons) Page(page string, selected bool) string {
	pair, ok := pageGlyphs[page]
	if icons != NerdIcons || !ok {
		return ""
	}
	if selected {
		return string(pair[1])
	}
	return string(pair[0])
}

// SelectIcon indicates whether a popup menu is open.
func SelectIcon(open bool) string {
	if open {
		return IconSelectOpen
	}
	return IconSelectClosed
}

// DisclosureIcon marks nested settings and inline details.
func DisclosureIcon(expanded bool) string {
	if expanded {
		return IconDisclosureOpen
	}
	return IconDisclosureClosed
}
