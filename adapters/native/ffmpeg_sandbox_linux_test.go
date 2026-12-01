package main

import (
	"bytes"
	"context"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	// The decoder re-execs its own binary. Dispatch the production launcher
	// when the binary running the fixture is the Go test executable.
	if len(os.Args) >= 6 && os.Args[1] == "ffmpeg-sandbox" {
		if runConfinedFFmpeg(os.Args[2:]) != nil {
			os.Exit(ffmpegSandboxFailure)
		}
	}
	os.Exit(m.Run())
}

func TestConfinedFileSource(t *testing.T) {
	if os.Getenv("WATCHTOWER_SOURCE_SANDBOX") != "required" {
		t.Skip("enable with WATCHTOWER_SOURCE_SANDBOX=required on Linux with FFmpeg and Landlock")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	input := filepath.Join(t.TempDir(), "fixture.mp4")
	cmd := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi",
		"-i", "color=blue:s=320x240", "-t", "1", "-c:v", "libx264", input)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("create fixture: %v %s", err, output)
	}
	args, err := (sourceConfig{Kind: "file", Input: input}).ffmpegArgs()
	if err != nil {
		t.Fatal(err)
	}
	delivered, err := pullMJPEGInput(ctx, args, nil, "file", input, func(frame []byte) (bool, error) {
		capture, err := jpeg.DecodeConfig(bytes.NewReader(frame))
		return err == nil && capture.Width == 640 && capture.Height == 480, err
	})
	if err != nil || delivered == 0 {
		t.Fatalf("confined file source delivered %d frames: %v", delivered, err)
	}
}
