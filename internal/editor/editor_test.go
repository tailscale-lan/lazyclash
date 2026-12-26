package editor

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestResolveEditorAndPassDocumentAsOneArgument(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"visual editor", "env-editor", "nano", "vi", "nvim", "vim"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	t.Setenv("VISUAL", "'visual editor' --wait")
	t.Setenv("EDITOR", "env-editor --clean")
	file := "/private/my files/$(config).yaml"
	if got, err := Effective(""); err != nil || got != "'visual editor' --wait" {
		t.Fatalf("unexpected effective VISUAL command %q, %v", got, err)
	}
	check := func(setting string, want ...string) {
		t.Helper()
		cmd, err := Command(t.Context(), setting, file)
		if err != nil {
			t.Fatal(err)
		}
		want[0] = filepath.Join(dir, want[0])
		if !slices.Equal(cmd.Args, append(want, file)) {
			t.Fatalf("unexpected arguments %q", cmd.Args)
		}
	}
	check("vi -f", "vi", "-f")
	check("", "visual editor", "--wait")
	check(filepath.Join(dir, "visual editor"), "visual editor")
	t.Setenv("VISUAL", "unavailable")
	if got, err := Effective(""); err != nil || got != "env-editor --clean" {
		t.Fatalf("unexpected effective EDITOR command %q, %v", got, err)
	}
	check("", "env-editor", "--clean")
	t.Setenv("EDITOR", "")
	if got, err := Effective(""); err != nil || got != "nano" {
		t.Fatalf("unexpected effective nano command %q, %v", got, err)
	}
	check("", "nano")
	if err := os.Remove(filepath.Join(dir, "nano")); err != nil {
		t.Fatal(err)
	}
	if got, err := Effective(""); err != nil || got != "vi" {
		t.Fatalf("unexpected effective vi command %q, %v", got, err)
	}
	check("", "vi")
	if _, err := Command(t.Context(), "missing-explicit-editor", file); err == nil {
		t.Fatal("lost explicit editor selection")
	}
	if err := os.Remove(filepath.Join(dir, "vi")); err != nil {
		t.Fatal(err)
	}
	if got, err := Effective(""); err != nil || got != "nvim" {
		t.Fatalf("unexpected effective nvim command %q, %v", got, err)
	}
	check("", "nvim")
	if err := os.Remove(filepath.Join(dir, "nvim")); err != nil {
		t.Fatal(err)
	}
	if got, err := Effective(""); err != nil || got != "vim" {
		t.Fatalf("unexpected effective vim command %q, %v", got, err)
	}
	check("", "vim")
	if err := os.Remove(filepath.Join(dir, "vim")); err != nil {
		t.Fatal(err)
	}
	if _, err := Command(t.Context(), "", file); err == nil {
		t.Fatal("no available editor")
	}
	if _, err := Effective(""); err == nil {
		t.Fatal("effective command unexpectedly succeeded without an editor")
	}
}
