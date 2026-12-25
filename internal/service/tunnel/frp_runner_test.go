package tunnel

import (
	"testing"

	"github.com/fatedier/frp/client"
	v1 "github.com/fatedier/frp/pkg/config/v1"

	"github.com/BrokenDreamStar/StarM-Edge/internal/model"
)

func TestNewFRPConfigBuilderPreservesLANTargets(t *testing.T) {
	row := model.Tunnel{
		ID:         1,
		Name:       "lan-frp",
		TunnelType: "frp",
		ServerCfg:  `{"server_addr":"frps.example.com","server_port":7000,"auth_token":"secret"}`,
		ProxiesCfg: `[
			{"name":"default-local","type":"tcp","localPort":22,"remotePort":2222},
			{"name":"nas-lan","type":"tcp","localIP":"192.168.1.50","localPort":5000,"remotePort":15000},
			{"name":"nas-ipv6","type":"udp","localIP":"[fd00::10]","localPort":5353,"remotePort":15353},
			{"name":"router-web","type":"http","localIP":"192.168.1.1","localPort":80,"customDomains":["router.example.com"],"hostHeaderRewrite":"192.168.1.1"},
			{"name":"sub-https","type":"https","localIP":"nas.local","localPort":5001,"subdomain":"nas"}
		]`,
	}

	build, err := newFRPConfigBuilder(row)
	if err != nil {
		t.Fatalf("newFRPConfigBuilder failed: %v", err)
	}
	common, aggregator, err := build()
	if err != nil {
		t.Fatalf("build() failed: %v", err)
	}

	if _, err := client.NewService(client.ServiceOptions{
		Common:                 common,
		ConfigSourceAggregator: aggregator,
	}); err != nil {
		t.Fatalf("client.NewService failed: %v", err)
	}

	proxies, _, err := aggregator.Load()
	if err != nil {
		t.Fatalf("aggregator.Load failed: %v", err)
	}
	if len(proxies) != 5 {
		t.Fatalf("expected 5 proxies, got %d", len(proxies))
	}

	wantIPs := map[string]string{
		"default-local": "",
		"nas-lan":       "192.168.1.50",
		"nas-ipv6":      "fd00::10",
		"router-web":    "192.168.1.1",
		"sub-https":     "nas.local",
	}
	for _, p := range proxies {
		base := p.GetBaseConfig()
		if got, want := base.LocalIP, wantIPs[base.Name]; got != want {
			t.Fatalf("proxy %q raw localIP = %q, want %q", base.Name, got, want)
		}
		cloned := p.Clone()
		cloned.Complete()
		expectedRuntime := wantIPs[base.Name]
		if expectedRuntime == "" {
			expectedRuntime = "127.0.0.1"
		}
		if got := cloned.GetBaseConfig().LocalIP; got != expectedRuntime {
			t.Fatalf("proxy %q completed localIP = %q, want %q", base.Name, got, expectedRuntime)
		}
		if base.Name == "router-web" {
			httpCfg, ok := p.(*v1.HTTPProxyConfig)
			if !ok {
				t.Fatalf("expected HTTPProxyConfig, got %T", p)
			}
			if httpCfg.HostHeaderRewrite != "192.168.1.1" {
				t.Fatalf("hostHeaderRewrite = %q, want 192.168.1.1", httpCfg.HostHeaderRewrite)
			}
		}
		if base.Name == "sub-https" {
			httpsCfg, ok := p.(*v1.HTTPSProxyConfig)
			if !ok {
				t.Fatalf("expected HTTPSProxyConfig, got %T", p)
			}
			if httpsCfg.SubDomain != "nas" {
				t.Fatalf("subdomain = %q, want nas", httpsCfg.SubDomain)
			}
		}
	}
}
