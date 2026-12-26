package widget

import (
	"testing"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

func TestIconMappingsAndWidth(t *testing.T) {
	check := func(key, glyph string) {
		t.Helper()
		r, _ := utf8.DecodeRuneInString(glyph)
		// Nerd Fonts v3 reserves U+F0001–U+F1AF0 for Material Design Icons.
		if r < 0xf0001 || r > 0xf1af0 || utf8.RuneCountInString(glyph) != 1 ||
			ansi.StringWidth(glyph) != 1 || ansi.StringWidthWc(glyph) != 1 {
			t.Errorf("%q maps to %U, want a single-cell Material Design Icon", key, r)
		}
	}
	for basic := range nerdGlyphs {
		if BasicIcons.Glyph(basic) != basic {
			t.Fatalf("basic glyph %q changed", basic)
		}
		check(basic, NerdIcons.Glyph(basic))
	}
	for _, icon := range []CardIcon{CardCore, CardProfile, CardNetwork, CardRoute, CardLatency, CardIP, CardTraffic} {
		check("card title", string(icon))
	}
	for page := range pageGlyphs {
		for _, selected := range []bool{true, false} {
			if BasicIcons.Page(page, selected) != "" {
				t.Errorf("basic navigation should keep just the title for %s", page)
			}
			check(page, NerdIcons.Page(page, selected))
		}
	}
}

func TestMaterialIconActions(t *testing.T) {
	for basic, want := range map[string]string{
		IconTest:         "\U000f0241",
		IconSort:         "\U000f04bf",
		IconSortName:     "\U000f1148",
		IconSortDelay:    "\U000f04c5",
		IconEnter:        "\U000f19b0",
		IconDetail:       "\U000f0142",
		IconDescending:   "\U000f1a09",
		IconAscending:    "\U000f1a0a",
		IconConfig:       "\U000f102b",
		IconCollection:   "\U000f0328",
		IconZoom:         "\U000f0293",
		IconRestore:      "\U000f0294",
		IconFormat:       "\U000f0ae3",
		IconFormatActive: "\U000f0ae2",
		IconExternal:     "\U000f03cc",
		IconAdjust:       "\U000f0493",
		IconTune:         "\U000f1542",
		IconOn:           "\U000f012f",
		IconOff:          "\U000f0130",
		IconUnavailable:  "\U000f073a",
		IconWaiting:      "\U000f0150",
	} {
		if got := NerdIcons.Glyph(basic); got != want {
			t.Errorf("NerdIcons.Glyph(%q) = %q, want %q", basic, got, want)
		}
	}
}

func TestSelectArrowsUseVergeTriangles(t *testing.T) {
	if BasicIcons.SelectGlyph(IconSelectClosed) != IconSelectClosed || BasicIcons.SelectGlyph(IconSelectOpen) != IconSelectOpen {
		t.Fatal("basic select arrows changed")
	}
	if NerdIcons.SelectGlyph(IconSelectClosed) != string(mdiSelectDown) || NerdIcons.SelectGlyph(IconSelectOpen) != string(mdiSelectUp) {
		t.Fatalf("Nerd select arrows = %q/%q, want Nerd %q/%q", NerdIcons.SelectGlyph(IconSelectClosed), NerdIcons.SelectGlyph(IconSelectOpen), string(mdiSelectDown), string(mdiSelectUp))
	}
	if ansi.StringWidth(NerdIcons.SelectGlyph(IconSelectClosed)) != 1 || ansi.StringWidth(NerdIcons.SelectGlyph(IconSelectOpen)) != 1 {
		t.Fatal("Nerd select arrows must occupy one terminal cell")
	}
	if NerdIcons.Glyph(IconDisclosureClosed) != "\U000f0142" || NerdIcons.Glyph(IconDisclosureOpen) != "\U000f0140" {
		t.Fatalf("disclosure arrows = %q/%q, want chevron-right/down", NerdIcons.Glyph(IconDisclosureClosed), NerdIcons.Glyph(IconDisclosureOpen))
	}
}

func TestIconPrefixIncludesOnlyTheLabelGap(t *testing.T) {
	for _, icon := range []string{IconBack, IconCheck, IconGrip, IconTest} {
		if got := BasicIcons.Prefix(icon); got != icon+" " {
			t.Errorf("basic prefix changed: %q", got)
		}
		if got := NerdIcons.Prefix(icon); got != NerdIcons.Glyph(icon)+"  " {
			t.Errorf("missing two spaces after %q: %q", icon, got)
		}
	}
	for _, icons := range []Icons{BasicIcons, NerdIcons} {
		if ansi.StringWidth(icons.Prefix(IconTest)) != 3 || ansi.StringWidth(icons.Slot(IconTest)) != 2 {
			t.Errorf("lightning slot padding counted twice, nerd=%v", icons)
		}
		if icons.DragGripWidth() != max(2, icons.SlotWidth(IconGrip)) {
			t.Errorf("grip reservation changed with the icon mode, nerd=%v", icons)
		}
	}
}
