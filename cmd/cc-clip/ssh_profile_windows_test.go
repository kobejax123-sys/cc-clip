//go:build windows

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHasSSHKey(t *testing.T) {
	dir := t.TempDir()
	if hasSSHKey(dir) {
		t.Fatal("empty dir reported a key")
	}
	if err := os.WriteFile(filepath.Join(dir, "id_ed25519.pub"), []byte("pub"), 0644); err != nil {
		t.Fatal(err)
	}
	if hasSSHKey(dir) {
		t.Fatal(".pub file reported a key")
	}
	if err := os.WriteFile(filepath.Join(dir, "id_ed25519"), []byte("key"), 0600); err != nil {
		t.Fatal(err)
	}
	if !hasSSHKey(dir) {
		t.Fatal("id_ed25519 not detected")
	}

	dir2 := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir2, "config"), []byte("Host foo\n  IdentityFile C:/keys/custom\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if !hasSSHKey(dir2) {
		t.Fatal("IdentityFile not detected")
	}
}

func TestHasSSHHost(t *testing.T) {
	dir := t.TempDir()
	if hasSSHHost(dir) {
		t.Fatal("missing config reported a host")
	}
	if err := os.WriteFile(filepath.Join(dir, "config"), []byte("# comment\nHostName example.com\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if hasSSHHost(dir) {
		t.Fatal("HostName without Host reported a host")
	}
	if err := os.WriteFile(filepath.Join(dir, "config"), []byte("host myserver\n  HostName 10.0.0.1\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if !hasSSHHost(dir) {
		t.Fatal("Host entry not detected")
	}
}
