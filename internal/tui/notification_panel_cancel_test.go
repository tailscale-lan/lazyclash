package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/i18n"
)

func TestCompactNotificationCancelsTaskWithoutQuitting(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, size := range [][2]int{{60, 10}, {20, 7}} {
			for _, mouse := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%dx%d/mouse=%v", language, size[0], size[1], mouse), func(t *testing.T) {
					m := noticeModel()
					m.locale = i18n.New(language)
					m.width, m.height = size[0], size[1]
					cmd := m.begin(strings.Repeat("Waiting for the remote profile source. ", 4), "Saved", func(ctx context.Context) error {
						return ctx.Err()
					}, notificationOperation{Key: "profile.refresh:work", Context: "Work profile"})
					defer m.cancel()
					task := actionCmd(t, cmd)
					m.syncNotification()
					m.notification.Items[0].ShowAfter = time.Time{}
					m.layout()
					id := m.notification.Items[0].ID
					cancelID := fmt.Sprintf("notification.cancel.%d", id)
					if mouse {
						m, _ = clickTarget(t, m, cancelID)
					} else {
						for range len(m.focusTargets()) + 1 {
							if m.focus == cancelID {
								break
							}
							m, _ = update(m, special(tea.KeyTab))
						}
						if m.focus != cancelID {
							t.Fatal("Cancel is not reachable with Tab")
						}
						findTarget(t, m, cancelID)
						if m.opCtx.Err() != nil {
							t.Fatal("focusing Cancel already canceled the task")
						}
						m, _ = update(m, special(tea.KeyEnter))
					}
					if !errors.Is(m.opCtx.Err(), context.Canceled) || m.quitting {
						t.Fatalf("Cancel must cancel the task without quitting: err=%v quitting=%v", m.opCtx.Err(), m.quitting)
					}
					m, _ = update(m, task())
					if m.busy || m.quitting || m.notification.Panel.Open {
						t.Fatal("canceling from the card left a task or a modal active")
					}
					assertScreen(t, m, size[0], size[1])
					m, _ = update(m, special(tea.KeyEscape))
					if m.notification.Panel.Open || m.quitting {
						t.Fatal("Escape after canceling a task opened a modal or quit")
					}
				})
			}
		}
	}
}
