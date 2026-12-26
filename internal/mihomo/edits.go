package mihomo

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"

	"github.com/nelvko/lazyclash/internal/diag"
)

// ConfigEdits describes the edits saved separately from Mihomo YAML overrides.
// Names and rule occurrences are resolved against the post-override configuration.
type ConfigEdits struct {
	Rules   RuleEdits
	Proxies []OutboundEdit
	Groups  []OutboundEdit
}

type RuleEdits struct {
	Prepend []string
	Append  []string
	Remove  []string // Suppress all source rows with the exact text.
}

type OutboundAction string

const (
	OutboundAdd    OutboundAction = "add"
	OutboundRemove OutboundAction = "remove" // Suppress the source row.
)

type OutboundEdit struct {
	Name    string         `yaml:"name"`
	Action  OutboundAction `yaml:"action"`
	Prepend bool           `yaml:"prepend,omitempty"`
	Fields  map[string]any `yaml:"fields,omitempty"`
}

type EditSource string

const (
	EditSourceBase          EditSource = "base"
	EditSourceOverlay       EditSource = "profile-override"
	EditSourceGlobalOverlay EditSource = "global-override"
	EditSourceCustom        EditSource = "custom"
	EditSourceSettings      EditSource = "settings"
	EditSourceTUN           EditSource = "tun"
	EditSourceTUNDefault    EditSource = "tun-default"
)

type RulePosition string

const (
	RulePrepend RulePosition = "prepend"
	RuleAppend  RulePosition = "append"
)

type RuleRow struct {
	Text     string
	Source   EditSource
	Position RulePosition
	Index    int  // Zero-based within Position for custom rules.
	Removed  bool // Only set on editor rows for suppressed source rules.
}

type OutboundRow struct {
	Name    string
	Fields  map[string]any
	Source  EditSource
	Prepend bool // Only set on custom rows placed before the source rows.
	Removed bool // Only set on editor rows for suppressed source outbounds.
}

type EditNotice struct {
	Path    string
	Code    string
	Message string
}

// FieldOwnership identifies the last YAML layer and the policy that wins.
// Input is empty if the layer supplied no value. No configuration data is kept.
type FieldOwnership struct {
	Input, Effective EditSource
}

// ConfigEditView records the effective routes and their editable source anchors.
// Fields may contain private configuration values and are only for inspection on demand.
type ConfigEditView struct {
	Rules            []RuleRow
	RuleEditorRows   []RuleRow // Effective order including suppressed source rows at their anchors.
	Proxies          []OutboundRow
	ProxyEditorRows  []OutboundRow // Effective order with suppressed source anchors retained.
	Groups           []OutboundRow
	GroupEditorRows  []OutboundRow // Effective order with suppressed source anchors retained.
	GroupMemberNames []string
	Notices          []EditNotice
	Managed          []string // Sorted authored override paths superseded by policy.
	Ownership        map[string]FieldOwnership

	outboundReferences map[string][]OutboundReference
}

func (e ConfigEdits) Empty() bool {
	return e.Rules.Count()+len(e.Proxies)+len(e.Groups) == 0
}

func (e RuleEdits) Count() int {
	return len(e.Prepend) + len(e.Append) + len(e.Remove)
}

func EncodeConfigEdits(edits ConfigEdits) ([]byte, error) {
	if edits.Empty() {
		return nil, nil
	}
	wire, err := newConfigEditsWire(edits)
	if err != nil {
		return nil, err
	}
	return encodeEditsYAML(wire)
}

func DecodeConfigEdits(raw []byte) (ConfigEdits, error) {
	if len(raw) == 0 {
		return ConfigEdits{}, nil
	}
	var wire *configEditsWire
	if err := decodeEditsYAML(raw, &wire); err != nil {
		return ConfigEdits{}, err
	}
	if wire == nil {
		return ConfigEdits{}, invalidConfigEditsEncoding()
	}
	return wire.configEdits()
}

func encodeEditsYAML(wire any) ([]byte, error) {
	raw, err := yaml.Marshal(wire)
	if err != nil {
		return nil, invalidConfigEditsEncoding()
	}
	if len(raw) > MaxConfigSize {
		return nil, configEditsSize()
	}
	return raw, nil
}

func decodeEditsYAML(raw []byte, wire any) error {
	if len(raw) > MaxConfigSize {
		return configEditsSize()
	}
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	decoder.KnownFields(true)
	if err := decoder.Decode(wire); err != nil {
		return invalidConfigEditsEncoding()
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return invalidConfigEditsEncoding()
	}
	return nil
}

func invalidConfigEditsEncoding() error {
	return diag.New("diagnostic.edits.encoding", "invalid configuration edits: expected one YAML mapping with known fields and unique keys")
}

func configEditsSize() error {
	return diag.New("diagnostic.edits.size", "saved configuration edits exceed 8 MiB")
}

func (v *ConfigEditView) source(key string) EditSource {
	if v != nil && v.Ownership[key].Input != "" {
		return v.Ownership[key].Input
	}
	return EditSourceBase
}

func (v *ConfigEditView) notice(path, code, message string) {
	if v != nil {
		v.Notices = append(v.Notices, EditNotice{Path: path, Code: code, Message: message})
	}
}

func editPath(field string, index int) string {
	return fmt.Sprintf("%s[%d]", field, index+1)
}

// ValidEditLine checks the single-line text common to rule edits and outbound
// names. Each editor validates its own syntax and references separately.
func ValidEditLine(text string) bool {
	return strings.TrimSpace(text) != "" && !strings.ContainsFunc(text, unicode.IsControl)
}
