package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/i18n"
)

func TestInstallResultShowsCommittedCoreAfterPartialGeoCancellation(t *testing.T) {
	for _, lang := range []string{"en", "zh-Hans"} {
		m := ready(&fakeBackend{snapshot: onboardingDefaultSnapshot()})
		m.locale = i18n.New(lang)
		m.width, m.height = 140, 40
		result := app.InstallResult{
			InstalledVersion: "v1.19.33",
			GeoData:          &app.GeoPreparation{Prepared: []string{"GeoSite.dat"}, Cancelled: true},
		}
		m.handleWizardResult(wizardMsg{kind: "install", result: result})
		modal, _, _ := m.wizardDocument(120)
		inline, _ := m.inlineInstallBody(120)
		for _, output := range []string{m.message, strings.Join(modal.Lines, "\n")} {
			plain := ansi.Strip(output)
			if !strings.Contains(plain, "GeoSite.dat") || !strings.Contains(plain, m.tr("geo.preparation.cancelled")) {
				t.Fatalf("%s omitted the partial result: %s", lang, plain)
			}
		}
		screen := ansi.Strip(inline)
		for _, want := range []string{"GeoSite.dat", "✓", m.tr("dashboard.setup.geoReady", 1, 4), m.tr("dashboard.setup.geoIncomplete"), m.tr("dashboard.setup.importSubscription"), m.tr("dashboard.action.start")} {
			if !strings.Contains(screen, want) {
				t.Fatalf("%s omitted %q from the inline result: %s", lang, want, screen)
			}
		}
		if m.wizard.Problem != "" || m.wizard.Focus != "done" {
			t.Fatal("optional preparation sent an installed core to the installation retry flow")
		}
	}
}

func TestInlineInstallRuleDataReadinessAndHint(t *testing.T) {
	files := app.DefaultGeoFiles()
	changed := diag.New("diagnostic.profile.serviceChanged", "service changed while validating the profile")
	for _, tc := range []struct {
		name     string
		geo      app.GeoPreparation
		ready    int
		showHint bool
	}{
		{"cancelled", app.GeoPreparation{Cancelled: true}, 0, true},
		{"partial failure", app.GeoPreparation{Prepared: files[:2], Present: files[2:3], Failed: files[3:]}, 3, true},
		{"publication failed", app.GeoPreparation{Failed: files, Warning: changed.Error(), Diagnostic: changed}, 0, true},
		{"complete using existing MMDB", app.GeoPreparation{Present: []string{"Country.mmdb", files[1]}, Prepared: files[2:]}, 4, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := ready(&fakeBackend{})
			m.locale = i18n.New("zh-Hans")
			result := app.InstallResult{InstalledVersion: "v1.19.33", GeoData: &tc.geo}
			m.handleWizardResult(wizardMsg{kind: "install", result: result})
			body, targets := m.inlineInstallBody(124)
			screen := ansi.Strip(body)
			count := m.tr("dashboard.setup.geoReady", tc.ready, len(files))
			if !strings.Contains(screen, count) || strings.Contains(screen, m.tr("dashboard.setup.geoIncomplete")) != tc.showHint ||
				strings.Contains(screen, m.tr("dashboard.setup.installed")) {
				t.Fatalf("rule data result:\n%s", screen)
			}
			if tc.geo.Diagnostic != nil && !strings.Contains(screen, m.locale.Diagnostic(tc.geo.Warning, tc.geo.Diagnostic)) {
				t.Fatalf("missing reason for failed publication:\n%s", screen)
			}
			if complete := tc.ready == len(files); hasAction(targets, "setup.geo-details") != complete {
				t.Fatalf("unexpected GeoData disclosure for %s", tc.name)
			} else if complete {
				m.wizard.Details = true
				body, _ = m.inlineInstallBody(124)
				screen = ansi.Strip(body)
			}
			for _, name := range files {
				if strings.Count(screen, name) != 1 {
					t.Fatalf("expected exactly one file row for %q:\n%s", name, screen)
				}
			}
		})
	}
}
