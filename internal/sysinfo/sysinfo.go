// Package sysinfo collects host, process and network metrics for the admin
// console. Collection is based on gopsutil (pure Go, no CGO) and follows the
// same shape as the StarMCSM sysmetrics collector: a long-lived sampler keeps
// CPU percentages and IO rates meaningful, and readers take Latest() at any
// time without waiting for two samples.
package sysinfo

import (
	"context"
	"math"
	"os"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	gcpu "github.com/shirou/gopsutil/v4/cpu"
	gdisk "github.com/shirou/gopsutil/v4/disk"
	ghost "github.com/shirou/gopsutil/v4/host"
	gload "github.com/shirou/gopsutil/v4/load"
	gmem "github.com/shirou/gopsutil/v4/mem"
	gnet "github.com/shirou/gopsutil/v4/net"
	gprocess "github.com/shirou/gopsutil/v4/process"

	stdnet "net"
	"net/netip"
)

// HostInfo is the static hardware profile; it changes rarely and is collected
// once when the sampler starts.
type HostInfo struct {
	Hostname      string `json:"hostname"`
	OS            string `json:"os"`
	Platform      string `json:"platform"`
	Arch          string `json:"arch"`
	Kernel        string `json:"kernel"`
	CPUModel      string `json:"cpu_model"`
	Cores         int    `json:"cores"`
	PhysicalCores int    `json:"physical_cores"`
	MemTotal      uint64 `json:"mem_total"`
	DiskTotal     uint64 `json:"disk_total"`
	BootTime      uint64 `json:"boot_time"`
}

// Metrics is one sampler snapshot.
type Metrics struct {
	CollectedAt int64 `json:"collected_at"`

	CPUPercent float64   `json:"cpu_percent"`
	CPUCores   []float64 `json:"cpu_cores,omitempty"`
	CPUFreqMHz float64   `json:"cpu_freq_mhz,omitempty"`
	Load1      float64   `json:"load1"`
	Load5      float64   `json:"load5"`
	Load15     float64   `json:"load15"`

	MemTotal     uint64  `json:"mem_total"`
	MemUsed      uint64  `json:"mem_used"`
	MemAvailable uint64  `json:"mem_available"`
	MemPercent   float64 `json:"mem_percent"`
	SwapTotal    uint64  `json:"swap_total,omitempty"`
	SwapUsed     uint64  `json:"swap_used,omitempty"`
	SwapPercent  float64 `json:"swap_percent,omitempty"`

	DiskTotal     uint64  `json:"disk_total"`
	DiskUsed      uint64  `json:"disk_used"`
	DiskPercent   float64 `json:"disk_percent"`
	DiskReadRate  float64 `json:"disk_read_rate"`
	DiskWriteRate float64 `json:"disk_write_rate"`

	UptimeSeconds uint64 `json:"uptime_seconds"`

	NetRxTotal uint64  `json:"net_rx_total"`
	NetTxTotal uint64  `json:"net_tx_total"`
	NetRxRate  float64 `json:"net_rx_rate"`
	NetTxRate  float64 `json:"net_tx_rate"`

	ProcessCPUPercent float64 `json:"process_cpu_percent"`
	ProcessRSS        uint64  `json:"process_rss"`

	Interfaces []Interface `json:"interfaces"`
}

// Interface is one network interface with its addresses and traffic counters.
type Interface struct {
	Name      string        `json:"name"`
	Addresses []string      `json:"addresses"`
	IPv6      []IPv6Address `json:"ipv6,omitempty"`
	RxBytes   uint64        `json:"rx_bytes"`
	TxBytes   uint64        `json:"tx_bytes"`
	RxRate    float64       `json:"rx_rate"`
	TxRate    float64       `json:"tx_rate"`
}

// IPv6Address is one IPv6 address plus the kernel state the console needs to
// tell a long-lived address from a rotating privacy one. Platforms without a
// flag source omit the state, leaving both flags false.
type IPv6Address struct {
	Address    string `json:"address"`
	Temporary  bool   `json:"temporary"`
	Deprecated bool   `json:"deprecated"`
}

// ProcessInfo is the Go runtime view of the StarM-Edge process.
type ProcessInfo struct {
	PID           int    `json:"pid"`
	Version       string `json:"version"`
	GoVersion     string `json:"go_version"`
	StartedAt     int64  `json:"started_at"`
	UptimeSeconds int64  `json:"uptime_seconds"`
	Goroutines    int    `json:"goroutines"`
	HeapAlloc     uint64 `json:"heap_alloc"`
	HeapSys       uint64 `json:"heap_sys"`
	GCCount       uint32 `json:"gc_count"`
}

// Paths are the configured runtime paths.
type Paths struct {
	DataDir string `json:"data_dir"`
	DBPath  string `json:"db_path"`
}

type netSample struct {
	rx uint64
	tx uint64
}

// Collector samples the host on a fixed interval and keeps the previous
// counters so rates are always measured over the sampling interval.
type Collector struct {
	mu       sync.Mutex
	latest   Metrics
	host     HostInfo
	diskPath string
	proc     *gprocess.Process

	hasPrev       bool
	prevAt        time.Time
	prevRx        uint64
	prevTx        uint64
	prevNet       map[string]netSample
	prevDiskRead  uint64
	prevDiskWrite uint64
}

// Start collects the static profile, takes one immediate baseline sample and
// then samples every interval until ctx is done.
func Start(ctx context.Context, interval time.Duration, diskPath string) *Collector {
	c := &Collector{
		diskPath: diskPath,
		host:     collectHostInfo(diskPath),
	}
	if proc, err := gprocess.NewProcess(int32(os.Getpid())); err == nil {
		c.proc = proc
	}
	c.sample()
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				c.sample()
			}
		}
	}()
	return c
}

// Latest returns the most recent snapshot.
func (c *Collector) Latest() Metrics {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.latest
}

// Host returns the static hardware profile.
func (c *Collector) Host() HostInfo { return c.host }

// CollectProcess reads the Go runtime statistics of the current process.
func CollectProcess(version string, started time.Time) ProcessInfo {
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	return ProcessInfo{
		PID:           os.Getpid(),
		Version:       version,
		GoVersion:     runtime.Version(),
		StartedAt:     started.Unix(),
		UptimeSeconds: int64(time.Since(started).Seconds()),
		Goroutines:    runtime.NumGoroutine(),
		HeapAlloc:     mem.Alloc,
		HeapSys:       mem.Sys,
		GCCount:       mem.NumGC,
	}
}

func collectHostInfo(diskPath string) HostInfo {
	var info HostInfo
	info.OS = runtime.GOOS
	info.Arch = runtime.GOARCH
	if hi, err := ghost.Info(); err == nil {
		info.Hostname = hi.Hostname
		info.OS = hi.OS
		info.Platform = platformName(hi)
		info.Arch = hi.KernelArch
		info.Kernel = hi.KernelVersion
		info.BootTime = hi.BootTime
	}
	if infos, err := gcpu.Info(); err == nil && len(infos) > 0 {
		info.CPUModel = strings.TrimSpace(infos[0].ModelName)
	}
	if cores, err := gcpu.Counts(true); err == nil {
		info.Cores = cores
	}
	if cores, err := gcpu.Counts(false); err == nil {
		info.PhysicalCores = cores
	}
	if vm, err := gmem.VirtualMemory(); err == nil {
		info.MemTotal = vm.Total
	}
	if du, err := gdisk.Usage(diskPath); err == nil {
		info.DiskTotal = du.Total
	}
	return info
}

// platformName turns gopsutil's platform fields into a readable system name.
func platformName(hi *ghost.InfoStat) string {
	switch hi.OS {
	case "darwin":
		return strings.TrimSpace("macOS " + hi.PlatformVersion)
	case "linux":
		platform := hi.Platform
		if platform == "" {
			return "Linux"
		}
		return strings.TrimSpace(strings.ToUpper(platform[:1]) + platform[1:] + " " + hi.PlatformVersion)
	default:
		if hi.Platform != "" {
			return strings.TrimSpace(hi.Platform + " " + hi.PlatformVersion)
		}
		return hi.OS
	}
}

func (c *Collector) sample() {
	now := time.Now()
	var metrics Metrics
	metrics.CollectedAt = now.Unix()

	if percents, err := gcpu.Percent(0, false); err == nil && len(percents) > 0 {
		metrics.CPUPercent = round1(percents[0])
	}
	if percents, err := gcpu.Percent(0, true); err == nil && len(percents) > 0 {
		metrics.CPUCores = make([]float64, len(percents))
		for index, value := range percents {
			metrics.CPUCores[index] = round1(value)
		}
	}
	if freq := readCPUFreqMHz(); freq > 0 {
		metrics.CPUFreqMHz = round1(freq)
	}
	if avg, err := gload.Avg(); err == nil {
		metrics.Load1 = round1(avg.Load1)
		metrics.Load5 = round1(avg.Load5)
		metrics.Load15 = round1(avg.Load15)
	}
	if vm, err := gmem.VirtualMemory(); err == nil {
		metrics.MemTotal = vm.Total
		metrics.MemUsed = vm.Used
		metrics.MemAvailable = vm.Available
		metrics.MemPercent = round1(vm.UsedPercent)
	}
	if swap, err := gmem.SwapMemory(); err == nil {
		metrics.SwapTotal = swap.Total
		metrics.SwapUsed = swap.Used
		metrics.SwapPercent = round1(swap.UsedPercent)
	}
	if du, err := gdisk.Usage(c.diskPath); err == nil {
		metrics.DiskTotal = du.Total
		metrics.DiskUsed = du.Used
		metrics.DiskPercent = round1(du.UsedPercent)
	}
	if uptime, err := ghost.Uptime(); err == nil {
		metrics.UptimeSeconds = uptime
	}
	if c.proc != nil {
		if percent, err := c.proc.Percent(0); err == nil {
			metrics.ProcessCPUPercent = round1(percent)
		}
		if memory, err := c.proc.MemoryInfo(); err == nil {
			metrics.ProcessRSS = memory.RSS
		}
	}

	elapsed := 0.0
	if c.hasPrev {
		elapsed = now.Sub(c.prevAt).Seconds()
	}

	if counters, err := gnet.IOCounters(false); err == nil && len(counters) > 0 {
		if elapsed > 0 {
			metrics.NetRxRate = ioRate(int64(counters[0].BytesRecv)-int64(c.prevRx), elapsed)
			metrics.NetTxRate = ioRate(int64(counters[0].BytesSent)-int64(c.prevTx), elapsed)
		}
		metrics.NetRxTotal = counters[0].BytesRecv
		metrics.NetTxTotal = counters[0].BytesSent
		c.prevRx = counters[0].BytesRecv
		c.prevTx = counters[0].BytesSent
	}

	perNIC := map[string]gnet.IOCountersStat{}
	if counters, err := gnet.IOCounters(true); err == nil {
		for _, counter := range counters {
			perNIC[counter.Name] = counter
		}
	}
	metrics.Interfaces = collectInterfaces(perNIC, c.prevNet, elapsed)
	if len(perNIC) > 0 {
		next := make(map[string]netSample, len(perNIC))
		for name, counter := range perNIC {
			next[name] = netSample{rx: counter.BytesRecv, tx: counter.BytesSent}
		}
		c.prevNet = next
	}

	if counters, err := gdisk.IOCounters(); err == nil {
		var readBytes, writeBytes uint64
		for _, counter := range wholeDisks(counters) {
			readBytes += counter.ReadBytes
			writeBytes += counter.WriteBytes
		}
		if elapsed > 0 {
			metrics.DiskReadRate = ioRate(int64(readBytes)-int64(c.prevDiskRead), elapsed)
			metrics.DiskWriteRate = ioRate(int64(writeBytes)-int64(c.prevDiskWrite), elapsed)
		}
		c.prevDiskRead = readBytes
		c.prevDiskWrite = writeBytes
	}

	c.prevAt = now
	c.hasPrev = true

	c.mu.Lock()
	c.latest = metrics
	c.mu.Unlock()
}

func collectInterfaces(
	counters map[string]gnet.IOCountersStat,
	previous map[string]netSample,
	elapsed float64,
) []Interface {
	list, err := stdnet.Interfaces()
	if err != nil {
		return nil
	}
	// Address state is collected once per sample instead of per interface: both
	// platform sources return every address in a single call.
	flags := platformIPv6Flags()
	rows := make([]Interface, 0, len(list))
	for _, iface := range list {
		if iface.Flags&stdnet.FlagUp == 0 || iface.Flags&stdnet.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		row := Interface{Name: iface.Name, Addresses: []string{}}
		for _, addr := range addrs {
			ipnet, ok := addr.(*stdnet.IPNet)
			if !ok || ipnet.IP.IsLinkLocalUnicast() {
				continue
			}
			row.Addresses = append(row.Addresses, ipnet.String())
			if ipnet.IP.To4() != nil {
				continue
			}
			value, ok := netip.AddrFromSlice(ipnet.IP)
			if !ok {
				continue
			}
			state := lookupIPv6Flags(flags, iface.Index, value.Unmap())
			row.IPv6 = append(row.IPv6, IPv6Address{
				Address:    ipnet.String(),
				Temporary:  state.temporary,
				Deprecated: state.deprecated,
			})
		}
		if counter, ok := counters[iface.Name]; ok {
			row.RxBytes = counter.BytesRecv
			row.TxBytes = counter.BytesSent
			if prev, ok := previous[iface.Name]; ok && elapsed > 0 {
				row.RxRate = ioRate(int64(counter.BytesRecv)-int64(prev.rx), elapsed)
				row.TxRate = ioRate(int64(counter.BytesSent)-int64(prev.tx), elapsed)
			}
		}
		// 没有可用地址的接口（macOS 的 awdl0 / utun* 等）不进入列表，
		// 否则概览会被一堆只有几 KB 流量的隧道接口淹没。
		if len(row.Addresses) == 0 {
			continue
		}
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Name < rows[j].Name })
	return rows
}

// 分区号后缀的各平台形态：macOS 卷分片链（s1s1/s5）、Linux 的 p2（nvme/mmcblk）
// 与传统数字分区（sda1）。macOS 的 disk3 中数字是盘号而非分区号，不可剥离。
var (
	sliceChain = regexp.MustCompile(`(?:s\d+)+$`)
	partP      = regexp.MustCompile(`p\d+$`)
	partDigit  = regexp.MustCompile(`\d+$`)
	macWhole   = regexp.MustCompile(`disk\d+$`)
)

// diskKey extracts the physical disk identity of a device name so partitions
// and volumes on the same disk are grouped together.
func diskKey(device string) string {
	name := device
	if index := strings.LastIndexByte(name, '/'); index >= 0 {
		name = name[index+1:]
	}
	if index := strings.LastIndexByte(name, '\\'); index >= 0 {
		name = name[index+1:]
	}
	if name = sliceChain.ReplaceAllString(name, ""); macWhole.MatchString(name) {
		return name
	}
	if key := partP.ReplaceAllString(name, ""); key != name && key != "" {
		return key
	}
	if key := partDigit.ReplaceAllString(name, ""); key != "" {
		name = key
	}
	return name
}

// wholeDisks drops partition entries when the whole disk is also present, so
// the machine-wide IO total does not double count.
func wholeDisks(counters map[string]gdisk.IOCountersStat) []gdisk.IOCountersStat {
	names := make(map[string]struct{}, len(counters))
	for name := range counters {
		names[name] = struct{}{}
	}
	kept := make([]gdisk.IOCountersStat, 0, len(counters))
	for name, counter := range counters {
		if key := diskKey(name); key != name {
			if _, ok := names[key]; ok {
				continue
			}
		}
		kept = append(kept, counter)
	}
	return kept
}

// ioRate converts a cumulative byte delta into bytes per second; counter
// resets and negative deltas count as zero.
func ioRate(delta int64, elapsed float64) float64 {
	if delta <= 0 || elapsed <= 0 {
		return 0
	}
	return round1(float64(delta) / elapsed)
}

func round1(value float64) float64 {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return 0
	}
	return float64(int(value*10+0.5)) / 10
}
