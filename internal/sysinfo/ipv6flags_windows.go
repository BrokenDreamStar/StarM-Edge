//go:build windows

package sysinfo

import (
	"errors"
	"net"
	"net/netip"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

// platformIPv6Flags walks GetAdaptersAddresses and maps each IPv6 unicast
// address to the state Windows reports for it:
//
//   - temporary: SuffixOrigin IpSuffixOriginRandom, i.e. an RFC 4941 privacy
//     address whose interface identifier is regenerated periodically. Stable
//     SLAAC addresses report IpSuffixOriginLinkLayerAddress instead.
//   - deprecated: DadState IpDadStateDeprecated, or an exhausted preferred
//     lifetime that still has a live valid lifetime.
//
// Both lifetimes use 0xffffffff for "infinite", so the second test only fires
// for a real countdown.
func platformIPv6Flags() map[int]map[netip.Addr]ipv6AddrFlags {
	const flags = windows.GAA_FLAG_SKIP_ANYCAST |
		windows.GAA_FLAG_SKIP_MULTICAST |
		windows.GAA_FLAG_SKIP_DNS_SERVER
	var size uint32
	err := windows.GetAdaptersAddresses(windows.AF_INET6, flags, 0, nil, &size)
	if err != nil && !errors.Is(err, windows.ERROR_BUFFER_OVERFLOW) {
		return nil
	}
	if size == 0 {
		return nil
	}
	// The buffer must outlive the call; keeping a reference to it until the walk
	// below is what pins it.
	buf := make([]byte, size)
	first := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0]))
	if err := windows.GetAdaptersAddresses(windows.AF_INET6, flags, 0, first, &size); err != nil {
		return nil
	}
	out := map[int]map[netip.Addr]ipv6AddrFlags{}
	for adapter := first; adapter != nil; adapter = adapter.Next {
		index := int(adapter.IfIndex)
		for entry := adapter.FirstUnicastAddress; entry != nil; entry = entry.Next {
			ip := entry.Address.IP()
			if len(ip) != net.IPv6len {
				continue
			}
			addr, ok := netip.AddrFromSlice(ip)
			if !ok {
				continue
			}
			addr = addr.Unmap()
			if out[index] == nil {
				out[index] = map[netip.Addr]ipv6AddrFlags{}
			}
			out[index][addr] = ipv6AddrFlags{
				temporary:  entry.SuffixOrigin == windows.IpSuffixOriginRandom,
				deprecated: entry.DadState == windows.IpDadStateDeprecated || (entry.PreferredLifetime == 0 && entry.ValidLifetime > 0),
			}
		}
	}
	// The adapter list lives inside buf; keep it reachable until the walk ends.
	runtime.KeepAlive(buf)
	return out
}
