package cert

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"log/slog"
	"math/big"
	"path/filepath"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/BrokenDreamStar/StarM-Edge/internal/config"
	"github.com/BrokenDreamStar/StarM-Edge/internal/model"
	"github.com/BrokenDreamStar/StarM-Edge/internal/pkg/bus"
	cryptoutil "github.com/BrokenDreamStar/StarM-Edge/internal/pkg/crypto"
)

func TestFallbackCertificateForUnknownSNI(t *testing.T) {
	manager := newTestManager(t)
	pair, err := manager.GetCertificate(&tls.ClientHelloInfo{ServerName: "unknown.local"})
	if err != nil {
		t.Fatal(err)
	}
	if pair == nil || pair.Leaf == nil {
		t.Fatal("expected fallback certificate")
	}
}

func TestWildcardMatchAndExplicitBinding(t *testing.T) {
	manager, db := newTestManagerWithDB(t)
	wildcardPEM, wildcardKey := testCertificate(t, []string{"*.example.com", "example.com"})
	wildcard := model.Certificate{
		Domains:    "*.example.com,example.com",
		SourceType: "manual",
		ExpiresAt:  time.Now().Add(90 * 24 * time.Hour),
	}
	if err := db.Create(&wildcard).Error; err != nil {
		t.Fatal(err)
	}
	if err := manager.Store().Save(wildcard.ID, []byte(wildcardPEM), []byte(wildcardKey)); err != nil {
		t.Fatal(err)
	}
	if err := manager.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	if domain, _, ok := manager.Match("app.example.com"); !ok || domain != "*.example.com" {
		t.Fatalf("wildcard match = %q, %v", domain, ok)
	}
	pair, err := manager.GetCertificate(&tls.ClientHelloInfo{ServerName: "app.example.com"})
	if err != nil || pair == nil {
		t.Fatalf("GetCertificate: %v", err)
	}

	explicitPEM, explicitKey := testCertificate(t, []string{"explicit.example.com"})
	explicit := model.Certificate{
		Domains:    "explicit.example.com",
		SourceType: "manual",
		ExpiresAt:  time.Now().Add(30 * 24 * time.Hour),
	}
	if err := db.Create(&explicit).Error; err != nil {
		t.Fatal(err)
	}
	if err := manager.Store().Save(explicit.ID, []byte(explicitPEM), []byte(explicitKey)); err != nil {
		t.Fatal(err)
	}
	host := model.GatewayHost{
		Enabled:   true,
		Domain:    "explicit.example.com",
		RouteType: "static_site",
		Target:    t.TempDir(),
		CertID:    &explicit.ID,
	}
	if err := db.Create(&host).Error; err != nil {
		t.Fatal(err)
	}
	if err := manager.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	pair, err = manager.GetCertificate(&tls.ClientHelloInfo{ServerName: "explicit.example.com"})
	if err != nil || pair == nil || pair.Leaf == nil {
		t.Fatalf("explicit certificate: %v", err)
	}
	if len(pair.Leaf.DNSNames) == 0 || pair.Leaf.DNSNames[0] != "explicit.example.com" {
		t.Fatalf("unexpected certificate %#v", pair.Leaf.DNSNames)
	}
}

func newTestManager(t *testing.T) *Manager {
	manager, _ := newTestManagerWithDB(t)
	return manager
}

func newTestManagerWithDB(t *testing.T) (*Manager, *gorm.DB) {
	t.Helper()
	cfg := &config.Config{DataDir: t.TempDir(), ACMEDirectory: "https://example.invalid/directory"}
	db, err := model.Open(filepath.Join(t.TempDir(), "cert.db"))
	if err != nil {
		t.Fatal(err)
	}
	key, err := cryptoutil.DeriveKey([]byte("01234567890123456789012345678901"), "test")
	if err != nil {
		t.Fatal(err)
	}
	cipher, err := cryptoutil.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	store, err := NewStore(filepath.Join(t.TempDir(), "certs"))
	if err != nil {
		t.Fatal(err)
	}
	manager, err := NewManager(cfg, db, bus.New(), slog.New(slog.NewTextHandler(io.Discard, nil)), cipher, store)
	if err != nil {
		t.Fatal(err)
	}
	return manager, db
}

func testCertificate(t *testing.T, domains []string) (string, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: domains[0]},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(365 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     domains,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	return string(certPEM), string(keyPEM)
}
