package providers

import (
	"errors"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestProviderRecordStatusReplacesItsLastLine(t *testing.T) {
	for _, quota := range []bool{false, true} {
		m := providerFrame(t, Proxies)
		if quota {
			m.snapshot.Providers[0].SubscriptionInfo = &controller.SubscriptionInfo{Download: 10, Total: 100}
		}
		row := m.snapshot.Providers[0]
		before, _ := m.rowLines(row, 72)
		m.updates[row.Name] = rowUpdate{state: "failed", err: errors.New("fixture timeout")}
		after, _ := m.rowLines(row, 72)
		if len(after) != len(before) || len(after) != recordHeight(row) {
			t.Fatalf("quota=%v: update failure changed the record height from %d to %d", quota, len(before), len(after))
		}
		last := ansi.Strip(after[len(after)-1])
		if !strings.Contains(last, "fixture timeout") || after[0] != before[0] {
			t.Fatalf("quota=%v: failure did not replace only the last line:\n%s", quota, ansi.Strip(strings.Join(after, "\n")))
		}
	}
}

func TestProviderRecordsAlignUpdateTimesAcrossReadOnlyRows(t *testing.T) {
	m := providerFrame(t, Proxies)
	m.Icons = widget.NerdIcons
	writable := m.snapshot.Providers[0]
	readonly := m.snapshot.Providers[1]
	readonly.updateable = false
	a, _ := m.rowLines(writable, 72)
	b, _ := m.rowLines(readonly, 72)
	when := m.tr("providers.updated_at", m.tr("providers.unknown_time"))
	end := func(line string) int {
		plain := ansi.Strip(line)
		return ansi.StringWidth(plain[:strings.Index(plain, when)+len(when)])
	}
	if end(a[0]) != end(b[0]) {
		t.Fatalf("read-only record moved its update time:\n%s\n%s", ansi.Strip(a[0]), ansi.Strip(b[0]))
	}
	if !strings.Contains(ansi.Strip(b[1]), m.tr("providers.readonly")) {
		t.Fatalf("read-only record lost its explanation: %q", ansi.Strip(b[1]))
	}
}

func TestProviderRecordsUseModalRowSurfaces(t *testing.T) {
	m := providerFrame(t, Rules)
	list := m.filtered()
	m.Focus, m.Hover = rowID(list[0].Name), rowID(list[1].Name)
	if _, surface := m.rowLines(list[0], 72); surface != theme.ModalRowHighlight {
		t.Fatalf("focused record used %s", surface)
	}
	if _, surface := m.rowLines(list[1], 72); surface != theme.ModalRowHover {
		t.Fatalf("hovered record used %s", surface)
	}
	m.Plain = true
	if _, surface := m.rowLines(list[0], 72); surface != theme.ModalBackground {
		t.Fatal("low-color record painted a band")
	}
	if !strings.HasPrefix(strings.TrimLeft(ansi.Strip(must(m.rowLines(list[0], 72))[0]), " "), widget.IconFocus) {
		t.Fatal("low-color record lost its focus marker")
	}
}

func must(lines []string, _ string) []string { return lines }

func TestProviderCountsGroupThousands(t *testing.T) {
	for value, want := range map[int]string{0: "0", 7: "7", 999: "999", 1000: "1,000", 120000: "120,000", 1234567: "1,234,567", -4200: "-4,200"} {
		if got := groupDigits(value); got != want {
			t.Fatalf("groupDigits(%d) = %q, want %q", value, got, want)
		}
	}
	m := providerFrame(t, Rules)
	row := m.filtered()[0]
	row.Count = 120000
	lines, _ := m.rowLines(row, 72)
	if want := m.tr("providers.entries.rules", "120,000"); !strings.Contains(ansi.Strip(lines[0]), want) {
		t.Fatalf("record header did not group the rule count: %q", ansi.Strip(lines[0]))
	}
}
