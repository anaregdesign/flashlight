//go:build linux || darwin

package tarpstore

import (
	"math"
	"syscall"
)

type filesystemID = syscall.Fsid

func readFilesystemSpace(dir string) (filesystemSpace, error) {
	var fs syscall.Statfs_t
	if err := syscall.Statfs(dir, &fs); err != nil {
		return filesystemSpace{}, err
	}
	space := filesystemSpace{id: fs.Fsid}
	if fs.Bavail <= 0 || fs.Bsize <= 0 {
		return space, nil
	}
	blocks, blockSize := uint64(fs.Bavail), uint64(fs.Bsize)
	if blocks > math.MaxUint64/blockSize {
		space.available = math.MaxUint64
	} else {
		space.available = blocks * blockSize
	}
	return space, nil
}
