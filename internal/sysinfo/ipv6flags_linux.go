//go:build linux

package sysinfo

import (
	"net/netip"

	"github.com/vishvananda/netlink"
)

// IFA_F_* bits from <linux/if_addr.h>. On IPv6 IFA_F_SECONDARY is the same bit
// as IFA_F_TEMPORARY, and IFA_F_DEPRECATED marks an address past its preferred
// lifetime.
const (
	ifaFSecondary  = 0x01
	ifaFDeprecated = 0x20
)

// platformIPv6Flags dumps every IPv6 address with its netlink flags. A nil
// result means the dump failed and callers should fall back to plain addresses.
func platformIPv6Flags() map[int]map[netip.Addr]ipv6AddrFlags {
	addrs, err := netlink.AddrList(nil, netlink.FAMILY_V6)
	if err != nil {
		return nil
	}
	out := make(map[int]map[netip.Addr]ipv6AddrFlags, len(addrs))
	for _, entry := range addrs {
		if entry.IPNet == nil || entry.IPNet.IP == nil {
			continue
		}
		addr, ok := netip.AddrFromSlice(entry.IPNet.IP)
		if !ok {
			continue
		}
		if out[entry.LinkIndex] == nil {
			out[entry.LinkIndex] = map[netip.Addr]ipv6AddrFlags{}
		}
		out[entry.LinkIndex][addr.Unmap()] = ipv6AddrFlags{
			temporary: entry.Flags&ifaFSecondary != 0,
			// IFA_F_DEPRECATED and an exhausted preferred lifetime mean the same
			// thing; accept either signal in case the kernel omits the flag.
			deprecated: entry.Flags&ifaFDeprecated != 0 || (entry.PreferedLft == 0 && entry.ValidLft > 0),
		}
	}
	return out
}
