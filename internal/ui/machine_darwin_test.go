//go:build darwin

package ui

import "testing"

func TestVMFree(t *testing.T) {
	out := `Mach Virtual Memory Statistics: (page size of 16384 bytes)
Pages free:                               10.
Pages active:                            500.
Pages inactive:                           20.
Pages speculative:                         5.
Pages purgeable:                           1.
`
	if got, want := vmFree(out), uint64(36*16384); got != want {
		t.Errorf("vmFree = %d, want %d", got, want)
	}
}

func TestReadMachineMac(t *testing.T) {
	r := readMachine().(machineMsg)
	if !r.m.Read || r.m.MemTotal == 0 || r.m.MemUsed > r.m.MemTotal || r.m.Up <= 0 || !r.hasCPU {
		t.Errorf("read %+v", r)
	}
}
