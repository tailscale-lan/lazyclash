package logs

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
)

func TestLogsWrapLongMessagesByDefaultAndToggleWithV(t *testing.T) {
	for _, width := range []int{24, 76} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m := New(i18n.Localizer{})
			message := "first line\n" + strings.Repeat("中文 segment ", 12) + "context deadline exceeded"
			m.Append([]controller.LogEntry{{Level: "info", Message: "short event"}, {Level: "warn", Message: message}}...)
			wrapped := ansi.Strip(strings.Join(m.documentAtWidth(width).lines, "\n"))
			if !strings.Contains(strings.Join(strings.Fields(wrapped), ""), "contextdeadlineexceeded") || strings.Contains(wrapped, "────") {
				t.Fatalf("default wrapping clipped the error or added separator rows:\n%s", wrapped)
			}
			if width == 76 && !strings.Contains(wrapped, "INFO   short event") {
				t.Fatal("short event did not share its timestamp row")
			}
			m.Key(tea.KeyPressMsg{Code: 'v', Text: "v"}, ViewOptions{})
			lines := m.documentAtWidth(width).lines
			if len(lines) != 2 || strings.Contains(strings.Join(lines, ""), "exceeded") || strings.Contains(lines[1], "\n") {
				t.Fatalf("v did not display one cropped row per event: %q", lines)
			}
			m.Key(tea.KeyPressMsg{Code: 'v', Text: "v"}, ViewOptions{})
			if got := ansi.Strip(strings.Join(m.documentAtWidth(width).lines, "\n")); got != wrapped {
				t.Fatalf("restoring wrapping changed the events:\n%s", got)
			}
		})
	}
}

func TestLogsCompactWrappingUsesAvailableWidthAfterMetadata(t *testing.T) {
	m := New(i18n.Localizer{})
	entry := controller.LogEntry{Level: "warning", Message: "event-001 中文 🚀 alarm " + strings.Repeat("host.example.invalid ", 4)}
	lines := m.renderEntry(entry, 36)
	if len(lines) > 6 || !strings.Contains(ansi.Strip(lines[0]), "WARN   event-001") {
		t.Fatalf("narrow metadata separated from its message or consumed the entire gutter: %q", lines)
	}
	for i, line := range lines {
		if ansi.StringWidth(line) > 36 || i > 0 && !strings.HasPrefix(ansi.Strip(line), "  ") {
			t.Fatalf("invalid narrow continuation at %d: %q", i, line)
		}
	}
	compact := func(text string) string { return strings.Join(strings.Fields(text), "") }
	if got := compact(ansi.Strip(strings.Join(lines, ""))); got != "--:--:--WARN"+compact(entry.Message) {
		t.Fatalf("narrow wrap dropped or reordered log text: %q", got)
	}
}
