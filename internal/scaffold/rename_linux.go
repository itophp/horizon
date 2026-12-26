package scaffold

import (
	"golang.org/x/sys/unix"
	"os"
)

func renameExclusive(dir *os.File, from, to string) error {
	fd := int(dir.Fd())
	return unix.Renameat2(fd, from, fd, to, unix.RENAME_NOREPLACE)
}
