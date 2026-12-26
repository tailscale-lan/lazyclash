package mihomo

import "gopkg.in/yaml.v3"

// ConfigTCPListenerPolicyChanged compares the policy captured by a TCP listener at
// creation. PUT /configs updates Mihomo's globals but reuses same-address
// listeners, whose future accepted sockets would still use the old policy.
func ConfigTCPListenerPolicyChanged(previous, next []byte) (bool, error) {
	type policy struct {
		FastOpen bool `yaml:"inbound-tfo"`
		Disabled bool `yaml:"disable-keep-alive"`
		Idle     int  `yaml:"keep-alive-idle"`
		Interval int  `yaml:"keep-alive-interval"`
	}
	var old, current policy
	if yaml.Unmarshal(previous, &old) != nil || yaml.Unmarshal(next, &current) != nil {
		return false, invalidGeneralSetting()
	}
	if old.FastOpen != current.FastOpen {
		return true, nil
	}
	if old.Disabled || current.Disabled {
		return old.Disabled != current.Disabled, nil
	}
	seconds := func(value int) int {
		// Go's net.KeepAliveConfig uses 15 seconds for zero and leaves
		// the kernel socket option untouched for any negative duration.
		if value == 0 {
			return 15
		}
		return max(-1, value)
	}
	return seconds(old.Idle) != seconds(current.Idle) || seconds(old.Interval) != seconds(current.Interval), nil
}
