//go:build linux

package sysinfo

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// readCPUFreqMHz returns the average current frequency of all logical CPUs.
// It prefers the cpufreq sysfs scaling_cur_freq (kHz, includes live frequency
// scaling) and falls back to the cpu MHz field of /proc/cpuinfo. A zero return
// means the platform did not provide the value and the sampler omits it.
func readCPUFreqMHz() float64 {
	if value, ok := sysfsCPUFreqMHz(); ok {
		return value
	}
	return procCPUInfoMHz()
}

func sysfsCPUFreqMHz() (float64, bool) {
	paths, _ := filepath.Glob("/sys/devices/system/cpu/cpu[0-9]*/cpufreq/scaling_cur_freq")
	if len(paths) == 0 {
		return 0, false
	}
	var sum float64
	var count int
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		khz, err := strconv.ParseFloat(strings.TrimSpace(string(data)), 64)
		if err != nil || khz <= 0 {
			continue
		}
		sum += khz / 1000
		count++
	}
	if count == 0 {
		return 0, false
	}
	return sum / float64(count), true
}

func procCPUInfoMHz() float64 {
	data, err := os.ReadFile("/proc/cpuinfo")
	if err != nil {
		return 0
	}
	var sum float64
	var count int
	for _, line := range strings.Split(string(data), "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok || strings.TrimSpace(key) != "cpu MHz" {
			continue
		}
		mhz, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
		if err != nil || mhz <= 0 {
			continue
		}
		sum += mhz
		count++
	}
	if count == 0 {
		return 0
	}
	return sum / float64(count)
}
