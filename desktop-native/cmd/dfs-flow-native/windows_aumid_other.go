//go:build !windows

package main

func shouldSkipWindowsAUMID(selfTest bool) bool {
	return true
}

func initWindowsAUMID(bool) bool {
	return false
}
