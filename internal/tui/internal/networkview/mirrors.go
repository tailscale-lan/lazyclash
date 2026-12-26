package networkview

import (
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const (
	MirrorGuide     = "mirror-guide"
	CopyMirrorGuide = "copy-mirror-guide"
)

// MirrorLinks is shared by the inline installer and the download settings dialog.
func MirrorLinks(width int, prefix string, locale i18n.Localizer, state widget.ControlState) layout.Block {
	link := widget.ButtonSpec{ID: prefix + MirrorGuide, Label: locale.T("wizard.network.mirrors"), Options: state.Button(prefix + MirrorGuide)}
	link.Options.Kind, link.Options.Disabled = widget.ButtonText, state.Disabled
	link.Options.Compact = prefix != "" // Match the inline field or the modal's preview button.
	copyLink := widget.ButtonSpec{ID: prefix + CopyMirrorGuide, Label: state.Icons.Glyph(widget.IconCopy), Options: state.Button(prefix + CopyMirrorGuide)}
	copyLink.Options.Kind, copyLink.Options.Disabled = widget.ButtonInlineIcon, state.Disabled
	if link.Width()+copyLink.Width() > width {
		link.Label = locale.T("wizard.network.mirrors_short")
	}
	// Keep both buttons next to the input's leading edge.
	row := widget.FooterButtons(min(width, link.Width()+copyLink.Width()), link, copyLink)
	for i, hit := range row.Targets {
		if hit.ID == copyLink.ID {
			row.Targets[i] = hit.WithTooltip("wizard.network.copy_mirror_link")
		}
	}
	return row
}
