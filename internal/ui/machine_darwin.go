//go:build darwin

package ui

import (
	"encoding/binary"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// readMachineOS reads a Mac, which has no /proc: the load, memory and
// uptime from sysctl and vm_stat, the CPU's share from ps (macOS keeps no
// running CPU times a program can read without cgo).
func readMachineOS(r *machineMsg) {
	// struct loadavg { uint32 ldavg[3]; long fscale; }
	if b, err := unix.SysctlRaw("vm.loadavg"); err == nil && len(b) >= 24 {
		scale := float64(binary.LittleEndian.Uint64(b[16:24]))
		for n := range 3 {
			r.m.Load[n] = float64(binary.LittleEndian.Uint32(b[4*n:])) / scale
		}
		r.m.Read = true
	}
	if tv, err := unix.SysctlTimeval("kern.boottime"); err == nil {
		r.m.Up = time.Since(time.Unix(tv.Unix())).Truncate(time.Second)
	}
	if total, err := unix.SysctlUint64("hw.memsize"); err == nil {
		r.m.MemTotal = total
		if out, err := exec.Command("vm_stat").Output(); err == nil {
			r.m.MemUsed = total - min(vmFree(string(out)), total)
		}
	}
	if out, err := exec.Command("ps", "-A", "-o", "%cpu=").Output(); err == nil && r.m.Cores > 0 {
		sum := 0.0
		for _, f := range strings.Fields(string(out)) {
			v, _ := strconv.ParseFloat(f, 64)
			sum += v
		}
		r.cpu, r.hasCPU = min(sum/100/float64(r.m.Cores), 1), true
	}
}

var (
	pageSizeRe = regexp.MustCompile(`page size of (\d+) bytes`)
	vmLineRe   = regexp.MustCompile(`(?m)^Pages (free|inactive|speculative|purgeable):\s+(\d+)\.`)
)

// vmFree is the memory vm_stat says can be had: free, inactive,
// speculative and purgeable pages.
func vmFree(s string) uint64 {
	page := uint64(4096)
	if m := pageSizeRe.FindStringSubmatch(s); m != nil {
		page, _ = strconv.ParseUint(m[1], 10, 64)
	}
	var n uint64
	for _, m := range vmLineRe.FindAllStringSubmatch(s, -1) {
		v, _ := strconv.ParseUint(m[2], 10, 64)
		n += v
	}
	return n * page
}
