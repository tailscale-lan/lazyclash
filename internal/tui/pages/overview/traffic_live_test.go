package overview

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/internal/traffic"
)

func TestOverviewWaitsForDataFromCurrentProcess(t *testing.T) {
	now := trafficChartTestNow()
	status := service.Status{Active: true, State: "active", PID: 12, StartTimestampMonotonic: 25}
	o := View{Locale: i18n.New(i18n.Chinese), Snapshot: app.Snapshot{Installed: true, Service: status},
		Runtime: liveRuntime(), RuntimeReceived: true, TrafficNow: now, Height: 32}
	o.Runtime.Service = status
	o.TrafficHistory = []traffic.Point{{At: now, Up: 2048, Down: 4096, Valid: true}}
	if down, up, ok := o.TrafficRates(); !ok || down != "4.0 KiB/s" || up != "2.0 KiB/s" {
		t.Fatalf("rates = (%s,%s,%v)", down, up, ok)
	}
	for _, tc := range []struct {
		name   string
		change func(*View)
	}{
		{"stopped", func(v *View) { v.Runtime.State = "stopped" }},
		{"uninstalled", func(v *View) { v.Runtime.State = "uninstalled" }},
		{"new pid", func(v *View) { v.Snapshot.Service.PID++ }},
		{"reused pid", func(v *View) { v.Snapshot.Service.StartTimestampMonotonic++ }},
		{"restarted", func(v *View) { v.Snapshot.Service.Restarts++ }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := o
			tc.change(&v)
			if _, _, ok := v.TrafficRates(); ok {
				t.Fatal("compact rates came from the previous process")
			}
			for _, history := range [][]traffic.Point{nil, o.TrafficHistory} {
				v.TrafficHistory = history
				plain := ansi.Strip(strings.Join(overviewTrafficCard(v, 76).Lines, "\n"))
				for _, stale := range []string{v.Locale.T("dashboard.traffic.startHint"), v.Locale.T("runtime.status.stopped"), "2.0 KiB/s", "4.0 KiB/s", "16.0 MiB"} {
					if strings.Contains(plain, stale) {
						t.Fatalf("old data %q in %s", stale, plain)
					}
				}
				if !strings.Contains(plain, v.Locale.T("dashboard.overview.trafficWaiting")) {
					t.Fatalf("missing waiting status: %s", plain)
				}
			}
		})
	}
	o.TrafficNow = now.Add(traffic.MaxGap + time.Second)
	if _, _, ok := o.TrafficRates(); ok {
		t.Fatal("expired sample shown as current")
	}
}
