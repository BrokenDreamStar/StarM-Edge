package tunnel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"strings"

	"github.com/cloudflare/cloudflare-go/v6"
	"github.com/cloudflare/cloudflare-go/v6/dns"
	"github.com/cloudflare/cloudflare-go/v6/option"
	"github.com/cloudflare/cloudflare-go/v6/zero_trust"
	"github.com/cloudflare/cloudflare-go/v6/zones"
	"gorm.io/gorm"

	"github.com/BrokenDreamStar/StarM-Edge/internal/config"
	"github.com/BrokenDreamStar/StarM-Edge/internal/model"
	cryptoutil "github.com/BrokenDreamStar/StarM-Edge/internal/pkg/crypto"
	"github.com/BrokenDreamStar/StarM-Edge/internal/pkg/dnsprovider"
)

type cfServerConfig struct {
	ProviderID  uint   `json:"provider_id"`
	AccountID   string `json:"account_id"`
	TunnelID    string `json:"tunnel_id"`
	TunnelToken string `json:"tunnel_token"`
}

type cfIngress struct {
	Hostname string `json:"hostname"`
	Service  string `json:"service"`
}

type cfRunner struct {
	cancel context.CancelFunc
	done   chan struct{}
}

func startCloudflareTunnel(parent context.Context, row model.Tunnel, cfg *config.Config, db *gorm.DB, cipher *cryptoutil.Cipher, log *slog.Logger, report func(state, detail string)) (*cfRunner, error) {
	var server cfServerConfig
	if err := json.Unmarshal([]byte(row.ServerCfg), &server); err != nil {
		return nil, fmt.Errorf("decode Cloudflare tunnel config: %w", err)
	}
	if server.AccountID == "" || server.TunnelID == "" {
		return nil, errors.New("Cloudflare account_id and tunnel_id are required")
	}
	if server.ProviderID == 0 {
		return nil, errors.New("Cloudflare tunnel requires a provider")
	}

	var provider model.Provider
	if err := db.First(&provider, server.ProviderID).Error; err != nil {
		return nil, fmt.Errorf("load Cloudflare provider: %w", err)
	}
	plain, err := cipher.Decrypt(provider.Credentials)
	if err != nil {
		return nil, fmt.Errorf("decrypt Cloudflare credentials: %w", err)
	}
	creds, err := dnsprovider.Parse(provider.Vendor, plain)
	if err != nil {
		return nil, err
	}
	if creds.APIToken == "" {
		return nil, errors.New("Cloudflare provider must use an api_token")
	}

	var ingress []cfIngress
	if row.ProxiesCfg != "" {
		if err := json.Unmarshal([]byte(row.ProxiesCfg), &ingress); err != nil {
			return nil, fmt.Errorf("decode Cloudflare ingress: %w", err)
		}
	}
	paramsIngress := make([]zero_trust.TunnelCloudflaredConfigurationUpdateParamsConfigIngress, 0, len(ingress)+1)
	for _, rule := range ingress {
		if strings.TrimSpace(rule.Hostname) == "" || strings.TrimSpace(rule.Service) == "" {
			return nil, errors.New("Cloudflare ingress requires hostname and service")
		}
		paramsIngress = append(paramsIngress, zero_trust.TunnelCloudflaredConfigurationUpdateParamsConfigIngress{
			Hostname: cloudflare.F(rule.Hostname),
			Service:  cloudflare.F(rule.Service),
		})
	}
	paramsIngress = append(paramsIngress, zero_trust.TunnelCloudflaredConfigurationUpdateParamsConfigIngress{
		Hostname: cloudflare.F(""),
		Service:  cloudflare.F("http_status:404"),
	})

	api := cloudflare.NewClient(option.WithAPIToken(creds.APIToken))
	update := zero_trust.TunnelCloudflaredConfigurationUpdateParams{
		AccountID: cloudflare.F(server.AccountID),
		Config: cloudflare.F(zero_trust.TunnelCloudflaredConfigurationUpdateParamsConfig{
			Ingress: cloudflare.F(paramsIngress),
		}),
	}
	if _, err := api.ZeroTrust.Tunnels.Cloudflared.Configurations.Update(parent, server.TunnelID, update); err != nil {
		return nil, fmt.Errorf("push Cloudflare ingress: %w", err)
	}
	for _, rule := range ingress {
		if err := ensureCNAME(parent, api, rule.Hostname, server.TunnelID); err != nil {
			return nil, err
		}
	}

	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	if server.TunnelToken == "" {
		close(done)
		log.Info("Cloudflare tunnel configuration pushed", "tunnel", row.Name)
		return &cfRunner{cancel: cancel, done: done}, nil
	}

	binary, err := exec.LookPath(cfg.CloudflaredBin)
	if err != nil {
		close(done)
		log.Warn("cloudflared not found; configuration was pushed without a local connector", "tunnel", row.Name, "error", err)
		return &cfRunner{cancel: cancel, done: done}, nil
	}
	cmd := exec.CommandContext(ctx, binary, "tunnel", "--no-autoupdate", "run", "--token", server.TunnelToken)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		close(done)
		cancel()
		return nil, fmt.Errorf("start cloudflared: %w", err)
	}
	go func() {
		defer close(done)
		if err := cmd.Wait(); err != nil {
			if ctx.Err() != nil {
				report(stateStopped, "")
				return
			}
			log.Error("cloudflared stopped", "tunnel", row.Name, "error", err)
			report(stateError, "cloudflared: "+err.Error())
		}
	}()
	log.Info("Cloudflare tunnel connector started", "tunnel", row.Name)
	return &cfRunner{cancel: cancel, done: done}, nil
}

func ensureCNAME(ctx context.Context, api *cloudflare.Client, hostname, tunnelID string) error {
	zoneID, err := findZone(ctx, api, hostname)
	if err != nil {
		return err
	}
	target := tunnelID + ".cfargotunnel.com"
	list, err := api.DNS.Records.List(ctx, dns.RecordListParams{
		ZoneID: cloudflare.F(zoneID),
		Name:   cloudflare.F(dns.RecordListParamsName{Exact: cloudflare.F(hostname)}),
		Type:   cloudflare.F(dns.RecordListParamsTypeCNAME),
	})
	if err != nil {
		return fmt.Errorf("list CNAME for %s: %w", hostname, err)
	}
	body := dns.CNAMERecordParam{
		Name:    cloudflare.F(hostname),
		TTL:     cloudflare.F(dns.TTL1),
		Type:    cloudflare.F(dns.CNAMERecordTypeCNAME),
		Content: cloudflare.F(target),
		Proxied: cloudflare.F(true),
	}
	if len(list.Result) > 0 {
		record := list.Result[0]
		if record.Content == target {
			return nil
		}
		if _, err := api.DNS.Records.Edit(ctx, record.ID, dns.RecordEditParams{
			ZoneID: cloudflare.F(zoneID),
			Body:   body,
		}); err != nil {
			return fmt.Errorf("update CNAME for %s: %w", hostname, err)
		}
		return nil
	}
	if _, err := api.DNS.Records.New(ctx, dns.RecordNewParams{
		ZoneID: cloudflare.F(zoneID),
		Body:   body,
	}); err != nil {
		return fmt.Errorf("create CNAME for %s: %w", hostname, err)
	}
	return nil
}

func findZone(ctx context.Context, api *cloudflare.Client, hostname string) (string, error) {
	for _, candidate := range zoneCandidates(hostname) {
		page, err := api.Zones.List(ctx, zones.ZoneListParams{Name: cloudflare.F(candidate)})
		if err != nil {
			continue
		}
		for _, zone := range page.Result {
			if strings.EqualFold(strings.TrimSuffix(zone.Name, "."), candidate) {
				return zone.ID, nil
			}
		}
	}
	return "", fmt.Errorf("no Cloudflare zone found for %s", hostname)
}

func zoneCandidates(domain string) []string {
	labels := strings.Split(domain, ".")
	if len(labels) < 2 {
		return nil
	}
	out := make([]string, 0, len(labels)-1)
	for i := 0; i <= len(labels)-2; i++ {
		out = append(out, strings.Join(labels[i:], "."))
	}
	return out
}
