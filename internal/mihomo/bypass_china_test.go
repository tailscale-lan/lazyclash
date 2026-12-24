package mihomo

import (
	"slices"
	"testing"

	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestBypassChinaPlacesDirectRules(t *testing.T) {
	const node = "proxies: [{name: node, type: socks5, server: 192.0.2.1, port: 1}]\n"
	site, ip, resolved := bypassChinaSite, bypassChinaIP, bypassChinaResolved
	for _, tc := range []struct {
		name, base string
		prepend    []string
		off        bool
		want       []string
	}{
		{"custom rules stay first", node + "rules: ['DOMAIN,a.invalid,node', 'MATCH,node', 'DOMAIN,b.invalid,node']", []string{"DOMAIN,c.cn,node"}, false,
			[]string{"DOMAIN,c.cn,node", site, ip, "DOMAIN,a.invalid,node", resolved, "MATCH,node", "DOMAIN,b.invalid,node"}},
		{"custom catch-all", node + "rules: ['MATCH,DIRECT']", []string{"MATCH,node"}, false, []string{"MATCH,node", site, ip, resolved, "MATCH,DIRECT"}},
		{"pass is not a catch-all", node + "rules: ['MATCH,PASS', 'MATCH,node']", nil, false, []string{site, ip, "MATCH,PASS", resolved, "MATCH,node"}},
		{"no rules", node, nil, false, []string{site, ip}},
		{"provider only", "proxy-providers: {p: {type: http, url: 'https://example.invalid/p'}}\nrules: ['MATCH,DIRECT']", nil, false, []string{site, ip, resolved, "MATCH,DIRECT"}},
		{"already direct", "rules: ['MATCH,DIRECT']", nil, false, []string{"MATCH,DIRECT"}},
		{"off", node + "rules: ['MATCH,node']", nil, true, []string{"MATCH,node"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := buildOptions(tc.base)
			opts.General = DefaultGeneralSettings()
			if tc.off {
				opts.General.BypassChina = "off"
			}
			opts.Edits.Rules.Prepend = tc.prepend
			rules, err := configRules(builtConfig(t, opts))
			testutil.NoError(t, err)
			if !slices.Equal(rules, tc.want) {
				t.Fatalf("rules = %v, want %v", rules, tc.want)
			}
		})
	}
}

func TestRainBuildsFollowTheirUpstreamRelease(t *testing.T) {
	ordered := []string{"v1.19.34-rain.5", "v1.19.35-rc.1", "v1.19.35", "v1.19.35-rain.2", "v1.19.35-rain.10", "v1.19.36"}
	for i := range len(ordered) - 1 {
		if CompareVersions(ordered[i], ordered[i+1], ChannelStable) != UpdateAvailable || CompareVersions(ordered[i+1], ordered[i], ChannelStable) != UpdateAhead {
			t.Errorf("%s should precede %s", ordered[i], ordered[i+1])
		}
	}
}
