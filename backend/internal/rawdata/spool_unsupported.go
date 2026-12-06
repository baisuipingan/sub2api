//go:build !linux && !darwin

package rawdata

import (
	"errors"
	"os"
)

func lockSpool(*os.File) error {
	return errors.New("private Rawdata spool is unsupported on this operating system")
}

func diskAvailable(string, int64) bool { return false }
