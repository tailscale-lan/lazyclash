package mihomo

import "testing"

func TestTCPListenerFastOpenChanges(t *testing.T) {
	for _, tt := range []struct {
		old, next string
		changed   bool
	}{
		{"{}", "inbound-tfo: false", false},
		{"inbound-tfo: true", "{}", true},
		{"disable-keep-alive: true", "disable-keep-alive: true\ninbound-tfo: true", true},
	} {
		changed, err := ConfigTCPListenerPolicyChanged([]byte(tt.old), []byte(tt.next))
		if err != nil || changed != tt.changed {
			t.Errorf("%q to %q: changed=%v, err=%v", tt.old, tt.next, changed, err)
		}
	}
}
