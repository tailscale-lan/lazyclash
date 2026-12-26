package profileview

import (
	"strings"

	"github.com/nelvko/lazyclash/internal/tui/layout"
)

// CropName keeps the library's " (n)" suffix visible on otherwise identical titles.
func CropName(name string, width int) string {
	label := layout.Crop(name, width)
	if label == name || !strings.HasSuffix(name, ")") {
		return label
	}
	i := strings.LastIndex(name, " (")
	if i <= 0 {
		return label
	}
	suffix := name[i+1:]
	number := suffix[1 : len(suffix)-1]
	if number == "" || strings.Trim(number, "0123456789") != "" || width < len(suffix) {
		return label
	}
	// Preserve a separator when there is room for the ellipsis as well.
	if width > len(suffix)+1 {
		suffix = name[i:]
	}
	return layout.Crop(name[:i], width-len(suffix)) + suffix
}
