package proxies

import "github.com/nelvko/lazyclash/internal/tui/widget"

const (
	IconCollapsed   = widget.IconExpand
	IconExpanded    = widget.IconCollapse
	IconBack        = widget.IconBack
	IconEnterGroup  = widget.IconEnter
	IconLocate      = widget.IconLocate
	IconSortDefault = widget.IconSort
	IconSortName    = widget.IconSortName
	IconSortDelay   = widget.IconSortDelay
	IconDelayQueued = "·"
)

func GroupArrow(expanded bool) string {
	if expanded {
		return IconExpanded
	}
	return IconCollapsed
}

func sortIcon(order string) string {
	switch order {
	case "name":
		return IconSortName
	case "delay":
		return IconSortDelay
	default:
		return IconSortDefault
	}
}
