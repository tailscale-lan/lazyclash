package app

import (
	"bytes"
	"strings"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/profile"
)

// A form edit regenerates only the changed category. A YAML edit owns its
// submitted bytes; keeping the typed view beside it does not make formatting
// or comments part of the deployed recipe identity.
func mergeCustomizationDocuments(current profile.Customization, draft ProfileCustomization) (profile.Customization, uint8, error) {
	result := current
	touched := draft.documentEdits
	if draft.YAMLKind != "" && draft.YAMLKind != "rules" && draft.YAMLKind != "proxies" && draft.YAMLKind != "groups" {
		return current, touched, diag.New("diagnostic.edits.encoding", "invalid configuration edits: expected one YAML mapping with known fields and unique keys")
	}
	if draft.YAMLKind == "rules" {
		touched |= 1
	}
	rules, err := mergeEditDocument(current.Rules, draft.Documents.Rules, draft.Edits.Rules,
		draft.YAMLKind == "rules", draft.YAMLText, draft.documentEdits&1 != 0,
		mihomo.DecodeRuleEditorYAML, ruleEditDocument)
	if err != nil {
		return current, touched, err
	}
	result.Rules = rules
	for _, category := range []struct {
		name        string
		bit         uint8
		old, staged string
		edits       []mihomo.OutboundEdit
		dst         *string
	}{
		{"proxies", 2, current.Proxies, draft.Documents.Proxies, draft.Edits.Proxies, &result.Proxies},
		{"groups", 4, current.Groups, draft.Documents.Groups, draft.Edits.Groups, &result.Groups},
	} {
		direct := draft.YAMLKind == category.name
		raw, err := mergeEditDocument(category.old, category.staged, category.edits, direct,
			draft.YAMLText, draft.documentEdits&category.bit != 0, mihomo.DecodeOutboundEditorYAML, outboundEditDocument)
		if err != nil {
			return current, touched, err
		}
		if direct {
			touched |= category.bit
		}
		*category.dst = raw
	}
	return result, touched, nil
}

func mergeEditDocument[T any](current, staged string, edits T, direct bool, text string, stagedPresent bool,
	decode func([]byte) (T, error), encode func(T) ([]byte, error)) (string, error) {
	if direct {
		if _, err := decode([]byte(text)); err != nil {
			return "", err
		}
		if strings.TrimSpace(text) == "" {
			return "", nil
		}
		return text, nil
	}
	want, err := encode(edits)
	if err != nil {
		return "", err
	}
	matches := func(raw string) bool {
		if bytes.Equal([]byte(raw), want) {
			return true
		}
		normalized, err := decode([]byte(raw))
		if err != nil {
			return false
		}
		got, err := encode(normalized)
		return err == nil && bytes.Equal(got, want)
	}
	if staged != current && (stagedPresent || staged != "") && matches(staged) {
		return staged, nil
	}
	if matches(current) {
		return current, nil
	}
	return string(want), nil
}

func ruleEditDocument(edits mihomo.RuleEdits) ([]byte, error) {
	if edits.Count() == 0 {
		return nil, nil
	}
	return mihomo.EncodeRuleEditorYAML(edits)
}

func outboundEditDocument(edits []mihomo.OutboundEdit) ([]byte, error) {
	if len(edits) == 0 {
		return nil, nil
	}
	return mihomo.EncodeOutboundEditorYAML(edits)
}
