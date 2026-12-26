package app

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestReadRuntimeConfigUsesVerifiedCommittedGeneration(t *testing.T) {
	a, svc := installedApp(t)
	addFixtureProfile(t, a, "work")
	_, path, _ := a.paths()
	actions := len(svc.actions)
	raw, err := a.ReadRuntimeConfig(t.Context())
	if err != nil || !bytes.Equal(raw, read(t, path)) || bytes.Equal(raw, read(t, savedSourcePath(t, a, "work"))) {
		t.Fatal("viewer must use the deployed config with instance settings", err)
	}
	journal := filepath.Join(a.Home, "apply-pending.json")
	write(t, journal, []byte("{}"))
	if got, err := a.ReadRuntimeConfig(t.Context()); err == nil || got != nil {
		t.Fatal("returned a generation with an outstanding apply transaction")
	}
	testutil.NoError(t, os.Remove(journal))
	write(t, path, append(raw, '#'))
	if got, err := a.ReadRuntimeConfig(t.Context()); err == nil || got != nil || len(svc.actions) != actions {
		t.Fatal("returned a modified file or changed the service")
	}
}
