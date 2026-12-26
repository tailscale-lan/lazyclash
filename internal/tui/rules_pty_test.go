package tui

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/service"
)

// TestRulesPTYFixture runs the real TUI against an opt-in, in-memory backend.
// It does not read managed storage, contact a core or change system services.
func TestRulesPTYFixture(t *testing.T) {
	report := ptyReportPath(t, "RULES")
	count := 60
	if value := os.Getenv("LAZYCLASH_RULES_PTY_COUNT"); value != "" {
		var err error
		count, err = strconv.Atoi(value)
		if err != nil || count < 20 {
			t.Fatal("LAZYCLASH_RULES_PTY_COUNT must be an integer of at least 20")
		}
	}
	b := newRulesPTYBackend(count)
	b.queryReport = report + ".queries"
	language := ptyLanguage("RULES")
	testutil.NoError(t, Run(context.Background(), b, b, language))
	writePTYReport(t, report, map[string]int64{
		"queries": b.queries.Load(), "service_changes": b.controls.Load(),
		"modes": b.modes.Load(), "selections": b.selections.Load(),
		"rules": int64(len(b.entries)),
	})
}

type rulesPTYBackend struct {
	*fakeBackend
	entries                              []controller.Rule
	queryReport                          string
	queries, controls, modes, selections atomic.Int64
}

func newRulesPTYBackend(count int) *rulesPTYBackend {
	var entries []controller.Rule
	add := func(kind, payload, proxy string, size int) {
		entries = append(entries, controller.Rule{Index: len(entries), Type: kind, Payload: payload, Proxy: proxy, Size: size})
	}
	add("RuleSet", "private_ip", "全球直连", 578)
	add("RuleSet", "private_domain", "全球直连", 152)
	add("DomainSuffix", "jumpdesktop.com", "Jump Desktop", -1)
	add("DomainSuffix", "qichiyu.com", "默认代理", -1)
	for _, item := range [][2]string{
		{"proxylite", "默认代理"}, {"apple_domain", "Apple"}, {"github_domain", "GitHub"},
		{"youtube_domain", "YouTube"}, {"google_domain", "Google"}, {"ai", "ChatGPT"},
		{"onedrive_domain", "OneDrive"}, {"microsoft_domain", "Microsoft"},
		{"tiktok_domain", "TikTok"}, {"speedtest_domain", "Speedtest"}, {"telegram_domain", "Telegram"},
	} {
		add("RuleSet", item[0], item[1], 2048)
	}
	add("DomainSuffix", "中文规则.example.invalid", "中文策略组", -1)
	add("Domain", "CaseSensitive.example.invalid", "PROXY", -1)
	add("Domain", "casesensitive.example.invalid", "PROXY", -1)
	add("DomainSuffix", strings.Repeat("long-中文/", 18)+"example.invalid", "Long target 中文策略组", -1)
	entries[len(entries)-1].Extra = &controller.RuleExtra{Disabled: true, HitCount: 4, MissCount: 9}
	padding := count - len(entries) - 1
	for i := 0; i < padding; i++ {
		add("DomainSuffix", fmt.Sprintf("rule-%02d.example.invalid", i), "默认代理", -1)
	}
	add("Match", "", "DIRECT", -1)
	proxies := map[string]controller.Proxy{"DIRECT": {Name: "DIRECT", Type: "Direct"}}
	for name, node := range map[string]string{
		"GitHub":       "GH-PTY",
		"jump desktop": "JD-PTY", // A differently cased rule target must stay plain text.
		"默认代理":         "Rule-PTY",
	} {
		proxies[name] = controller.Proxy{Name: name, Type: "Selector", Now: node, All: []string{"DIRECT", node}}
		proxies[node] = controller.Proxy{Name: node, Type: "Shadowsocks"}
	}
	return &rulesPTYBackend{
		fakeBackend: &fakeBackend{snapshot: app.Snapshot{
			Installed: true, ConfigReady: true, HasRun: true, Version: "v1.19.33", RunningVersion: "v1.19.33",
			Applied: "rules-pty", AppliedName: "Rules preview", Generation: "rules-pty-generation",
			Service:      service.Status{Active: true, State: "active", PID: 4242},
			Mode:         app.ModeStatus{Desired: "rule", Actual: "rule", Running: true},
			Groups:       controller.ProxyGroups(proxies),
			Proxies:      proxies,
			Capabilities: app.Capabilities{Scope: "user", Runtime: app.Capability{Supported: true}},
		}},
		entries: entries,
	}
}

func (b *rulesPTYBackend) Rules(ctx context.Context) (app.RuleSnapshot, error) {
	query := b.queries.Add(1)
	if b.queryReport != "" {
		if err := os.WriteFile(b.queryReport, []byte(strconv.FormatInt(query, 10)), 0600); err != nil {
			return app.RuleSnapshot{}, err
		}
	}
	return app.RuleSnapshot{State: "ready", Rules: append([]controller.Rule(nil), b.entries...), ObservedAt: time.Now()}, ctx.Err()
}

func (b *rulesPTYBackend) Runtime(ctx context.Context) (app.RuntimeSnapshot, error) {
	return app.RuntimeSnapshot{State: "ready", Service: b.snapshot.Service, RunningVersion: b.snapshot.RunningVersion}, ctx.Err()
}

func (b *rulesPTYBackend) Control(ctx context.Context, _ string) error {
	b.controls.Add(1)
	return ctx.Err()
}

func (b *rulesPTYBackend) SetMode(ctx context.Context, _ string) error {
	b.modes.Add(1)
	return ctx.Err()
}

func (b *rulesPTYBackend) SelectObserved(ctx context.Context, _ app.ProxySelection) error {
	b.selections.Add(1)
	return ctx.Err()
}

func (b *rulesPTYBackend) StreamRuntime(ctx context.Context, emit func(app.RuntimeEvent)) error {
	return streamRuntimeFixture(ctx, b, emit)
}
