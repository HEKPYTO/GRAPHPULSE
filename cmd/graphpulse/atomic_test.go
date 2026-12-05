package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteFileAtomicKeepsPreviousFileOnFailure(t *testing.T) {
	target := filepath.Join(t.TempDir(), "card.json")
	previous := []byte("previous\n")
	if err := writeFileAtomic(target, previous); err != nil {
		t.Fatal(err)
	}
	if os.Geteuid() == 0 {
		t.Skip("root bypasses directory write permissions")
	}
	directory := filepath.Dir(target)
	if err := os.Chmod(directory, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(directory, 0o700) })
	if err := writeFileAtomic(target, []byte("replacement\n")); err == nil {
		t.Fatal("atomic write succeeded in read-only directory")
	}
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != string(previous) {
		t.Fatalf("previous file changed: %q", data)
	}
	assertNoAtomicTempFiles(t, directory)
}

func TestWriteFileAtomicRemovesTempOnRenameFailure(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "target")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "keep"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(target, []byte("replacement\n")); err == nil {
		t.Fatal("atomic write replaced a non-empty directory")
	}
	assertNoAtomicTempFiles(t, root)
}

func assertNoAtomicTempFiles(t *testing.T, directory string) {
	t.Helper()
	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".graphpulse-") {
			t.Fatalf("temporary file left behind: %s", entry.Name())
		}
	}
}
