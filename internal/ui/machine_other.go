//go:build !darwin

package ui

// readMachineOS reads what /proc doesn't have: nothing, off a Mac.
func readMachineOS(*machineMsg) {}
