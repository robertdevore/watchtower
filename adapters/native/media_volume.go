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

	"golang.org/x/sys/unix"
)

const mediaBindingName = ".media-volume"
const mediaMarkerName = ".watchtower-volume"

var errPublicationVolumeUnavailable = errors.New("recording volume unavailable for publication")

func publicationCategory(err error) string {
	switch {
	case errors.Is(err, errPublicationVolumeUnavailable), errors.Is(err, unix.ENOENT), errors.Is(err, unix.ENOTDIR):
		return "volume_unavailable"
	case errors.Is(err, unix.ENOSPC), errors.Is(err, unix.EDQUOT):
		return "space_exhausted"
	case errors.Is(err, unix.EROFS):
		return "read_only"
	case errors.Is(err, unix.EACCES), errors.Is(err, unix.EPERM):
		return "permission_denied"
	case errors.Is(err, unix.EEXIST):
		return "destination_exists"
	case errors.Is(err, unix.EIO):
		return "io_error"
	default:
		return "unclassified"
	}
}

func readMediaMarker(file *os.File) (string, error) {
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		return "", errors.New("media identity must be a private regular file")
	}
	data, err := io.ReadAll(io.LimitReader(file, 65))
	if err != nil || !validDigest(string(data)) {
		return "", errors.New("invalid media identity")
	}
	return string(data), nil
}

func mediaBinding(root string) (string, error) {
	file, err := readPrivate(filepath.Join(root, mediaBindingName))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer file.Close()
	return readMediaMarker(file)
}

func openMedia(root, expected string) (*os.File, error) {
	path := filepath.Join(root, "media")
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, errors.New("recording volume unavailable")
	}
	directory := os.NewFile(uintptr(fd), path)
	info, err := directory.Stat()
	if err != nil || info.Mode().Perm() != 0700 {
		directory.Close()
		return nil, errors.New("recording volume must have mode 0700")
	}
	if expected == "" {
		var marker unix.Stat_t
		err := unix.Fstatat(fd, mediaMarkerName, &marker, unix.AT_SYMLINK_NOFOLLOW)
		if !errors.Is(err, unix.ENOENT) {
			directory.Close()
			return nil, errors.New("recording volume has an unexpected identity")
		}
	} else {
		markerFD, err := unix.Openat(fd, mediaMarkerName, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
		if err != nil {
			directory.Close()
			return nil, errors.New("bound recording volume unavailable")
		}
		marker := os.NewFile(uintptr(markerFD), mediaMarkerName)
		actual, err := readMediaMarker(marker)
		marker.Close()
		if err != nil || actual != expected {
			directory.Close()
			return nil, errors.New("recording volume identity mismatch")
		}
	}
	return directory, nil
}

func confirmMedia(root, expected string, original *os.File) error {
	binding, err := mediaBinding(root)
	if err != nil {
		return err
	}
	if binding != expected {
		return errors.New("recording volume binding changed during operation")
	}
	directory, err := openMedia(root, expected)
	if err != nil {
		return err
	}
	defer directory.Close()
	before, beforeErr := original.Stat()
	after, afterErr := directory.Stat()
	if beforeErr != nil || afterErr != nil || !os.SameFile(before, after) {
		return errors.New("recording volume changed during operation")
	}
	return nil
}

func bindMedia(runtime, root string) error {
	lock, err := lockStation(root)
	if err != nil {
		return err
	}
	defer lock.Close()
	if admin, err := readPrivate(filepath.Join(root, "admin.token")); err != nil {
		return errors.New("initialize the Watchtower station before binding its recording volume")
	} else {
		admin.Close()
	}
	expected, err := mediaBinding(root)
	if err != nil {
		return err
	}
	directory, err := openMedia(root, expected)
	if err != nil {
		return err
	}
	defer directory.Close()
	if expected != "" {
		return nil
	}
	database, err := stationDatabase(root)
	if err != nil {
		if _, missing := os.Lstat(filepath.Join(root, databaseName)); !errors.Is(missing, os.ErrNotExist) {
			return err
		}
		if entries, err := directory.ReadDir(1); len(entries) != 0 || !errors.Is(err, io.EOF) {
			return errors.New("a new recording volume must be empty")
		}
	} else {
		report, err := walkMedia(context.Background(), runtime, "station-index", database, directory, "", false, 0, false)
		if err != nil {
			return err
		}
		if !report.healthy() {
			return errors.New("recording volume discrepancies must be reconciled before binding")
		}
	}
	if err := confirmMedia(root, expected, directory); err != nil {
		return err
	}
	var nonce [32]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return err
	}
	identity := hex.EncodeToString(nonce[:])
	fd, err := unix.Openat(int(directory.Fd()), mediaMarkerName, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC, 0600)
	if err != nil {
		return err
	}
	marker := os.NewFile(uintptr(fd), mediaMarkerName)
	defer marker.Close()
	ready := false
	defer func() {
		if !ready {
			_ = unix.Unlinkat(int(directory.Fd()), mediaMarkerName, 0)
		}
	}()
	if _, err := marker.WriteString(identity); err != nil {
		return err
	}
	if err := marker.Sync(); err != nil {
		return err
	}
	if err := directory.Sync(); err != nil {
		return err
	}
	stage, err := os.CreateTemp(root, ".bind-media-")
	if err != nil {
		return err
	}
	defer os.Remove(stage.Name())
	defer stage.Close()
	if _, err := stage.WriteString(identity); err != nil {
		return err
	}
	if err := stage.Sync(); err != nil {
		return err
	}
	if err := renameWithoutReplacement(stage.Name(), filepath.Join(root, mediaBindingName)); err != nil {
		return err
	}
	ready = true
	return syncPaths(root)
}

func publishVolumeFrame(root, id string, input io.Reader) error {
	if !frameID.MatchString(id) {
		return errors.New("invalid recording id")
	}
	expected, err := mediaBinding(root)
	if err != nil || expected == "" {
		return errPublicationVolumeUnavailable
	}
	directory, err := openMedia(root, expected)
	if err != nil {
		return errPublicationVolumeUnavailable
	}
	defer directory.Close()
	data, err := io.ReadAll(io.LimitReader(input, maxFrame+1))
	if err != nil || len(data) == 0 || len(data) > maxFrame {
		return errors.New("invalid recording size")
	}
	return publishRecording(directory, id, data)
}

func publishRecording(directory *os.File, id string, data []byte) error {
	base := int(directory.Fd())
	temporary := "." + id + ".tmp"
	fd, err := unix.Openat(base, temporary, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC, 0600)
	if err != nil {
		return err
	}
	defer unix.Unlinkat(base, temporary, 0)
	file := os.NewFile(uintptr(fd), temporary)
	defer file.Close()
	if err := file.Chmod(0600); err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := unix.Linkat(base, temporary, base, id+".jpg", 0); err != nil {
		return err
	}
	if err := unix.Unlinkat(base, temporary, 0); err != nil {
		return err
	}
	return directory.Sync()
}

func purgeRecordingBatch(root string, input io.Reader, output io.Writer) error {
	var ids []string
	data, err := io.ReadAll(io.LimitReader(input, 8193))
	if err != nil || len(data) > 8192 || json.Unmarshal(data, &ids) != nil || len(ids) > 256 {
		return errors.New("invalid recording removal batch")
	}
	for _, id := range ids {
		if !frameID.MatchString(id) {
			return errors.New("invalid recording id")
		}
	}
	expected, err := mediaBinding(root)
	if err != nil {
		return err
	}
	directory, err := openMedia(root, expected)
	if err != nil {
		return err
	}
	defer directory.Close()
	removed := []string{}
	for _, id := range ids {
		if err := unix.Unlinkat(int(directory.Fd()), id+".jpg", 0); err == nil || errors.Is(err, unix.ENOENT) {
			removed = append(removed, id)
		}
	}
	if len(removed) > 0 {
		if err := directory.Sync(); err != nil {
			return err
		}
	}
	return json.NewEncoder(output).Encode(removed)
}
