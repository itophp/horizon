//go:build !darwin && !linux

package scaffold

import (
	"errors"
	"os"
)

func renameExclusive(dir *os.File, from, to string) error {
	return errors.New("atomic no-replace directory rename is unavailable on this platform")
}
