package main

import "golang.org/x/sys/unix"

func filesystemParameters(stat unix.Statfs_t) (uint64, bool) {
	return uint64(stat.Bsize), stat.Flags&unix.MNT_RDONLY != 0
}
