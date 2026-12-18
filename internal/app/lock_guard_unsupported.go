//go:build !windows && !linux && !darwin && !freebsd && !netbsd && !openbsd && !dragonfly

package app

import (
	"errors"
	"os"
)

func lockRunGuard(_ *os.File) error {
	return errors.New("this platform does not support the run directory guard")
}
