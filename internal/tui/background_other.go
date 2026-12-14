//go:build !unix

package tui

func queryBackground() (r, g, b int, ok bool) { return 0, 0, 0, false }
