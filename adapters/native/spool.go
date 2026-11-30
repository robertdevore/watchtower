package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

var uploadName = regexp.MustCompile(`^\.kujo-http-upload-[a-f0-9-]{36}\.body$`)

func recoverSpool(path string) error {
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		return errors.New("unsafe Watchtower spool directory")
	}
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	cutoff := time.Now().Add(-time.Minute)
	for {
		entries, err := dir.ReadDir(256)
		for _, entry := range entries {
			if !uploadName.MatchString(entry.Name()) || !entry.Type().IsRegular() {
				continue
			}
			metadata, err := entry.Info()
			if err == nil && metadata.ModTime().Before(cutoff) {
				if err := os.Remove(filepath.Join(path, entry.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
					return errors.New("could not remove an interrupted upload")
				}
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}
