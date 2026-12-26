// Package testutil provides assertions shared by tests in different packages.
package testutil

import "testing"

// NoError reports a failed operation at the calling line.
func NoError(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
