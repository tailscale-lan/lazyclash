package connections

import (
	"strings"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/termtext"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// Totals belong to the observed core, independent of the active/closed tab and
// its search. Pause keeps the same observation on screen.
func Totals(snapshot *controller.ConnectionSnapshot, locale i18n.Localizer, width int, compact bool) string {
	down, up := "--", "--"
	if snapshot != nil {
		down, up = termtext.Bytes(snapshot.DownloadTotal), termtext.Bytes(snapshot.UploadTotal)
	}
	download, upload := locale.T("connections.summary_download")+": ", locale.T("connections.summary_upload")+": "
	gap := "  "
	if compact {
		download, upload = "↓ ", "↑ "
		// Below 70 columns, actions move onto their own header row.
		if width < 55 || (width >= 70 && width < 95) {
			download, upload, gap = "↓", "↑", " "
			down, up = shortTotal(down), shortTotal(up)
		}
	}
	return strings.Join([]string{
		theme.Render(download, theme.Muted, theme.Background, false) + theme.Render(down, theme.Accent, theme.Background, false),
		theme.Render(upload, theme.Muted, theme.Background, false) + theme.Render(up, theme.Warning, theme.Background, false),
	}, theme.Render(gap, theme.Foreground, theme.Background, false))
}

func shortTotal(value string) string {
	number, unit, ok := strings.Cut(value, " ")
	if !ok {
		return value
	}
	return strings.TrimSuffix(number, ".0") + unit[:1]
}
