package main

import (
	"encoding/json"
	"errors"
	"io"
	"math"

	"golang.org/x/sys/unix"
)

type filesystemCapacity struct {
	Total     int64 `json:"total_bytes"`
	Used      int64 `json:"used_bytes"`
	Available int64 `json:"available_bytes"`
	ReadOnly  bool  `json:"read_only"`
}

func filesystemUsage(root string, output io.Writer) error {
	expected, err := mediaBinding(root)
	if err != nil {
		return err
	}
	directory, err := openMedia(root, expected)
	if err != nil {
		return err
	}
	defer directory.Close()
	var stat unix.Statfs_t
	if err := unix.Fstatfs(int(directory.Fd()), &stat); err != nil {
		return err
	}
	blockSize, readOnly := filesystemParameters(stat)
	if blockSize == 0 || stat.Blocks == 0 || stat.Blocks > math.MaxInt64/blockSize || stat.Bfree > stat.Blocks {
		return errors.New("invalid recording filesystem counters")
	}
	available := stat.Bavail
	if available > stat.Bfree {
		// Some filesystems expose a negative available count as unsigned.
		available = 0
	}
	return json.NewEncoder(output).Encode(filesystemCapacity{
		Total: int64(stat.Blocks * blockSize), Used: int64((stat.Blocks - stat.Bfree) * blockSize),
		Available: int64(available * blockSize), ReadOnly: readOnly,
	})
}
