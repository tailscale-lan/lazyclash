// Package frame measures the dashboard viewport and fits navigation to the available terminal cells.
package frame

const (
	MinInstallColumns = 38
	SidebarWidth      = 20
	SidebarMinWidth   = 115
	SidebarMinHeight  = 9
)

func SidebarVisible(width, height int) bool {
	return width >= SidebarMinWidth && height >= SidebarMinHeight
}

type Geometry struct {
	X, Width, Y, Height   int
	HeaderX, HeaderWidth  int
	HeaderY, HeaderHeight int
	ContentY              int // Top of the content area before any fixed toolbars.
	Sidebar               bool
}

// Window contains only the constraints that affect the main viewport.
type Window struct {
	Width, Height                                                         int
	Page                                                                  string
	InstallOnly, InlineInstall, HasHeaderActions, HideKeyHints, BodyRange bool
	BodyTopRows                                                           int
}

func (o Window) Measure() Geometry {
	if o.InstallOnly {
		// Expanded transfers still need a row for the pinned elapsed time.
		top := o.BodyTopRows
		return Geometry{Width: o.Width, Y: top, Height: ContentBottom(o.Height, o.HideKeyHints) - top}
	}
	sidebar := SidebarVisible(o.Width, o.Height)
	width := max(1, o.Width-4)
	left := 2
	if sidebar {
		left = SidebarWidth + 2
		width = max(1, o.Width-left-3)
	}
	headerX, headerWidth := left, width
	if o.Page == "" || o.Page == "overview" {
		left = (o.Width - width) / 2
		if sidebar {
			left = SidebarWidth + (o.Width-SidebarWidth-width)/2
		}
		if !sidebar && o.InlineInstall && o.Width < MinInstallColumns {
			// The compact setup notice needs the full row at very small sizes.
			width, left = o.Width, 0
		}
	}
	headerY, headerHeight := 0, 1
	if o.Height >= 24 {
		headerY, headerHeight = 1, 3
	}
	narrowHeader := o.Width < 70 || o.Page == "proxies" && o.Width < SidebarMinWidth
	if o.Height < 24 && o.HasHeaderActions && narrowHeader {
		headerHeight++
	}
	contentY := headerHeight
	if o.Height < 24 {
		// Short headers have no lower padding, so retain one separating row.
		contentY++
	}
	bodyY := contentY + o.BodyTopRows
	height := max(0, ContentBottom(o.Height, o.HideKeyHints)-bodyY)
	if o.BodyRange && height > 1 {
		height--
	}
	return Geometry{
		X: left, Width: width, Y: bodyY, Height: height,
		HeaderX: headerX, HeaderWidth: headerWidth, HeaderY: headerY, HeaderHeight: headerHeight,
		ContentY: contentY, Sidebar: sidebar,
	}
}
func ContentBottom(height int, hideKeyHints bool) int {
	if hideKeyHints {
		return height
	}
	return height - 1
}
