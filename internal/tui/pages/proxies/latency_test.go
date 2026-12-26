package proxies

import (
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
)

func TestDelayTimeoutChangeRebuildsTargetsWithoutMovingFocus(t *testing.T) {
	model := New()
	frame := Frame{Model: &model, Page: "proxies", Focus: "node.0.0", Scroll: 2, SnapshotReady: true}
	frame.Snapshot.Installed, frame.Snapshot.Service.Active = true, true
	frame.Snapshot.Proxies = map[string]controller.Proxy{"HK": {Name: "HK", Type: "Socks5"}}
	frame.Snapshot.Groups = []controller.Group{{Name: "MAIN", All: []string{"HK"}}}
	frame.SyncDelayDirectory()
	old, ok := frame.DelayTarget("MAIN", "HK")
	if !ok || old.Key().Timeout != 5*time.Second {
		t.Fatalf("invalid initial target: %+v", old)
	}
	frame.Latency.Samples = map[app.ProxyDelayKey]Measurement{old.Key(): {Result: controller.ProxyDelay{State: "timeout"}}}
	frame.Snapshot.ClientSettings.SubscriptionTimeoutSeconds = 2
	frame.SyncDelayDirectory()
	if frame.Delay("MAIN", "HK").Result.State != "timeout" {
		t.Fatal("subscription preferences invalidated a manual delay measurement")
	}
	frame.Snapshot.ClientSettings.ManualDelayTimeoutSeconds = 12
	if _, ok := frame.DelayTarget("MAIN", "HK"); ok {
		t.Fatal("accepted a request prepared with the old timeout")
	}
	frame.SyncDelayDirectory()
	next, ok := frame.DelayTarget("MAIN", "HK")
	if !ok || next.Key().Timeout != 12*time.Second || next.Key().URL != old.Key().URL {
		t.Fatalf("did not apply the new probe timeout: %+v", next)
	}
	if len(frame.Latency.Samples) != 0 || frame.Focus != "node.0.0" || frame.Scroll != 2 {
		t.Fatal("changed timeout retained obsolete results or moved browsing position")
	}
}
