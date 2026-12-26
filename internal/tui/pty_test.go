package tui

import (
	"cmp"
	"encoding/json"
	"os"
	"testing"

	"github.com/nelvko/lazyclash/internal/testutil"
)

// Each PTY script explicitly opts into its own terminal and report. A normal
// go test (or an unrelated fixture's environment) must never take over stdin.
func ptyReportPath(t *testing.T, name string) string {
	t.Helper()
	key := "LAZYCLASH_" + name + "_PTY_REPORT"
	report := os.Getenv(key)
	if report == "" {
		t.Skipf("explicit PTY report path required in %s", key)
	}
	return report
}

func ptyLanguage(name string) string {
	return cmp.Or(os.Getenv("LAZYCLASH_"+name+"_PTY_LANGUAGE"), "en")
}

func writePTYReport(t *testing.T, path string, result any) {
	t.Helper()
	data, err := json.Marshal(result)
	testutil.NoError(t, err)
	testutil.NoError(t, os.WriteFile(path, data, 0600))
}
