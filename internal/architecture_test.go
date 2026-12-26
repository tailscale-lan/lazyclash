package internal_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"strconv"
	"strings"
	"testing"
)

func TestPackageDependencies(t *testing.T) {
	const internalImport = "github.com/nelvko/lazyclash/internal/"

	files := os.DirFS(".")
	err := fs.WalkDir(files, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		pkg := path.Dir(name)
		raw, err := fs.ReadFile(files, name)
		if err != nil {
			return err
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, raw, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, spec := range file.Imports {
			dependency, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return err
			}
			projectPackage, local := strings.CutPrefix(dependency, internalImport)
			switch {
			case projectPackage == "mihomo/geodata/geotest" || projectPackage == "testutil":
				t.Errorf("%s imports test support %s in production", name, dependency)
			case businessPackage(pkg):
				if projectPackage == "i18n" || projectPackage == "cli" || projectPackage == "tui" || strings.HasPrefix(projectPackage, "tui/") || presentationFramework(dependency) {
					t.Errorf("%s imports presentation dependency %s", name, dependency)
				}
			case !local:
				continue
			case (pkg == "tui" || strings.HasPrefix(pkg, "tui/")) && projectPackage == "cli":
				t.Errorf("%s calls the CLI from the TUI", name)
			case pkg == "tui/layout" || pkg == "tui/theme":
				t.Errorf("%s imports %s from a UI primitive", name, dependency)
			case pkg == "tui/widget":
				if projectPackage != "tui/layout" && projectPackage != "tui/theme" && projectPackage != "i18n" && projectPackage != "termtext" {
					t.Errorf("%s imports %s from outside the shared UI", name, dependency)
				}
			case strings.HasPrefix(pkg, "tui/"):
				owner := uiOwner(projectPackage)
				if projectPackage == "tui" || owner != "" && owner != uiOwner(pkg) {
					t.Errorf("%s reaches across page or panel ownership to %s", name, dependency)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Only the root TUI coordinates multiple pages and panels. Nested packages
// such as profiles/document belong to the same page as their parent.
func uiOwner(pkg string) string {
	for _, prefix := range []string{"tui/pages/", "tui/panels/"} {
		if rest, ok := strings.CutPrefix(pkg, prefix); ok {
			owner, _, _ := strings.Cut(rest, "/")
			return prefix + owner
		}
	}
	return ""
}

func businessPackage(pkg string) bool {
	root, _, _ := strings.Cut(pkg, "/")
	switch root {
	case ".", "cli", "tui", "i18n", "termtext":
		return false
	default:
		return true
	}
}

func presentationFramework(importPath string) bool {
	switch importPath {
	case "github.com/spf13/cobra", "charm.land/bubbletea/v2", "charm.land/lipgloss/v2":
		return true
	default:
		return strings.HasPrefix(importPath, "charm.land/bubbles/")
	}
}
