package sysinfo

import (
	stdnet "net"
	"net/netip"
	"testing"
)

// TestPlatformIPv6FlagsCoverAddresses checks that every non-link-local IPv6
// address net.Interfaces reports also has a state entry. Coverage is the part
// that matters: a missing entry silently degrades the console back to
// first-address-wins, which is what this data is meant to fix.
func TestPlatformIPv6FlagsCoverAddresses(t *testing.T) {
	flags := platformIPv6Flags()
	if flags == nil {
		t.Skip("platform does not expose IPv6 address state")
	}
	links, err := stdnet.Interfaces()
	if err != nil {
		t.Fatalf("interfaces: %v", err)
	}
	checked := 0
	for _, link := range links {
		addrs, err := link.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			ipnet, ok := addr.(*stdnet.IPNet)
			if !ok || ipnet.IP.To4() != nil || ipnet.IP.IsLinkLocalUnicast() {
				continue
			}
			value, ok := netip.AddrFromSlice(ipnet.IP)
			if !ok {
				continue
			}
			if _, found := flags[link.Index][value.Unmap()]; !found {
				t.Errorf("%s: %s has no state entry", link.Name, ipnet)
			}
			checked++
		}
	}
	t.Logf("checked %d IPv6 addresses on %d interfaces", checked, len(links))
}
