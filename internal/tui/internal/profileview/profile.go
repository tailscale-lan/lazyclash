package profileview

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/termtext"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func Subtitle(info app.ProfileInfo, locale i18n.Localizer) string {
	if description := strings.TrimSpace(layout.Clean(info.Description)); description != "" {
		return description
	}
	return Origin(info, locale)
}

type DetailOptions struct {
	Surface, Status       string
	LabelExpiry, Overview bool
}

// The subscription grid reserves three rows. Overview places the age and
// refresh action independently and shares the same usage and expiry rules.
func Details(info app.ProfileInfo, now time.Time, locale i18n.Localizer, inner int, opts DetailOptions) [3]string {
	metadata := layout.Pair(Subtitle(info, locale), Age(info.UpdatedAt, now, locale), inner)
	usage, bar := UsageRows(info, now, locale, inner, opts)
	return [3]string{theme.Render(metadata, theme.Muted, opts.Surface, false), usage, bar}
}

func UsageRows(info app.ProfileInfo, now time.Time, locale i18n.Localizer, inner int, opts DetailOptions) (string, string) {
	surface, status := opts.Surface, opts.Status
	quota, expiresAt := Quota(info)
	expiry := Expiry(expiresAt, now, locale)
	if opts.LabelExpiry && quota == "" && expiresAt > now.Unix() {
		if date := locale.T("profiles.expires_short", expiry); ansi.StringWidth(date) <= inner {
			expiry = date
		}
	}
	// Keep the usage and total intact when the date would displace them.
	// The detail pane always has room for both, on separate rows.
	if !fitsExpiry(quota, expiry, inner) {
		expiry = ""
	}
	if opts.Overview && expiry != "" {
		color := theme.Muted
		switch remaining := time.Unix(expiresAt, 0).Sub(now); {
		case remaining <= 0:
			color = theme.Error
		case remaining <= 24*time.Hour:
			color = theme.Warning
		case remaining <= 7*24*time.Hour:
			color = theme.NoticeWarning
		}
		expiry = theme.Render(expiry, color, surface, false)
	}
	footer := theme.Render(layout.Crop(status, inner), theme.Warning, surface, false)
	if q := info.Quota; q != nil && q.TotalBytes > 0 {
		ratio := float64(q.UsedBytes) / float64(q.TotalBytes)
		color := UsageProgressColor(q.UsedBytes, q.TotalBytes)
		if opts.Overview && (expiresAt <= 0 || expiry != "") {
			percent := fmt.Sprintf(" (%.1f%%)", ratio*100)
			if ansi.StringWidth(quota+percent) <= inner && (expiry == "" || fitsExpiry(quota+percent, expiry, inner)) {
				quota += theme.Render(percent, color, surface, false)
			}
		}
		barWidth := inner
		if status != "" {
			barWidth -= ansi.StringWidth(status) + 2
		}
		if barWidth >= 4 {
			bar := widget.Progress{Style: widget.ProgressThin, Width: barWidth, Surface: surface, FullColor: color, EmptyColor: theme.Border}
			graph := bar.ViewAs(ratio)
			if status != "" {
				graph += "  " + footer
			}
			footer = graph
		}
	}
	quotaRow := layout.Pair(quota, expiry, inner)
	return theme.Render(quotaRow, theme.Foreground, surface, false), footer
}

// UsageProgressColor is shared by subscription and provider quota meters so
// the same usage thresholds and visual urgency apply in both views.
func UsageProgressColor(used, total uint64) string {
	if total <= 0 {
		return theme.Success
	}
	ratio := float64(used) / float64(total)
	switch {
	case ratio >= .95:
		return theme.Error
	case ratio >= .8:
		return theme.Warning
	default:
		return theme.Success
	}
}

func Quota(info app.ProfileInfo) (amount string, expiresAt int64) {
	if q := info.Quota; q != nil {
		if q.TotalBytes > 0 {
			amount = termtext.Bytes(q.UsedBytes) + " / " + termtext.Bytes(q.TotalBytes)
		}
		expiresAt = q.ExpiresAt
	}
	return amount, expiresAt
}

func Expiry(expiresAt int64, now time.Time, locale i18n.Localizer) string {
	if expiresAt <= 0 {
		return ""
	}
	if now.Unix() >= expiresAt {
		return locale.T("profiles.expired")
	}
	return time.Unix(expiresAt, 0).Format(time.DateOnly)
}

func fitsExpiry(quota, expiry string, width int) bool {
	return quota == "" || ansi.StringWidth(quota)+2+ansi.StringWidth(expiry) <= width
}

// ExpiryWarning returns a warning only when the quota row cannot show it.
// A zero width means the card has no room for a quota row at all.
func ExpiryWarning(info app.ProfileInfo, now time.Time, locale i18n.Localizer, width int) string {
	if q := info.Quota; q == nil || q.ExpiresAt <= 0 || q.ExpiresAt > now.Unix() {
		return ""
	}
	amount, expiresAt := Quota(info)
	expired := Expiry(expiresAt, now, locale)
	if width > 0 && fitsExpiry(amount, expired, width) {
		return ""
	}
	return expired
}

func Warning(info app.ProfileInfo, snapshot *app.Snapshot, locale i18n.Localizer) string {
	label, _ := CardStatus(info, snapshot, locale)
	return label
}

// CardStatus identifies the existing diagnostics notice without confusing it
// with precedence warnings such as a failed validation or an unavailable core.
func CardStatus(info app.ProfileInfo, snapshot *app.Snapshot, locale i18n.Localizer) (label string, diagnostics bool) {
	switch {
	case info.ID == snapshot.Applied && (snapshot.ServiceError != "" || (snapshot.Service.Active && snapshot.APIError != "")):
		return locale.T("profiles.selected_unavailable"), false
	case info.Pending || (info.ID == snapshot.Applied && snapshot.ProfilePending):
		return locale.T("profiles.refresh_failed"), false
	case info.ValidationFailure.Code != "":
		return locale.T("profiles.validation_failed"), false
	case info.EditNotices > 0:
		return locale.T("customization.card_notices", info.EditNotices), true
	case !info.Validated:
		return locale.T("profiles.validation_pending"), false
	default:
		return "", false
	}
}

func FailureLines(info app.ProfileInfo, width int, locale i18n.Localizer) []string {
	failure := info.ValidationFailure
	if failure.Code == "" {
		return nil
	}
	return strings.Split(layout.Wrap(FailureReason(locale, failure), max(1, width)), "\n")
}

func FailureReason(locale i18n.Localizer, failure profile.ValidationFailure) string {
	var args []any
	if failure.Field != "" {
		args = append(args, failure.Field)
	}
	if failure.Entry > 0 {
		args = append(args, failure.Entry)
	}
	return layout.Clean(locale.T(failure.Code, args...))
}

func Age(updated, now time.Time, locale i18n.Localizer) string {
	if updated.IsZero() {
		return ""
	}
	age := now.Sub(updated)
	switch {
	case age < time.Minute:
		return locale.T("profiles.just_updated")
	case age < time.Hour:
		return locale.T("profiles.updated_minutes", int(age/time.Minute))
	case age < 24*time.Hour:
		return locale.T("profiles.updated_hours", int(age/time.Hour))
	default:
		return locale.T("profiles.updated_days", int(age/(24*time.Hour)))
	}
}

func Origin(info app.ProfileInfo, locale i18n.Localizer) string {
	if info.Kind == "local" {
		return locale.T("profiles.create_local")
	}
	return strings.TrimSpace(layout.Clean(info.Origin))
}

func Find(s *app.Snapshot, id string) *app.ProfileInfo {
	if id == "" {
		return nil
	}
	for i := range s.ProfileDetails {
		if s.ProfileDetails[i].ID == id {
			return &s.ProfileDetails[i]
		}
	}
	return nil
}

// Name is for display only. The snapshot keeps the original editable name.
func Name(snapshot *app.Snapshot, id string, locale i18n.Localizer) string {
	if id == "" {
		return locale.T("profiles.none_selected")
	}
	if id == snapshot.Applied && snapshot.AppliedName != "" {
		return profile.DisplayName(snapshot.AppliedName, id)
	}
	if info := Find(snapshot, id); info != nil {
		return profile.DisplayName(info.Name, id)
	}
	return id
}

func IDs(ids []string) []string {
	if !HasSaved(ids) {
		return nil
	}
	// Dragging retains this order independently of later snapshots.
	order := make([]string, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if id != "default" && !seen[id] {
			order = append(order, id)
			seen[id] = true
		}
	}
	return order
}

func Info(s *app.Snapshot, id string) app.ProfileInfo {
	if info := Find(s, id); info != nil {
		return *info
	}
	return app.ProfileInfo{ID: id, Name: id}
}

func HasSaved(ids []string) bool {
	for _, id := range ids {
		if id != "default" {
			return true
		}
	}
	return false
}
