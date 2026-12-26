package tui

import (
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/prefs"
)

func TestPageShortcutsNeverFallThroughToServiceControl(t *testing.T) {
	for _, page := range prefs.StartPages() {
		for _, shortcut := range []string{"s", "x", "r"} {
			t.Run(page+"/"+shortcut, func(t *testing.T) {
				snapshot := settingsTestSnapshot()
				snapshot.Service.Active, snapshot.Service.State, snapshot.Service.PID = true, "active", 123
				snapshot.Profiles, snapshot.ProfileDetails = []string{"work"}, profileFixtures("work")
				snapshot.Applied, snapshot.GuideDismissed = "work", true
				m := ready(&fakeBackend{snapshot: snapshot})
				t.Cleanup(m.cancel)
				m.navigate(page)
				m.layout()
				if strings.HasPrefix(m.focus, "nav.") || m.profilesUI.Editing {
					t.Fatal("expected page content focus")
				}
				m, _ = update(m, key(shortcut))
				if op := m.notification.operation.Key; strings.HasPrefix(op, "service.") {
					t.Fatalf("unqualified %q on %s invoked %s", shortcut, page, op)
				}
			})
		}
	}
}
