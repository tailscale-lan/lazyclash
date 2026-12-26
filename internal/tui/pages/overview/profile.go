package overview

import (
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const ProfileRefreshID = "overview.profile.refresh"

func (o View) CanRefreshProfile() bool {
	s := &o.Snapshot
	return !o.Busy && !o.StateUnavailable && s.Installed && s.Applied != "default" && profileview.Find(s, s.Applied) != nil
}

func ProfileActionLabel(s *app.Snapshot) string {
	if s.Applied != "" {
		return "navigation.controls.openProfiles"
	}
	if profileview.HasSaved(s.Profiles) {
		return "dashboard.profile.choose"
	}
	return "profiles.add_subscription"
}

func overviewProfileCard(o View, width int) cardBlock {
	tr := o.Locale.T
	s := &o.Snapshot
	inner := overviewInnerWidth(width)
	actionID := "card.profiles"
	if o.Busy {
		actionID = ""
	}
	if s.Applied == "" {
		action := overviewControlButton{id: actionID, label: tr(ProfileActionLabel(s)), enabled: actionID != ""}
		face := overviewButton(o, action, widget.ButtonText)
		title := o.Icons.CardTitle(widget.CardProfile, tr("dashboard.profile.title"), inner)
		heading := overviewTextBlock([]string{overviewHeading(o, title)}, inner)
		var body layout.Block
		if profileview.HasSaved(s.Profiles) {
			body = overviewTextBlock([]string{theme.Render(tr("dashboard.profile.unselected"), theme.Muted, theme.Panel, o.Dim)}, inner)
		}
		appendControl(&body, face, actionID, inner)
		return overviewEmptyPanel(o, width, heading, body, len(body.Lines))
	}

	title := tr("dashboard.profile.active")
	name := profileview.Name(s, s.Applied, o.Locale)
	inline := o.compactSummary || o.overviewCardHeight == 7
	var warning layout.Block
	info := profileview.Find(s, s.Applied)
	status := ""
	if !s.ConfigReady {
		status = tr("dashboard.profile.notApplied")
	} else if info != nil {
		status = profileview.Warning(*info, s, o.Locale)
	}
	if status != "" {
		warning = overviewTextBlock([]string{theme.Render(status, theme.Warning, theme.Panel, o.Dim)}, inner)
	}

	now := o.Now
	if now.IsZero() {
		now = time.Now()
	}
	room := 3
	if o.compactSummary {
		room = o.overviewCardHeight - len(warning.Lines) - 3 // heading and perimeter
	}
	var source, usage, bar, extra, extraColor string
	if info != nil {
		if room > 0 {
			usage, bar = profileview.UsageRows(*info, now, o.Locale, inner, profileview.DetailOptions{Surface: theme.Panel, Overview: true})
			source = profileview.Subtitle(*info, o.Locale)
		}
		if status == "" {
			quotaWidth := inner
			if room <= 0 {
				quotaWidth = 0
			}
			if expired := profileview.ExpiryWarning(*info, now, o.Locale, quotaWidth); expired != "" {
				extra, extraColor = expired, theme.Warning
			} else if room <= 0 {
				// A very short viewport leaves just the heading. Never shorten
				// the name to fit optional usage figures.
				quota, until := profileview.Quota(*info)
				if quota != "" && until > 0 {
					quota += "  " + profileview.Expiry(until, now, o.Locale)
				}
				if quota != "" && ansi.StringWidth(title+name+quota)+4+headingLinkSpace <= inner {
					extra, extraColor = quota, theme.Muted
				}
			}
		}
	}

	// Reserve the name before spending space on the timestamp or refresh.
	nameWidth := inner
	nameGap := "  "
	if inline {
		nameWidth -= ansi.StringWidth(title) + len(nameGap) + headingLinkSpace
		// Keep a complete name when it needs just one more cell.
		if ansi.StringWidth(name) == nameWidth+1 {
			nameGap = " "
			nameWidth++
		}
		if nameWidth < 4 {
			inline, nameWidth = false, inner
		}
	}
	if extra != "" {
		if available := nameWidth - ansi.StringWidth(extra) - 2; available >= 4 {
			nameWidth, extra = available, "  "+theme.Render(extra, extraColor, theme.Panel, o.Dim)
		} else {
			warning = overviewTextBlock([]string{theme.Render(extra, extraColor, theme.Panel, o.Dim)}, inner)
			extra = ""
		}
	}
	// Preserve the usage, expiry and progress bar before the source row.
	showSource := room > 0 && (ansi.StringWidth(usage) == 0 || room >= 3 || room == 2 && ansi.StringWidth(bar) == 0)
	stamp, refresh := o.profileStamp(info, now, inner)
	if !inline && stamp != "" {
		if available := nameWidth - ansi.StringWidth(stamp) - 2; available >= 4 {
			nameWidth = available
		} else {
			stamp = ""
		}
	}
	label := lipgloss.NewStyle().Bold(true).Render(profileview.CropName(name, nameWidth))
	label = theme.Render(label, theme.Foreground, theme.Panel, o.Dim) + extra
	detail := ""
	if inline {
		detail = nameGap + label
	}
	titleRoom := inner - headingLinkSpace - ansi.StringWidth(detail)
	inlineStamp := inline && !showSource && stamp != "" && ansi.StringWidth(title+stamp)+2 <= titleRoom
	if inlineStamp {
		titleRoom -= ansi.StringWidth(stamp) + 2
	}
	title = o.Icons.CardTitle(widget.CardProfile, title, titleRoom)
	heading := overviewLinkHeading(o, inner, title, detail, actionID)
	var content layout.Block
	if !inline {
		content.Lines = append(content.Lines, layout.Pair(label, stamp, inner))
		if stamp != "" && refresh.ID != "" {
			content.Targets = append(content.Targets, refresh)
		}
	}
	content.Append(warning)

	if inline && showSource {
		if stamp != "" && refresh.ID != "" {
			refresh.Y = len(content.Lines)
			content.Targets = append(content.Targets, refresh)
		}
		source = layout.Pair(source, stamp, inner)
	} else if inlineStamp {
		right := inner - headingLinkSpace
		layout.PutRows(heading.Lines, right-ansi.StringWidth(stamp), 0, stamp, inner)
		if refresh.ID != "" {
			refresh.X = right - refresh.W
			heading.Targets = append(heading.Targets, refresh)
		}
	}
	if showSource && source != "" {
		content.Lines = append(content.Lines, theme.Render(layout.Crop(source, inner), theme.Muted, theme.Panel, o.Dim))
	}
	if ansi.StringWidth(usage) > 0 {
		if !inline && o.overviewCardHeight == overviewSummaryHeight && len(content.Lines) < 3 {
			content.Blank()
		}
		content.Lines = append(content.Lines, usage)
		if room >= 2 && ansi.StringWidth(bar) > 0 {
			content.Lines = append(content.Lines, bar)
		}
	}
	return overviewPanel(o, width, heading, content, nil)
}

func (o View) profileStamp(info *app.ProfileInfo, now time.Time, width int) (string, layout.Region) {
	if info == nil {
		return "", layout.Region{}
	}
	age := theme.Render(profileview.Age(info.UpdatedAt, now, o.Locale), theme.Muted, theme.Panel, o.Dim)
	if !o.Snapshot.Installed || o.Snapshot.Applied == "default" {
		return age, layout.Region{}
	}
	refresh := overviewControlButton{id: ProfileRefreshID, label: o.Icons.Glyph(widget.IconRefresh), enabled: o.CanRefreshProfile()}
	if strings.HasPrefix(o.PendingOperation, "profile.refresh:") && o.Spinner != "" {
		refresh.label = strings.TrimSpace(o.Spinner)
	}
	icon := overviewButton(o, refresh, widget.ButtonIcon)
	w := ansi.StringWidth(icon)
	if ansi.StringWidth(age)+w > width {
		return age, layout.Region{}
	}
	hit := layout.Region{X: width - w, W: w, H: 1}
	if refresh.enabled {
		hit.ID = refresh.id
		hit = hit.WithTooltip("profiles.update")
	}
	return age + icon, hit
}
