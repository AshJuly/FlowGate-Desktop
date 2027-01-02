//go:build !windows

package main

func supportsMicaBackdrop() bool {
	return false
}
