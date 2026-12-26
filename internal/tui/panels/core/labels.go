package core

import (
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/termtext"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func byteSize(locale i18n.Localizer, n int64) string {
	if n < 0 {
		return locale.T("wizard.unknown")
	}
	return termtext.BytesUpToGiB(n)
}

func operationLabel(locale i18n.Localizer, operation string) string {
	switch operation {
	case "install", "update", "reinstall":
		return locale.T("wizard.operation." + operation)
	case "use existing":
		return locale.T("wizard.operation.use_existing")
	default:
		return operation
	}
}

// StageLabel formats the original progress ID for both active and failed jobs.
func StageLabel(locale i18n.Localizer, stage string) string {
	switch stage {
	case "query", "download", "extract", "verify", "deploy", "geodata", "restart", "rollback", "done":
		return locale.T("wizard.stage." + stage)
	default:
		return layout.Clean(stage)
	}
}
