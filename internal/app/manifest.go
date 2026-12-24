package app

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/proxy"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/store"
)

type manifest struct {
	Backend            string                 `json:"backend"`
	TUN                bool                   `json:"tun"`
	LifecycleSHA       string                 `json:"lifecycle_sha256,omitempty"`
	Build              *buildRecord           `json:"build,omitempty"`
	EditNotices        int                    `json:"edit_notices,omitempty"`
	ID                 string                 `json:"id"`
	Service            string                 `json:"service"`
	Version            string                 `json:"version"`
	Controller         string                 `json:"controller"`
	PausedController   *savedController       `json:"paused_controller,omitempty"` // Settings to restore when the network listeners are enabled again.
	Secret             string                 `json:"secret"`
	Port               int                    `json:"mixed_port"`
	Applied            string                 `json:"applied"`
	Mode               string                 `json:"mode"`
	SecretRevision     string                 `json:"secret_revision,omitempty"`
	Listeners          mihomo.ListenerOptions `json:"listeners"`
	accessRules        mihomo.AccessRules     // Instance policy read from the verified config.
	proxyUsers         []string               // Read from the verified config; never duplicate passwords in the manifest.
	CoreSettings       mihomo.GeneralSettings `json:"core_settings"`
	DNSOverride        mihomo.DNSOverride     `json:"dns_override,omitzero"`
	Bypass             string                 `json:"bypass,omitempty"` // Shared bypass entries built into the deployed rules.
	GeoScheduleAtStart *runningGeoSchedule    `json:"geo_schedule_at_start,omitempty"`
	GeoSources         map[string]string      `json:"geo_sources,omitempty"`
	SHA                string                 `json:"config_sha256"`
	BinarySHA          string                 `json:"binary_sha256"`
}

func (m manifest) selectedProfile() string {
	if m.Applied == "default" {
		return ""
	}
	return m.Applied
}

var generationName = regexp.MustCompile(`^generations/g-[a-f0-9]{24}$`)

const generationRecipeSourceFile = "recipe-source.yaml"

func (p *pinnedProfileRecipe) validSource() bool {
	return p != nil && p.Core == "mihomo" && len(p.Source) > 0 && len(p.Source) <= profile.MaxDocumentSize &&
		digest([]byte(p.Source)) == p.Revision
}

// A built-in generation has no subscription source. Named generations may
// only be rebuilt from the source pinned by that generation's own manifest.
func (m manifest) expectsRecipeSource() (bool, error) {
	if m.Applied != "" && m.Applied != "default" && !profile.ValidID(m.Applied) {
		return false, missingPinnedRecipe()
	}
	if m.Build == nil {
		// Existing emergency controls can still use the verified deployed
		// configuration. A missing recipe never falls back to saved inputs.
		return false, nil
	}
	if m.Applied == "default" || m.Applied == "" {
		if m.Build.Profile == "default" && m.Build.Recipe == nil {
			return false, nil
		}
		return false, missingPinnedRecipe()
	}
	if m.Build.Profile != m.Applied || m.Build.Recipe == nil || m.Build.Recipe.Core != "mihomo" {
		return false, missingPinnedRecipe()
	}
	return true, nil
}

// readGenerationRecipeSource checks the contents without ever replacing the
// manifest pin with the newest source in the subscription directory.
func readGenerationRecipeSource(dir string, m *manifest, rootOwned bool) error {
	required, err := m.expectsRecipeSource()
	if err != nil {
		return err
	}
	path := filepath.Join(dir, generationRecipeSourceFile)
	if !required {
		if m.Build == nil && profile.ValidID(m.Applied) {
			return nil // The missing manifest recipe leaves any old pin unclaimed.
		}
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return missingPinnedRecipe()
	}
	if rootOwned {
		if err := trustedRootFile(path); err != nil {
			return err
		}
	}
	raw, err := store.Read(path)
	if err != nil {
		return missingPinnedRecipe()
	}
	m.Build.Recipe.Source = string(raw)
	if !m.Build.Recipe.validSource() {
		return missingPinnedRecipe()
	}
	return nil
}

// deployedConfig pairs the bytes validated against the manifest with their
// immutable generation. Keep it local to a locked operation, out of snapshots
// and journals. After a generation switch, load the new pair.
type deployedConfig struct {
	target, manifestSHA string
	raw                 []byte
}

func (a *App) load() (manifest, string, error) {
	m, deployed, err := a.loadCurrent()
	return m, deployed.target, err
}

func (a *App) loadCurrent() (manifest, deployedConfig, error) {
	dir := filepath.Join(a.Home, "installation")
	if _, err := os.Lstat(dir); err != nil {
		return manifest{}, deployedConfig{}, err
	}

	target, err := os.Readlink(filepath.Join(dir, "current"))
	if err != nil {
		return manifest{}, deployedConfig{}, diag.New("diagnostic.installation.noGeneration", "installation has no valid current generation; refusing to modify")
	}
	return a.loadGeneration(target)
}

// During a GEO switch current deliberately cannot be used as a directory.
// Recovery may load only the guarded old generation named by its journal.
func (a *App) loadGeneration(target string) (manifest, deployedConfig, error) {
	dir := filepath.Join(a.Home, "installation")
	for _, p := range []string{dir, filepath.Join(dir, "generations"), filepath.Join(dir, "runtime")} {
		if err := existingDir(p); err != nil {
			return manifest{}, deployedConfig{}, diag.New("diagnostic.installation.incomplete", "installation is incomplete or unsafe: %v", err)
		}
	}
	if !generationName.MatchString(target) {
		return manifest{}, deployedConfig{}, diag.New("diagnostic.installation.generationTarget", "invalid current generation target")
	}
	if err := existingDir(filepath.Join(dir, target)); err != nil {
		return manifest{}, deployedConfig{}, diag.New("diagnostic.installation.generationUnsafe", "installation generation is incomplete or unsafe: %v", err)
	}
	if a.systemService() != nil {
		if err := trustedRootAncestors(filepath.Join(dir, target)); err != nil {
			return manifest{}, deployedConfig{}, err
		}
		for _, path := range []string{filepath.Join(dir, "mihomo"), filepath.Join(dir, target, "config.yaml"), filepath.Join(dir, target, "manifest.json")} {
			if err := trustedRootFile(path); err != nil {
				return manifest{}, deployedConfig{}, err
			}
		}
	}
	raw, err := store.Read(filepath.Join(dir, target, "manifest.json"))
	if err != nil {
		return manifest{}, deployedConfig{}, diag.New("diagnostic.installation.manifestUnavailable", "installation manifest is unavailable: %v", err)
	}
	var m manifest
	if json.Unmarshal(raw, &m) != nil || m.ID == "" || m.Secret == "" || m.Service != a.Name {
		return m, deployedConfig{}, diag.New("diagnostic.installation.manifestInvalid", "invalid installation manifest or service name mismatch")
	}
	record, err := service.ReadInstance(dir)
	if err != nil {
		return m, deployedConfig{}, err
	}
	if record.ID != m.ID || record.Backend != m.Backend || (a.Service != nil && record.Backend != a.backendName()) {
		return m, deployedConfig{}, errors.New("installation identity or core manager differs from the active generation")
	}
	if m.Mode != "" && !mihomo.ValidMode(m.Mode) {
		return m, deployedConfig{}, diag.New("diagnostic.installation.persistedMode", "invalid persisted proxy mode")
	}
	cfg, err := a.readGenerationConfig(target, m.SHA)
	if err != nil {
		return m, deployedConfig{}, err
	}
	if err := readGenerationRecipeSource(filepath.Join(dir, target), &m, a.systemService() != nil); err != nil {
		return m, deployedConfig{}, err
	}
	applied, err := mihomo.ReadAppliedConfig(cfg, m.Mode, m.CoreSettings)
	if err != nil {
		return m, deployedConfig{}, err
	}
	m.proxyUsers, m.accessRules = applied.ProxyUsers, applied.AccessRules
	m.Mode, m.CoreSettings = applied.Mode, applied.General
	if m.CoreSettings.BypassChina == "on" && m.Bypass == "" {
		m.Bypass = proxy.ChinaBypass
	}
	m.CoreSettings.BypassChina = ""
	m.DNSOverride, err = m.DNSOverride.Normalize()
	if err != nil {
		return m, deployedConfig{}, err
	}
	bin, _, _ := a.paths()
	info, err := os.Lstat(bin)
	if err != nil {
		return m, deployedConfig{}, diag.New("diagnostic.installation.binaryUnavailable", "installation binary is unavailable: %v", err)
	}
	if !info.Mode().IsRegular() {
		return m, deployedConfig{}, diag.New("diagnostic.installation.binaryRegular", "installed binary is not a regular file")
	}
	hash, err := fileDigest(bin)
	if err != nil {
		return m, deployedConfig{}, err
	}
	if hash != m.BinarySHA {
		return m, deployedConfig{}, diag.New("diagnostic.installation.binaryModified", "installed binary was modified; refusing to operate")
	}
	m.Listeners.CoreOS = installedCoreOS(bin)
	if err := a.verifyLifecycle(m); err != nil {
		return m, deployedConfig{}, err
	}
	// Validate stored connection settings without exposing credentials.
	if err := m.Listeners.Validate(m.Controller, m.Secret, m.Port); err != nil {
		return m, deployedConfig{}, diag.New("diagnostic.installation.controllerSettings", "invalid managed controller settings")
	}
	if err := a.validateTUN(m, applied.TUN); err != nil {
		return m, deployedConfig{}, err
	}
	return m, deployedConfig{target: target, manifestSHA: digest(raw), raw: cfg}, nil
}

func (a *App) readGenerationConfig(target, sha string) ([]byte, error) {
	cfg, err := store.Read(filepath.Join(a.Home, "installation", target, "config.yaml"))
	if err != nil {
		return nil, diag.New("diagnostic.installation.configUnavailable", "installation configuration is unavailable: %v", err)
	}
	if digest(cfg) != sha {
		return nil, diag.New("diagnostic.installation.configModified", "active configuration was modified; refusing to replace user changes")
	}
	return cfg, nil
}
