package overrides

import (
	"slices"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/viewport"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/document"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const DocumentID = "customization.document"

type Preview struct {
	document.Viewer
	key            string
	Limited, Stale bool
}

type LocalDiff struct {
	Before []byte
	Err    error
	Ready  bool
}

// The full viewer uses the same byte source, including a disabled layer's saved YAML.
func (v View) Document() (title string, raw []byte, available bool) {
	c := v.Workspace
	if c.Scope() {
		raw, available, _ = c.Override(c.Page.Name != "profile")
		return "workspace.saved_yaml", raw, available
	}
	if kind := c.PreviewKind(); kind != "" {
		raw = []byte(c.SavedIncrementalYAML())
		return incrementalTitle(kind), raw, len(raw) != 0
	}
	if !c.AggregatePreview(v.Wide) {
		return "", nil, false
	}
	switch c.PreviewTab {
	case "source":
		return "source", c.Draft.Source, len(c.Draft.Source) != 0
	case "effective":
		return "effective", c.Draft.Effective, len(c.Draft.Effective) != 0
	case "diff":
		_, _, _, available := v.DiffInputs()
		return "diff", nil, available
	case "diagnostics":
		return "diagnostics", nil, c.diagnosticCount() > 0
	}
	return "", nil, false
}

// An enlarged viewer is useful for diffs or configs actually cut by the
// preview's byte cap. Ordinary viewport scrolling does not need another view.
func (v View) ExpandLabel() string {
	// Check byte length without copying the YAML on every repaint.
	if v.IncrementalPreview() {
		if len(v.SavedIncrementalYAML()) > document.PreviewLimit {
			return "workspace.expand_view"
		}
		return ""
	}

	title, raw, available := v.Document()
	if !available {
		return ""
	}
	switch title {
	case "workspace.saved_yaml":
		return "workspace.open_document"
	case "diff":
		return "workspace.expand_view"
	default:
		if len(raw) > document.PreviewLimit {
			return "workspace.expand_view"
		}
	}
	return ""
}

func (v View) paintTabs(surface widget.Surface, x, y, width, height int) []layout.Region {
	c := v.Workspace
	tabs := widget.Tabs{
		Selected: PreviewPrefix + c.PreviewTab, PointerFocus: v.PointerFocus, Focused: c.Page.Focus, Hovered: v.Hover,
		Variant: widget.LineTabs, Surface: theme.ModalBackground,
		Plain: v.Plain, Gap: 2,
	}
	if height <= 8 {
		tabs.Variant, tabs.Compact = widget.MinimalTabs, true
	}
	for _, tab := range PreviewTabs {
		item := widget.Tab{ID: PreviewPrefix + tab, Label: v.Locale.T("customization.preview." + tab), Disabled: v.Disabled}
		if tab == "diagnostics" {
			if count := c.diagnosticCount(); count > 0 {
				item.Count = strconv.Itoa(count)
			}
		}
		tabs.Items = append(tabs.Items, item)
	}
	block := tabs.Layout(width)
	if len(block.Lines)+1 >= height {
		tabs.Variant, tabs.Compact, tabs.Gap = widget.MinimalTabs, true, 1
		for i, tab := range PreviewTabs {
			tabs.Items[i].Label = v.Locale.T("customization.preview_short." + tab)
		}
		block = tabs.Layout(width)
	}
	block.Lines = block.Lines[:min(height, len(block.Lines))]
	block.Targets = slices.DeleteFunc(block.Targets, func(target layout.Region) bool { return target.Y >= height })
	hits := surface.PutBlock(x, y, block)
	y += len(block.Lines)
	if remaining := height - len(block.Lines); remaining > 0 {
		hits = append(hits, v.paintDocument(surface, x, y, width, remaining)...)
	}
	return hits
}

func (v View) paintScope(surface widget.Surface, x, y, width, height int) []layout.Region {
	c := v.Workspace
	global := c.Page.Name != "profile"
	_, present, enabled := c.Override(global)
	if !present {
		// Keep the existing empty-state headings. The wide rail already
		// labels the local scope; leave a narrow title only when it fits.
		if !global && !v.Wide && height > 1 {
			title := v.Locale.T("customization.workspace.profile_yaml")
			surface.Put(x, y, theme.Render(layout.Crop(title, width), theme.Accent, theme.ModalBackground, false))
			y++
			height--
		}
		if height < 1 {
			return nil
		}
		if c.Page.Name == GlobalPage && c.Global == nil {
			// An unavailable snapshot isn't proof that the global YAML is empty.
			description := v.Locale.T("customization.scope.global_description")
			surface.Put(x, y, theme.Render(layout.Crop(description, width), theme.Muted, theme.ModalBackground, false))
			return nil
		}
		hint := ""
		if global {
			hint = v.Locale.T("customization.workspace.empty_global_hint")
		}
		paintEmpty(surface, x, y, width, height, v.Locale.T("customization.workspace.no_yaml"), hint)
		return nil
	}
	if !global && !c.RailVisible(v.Wide) {
		title := v.Locale.T("customization.workspace.local_title")
		status := theme.Render(v.localStatus(true, enabled), overrideStatusColor(enabled), theme.ModalBackground, false)
		surface.Put(x, y, layout.Pair(theme.Render(title, theme.Accent, theme.ModalBackground, false), status, width))
		y++
		height--
	}
	return v.paintDocument(surface, x, y, width, height)
}

func overrideStatusColor(enabled bool) string {
	if enabled {
		return theme.Success
	}
	return theme.Muted
}

func (v View) GlobalStatus(enabled bool) string {
	return theme.Render(v.OverrideStatus(true, enabled), overrideStatusColor(enabled), theme.ModalBackground, false)
}

// Center one row above the middle of the document body, leaving the
// footer in its own position even in a short terminal.
func paintEmpty(surface widget.Surface, x, y, width, height int, label, hint string) {
	if width <= 0 || height <= 0 {
		return
	}
	content := layout.Block{Lines: []string{theme.Render(layout.Crop(label, width), theme.Muted, theme.ModalBackground, false)}}
	if hint != "" {
		lines := strings.Split(layout.Wrap(hint, width), "\n")
		if len(lines) < height {
			for _, line := range lines {
				content.Lines = append(content.Lines, theme.Render(line, theme.Muted, theme.ModalBackground, false))
			}
		}
	}
	top := max(0, (height-len(content.Lines))/2-1)
	surface.PutBlock(x, y+top, layout.Center(content, width, len(content.Lines)))
}

func (v View) paintDocument(surface widget.Surface, x, y, width, height int) []layout.Region {
	if width < 6 || height <= 0 {
		return nil
	}
	c := v.Workspace
	viewer := v.inlineViewer()
	focus := c.Page.Focus == DocumentID
	if c.Inline.Limited && height > 1 {
		hint := "customization.workspace.preview_limit"
		if c.AggregatePreview(v.Wide) {
			hint = "customization.workspace.config_preview_limit"
			if c.PreviewTab == "diff" {
				hint = "customization.workspace.diff_preview_limit"
			}
		}
		surface.Put(x, y+height-1, theme.Render(layout.Crop(v.Locale.T(hint), width), theme.Muted, theme.ModalBackground, false))
		height--
	}
	viewer.SetSize(width-1, height)
	// A numbered YAML document already has a gutter divider. Preserve
	// the inset (and hit/scroll geometry) but not the duplicate rule.
	bg, marker, ink := theme.GridCardBackground, "│", theme.Border
	markerBackground := bg
	if focus {
		ink = theme.Focus
	}
	var document string
	if viewer.Lines != nil && !v.DiffShown() {
		marker, markerBackground = " ", viewer.Surface()
		document = viewer.YAMLView(focus)
	} else {
		document = viewer.View()
	}
	lines := strings.Split(document, "\n")
	for i, line := range lines[:min(len(lines), height)] {
		surface.Put(x, y+i, theme.Render(marker, ink, markerBackground, false)+theme.Render(layout.Pad(layout.Crop(line, width-1), width-1), theme.Foreground, bg, false))
	}
	if !v.Disabled {
		return []layout.Region{surface.Screen(layout.Region{ID: DocumentID, X: x, Y: y, W: width, H: height})}
	}
	return nil
}

func (v View) inlineViewer() *document.Viewer {
	c := v.Workspace
	key := c.Page.Name + "/" + c.PreviewTab
	if c.AggregatePreview(v.Wide) {
		key = "preview/" + c.PreviewTab
	}
	if v.DiffShown() {
		if c.FullDiff {
			key += "/all"
		} else {
			key += "/local"
		}
	}
	if c.Inline.key == key && !c.Inline.Stale {
		return &c.Inline.Viewer
	}
	preserveScroll := c.Inline.key == key
	x, y, width, height := c.Inline.Viewport.XOffset(), c.Inline.Viewport.YOffset(), c.Inline.Viewport.Width(), c.Inline.Viewport.Height()
	c.Inline.key, c.Inline.Stale = key, false
	c.Inline.Limited = false
	title, raw, available := v.Document()
	switch {
	case title == "diff":
		c.Inline.Viewer = v.diffInline()
	case title == "diagnostics":
		text := v.Diagnostics()
		if text == "" {
			text = v.Locale.T("customization.workspace.no_diagnostics")
		}
		c.Inline.Viewer = plainViewport(strings.TrimSuffix(layout.CleanMultiline(text), "\n"))
	case available:
		text, limited := document.PreviewText(raw)
		c.Inline.Limited = limited
		c.Inline.Viewer = document.NewViewer(text)
	default:
		c.Inline.Viewer = plainViewport(v.Locale.T("customization.workspace.preview_unavailable"))
	}
	if preserveScroll {
		// Width excludes the gutter. Restore offsets before the next paint
		// clamps them to the actual pane size and possibly shorter content.
		c.Inline.Viewport.SetWidth(width)
		c.Inline.Viewport.SetHeight(height)
		c.Inline.Viewport.SetXOffset(x)
		c.Inline.Viewport.SetYOffset(y)
	}
	return &c.Inline.Viewer
}

func plainViewport(text string) document.Viewer {
	v := document.Viewer{Viewport: viewport.New()}
	v.Viewport.SetContent(text)
	return v
}

func (v View) DiffInputs() (before, after []byte, err error, available bool) {
	c := v.Workspace
	if len(c.Draft.Effective) == 0 {
		return nil, nil, nil, false
	}
	if c.FullDiff {
		return c.Draft.Source, c.Draft.Effective, nil, true
	}
	return v.LocalDiff.Before, c.Draft.Effective, v.LocalDiff.Err, v.LocalDiff.Ready && v.LocalDiff.Err == nil
}

func (v View) diffInline() document.Viewer {
	before, after, err, available := v.DiffInputs()
	switch {
	case err != nil:
		return plainViewport(v.Locale.T("customization.workspace.diff_local_failed", layout.Clean(v.Locale.Error(err))))
	case !available && len(after) != 0:
		return plainViewport(v.Locale.T("customization.workspace.diff_local_loading"))
	case !available:
		return plainViewport(v.Locale.T("customization.workspace.preview_unavailable"))
	case len(before)+len(after) > 384<<10:
		return plainViewport(v.Locale.T("customization.workspace.large_diff"))
	default:
		diff, changes := document.Compare(before, after).Compact(v.Locale.T("customization.no_diff"), v.Locale.T("customization.rule_diff_limit"))
		text, limited := document.PreviewText(diff)
		v.Inline.Limited = limited
		return document.NewCompactViewer(text, changes)
	}
}

func (v View) Diagnostics() string {
	c := v.Workspace
	var lines []string
	if c.Draft.BuildError != nil {
		lines = append(lines, layout.Clean(v.Locale.Error(c.Draft.BuildError)))
	}
	for _, notice := range c.Draft.View.Notices {
		text := v.Locale.T(notice.Code)
		if text == notice.Code {
			text = notice.Message
		}
		lines = append(lines, notice.Path+" · "+text)
	}
	for _, path := range c.Draft.View.Managed {
		field := c.Draft.View.Ownership[path]
		key := "customization.managed"
		switch field.Effective {
		case mihomo.EditSourceTUNDefault:
			key = "customization.managed_tun_default"
		case mihomo.EditSourceTUN:
			key = "customization.managed_tun"
		}
		lines = append(lines, v.Locale.T(key, path, v.source(field.Input)))
	}
	return strings.Join(lines, "\n")
}

func (v View) source(source mihomo.EditSource) string {
	key := "base"
	switch source {
	case mihomo.EditSourceOverlay:
		key = "profile"
	case mihomo.EditSourceGlobalOverlay:
		key = "global"
	case mihomo.EditSourceCustom:
		key = "custom"
	}
	return v.Locale.T("customization.origin." + key)
}

func (v View) DiffShown() bool {
	return v.AggregatePreview(v.Wide) && v.PreviewTab == "diff" && v.Draft.Token != ""
}

// PaintPreview paints the detail pane beside the rail or on a narrow page.
func (v View) PaintPreview(surface widget.Surface, x, y, width, height int) []layout.Region {
	if height <= 0 {
		return nil
	}
	switch {
	case v.Scope():
		return v.paintScope(surface, x, y, width, height)
	case v.AggregatePreview(v.Wide) && v.Draft.Token != "":
		return v.paintTabs(surface, x, y, width, height)
	case v.IncrementalPreview():
		kind := v.PreviewKind()
		if !v.RailVisible(v.Wide) {
			title := v.Locale.T("customization." + incrementalTitle(kind))
			surface.Put(x, y, theme.Render(layout.Crop(title, width), theme.Accent, theme.ModalBackground, false))
			y++
			height--
		}
		if v.SavedIncrementalYAML() == "" {
			paintEmpty(surface, x, y, width, height, v.Locale.T("customization.workspace.empty_"+kind), "")
			return nil
		}
		return v.paintDocument(surface, x, y, width, height)
	}
	return nil
}
