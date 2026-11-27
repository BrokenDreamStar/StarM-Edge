package sysinfo

import "net/netip"

// ipv6AddrFlags is the kernel state of one IPv6 address. Only the two flags the
// console needs are kept: temporary marks a privacy address that rotates
// (RFC 4941), deprecated marks an address that is still valid but no longer
// preferred as a source address.
type ipv6AddrFlags struct {
	temporary  bool
	deprecated bool
}

// lookupIPv6Flags reads the state of one address without panicking on a missing
// interface or a nil map, so callers can use it unconditionally. Entries are
// keyed by interface index, which every platform reports consistently.
func lookupIPv6Flags(all map[int]map[netip.Addr]ipv6AddrFlags, index int, addr netip.Addr) ipv6AddrFlags {
	return all[index][addr]
}
