package main

import (
	"context"
	"errors"
	"os/exec"
)

var errClipSandboxUnsupported = errors.New("required FFmpeg clip sandbox is only available on Linux")

func confinedClipCommand(context.Context, *exec.Cmd) (*exec.Cmd, error) {
	return nil, errClipSandboxUnsupported
}

func runConfinedClip([]string) error {
	return errClipSandboxUnsupported
}
