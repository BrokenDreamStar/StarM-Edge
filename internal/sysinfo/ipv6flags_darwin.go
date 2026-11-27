//go:build darwin

package sysinfo

import (
	"encoding/binary"
	stdnet "net"
	"net/netip"
	"syscall"
	"unsafe"
)

// ifa_flags bits for AF_INET6 on Darwin, from <netinet6/in6_var.h>. They are
// per-address flags, not the IFF_* interface flags that getifaddrs reports for
// every address of one interface.
const (
	in6IFFDeprecated = 0x0010
	in6IFFTemporary  = 0x0080
)

const (
	// in6IfreqSize is sizeof(struct in6_ifreq) on Darwin: IFNAMSIZ (16) plus the
	// 272-byte union whose largest member is struct icmp6_ifstat. The ioctl
	// number is derived from it, so both must stay in sync with the SDK.
	in6IfreqSize = 288
	// in6IfruOff is offsetof(struct in6_ifreq, ifr_ifru); the union holds both
	// the sockaddr_in6 to query and the flags the kernel writes back.
	in6IfruOff = 16
	// siocgifaflagIN6 is _IOWR('i', 73, struct in6_ifreq) from <sys/sockio.h>.
	siocgifaflagIN6 = 0xC0000000 | (in6IfreqSize << 16) | (int('i') << 8) | 73
)

// platformIPv6Flags queries IN6_IFF_TEMPORARY and IN6_IFF_DEPRECATED for every
// IPv6 address with SIOCGIFAFLAG_IN6. Neither the routing-table dump nor
// getifaddrs carries per-address flags on Darwin, so the ioctl is the only
// pure-Go source; a nil result means the socket failed and callers fall back to
// plain addresses.
func platformIPv6Flags() map[int]map[netip.Addr]ipv6AddrFlags {
	fd, err := syscall.Socket(syscall.AF_INET6, syscall.SOCK_DGRAM, 0)
	if err != nil {
		return nil
	}
	defer syscall.Close(fd)
	links, err := stdnet.Interfaces()
	if err != nil {
		return nil
	}
	out := make(map[int]map[netip.Addr]ipv6AddrFlags, len(links))
	for _, link := range links {
		addrs, err := link.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			ipnet, ok := addr.(*stdnet.IPNet)
			if !ok || ipnet.IP.To4() != nil {
				continue
			}
			value, ok := netip.AddrFromSlice(ipnet.IP)
			if !ok {
				continue
			}
			value = value.Unmap()
			flags, ok := queryIn6Flags(fd, link.Name, value)
			if !ok {
				continue
			}
			if out[link.Index] == nil {
				out[link.Index] = map[netip.Addr]ipv6AddrFlags{}
			}
			out[link.Index][value] = flags
		}
	}
	return out
}

// queryIn6Flags issues SIOCGIFAFLAG_IN6 for one address on one interface.
func queryIn6Flags(fd int, iface string, addr netip.Addr) (ipv6AddrFlags, bool) {
	if len(iface) >= syscall.IFNAMSIZ {
		return ipv6AddrFlags{}, false
	}
	// The request buffer stays on the Go heap for the duration of the call, so
	// the pointer handed to the kernel cannot move.
	var req [in6IfreqSize]byte
	copy(req[:syscall.IFNAMSIZ], iface)
	// struct sockaddr_in6 at the start of the union: sin6_len, sin6_family,
	// sin6_port, sin6_flowinfo, sin6_addr, sin6_scope_id.
	req[in6IfruOff] = 28
	req[in6IfruOff+1] = syscall.AF_INET6
	raw := addr.As16()
	copy(req[in6IfruOff+8:in6IfruOff+24], raw[:])
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), uintptr(siocgifaflagIN6), uintptr(unsafe.Pointer(&req[0]))); errno != 0 {
		return ipv6AddrFlags{}, false
	}
	flags := binary.LittleEndian.Uint32(req[in6IfruOff:])
	return ipv6AddrFlags{
		temporary:  flags&in6IFFTemporary != 0,
		deprecated: flags&in6IFFDeprecated != 0,
	}, true
}
