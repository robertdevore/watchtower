package main

import "golang.org/x/sys/unix"

func filesystemParameters(stat unix.Statfs_t) (uint64, bool) {
	const readOnly = 1 // ST_RDONLY from Linux statfs.
	blockSize := max(int64(0), int64(stat.Bsize))
	if stat.Frsize > 0 {
		blockSize = int64(stat.Frsize)
	}
	return uint64(blockSize), stat.Flags&readOnly != 0
}
