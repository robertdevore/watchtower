package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
)

func lockStation(root string) (*os.File, error) {
	if err := privateDirectory(root); err != nil {
		return nil, err
	}
	fd, err := syscall.Open(filepath.Join(root, ".station.lock"), syscall.O_CREAT|syscall.O_RDWR|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0600)
	if err != nil {
		return nil, errors.New("could not open station lock")
	}
	file := os.NewFile(uintptr(fd), "station lock")
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		file.Close()
		return nil, errors.New("unsafe station lock")
	}
	if err := syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errors.New("station data is in use; stop the station before operating on it")
		}
		return nil, errors.New("station locking is unavailable on this volume")
	}
	return file, nil
}

func runStation(root string, argv []string) error {
	lock, err := lockStation(root)
	if err != nil {
		return err
	}
	defer lock.Close()
	bash, err := exec.LookPath("bash")
	if err != nil {
		return err
	}
	descriptor, err := syscall.Dup(int(lock.Fd()))
	if err != nil {
		return err
	}
	defer syscall.Close(descriptor)
	if err := os.Setenv("WATCHTOWER_LOCK_FD", strconv.Itoa(descriptor)); err != nil {
		return err
	}
	return syscall.Exec(bash, append([]string{bash}, argv...), os.Environ())
}
