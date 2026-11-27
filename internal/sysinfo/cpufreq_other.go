//go:build !linux

package sysinfo

// readCPUFreqMHz is only implemented on Linux. Other platforms report 0 and
// the sampler omits the field instead of inventing a frequency.
func readCPUFreqMHz() float64 { return 0 }
