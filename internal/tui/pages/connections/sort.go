package connections

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

type Sort uint8

const (
	ByNewest Sort = iota
	ByDownloadRate
	ByUploadRate
	ByDownloadTotal
	ByUploadTotal
	ByDuration
	ByDestination
	ByProtocol
	ByProcess
	ByChain
	ByRule
	sortFieldCount
)

func (s Sort) key() string {
	switch s {
	case ByDownloadRate:
		return "connections.sort_download_rate"
	case ByUploadRate:
		return "connections.sort_upload_rate"
	case ByDownloadTotal:
		return "connections.sort_download_total"
	case ByUploadTotal:
		return "connections.sort_upload_total"
	case ByDuration:
		return "connections.sort_duration"
	case ByDestination:
		return "connections.destination"
	case ByProtocol:
		return "connections.protocol"
	case ByProcess:
		return "connections.process"
	case ByChain:
		return "connections.chain"
	case ByRule:
		return "connections.rule"
	default:
		return "connections.sort_newest"
	}
}

func (s Sort) textField() bool {
	switch s {
	case ByDestination, ByProtocol, ByProcess, ByChain, ByRule:
		return true
	default:
		return false
	}
}

func (s Sort) descending(reversed bool) bool {
	if s.textField() {
		return reversed
	}
	return !reversed
}

// Compute the displayed column's key once per match. In particular, sorting
// chains should not rebuild the route or shorten it to the current cell width
// during each comparison.
type connectionSortRow struct {
	connection *controller.Connection
	text       string
	number     int64
	recent     time.Time
	missing    bool
}

func (s Sort) row(c *controller.Connection, now, closedAt time.Time, rates Rates) connectionSortRow {
	row := connectionSortRow{connection: c, recent: closedAt}
	switch s {
	case ByDestination:
		row.text = Destination(*c)
	case ByProtocol:
		row.text = layout.Clean(c.Metadata.Network)
	case ByProcess:
		row.text = layout.Clean(c.Metadata.Process)
	case ByChain:
		row.text = Chain(*c)
	case ByRule:
		row.text = Rule(*c)
	case ByDownloadRate:
		row.number = rates.For(c.ID).Download
	case ByUploadRate:
		row.number = rates.For(c.ID).Upload
	case ByDownloadTotal:
		row.number = c.Download
	case ByUploadTotal:
		row.number = c.Upload
	case ByDuration:
		if !closedAt.IsZero() {
			now = closedAt
		}
		row.number = int64(now.Sub(c.Start))
		row.missing = c.Start.IsZero()
	case ByNewest:
		if row.recent.IsZero() {
			row.recent = c.Start
		}
		row.missing = row.recent.IsZero()
	}
	if s.textField() {
		row.text = strings.ToLower(strings.TrimSpace(row.text))
		row.missing = row.text == "" || row.text == "--"
	} else {
		row.missing = row.missing || row.number < 0
	}
	return row
}

func (s Sort) sortRows(rows Matches, reversed bool) {
	descending := s.descending(reversed)
	slices.SortFunc(rows, func(a, b connectionSortRow) int {
		if a.missing != b.missing {
			if a.missing {
				return 1
			}
			return -1
		}
		if !a.missing {
			primary := cmp.Or(cmp.Compare(a.number, b.number), strings.Compare(a.text, b.text))
			if s == ByNewest {
				primary = a.recent.Compare(b.recent)
			}
			if primary != 0 {
				if descending {
					return -primary
				}
				return primary
			}
		}
		// Preserve the archive's newest-closure tie break, then identity,
		// independently of the selected field's direction.
		return cmp.Or(b.recent.Compare(a.recent), strings.Compare(a.connection.ID, b.connection.ID),
			a.connection.Start.Compare(b.connection.Start))
	})
}
