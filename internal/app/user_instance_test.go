package app

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUserInstanceBindingPreventsChangingInstallationPaths(t *testing.T) {
	registry := t.TempDir()
	first := &App{Home: filepath.Join(t.TempDir(), "lazyclash"), userBinding: registry}
	second := &App{Home: filepath.Join(t.TempDir(), "lazyclash"), userBinding: registry}
	testutil.NoError(t, first.bindUserInstance())
	if err := second.bindUserInstance(); err == nil || !strings.Contains(err.Error(), first.Home) {
		t.Fatalf("expected refusal for a different registered home, got %v", err)
	}
	if err := second.releaseUserInstance(); err == nil {
		t.Fatal("different home removed the active binding")
	}
	testutil.NoError(t, first.releaseUserInstance())
	if _, err := os.Lstat(first.userBindingPath()); !os.IsNotExist(err) {
		t.Fatalf("binding survived uninstall: %v", err)
	}
	testutil.NoError(t, second.bindUserInstance())
}
