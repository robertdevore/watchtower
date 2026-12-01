package main

import (
	"context"
	"errors"
	"os/exec"
)

var errFFmpegSandboxUnsupported = errors.New("required FFmpeg sandbox is only available on Linux")

func confinedFFmpegCommand(context.Context, *exec.Cmd, string, string) (*exec.Cmd, error) {
	return nil, errFFmpegSandboxUnsupported
}

func runConfinedFFmpeg([]string) error {
	return errFFmpegSandboxUnsupported
}
