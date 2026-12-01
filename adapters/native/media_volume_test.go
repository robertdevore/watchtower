package main

import (
	"errors"
	"os"
	"testing"

	"golang.org/x/sys/unix"
)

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
