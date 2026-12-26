package overrides

import (
	"errors"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo/sharelink"
	"github.com/nelvko/lazyclash/internal/profile"
)

const pasteLimit = profile.MaxDocumentSize

func parseIncrementalLinks(raw string) ([]map[string]any, error) {
	if len(raw) > pasteLimit {
		return nil, diag.New("customization.editor.paste_limit", "Paste up to 8 MiB at a time.")
	}
	nodes, err := sharelink.Parse(raw)
	if err == nil {
		return nodes, nil
	}
	var failure *sharelink.LineError
	if errors.As(err, &failure) {
		switch failure.Kind {
		case "empty":
			return nil, diag.New("customization.editor.links_empty", "Paste at least one node URI.")
		case "scheme":
			return nil, diag.New("customization.editor.link_scheme", "Unsupported node link protocol on line %d. Select the YAML tab to paste the configuration directly.", failure.Line)
		case "option":
			return nil, diag.New("customization.editor.link_option", "Unsupported node link option on line %d. Select the YAML tab to preserve those settings.", failure.Line)
		default:
			if failure.Line > 0 {
				return nil, diag.New("customization.editor.link_error", "Invalid or incomplete node link on line %d.", failure.Line)
			}
		}
	}
	// The converter should only return LineError; never show raw import errors.
	return nil, diag.New("customization.editor.link_invalid", "Unable to parse the node links.")
}
