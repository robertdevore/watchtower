package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"

	"golang.org/x/sys/unix"
)

const recoveryDirectory = ".watchtower-recovery"
const recoveryBatchLimit = 256

var interruptedRecording = regexp.MustCompile(`^\.(?:kujo-private-[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}|[A-Za-z0-9_-]{22})\.tmp$`)

type recoveryReport struct {
	Schema     string        `json:"schema"`
	Batch      string        `json:"batch,omitempty"`
	Moved      []string      `json:"moved"`
	Before     storageReport `json:"media_before"`
	Unresolved int64         `json:"unresolved"`
}

func privateRecoveryDirectory(entry os.DirEntry) bool {
	info, err := entry.Info()
	return err == nil && info.IsDir() && info.Mode().Perm() == 0700
}

func recoverableEntry(entry os.DirEntry) bool {
	info, err := entry.Info()
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm() == 0600 && info.Size() <= maxFrame
}

func recoveryDirectoryAt(parent int, name string) (*os.File, error) {
	fd, err := unix.Openat(parent, name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil || uint32(stat.Mode)&0777 != 0700 || stat.Uid != uint32(os.Geteuid()) {
		unix.Close(fd)
		return nil, errors.New("recovery directory must be owned by the station and have mode 0700")
	}
	return os.NewFile(uintptr(fd), name), nil
}

func newRecoveryBatch(media *os.File) (*os.File, string, error) {
	base := int(media.Fd())
	if err := unix.Mkdirat(base, recoveryDirectory, 0700); err != nil && !errors.Is(err, unix.EEXIST) {
		return nil, "", err
	}
	recovery, err := recoveryDirectoryAt(base, recoveryDirectory)
	if err != nil {
		return nil, "", err
	}
	defer recovery.Close()
	if err := media.Sync(); err != nil {
		return nil, "", err
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return nil, "", err
	}
	name := hex.EncodeToString(nonce[:])
	parent := int(recovery.Fd())
	if err := unix.Mkdirat(parent, name, 0700); err != nil {
		return nil, "", err
	}
	if err := recovery.Sync(); err != nil {
		return nil, "", err
	}
	batch, err := recoveryDirectoryAt(parent, name)
	return batch, filepath.Join("media", recoveryDirectory, name), err
}

func quarantineRecording(source, destination int, name string) error {
	fd, err := unix.Openat(source, name, unix.O_RDWR|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	file := os.NewFile(uintptr(fd), name)
	defer file.Close()
	var opened, path unix.Stat_t
	if err := unix.Fstat(fd, &opened); err != nil || uint32(opened.Mode)&(unix.S_IFMT|0777) != (unix.S_IFREG|0600) ||
		opened.Uid != uint32(os.Geteuid()) || opened.Size > maxFrame {
		return errors.New("leftover recording is not a bounded private file")
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := unix.Fstatat(source, name, &path, unix.AT_SYMLINK_NOFOLLOW); err != nil || path.Ino != opened.Ino || path.Dev != opened.Dev {
		return errors.New("leftover recording changed during reconciliation")
	}
	return renameRelativeWithoutReplacement(source, name, destination, name)
}

func reconcileMedia(runtime, root string, output io.Writer) error {
	lock, err := lockStation(root)
	if err != nil {
		return err
	}
	defer lock.Close()
	database, err := stationDatabase(root)
	if err != nil {
		return err
	}
	expected, err := mediaBinding(root)
	if err != nil {
		return err
	}
	media, err := openMedia(root, expected)
	if err != nil {
		return err
	}
	defer media.Close()
	before, err := walkMedia(context.Background(), runtime, "station-index", database, media.Name(), "", false, 0, expected != "")
	if err != nil {
		return err
	}
	current, err := openMedia(root, expected)
	if err != nil {
		return err
	}
	defer current.Close()
	originalInfo, origErr := media.Stat()
	currentInfo, curErr := current.Stat()
	if origErr != nil || curErr != nil || !os.SameFile(originalInfo, currentInfo) {
		return errors.New("recording volume changed during reconciliation")
	}
	report := recoveryReport{Schema: "watchtower.storage-reconcile/v1", Before: before, Moved: []string{}}
	var operationErr error
	if len(before.leftovers) > 0 {
		batch, name, err := newRecoveryBatch(media)
		operationErr = err
		if err == nil {
			defer batch.Close()
			report.Batch = name
			for _, leftover := range before.leftovers {
				if err := quarantineRecording(int(media.Fd()), int(batch.Fd()), leftover); err != nil {
					operationErr = err
					continue
				}
				report.Moved = append(report.Moved, leftover)
			}
			operationErr = errors.Join(operationErr, batch.Sync(), media.Sync())
		}
	}
	report.Unresolved = before.Missing + before.Changed + before.Unindexed + before.Interrupted + before.Unknown - int64(len(report.Moved))
	if err := json.NewEncoder(output).Encode(report); err != nil {
		return err
	}
	if operationErr != nil {
		return operationErr
	}
	if report.Unresolved != 0 {
		return errors.New("recording discrepancies remain")
	}
	return nil
}
