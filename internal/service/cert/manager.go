package cert

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"strings"
	"sync"
	"time"

	"github.com/go-acme/lego/v5/acme"
	"github.com/go-acme/lego/v5/certcrypto"
	"github.com/go-acme/lego/v5/certificate"
	"github.com/go-acme/lego/v5/challenge/dns01"
	"github.com/go-acme/lego/v5/lego"
	"github.com/go-acme/lego/v5/registration"
	"github.com/robfig/cron/v3"
	"gorm.io/gorm"

	"github.com/BrokenDreamStar/StarM-Edge/internal/config"
	"github.com/BrokenDreamStar/StarM-Edge/internal/model"
	"github.com/BrokenDreamStar/StarM-Edge/internal/pkg/bus"
	cryptoutil "github.com/BrokenDreamStar/StarM-Edge/internal/pkg/crypto"
	"github.com/BrokenDreamStar/StarM-Edge/internal/pkg/dnsprovider"
)

const (
	accountKeySetting = "acme.account_key"
	accountRegSetting = "acme.registration"
)

// Manager owns the in-memory certificate store and the SNI callback.
type Manager struct {
	cfg    *config.Config
	db     *gorm.DB
	bus    *bus.EventBus
	log    *slog.Logger
	cipher *cryptoutil.Cipher
	store  *Store

	mu        sync.RWMutex
	certs     map[uint]*tls.Certificate
	domains   map[string]*tls.Certificate
	hostCerts map[string]uint
	fallback  *tls.Certificate

	issueMu sync.Mutex
	cron    *cron.Cron
	cancel  func()
}

// NewManager loads the current certificates and creates a fallback certificate.
func NewManager(cfg *config.Config, db *gorm.DB, eventBus *bus.EventBus, log *slog.Logger, cipher *cryptoutil.Cipher, store *Store) (*Manager, error) {
	if store == nil {
		return nil, errors.New("certificate store is required")
	}
	m := &Manager{
		cfg:       cfg,
		db:        db,
		bus:       eventBus,
		log:       log,
		cipher:    cipher,
		store:     store,
		certs:     make(map[uint]*tls.Certificate),
		domains:   make(map[string]*tls.Certificate),
		hostCerts: make(map[string]uint),
	}
	fallback, err := selfSignedCertificate()
	if err != nil {
		return nil, err
	}
	m.fallback = fallback
	if err := m.Reload(context.Background()); err != nil {
		return nil, err
	}
	return m, nil
}

// Store exposes the file store used for certificate material.
func (m *Manager) Store() *Store {
	return m.store
}

// Start subscribes to reload events and starts the daily renewal cron.
func (m *Manager) Start(ctx context.Context) {
	ch, cancel := m.bus.Subscribe(bus.TopicCertReload, 8)
	m.cancel = cancel
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case _, ok := <-ch:
				if !ok {
					return
				}
				if err := m.Reload(ctx); err != nil {
					m.log.Error("reload certificates", "error", err)
				}
			}
		}
	}()

	m.cron = cron.New()
	if _, err := m.cron.AddFunc("0 3 * * *", func() {
		m.renewExpiring(context.Background())
	}); err != nil {
		m.log.Error("schedule certificate renewal", "error", err)
	}
	m.cron.Start()
}

// Shutdown stops background work.
func (m *Manager) Shutdown() {
	if m.cron != nil {
		m.cron.Stop()
	}
	if m.cancel != nil {
		m.cancel()
	}
}

// Reload rebuilds the in-memory index from the database and certificate files.
func (m *Manager) Reload(ctx context.Context) error {
	var rows []model.Certificate
	if err := m.db.WithContext(ctx).Find(&rows).Error; err != nil {
		return fmt.Errorf("load certificates: %w", err)
	}

	certs := make(map[uint]*tls.Certificate, len(rows))
	domains := make(map[string]*tls.Certificate)
	for _, row := range rows {
		certPEM, keyPEM, err := m.store.Load(row.ID)
		if err != nil {
			if row.LastStatus == "pending" || row.LastStatus == "issuing" {
				m.log.Debug("certificate files not written yet", "id", row.ID, "domains", row.Domains)
			} else {
				m.log.Warn("skip certificate without files", "id", row.ID, "domains", row.Domains, "error", err)
			}
			continue
		}
		pair, err := tls.X509KeyPair(certPEM, keyPEM)
		if err != nil {
			m.log.Warn("skip invalid certificate", "id", row.ID, "error", err)
			continue
		}
		if pair.Leaf == nil {
			if block, _ := pem.Decode(certPEM); block != nil {
				if leaf, err := x509.ParseCertificate(block.Bytes); err == nil {
					pair.Leaf = leaf
				}
			}
		}
		certs[row.ID] = &pair
		for _, domain := range splitDomains(row.Domains) {
			domains[domain] = &pair
		}
	}

	var hosts []model.GatewayHost
	if err := m.db.WithContext(ctx).Where("cert_id IS NOT NULL").Find(&hosts).Error; err != nil {
		return fmt.Errorf("load host certificate bindings: %w", err)
	}
	hostCerts := make(map[string]uint, len(hosts))
	for _, host := range hosts {
		if host.CertID != nil {
			hostCerts[normalizeName(host.Domain)] = *host.CertID
		}
	}

	m.mu.Lock()
	m.certs = certs
	m.domains = domains
	m.hostCerts = hostCerts
	m.mu.Unlock()
	return nil
}

// GetCertificate implements tls.Config.GetCertificate with exact, explicit,
// wildcard and fallback matching.
func (m *Manager) GetCertificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	sni := normalizeName(hello.ServerName)

	m.mu.RLock()
	defer m.mu.RUnlock()

	if id, ok := m.hostCerts[sni]; ok {
		if pair, ok := m.certs[id]; ok {
			return pair, nil
		}
	}
	if pair, ok := m.domains[sni]; ok {
		return pair, nil
	}
	if i := strings.IndexByte(sni, '.'); i > 0 {
		wildcard := "*" + sni[i:]
		if pair, ok := m.domains[wildcard]; ok {
			return pair, nil
		}
	}
	return m.fallback, nil
}

// Match reports the certificate domain and expiry that would be used for a host.
func (m *Manager) Match(domain string) (string, time.Time, bool) {
	name := normalizeName(domain)
	m.mu.RLock()
	defer m.mu.RUnlock()

	if id, ok := m.hostCerts[name]; ok {
		if pair, exists := m.certs[id]; exists {
			return name, expiryOf(pair), true
		}
	}
	if pair, ok := m.domains[name]; ok {
		return name, expiryOf(pair), true
	}
	if i := strings.IndexByte(name, '.'); i > 0 {
		wildcard := "*" + name[i:]
		if pair, ok := m.domains[wildcard]; ok {
			return wildcard, expiryOf(pair), true
		}
	}
	return "", time.Time{}, false
}

func expiryOf(pair *tls.Certificate) time.Time {
	if pair.Leaf != nil {
		return pair.Leaf.NotAfter
	}
	if len(pair.Certificate) > 0 {
		if leaf, err := x509.ParseCertificate(pair.Certificate[0]); err == nil {
			return leaf.NotAfter
		}
	}
	return time.Time{}
}

// Issue obtains a certificate with ACME DNS-01 and persists it.
func (m *Manager) Issue(ctx context.Context, id uint) error {
	m.issueMu.Lock()
	defer m.issueMu.Unlock()

	var row model.Certificate
	if err := m.db.First(&row, id).Error; err != nil {
		return fmt.Errorf("load certificate %d: %w", id, err)
	}
	if row.SourceType != "acme" {
		return errors.New("manual certificates cannot be issued")
	}
	if row.ProviderID == nil {
		return errors.New("ACME certificate requires a DNS provider")
	}

	var provider model.Provider
	if err := m.db.First(&provider, *row.ProviderID).Error; err != nil {
		return fmt.Errorf("load DNS provider: %w", err)
	}
	plain, err := m.cipher.Decrypt(provider.Credentials)
	if err != nil {
		return fmt.Errorf("decrypt provider credentials: %w", err)
	}
	creds, err := dnsprovider.Parse(provider.Vendor, plain)
	if err != nil {
		return err
	}
	dnsProvider, err := dnsprovider.Lego(provider.Vendor, creds)
	if err != nil {
		return err
	}

	email := row.AcmeEmail
	if email == "" {
		email = m.cfg.ACMEEmail
	}
	user, err := m.acmeUser(ctx, email)
	if err != nil {
		return err
	}

	legoCfg := lego.NewConfig(user)
	if m.cfg.ACMEDirectory != "" {
		legoCfg.CADirURL = m.cfg.ACMEDirectory
	}
	legoCfg.UserAgent = "StarM-Edge/1.0"
	client, err := lego.NewClient(legoCfg)
	if err != nil {
		return fmt.Errorf("create ACME client: %w", err)
	}
	// The authoritative nameserver check is sufficient for DNS-01. Skipping the
	// recursive check avoids false negatives from recursive resolvers caching the
	// pre-challenge NXDOMAIN for _acme-challenge records.
	if err := client.Challenge.SetDNS01Provider(dnsProvider, dns01.DisableRecursiveNSsPropagationRequirement()); err != nil {
		return fmt.Errorf("configure DNS-01 solver: %w", err)
	}
	if user.reg == nil {
		account, err := client.Registration.Register(ctx, registration.RegisterOptions{TermsOfServiceAgreed: true})
		if err != nil {
			return fmt.Errorf("register ACME account: %w", err)
		}
		user.reg = account
		if raw, err := json.Marshal(account); err == nil {
			if err := model.SetSetting(m.db, accountRegSetting, string(raw)); err != nil {
				m.log.Warn("persist ACME registration", "error", err)
			}
		}
	}

	domains := splitDomains(row.Domains)
	if len(domains) == 0 {
		return errors.New("certificate has no domains")
	}
	m.setStatus(id, "issuing")
	resource, err := client.Certificate.Obtain(ctx, certificate.ObtainRequest{
		Domains: domains,
		Bundle:  true,
		KeyType: certcrypto.EC256,
	})
	if err != nil {
		m.setStatus(id, "error: "+truncate(err.Error(), 240))
		return fmt.Errorf("obtain certificate: %w", err)
	}

	leaf, err := leafCertificate(resource.Certificate)
	if err != nil {
		m.setStatus(id, "error: "+truncate(err.Error(), 240))
		return err
	}
	if err := m.store.Save(id, resource.Certificate, resource.PrivateKey); err != nil {
		m.setStatus(id, "error: "+truncate(err.Error(), 240))
		return fmt.Errorf("save certificate files: %w", err)
	}
	if err := m.db.Model(&model.Certificate{}).Where("id = ?", id).Updates(map[string]any{
		"expires_at":  leaf.NotAfter,
		"last_status": "issued",
	}).Error; err != nil {
		return fmt.Errorf("save certificate: %w", err)
	}
	m.log.Info("certificate files written", "id", id, "dir", m.store.Dir(id))
	m.bus.Publish(bus.TopicCertReload, id)
	return nil
}

// RenewExpiring renews ACME certificates that expire within 30 days.
func (m *Manager) RenewExpiring(ctx context.Context) {
	m.renewExpiring(ctx)
}

func (m *Manager) renewExpiring(ctx context.Context) {
	var rows []model.Certificate
	cutoff := time.Now().Add(30 * 24 * time.Hour)
	if err := m.db.WithContext(ctx).
		Where("source_type = ? AND (expires_at < ? OR expires_at IS NULL)", "acme", cutoff).
		Find(&rows).Error; err != nil {
		m.log.Error("query expiring certificates", "error", err)
		return
	}
	for _, row := range rows {
		m.log.Info("renewing certificate", "id", row.ID, "domains", row.Domains)
		if err := m.Issue(ctx, row.ID); err != nil {
			m.log.Error("renew certificate", "id", row.ID, "error", err)
		}
	}
}

func (m *Manager) setStatus(id uint, status string) {
	if err := m.db.Model(&model.Certificate{}).Where("id = ?", id).Update("last_status", truncate(status, 255)).Error; err != nil {
		m.log.Warn("update certificate status", "id", id, "error", err)
		return
	}
	m.bus.Publish(bus.TopicResourceChanged, bus.ResourceChange{Resource: "certs"})
}

type acmeUser struct {
	email string
	key   crypto.Signer
	reg   *acme.ExtendedAccount
}

func (u *acmeUser) GetEmail() string                       { return u.email }
func (u *acmeUser) GetPrivateKey() crypto.Signer           { return u.key }
func (u *acmeUser) GetRegistration() *acme.ExtendedAccount { return u.reg }

func (m *Manager) acmeUser(ctx context.Context, email string) (*acmeUser, error) {
	key, err := m.loadAccountKey()
	if err != nil {
		return nil, err
	}
	user := &acmeUser{email: email, key: key}
	raw, err := model.GetSetting(m.db, accountRegSetting)
	if err != nil {
		return nil, err
	}
	if raw != "" {
		var account acme.ExtendedAccount
		if err := json.Unmarshal([]byte(raw), &account); err == nil {
			user.reg = &account
		}
	}
	return user, nil
}

func (m *Manager) loadAccountKey() (crypto.Signer, error) {
	encoded, err := model.GetSetting(m.db, accountKeySetting)
	if err != nil {
		return nil, err
	}
	if encoded != "" {
		plain, err := m.cipher.Decrypt(encoded)
		if err == nil {
			if block, _ := pem.Decode(plain); block != nil {
				if key, err := x509.ParseECPrivateKey(block.Bytes); err == nil {
					return key, nil
				}
			}
		}
		m.log.Warn("ACME account key is unreadable; generating a new key")
	}

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate ACME account key: %w", err)
	}
	der, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, fmt.Errorf("marshal ACME account key: %w", err)
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der})
	sealed, err := m.cipher.Encrypt(pemBytes)
	if err != nil {
		return nil, err
	}
	if err := model.SetSetting(m.db, accountKeySetting, sealed); err != nil {
		return nil, fmt.Errorf("persist ACME account key: %w", err)
	}
	return key, nil
}

func selfSignedCertificate() (*tls.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate fallback key: %w", err)
	}
	now := time.Now()
	template := &x509.Certificate{
		SerialNumber: big.NewInt(now.UnixNano()),
		Subject:      pkix.Name{CommonName: "StarM-Edge Fallback"},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(10 * 365 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"starm-edge.local"},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return nil, fmt.Errorf("create fallback certificate: %w", err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, fmt.Errorf("marshal fallback key: %w", err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, fmt.Errorf("build fallback key pair: %w", err)
	}
	leaf, _ := x509.ParseCertificate(der)
	pair.Leaf = leaf
	return &pair, nil
}

func leafCertificate(bundle []byte) (*x509.Certificate, error) {
	block, _ := pem.Decode(bundle)
	if block == nil {
		return nil, errors.New("certificate bundle contains no PEM block")
	}
	return x509.ParseCertificate(block.Bytes)
}

func splitDomains(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, part := range parts {
		domain := normalizeName(part)
		if domain == "" {
			continue
		}
		if _, ok := seen[domain]; ok {
			continue
		}
		seen[domain] = struct{}{}
		out = append(out, domain)
	}
	return out
}

func normalizeName(name string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(name)), ".")
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}
