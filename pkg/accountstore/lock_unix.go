//go:build !windows

package accountstore

import (
	"golang.org/x/sys/unix"
	"os"
)

func lockAccounts(file *os.File, exclusive bool) error {
	mode := unix.LOCK_SH
	if exclusive {
		mode = unix.LOCK_EX
	}
	return unix.Flock(int(file.Fd()), mode|unix.LOCK_NB)
}
