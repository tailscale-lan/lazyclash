package app

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"bytes"
	"path/filepath"
	"testing"
)

func TestObsoleteCustomizationSyntaxDoesNotRewriteStoredEdits(t *testing.T) {
	for _, tc := range []struct{ name, category, stored, code string }{
		{"relative rule", "rules", "changes: [{target: {text: 'MATCH,ROUTE', occurrence: 1}, before: ['DOMAIN,fixture.invalid,DIRECT']}]\n", "diagnostic.edits.encoding"},
		{"node patch", "proxies", "proxies: [{name: Original, action: update, fields: {udp: true}}]\n", "diagnostic.edits.encoding"},
		{"group member patch", "groups", "groups: [{name: ROUTE, action: update, members: {add: [DIRECT]}}]\n", "diagnostic.edits.encoding"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _, _ := customRulesApp(t, false)
			lib, raw, err := a.library().Load()
			testutil.NoError(t, err)
			id := fixtureProfileID(lib, "saved")
			record := lib.Profiles[id]
			switch tc.category {
			case "rules":
				record.Spec.Rules = tc.stored
			case "proxies":
				record.Spec.Proxies = tc.stored
			case "groups":
				record.Spec.Groups = tc.stored
			}
			lib.Profiles[id] = record
			testutil.NoError(t, a.library().Save(lib, raw))
			path := filepath.Join(a.Home, "profiles", id, tc.category+".yaml")
			before := read(t, path)
			_, err = a.GetProfileCustomization(t.Context(), id)
			customRulesDiagnostic(t, err, tc.code)
			if got := read(t, path); !bytes.Equal(got, before) {
				t.Fatal("reading obsolete edits must not rewrite the library")
			}
		})
	}
}
