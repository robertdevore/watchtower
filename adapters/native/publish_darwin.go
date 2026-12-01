package main

import "golang.org/x/sys/unix"

func renameWithoutReplacement(from, to string) error {
	return unix.RenamexNp(from, to, unix.RENAME_EXCL)
}

func renameRelativeWithoutReplacement(fromDir int, from string, toDir int, to string) error {
	return unix.RenameatxNp(fromDir, from, toDir, to, unix.RENAME_EXCL)
}
