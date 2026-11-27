package cert

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
)

const (
	certFileName = "cert.pem"
	keyFileName  = "key.pem"
)

// Material is one certificate chain and its matching private key.
type Material struct {
	CertPEM []byte
	KeyPEM  []byte
}

// Store persists certificate material under <data-dir>/certs/<id>/.
// Database rows only keep metadata; the PEM chain and private key never
// travel through SQL statements.
type Store struct {
	root string
}

// NewStore ensures the certificate directory exists with owner-only access.
func NewStore(root string) (*Store, error) {
	if root == "" {
		return nil, errors.New("certificate directory is empty")
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, fmt.Errorf("create certificate directory: %w", err)
	}
	if err := os.Chmod(root, 0o700); err != nil {
		return nil, fmt.Errorf("secure certificate directory: %w", err)
	}
	return &Store{root: root}, nil
}

// Root returns the directory that holds every certificate.
func (s *Store) Root() string {
	return s.root
}

// Dir returns the directory that holds one certificate.
func (s *Store) Dir(id uint) string {
	return filepath.Join(s.root, strconv.FormatUint(uint64(id), 10))
}

// CertPath returns the path of the certificate chain file.
func (s *Store) CertPath(id uint) string {
	return filepath.Join(s.Dir(id), certFileName)
}

// KeyPath returns the path of the private key file.
func (s *Store) KeyPath(id uint) string {
	return filepath.Join(s.Dir(id), keyFileName)
}

// Save atomically writes the certificate chain and its private key.
// The key is written first; a half-written pair is never left behind because
// both files are replaced through rename.
func (s *Store) Save(id uint, certPEM, keyPEM []byte) error {
	if len(certPEM) == 0 || len(keyPEM) == 0 {
		return errors.New("certificate and private key are required")
	}
	dir := s.Dir(id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create certificate directory %d: %w", id, err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return fmt.Errorf("secure certificate directory %d: %w", id, err)
	}
	if err := writeFileAtomic(s.KeyPath(id), keyPEM); err != nil {
		return fmt.Errorf("write private key %d: %w", id, err)
	}
	if err := writeFileAtomic(s.CertPath(id), certPEM); err != nil {
		return fmt.Errorf("write certificate %d: %w", id, err)
	}
	return nil
}

// Load reads the certificate chain and private key of one certificate.
func (s *Store) Load(id uint) ([]byte, []byte, error) {
	certPEM, err := os.ReadFile(s.CertPath(id))
	if err != nil {
		return nil, nil, fmt.Errorf("read certificate %d: %w", id, err)
	}
	keyPEM, err := os.ReadFile(s.KeyPath(id))
	if err != nil {
		return nil, nil, fmt.Errorf("read private key %d: %w", id, err)
	}
	return certPEM, keyPEM, nil
}

// Remove deletes the files of one certificate.
func (s *Store) Remove(id uint) error {
	if err := os.RemoveAll(s.Dir(id)); err != nil {
		return fmt.Errorf("remove certificate %d files: %w", id, err)
	}
	return nil
}

// ReplaceAll atomically replaces the whole certificate directory with the
// supplied material. Certificates without material are not written. The swap
// happens through a sibling staging directory, so a failed import never leaves
// a half-written certificate set behind.
func (s *Store) ReplaceAll(materials map[uint]Material) error {
	parent := filepath.Dir(s.root)
	base := filepath.Base(s.root)

	staging, err := os.MkdirTemp(parent, "."+base+"-import-*")
	if err != nil {
		return fmt.Errorf("create certificate staging directory: %w", err)
	}
	defer os.RemoveAll(staging)

	stagingStore, err := NewStore(staging)
	if err != nil {
		return err
	}
	for id, material := range materials {
		if len(material.CertPEM) == 0 || len(material.KeyPEM) == 0 {
			continue
		}
		if err := stagingStore.Save(id, material.CertPEM, material.KeyPEM); err != nil {
			return fmt.Errorf("stage certificate %d: %w", id, err)
		}
	}

	old, err := os.MkdirTemp(parent, "."+base+"-old-*")
	if err != nil {
		return fmt.Errorf("create certificate backup directory: %w", err)
	}
	if err := os.Remove(old); err != nil {
		return fmt.Errorf("prepare certificate backup directory: %w", err)
	}

	moved := false
	if _, statErr := os.Stat(s.root); statErr == nil {
		if err := os.Rename(s.root, old); err != nil {
			return fmt.Errorf("move current certificates aside: %w", err)
		}
		moved = true
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return fmt.Errorf("inspect certificate directory: %w", statErr)
	}

	if err := os.Rename(staging, s.root); err != nil {
		if moved {
			_ = os.Rename(old, s.root)
		}
		return fmt.Errorf("activate imported certificates: %w", err)
	}
	if moved {
		_ = os.RemoveAll(old)
	}
	return nil
}

func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".tmp-"+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	// Normalize permissions even when the destination pre-existed.
	return os.Chmod(path, 0o600)
}
