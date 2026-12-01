package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

func matchingRecording(file *os.File, expected indexEntry) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(file, expected.Bytes+1))
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	if int64(len(data)) != expected.Bytes || hex.EncodeToString(sum[:]) != expected.Digest {
		return nil, nil
	}
	return data, nil
}

func repairRecording(runtime, root, backup, id string, output io.Writer) error {
	if !frameID.MatchString(id) {
		return errors.New("invalid recording id")
	}
	lock, err := lockStation(root)
	if err != nil {
		return err
	}
	defer lock.Close()
	database, err := stationDatabase(root)
	if err != nil {
		return err
	}
	var expected indexEntry
	err = scanRecordingIndex(context.Background(), runtime, "station-index", database, func(row indexEntry) error {
		if row.ID == id && row.Purge != 1 {
			expected = row
		}
		return nil
	})
	if err != nil {
		return err
	}
	if expected.ID == "" {
		return errors.New("recording is not indexed by this station")
	}
	if _, err := readBackup(runtime, backup, ""); err != nil {
		return err
	}
	name := id + ".jpg"
	source, err := readPrivate(filepath.Join(backup, "media", name))
	if err != nil {
		return err
	}
	defer source.Close()
	data, err := matchingRecording(source, expected)
	if err != nil {
		return err
	}
	if data == nil {
		return errors.New("backup recording disagrees with the current index")
	}
	identity, err := mediaBinding(root)
	if err != nil {
		return err
	}
	media, err := openMedia(root, identity)
	if err != nil {
		return err
	}
	defer media.Close()
	result := map[string]string{"schema": "watchtower.storage-repair/v1", "frame_id": id, "status": "restored"}
	base := int(media.Fd())
	fd, err := unix.Openat(base, name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if err == nil {
		current := os.NewFile(uintptr(fd), name)
		defer current.Close()
		info, err := current.Stat()
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() > maxFrame {
			return errors.New("existing recording is not a bounded private file")
		}
		valid, err := matchingRecording(current, expected)
		if err != nil {
			return err
		}
		if valid != nil {
			result["status"] = "already_verified"
			return json.NewEncoder(output).Encode(result)
		}
		batch, path, err := newRecoveryBatch(media)
		if err != nil {
			return err
		}
		defer batch.Close()
		if err := quarantineRecording(base, int(batch.Fd()), name); err != nil {
			return err
		}
		result["previous_file"] = filepath.Join(path, name)
		if err := errors.Join(batch.Sync(), media.Sync()); err != nil {
			result["status"] = "sync_failed"
			return errors.Join(err, json.NewEncoder(output).Encode(result))
		}
	} else if !errors.Is(err, unix.ENOENT) {
		return err
	}
	if err := publishRecording(media, id, data); err != nil {
		result["status"] = "publish_failed"
		return errors.Join(err, json.NewEncoder(output).Encode(result))
	}
	return json.NewEncoder(output).Encode(result)
}
