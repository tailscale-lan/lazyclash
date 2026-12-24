package mihomo

import (
	"slices"
	"testing"

	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestBypassRuleOrder(t *testing.T) {
	const node = "proxies: [{name: node, type: socks5, server: 192.0.2.1, port: 1}]\n"
	const china = "geoip:cn,geosite:cn"
	site, ip := bypassChinaSite, bypassChinaIP
	for _, tc := range []struct {
		name, base, list string
		prepend, want    []string
	}{
		{"specific before general", node + "rules: ['DOMAIN,ad.cn,REJECT', 'DOMAIN,a.invalid,node', 'MATCH,node', 'DOMAIN,b.invalid,node']",
			china + ",10.0.0.0/8,ip.sb,*.corp.test,.lan.test,2001:db8::1", []string{"DOMAIN,c.cn,node"},
			[]string{"DOMAIN-SUFFIX,ip.sb,DIRECT", "DOMAIN-SUFFIX,corp.test,DIRECT", "DOMAIN-SUFFIX,lan.test,DIRECT", "IP-CIDR,10.0.0.0/8,DIRECT,no-resolve", "IP-CIDR6,2001:db8::1/128,DIRECT,no-resolve",
				"DOMAIN,c.cn,node", "DOMAIN,ad.cn,REJECT", site, "DOMAIN,a.invalid,node", ip, "MATCH,node", "DOMAIN,b.invalid,node"}},
		{"blocking group", node + "proxy-groups: [{name: ads, type: select, proxies: [REJECT, DIRECT]}, {name: home, type: select, proxies: [DIRECT, node]}]\nrules: ['DOMAIN,ad.cn,ads', 'DOMAIN,a.cn,home', 'MATCH,node']", china, nil,
			[]string{"DOMAIN,ad.cn,ads", site, "DOMAIN,a.cn,home", ip, "MATCH,node"}},
		{"provider group may use nodes", node + "proxy-groups: [{name: all, type: select, proxies: [DIRECT], include-all: true}]\nrules: ['DOMAIN,a.cn,all', 'MATCH,node']", china, nil,
			[]string{site, "DOMAIN,a.cn,all", ip, "MATCH,node"}},
		{"custom catch-all", node + "rules: ['MATCH,DIRECT']", china, []string{"MATCH,node"}, []string{"MATCH,node", site, ip, "MATCH,DIRECT"}},
		{"pass is not a catch-all", node + "rules: ['MATCH,PASS', 'MATCH,node']", china, nil, []string{site, "MATCH,PASS", ip, "MATCH,node"}},
		{"no rules", node, china, nil, []string{site, ip}},
		{"only blocking rules", node + "rules: ['DOMAIN,ad.cn,REJECT']", china, nil, []string{"DOMAIN,ad.cn,REJECT", site, ip}},
		{"domains only", node + "rules: ['MATCH,node']", "geosite:cn", nil, []string{site, "MATCH,node"}},
		{"provider only", "proxy-providers: {p: {type: http, url: 'https://example.invalid/p'}}\nrules: ['MATCH,DIRECT']", china, nil, []string{site, ip, "MATCH,DIRECT"}},
		{"already direct", "rules: ['MATCH,DIRECT']", china + ",ip.sb", nil, []string{"MATCH,DIRECT"}},
		{"replaces subscription rules", node + "rules: ['DOMAIN,a.invalid,node', 'GEOSITE,CN,DIRECT', 'GEOIP,CN,DIRECT', 'DOMAIN,b.invalid,node', 'GEOIP,cn,node,no-resolve', 'MATCH,node']", china, nil,
			[]string{site, "DOMAIN,a.invalid,node", ip, "DOMAIN,b.invalid,node", "MATCH,node"}},
		{"keeps an earlier literal rule", node + "rules: ['GEOIP,CN,DIRECT,no-resolve', 'MATCH,node']", "geoip:cn", nil, []string{"GEOIP,CN,DIRECT,no-resolve", ip, "MATCH,node"}},
		{"own rules decide", node + "rules: ['MATCH,node']", china, []string{"GEOSITE,cn,node", "GEOIP,CN,node"}, []string{"GEOSITE,cn,node", "GEOIP,CN,node", "MATCH,node"}},
		{"empty list", node + "rules: ['MATCH,node']", "", nil, []string{"MATCH,node"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := buildOptions(tc.base)
			opts.Bypass, opts.Edits.Rules.Prepend = tc.list, tc.prepend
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
