//go:build !darwin && !linux && !windows

package sysinfo

import "net/netip"

// platformIPv6Flags is not implemented on this platform. Returning nil keeps
// the console working with plain addresses.
func platformIPv6Flags() map[int]map[netip.Addr]ipv6AddrFlags { return nil }
