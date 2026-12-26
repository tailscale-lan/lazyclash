package overrides

import (
	"bytes"
	"strings"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/profile"
)

// yaml returns only the saved document, never an unsaved preview or a template.
func (b *Baseline) yaml(kind string) string {
	return overrideDocument(b.Documents, kind)
}

func overrideDocument(docs profile.Customization, kind string) string {
	switch kind {
	case "rules":
		return docs.Rules
	case "proxies":
		return docs.Proxies
	case "groups":
		return docs.Groups
	}
	return ""
}

// yamlValue opens the authored text verbatim. Only an empty document needs
// a generated template, which is not itself a pending edit.
func (s *Session) yamlValue(kind string) (string, error) {
	if stored := overrideDocument(s.Draft.Documents, kind); stored != "" {
		return stored, nil
	}
	var raw []byte
	var err error
	switch kind {
	case "rules":
		raw, err = mihomo.EncodeRuleEditorYAML(s.Draft.Edits.Rules)
	case "groups":
		raw, err = mihomo.EncodeOutboundEditorYAML(s.Draft.Edits.Groups)
	default:
		raw, err = mihomo.EncodeOutboundEditorYAML(s.Draft.Edits.Proxies)
	}
	return string(raw), err
}

// yamlSubmission builds a candidate for either preview or save without
// changing the accepted draft, even if the edited YAML cannot be parsed.
func (s *Session) yamlSubmission(kind, text string, crlf bool) (app.ProfileCustomization, error) {
	draft := s.Draft
	if kind == "rules" {
		rules, err := mihomo.DecodeRuleEditorYAML([]byte(text))
		if err != nil {
			return app.ProfileCustomization{}, err
		}
		draft.Edits.Rules = rules
	} else {
		edits := &draft.Edits.Proxies
		if kind == "groups" {
			edits = &draft.Edits.Groups
		}
		outbounds, err := mihomo.DecodeOutboundEditorYAML([]byte(text))
		if err != nil {
			return app.ProfileCustomization{}, err
		}
		// A comment or formatting change must not reorder an otherwise unchanged
		// aggregate patch or introduce its redundant definition name.
		currentYAML, oldErr := mihomo.EncodeOutboundEditorYAML(*edits)
		nextYAML, err := mihomo.EncodeOutboundEditorYAML(outbounds)
		if err != nil {
			return app.ProfileCustomization{}, err
		}
		if oldErr != nil || !bytes.Equal(currentYAML, nextYAML) {
			*edits = outbounds
		}
	}
	draft.YAMLKind, draft.YAMLText = kind, text
	if crlf {
		draft.YAMLText = strings.ReplaceAll(text, "\n", "\r\n")
	}
	return draft, nil
}

type Count struct {
	Added, Removed int
	Unavailable    bool
}

// Count declarations before applying them to any source. One remove entry can
// match several base rules, or nothing; it still represents one saved operation.
func overrideCounts(docs profile.Customization) [3]Count {
	var counts [3]Count
	rules, err := mihomo.DecodeRuleEditorYAML([]byte(docs.Rules))
	counts[0] = Count{
		Added: len(rules.Prepend) + len(rules.Append), Removed: len(rules.Remove), Unavailable: err != nil,
	}
	for i, raw := range [2]string{docs.Proxies, docs.Groups} {
		count := &counts[i+1]
		edits, err := mihomo.DecodeOutboundEditorYAML([]byte(raw))
		if err != nil {
			count.Unavailable = true
			continue
		}
		for _, edit := range edits {
			switch edit.Action {
			case mihomo.OutboundAdd:
				count.Added++
			case mihomo.OutboundRemove:
				count.Removed++
			}
		}
	}
	return counts
}

func (w *Workspace) HasUnstagedYAML() bool {
	// A discard confirmation covers its editor without resolving the draft.
	return (w.IncrementalPage() || w.ParentIsEditor()) && w.Editor.Mode == YAMLMode && w.Editor.yamlDirty
}

func (e *Editor) YAMLChanged() { e.yamlDirty = e.YAML.Value() != e.yamlOriginal }

func (w *Workspace) SubmitYAML(visual bool) (app.ProfileCustomization, error) {
	draft, err := w.yamlSubmission(w.Page.Name, w.Editor.YAML.Value(), w.Editor.yamlCRLF)
	if err == nil {
		w.Editor.pending = pendingEdit{visual: visual}
	}
	return draft, err
}

func (w *Workspace) formMode() string {
	w.Editor.Mode = FormMode
	w.Editor.resetMode()
	return w.bodyControls(false)[0]
}

func (e *Editor) resetMode() {
	e.Picking, e.scroll, e.BlockedDelete = false, 0, nil
	e.yamlDirty, e.Zoomed = false, false
}

func (w *Workspace) SwitchMode(mode EditMode) (string, error) {
	if mode == FormMode {
		return w.formMode(), nil
	}
	value, err := w.yamlValue(w.Page.Name)
	if err != nil {
		return "", err
	}
	e := &w.Editor
	// The editor shows LF and restores a uniform CRLF convention on submission.
	e.yamlCRLF = strings.Contains(value, "\r\n") && strings.Count(value, "\r\n") == strings.Count(value, "\n")
	if e.yamlCRLF {
		value = strings.ReplaceAll(value, "\r\n", "\n")
	}
	e.YAML.SetValue(value)
	if e.YAML.Value() != value {
		return "", diag.New("customization.editor.yaml_load_error", "Could not open the complete incremental YAML.")
	}
	e.YAML.MoveToBegin()
	e.yamlOriginal = value
	e.Mode = YAMLMode
	e.resetMode()
	return YAMLTextID, nil
}
