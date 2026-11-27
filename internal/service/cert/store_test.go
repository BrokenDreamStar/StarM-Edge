package cert

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStoreSaveLoadRemove(t *testing.T) {
	root := filepath.Join(t.TempDir(), "certs")
	store, err := NewStore(root)
	if err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(root); err != nil {
		t.Fatal(err)
	} else if info.Mode().Perm() != 0o700 {
		t.Fatalf("store permissions = %v, want 0700", info.Mode().Perm())
	}

	if err := store.Save(42, []byte("CERT"), []byte("KEY")); err != nil {
		t.Fatal(err)
	}
	certPEM, keyPEM, err := store.Load(42)
	if err != nil {
		t.Fatal(err)
	}
	if string(certPEM) != "CERT" || string(keyPEM) != "KEY" {
		t.Fatalf("loaded %q / %q", certPEM, keyPEM)
	}

	if info, err := os.Stat(store.Dir(42)); err != nil {
		t.Fatal(err)
	} else if info.Mode().Perm() != 0o700 {
		t.Fatalf("certificate directory permissions = %v, want 0700", info.Mode().Perm())
	}
	for _, path := range []string{store.CertPath(42), store.KeyPath(42)} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("%s permissions = %v, want 0600", path, info.Mode().Perm())
		}
	}

	// Overwriting must not leave temporary files behind.
	if err := store.Save(42, []byte("CERT2"), []byte("KEY2")); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(store.Dir(42))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("certificate directory has %d entries, want 2", len(entries))
	}
	certPEM, keyPEM, err = store.Load(42)
	if err != nil {
		t.Fatal(err)
	}
	if string(certPEM) != "CERT2" || string(keyPEM) != "KEY2" {
		t.Fatalf("loaded %q / %q after overwrite", certPEM, keyPEM)
	}

	if err := store.Remove(42); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Load(42); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Load after Remove error = %v, want not-exist", err)
	}
}

func TestNewStoreTightensExistingDirectory(t *testing.T) {
	root := filepath.Join(t.TempDir(), "certs")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := NewStore(root); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(root)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o700 {
		t.Fatalf("store permissions = %v, want 0700", info.Mode().Perm())
	}
}

func TestStoreReplaceAllSwapsDirectories(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "certs")
	store, err := NewStore(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(1, []byte("OLD-CERT"), []byte("OLD-KEY")); err != nil {
		t.Fatal(err)
	}

	if err := store.ReplaceAll(map[uint]Material{
		2: {CertPEM: []byte("CERT-2"), KeyPEM: []byte("KEY-2")},
		3: {CertPEM: []byte("CERT-3"), KeyPEM: []byte("KEY-3")},
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Load(1); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("old certificate should be gone, error = %v", err)
	}
	for _, id := range []uint{2, 3} {
		certPEM, keyPEM, err := store.Load(id)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(string(certPEM), "CERT-") || !strings.HasPrefix(string(keyPEM), "KEY-") {
			t.Fatalf("certificate %d loaded %q / %q", id, certPEM, keyPEM)
		}
		info, err := os.Stat(store.Dir(id))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o700 {
			t.Fatalf("certificate %d directory permissions = %v", id, info.Mode().Perm())
		}
	}

	entries, err := os.ReadDir(parent)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "certs" {
		t.Fatalf("temporary certificate directories left behind: %v", entries)
	}

	if err := store.ReplaceAll(nil); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Load(2); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("certificate should be gone after empty replace, error = %v", err)
	}
	if info, err := os.Stat(root); err != nil {
		t.Fatal(err)
	} else if info.Mode().Perm() != 0o700 {
		t.Fatalf("store permissions after replace = %v, want 0700", info.Mode().Perm())
	}
}

func TestStoreRejectsEmptyMaterial(t *testing.T) {
	store, err := NewStore(filepath.Join(t.TempDir(), "certs"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(1, nil, []byte("KEY")); err == nil {
		t.Fatal("Save should reject an empty certificate")
	}
	if err := store.Save(1, []byte("CERT"), nil); err == nil {
		t.Fatal("Save should reject an empty private key")
	}
}
