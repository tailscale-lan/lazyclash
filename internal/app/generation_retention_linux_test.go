package app

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"os"
	"path/filepath"
	"testing"
)

func TestGenerationRetentionRespectsOpenFilesAndRetries(t *testing.T) {
	for _, name := range []string{"config.yaml", "manifest.json", generationRecipeSourceFile} {
		t.Run(name, func(t *testing.T) {
			a, _ := installedApp(t)
			addFixtureProfile(t, a, "active")
			dir := filepath.Join(a.Home, "installation", retentionTarget(t, a))
			changeRetentionMode(t, a, "global")
			reader, err := os.Open(filepath.Join(dir, name))
			testutil.NoError(t, err)
			t.Cleanup(func() { reader.Close() })
			changeRetentionMode(t, a, "direct")
			if got := generationReport(t, a); got.Count != 3 || got.Unverified != 0 {
				t.Fatalf("retired or partially removed an open generation: %+v", got)
			}
			testutil.NoError(t, reader.Close())
			changeRetentionMode(t, a, "rule")
			assertMissing(t, dir)
		})
	}
}
