package mihomo

// AppliedConfig contains just the fields needed to load a managed generation.
type AppliedConfig struct {
	ProxyUsers  []string `json:"-" yaml:"-"`
	AccessRules AccessRules
	Mode        string
	General     GeneralSettings
	TUN         bool
}

// ReadAppliedConfig uses the saved mode and general settings where specified.
// Parse once, retaining the YAML node for typed decoding of accounts, access
// rules and unset settings, and the normalized mapping for strict mode and TUN.
func ReadAppliedConfig(raw []byte, mode string, general GeneralSettings) (AppliedConfig, error) {
	cfg, doc, err := decodeConfigWithNode(raw)
	if err != nil {
		return AppliedConfig{}, err
	}
	users, rules, err := configProxyAccess(doc.Decode)
	if err != nil {
		return AppliedConfig{}, err
	}
	if mode == "" {
		mode, err = configMode(cfg)
		if err != nil {
			return AppliedConfig{}, err
		}
	}
	general, err = general.resolveApplied(doc.Decode)
	if err != nil {
		return AppliedConfig{}, err
	}
	tun, err := configTUN(cfg)
	if err != nil {
		return AppliedConfig{}, err
	}
	return AppliedConfig{ProxyUsers: users, AccessRules: rules, Mode: mode, General: general, TUN: tun}, nil
}
