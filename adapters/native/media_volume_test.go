package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestBackupPinsOpenedRecordingDirectory(t *testing.T) {
	root := t.TempDir()
	media := filepath.Join(root, "media")
	name := "AAAAAAAAAAAAAAAAAAAAAA.jpg"
	identity := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if err := os.WriteFile(filepath.Join(root, mediaBindingName), []byte(identity), 0600); err != nil {
		t.Fatal(err)
	}
	makeVolume := func(contents string) {
		t.Helper()
		if err := os.Mkdir(media, 0700); err != nil {
			t.Fatal(err)
		}
		for file, text := range map[string]string{mediaMarkerName: identity, name: contents} {
			if err := os.WriteFile(filepath.Join(media, file), []byte(text), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	makeVolume("original")
	directory, err := openMedia(root, identity)
	if err != nil {
		t.Fatal(err)
	}
	defer directory.Close()
	if err := confirmMedia(root, identity, directory); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(media, filepath.Join(root, "prior")); err != nil {
		t.Fatal(err)
	}
	makeVolume("replaced")
	copied := filepath.Join(root, "copy.jpg")
	sum, err := receiveRecording(directory, name, copied, 8)
	if err != nil || sum.Bytes != 8 || sum.Digest != fmt.Sprintf("%x", sha256.Sum256([]byte("original"))) {
		t.Fatalf("recording read returned %v, %v", sum, err)
	}
	if data, err := os.ReadFile(copied); err != nil || string(data) != "original" {
		t.Fatalf("copy returned %q, %v", data, err)
	}
	if err := confirmMedia(root, identity, directory); err == nil {
		t.Fatal("replacement recording directory was accepted")
	}
}

func TestPublicationCategoryUsesBoundedCodes(t *testing.T) {
	cases := []struct {
		err  error
		want string
	}{
		{errPublicationVolumeUnavailable, "volume_unavailable"},
		{unix.ENOSPC, "space_exhausted"},
		{unix.EDQUOT, "space_exhausted"},
		{unix.EROFS, "read_only"},
		{unix.EACCES, "permission_denied"},
		{unix.EEXIST, "destination_exists"},
		{unix.EIO, "io_error"},
		{errors.New("unexpected detail"), "unclassified"},
	}
	for _, test := range cases {
		wrapped := &os.PathError{Op: "write", Path: "/private/fixture", Err: test.err}
		if got := publicationCategory(wrapped); got != test.want {
			t.Errorf("category = %q, want %q", got, test.want)
		}
	}
}
