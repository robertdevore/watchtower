package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

type clipFrame struct {
	ID         string `json:"id"`
	ReceivedAt int64  `json:"received_at"`
	Digest     string `json:"digest"`
	Bytes      int64  `json:"bytes"`
}

var frameID = regexp.MustCompile(`^[a-zA-Z0-9_-]{22}$`)

const ffmpegSandboxFailure = 125

const browserClipLimit = 6 << 20

func browserClip(root string) error {
	spool := filepath.Join(root, "spool")
	if err := privateDirectory(spool); err != nil {
		return err
	}
	fd, err := syscall.Open(filepath.Join(spool, ".browser-clip.lock"),
		syscall.O_CREAT|syscall.O_RDWR|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0600)
	if err != nil {
		return err
	}
	lock := os.NewFile(uintptr(fd), "browser clip lock")
	defer lock.Close()
	info, err := lock.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		return errors.New("unsafe browser clip lock")
	}
	if err := syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return errors.New("clip_render_busy")
		}
		return err
	}

	// The lock makes it safe to remove scratch space left by an interrupted render.
	work := filepath.Join(spool, ".watchtower-browser-clip")
	if err := os.RemoveAll(work); err != nil {
		return err
	}
	if err := os.Mkdir(work, 0700); err != nil {
		return err
	}
	defer os.RemoveAll(work)
	destination := filepath.Join(work, "clip.mp4")
	if err := renderClip(filepath.Join(root, "media"), destination, 25*time.Second); err != nil {
		return err
	}
	info, err = os.Stat(destination)
	if err != nil {
		return err
	}
	if info.Size() <= 0 || info.Size() > browserClipLimit {
		return errors.New("clip_output_too_large")
	}
	data, err := os.ReadFile(destination)
	if err != nil {
		return err
	}
	_, err = io.WriteString(os.Stdout, base64.StdEncoding.EncodeToString(data))
	return err
}

func clip(root, destination string) error {
	return renderClip(root, destination, 90*time.Second)
}

func renderClip(root, destination string, timeout time.Duration) error {
	sandbox := os.Getenv("WATCHTOWER_CLIP_SANDBOX")
	if sandbox != "" && sandbox != "required" {
		return errors.New("WATCHTOWER_CLIP_SANDBOX must be unset or required")
	}
	if !filepath.IsAbs(destination) || filepath.Ext(destination) != ".mp4" {
		return errors.New("clip destination must be an absolute MP4 path")
	}
	if _, err := os.Lstat(destination); !errors.Is(err, os.ErrNotExist) {
		return errors.New("clip destination already exists or is inaccessible")
	}
	var sequence []clipFrame
	if json.NewDecoder(io.LimitReader(os.Stdin, 1<<20)).Decode(&sequence) != nil || len(sequence) < 2 || len(sequence) > 250 {
		return errors.New("clip requires between 2 and 250 recorded frames")
	}
	dir, err := os.MkdirTemp(filepath.Dir(destination), ".watchtower-clip-")
	if err != nil {
		return errors.New("could not stage clip in the destination directory")
	}
	defer os.RemoveAll(dir)
	var manifest strings.Builder
	manifest.WriteString("ffconcat version 1.0\n")
	for i, frame := range sequence {
		name := fmt.Sprintf("%04d.jpg", i)
		if err := copyVerifiedFrame(root, filepath.Join(dir, name), frame); err != nil {
			return err
		}
		fmt.Fprintf(&manifest, "file %s\n", name)
		if i+1 < len(sequence) {
			delta := sequence[i+1].ReceivedAt - frame.ReceivedAt
			if delta <= 0 || delta > 5000 {
				return errors.New("selected range contains a recording gap or non-monotonic timestamps")
			}
			fmt.Fprintf(&manifest, "duration %.3f\n", float64(delta)/1000)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "frames.txt"), []byte(manifest.String()), 0600); err != nil {
		return err
	}
	output := filepath.Join(dir, "clip.mp4")
	file, err := os.OpenFile(output, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	process := exec.CommandContext(ctx, "ffmpeg", "-hide_banner", "-nostdin", "-loglevel", "error", "-y",
		"-safe", "1", "-f", "concat", "-protocol_whitelist", "file,pipe", "-i", "frames.txt",
		"-vf", "fps=10:eof_action=pass,scale=640:480:force_original_aspect_ratio=decrease,pad=640:480:(ow-iw)/2:(oh-ih)/2",
		"-pix_fmt", "yuv420p", "-c:v", "libx264", "-threads", "2", "-movflags", "+faststart", "clip.mp4")
	process.Dir = dir
	process.Env = []string{"PATH=" + os.Getenv("PATH"), "LC_ALL=C"}
	if sandbox == "required" {
		process, err = confinedFFmpegCommand(ctx, process, "clip", "")
		if err != nil {
			return err
		}
	}
	if err := process.Run(); err != nil {
		var exit *exec.ExitError
		if sandbox == "required" && errors.As(err, &exit) && exit.ExitCode() == ffmpegSandboxFailure {
			return errors.New("required FFmpeg clip sandbox could not be applied")
		}
		return errors.New("FFmpeg could not render the selected clip")
	}
	info, err := os.Lstat(output)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return errors.New("FFmpeg did not produce a clip")
	}
	if err := os.Chmod(output, 0600); err != nil {
		return err
	}
	return os.Link(output, destination)
}

func copyVerifiedFrame(root, target string, frame clipFrame) error {
	if !frameID.MatchString(frame.ID) || frame.Bytes <= 0 || frame.Bytes > maxFrame {
		return errors.New("invalid frame receipt")
	}
	input, err := os.Open(filepath.Join(root, frame.ID+".jpg"))
	if err != nil {
		return errors.New("a selected frame is no longer available")
	}
	defer input.Close()
	info, err := input.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != frame.Bytes {
		return errors.New("frame size differs from its receipt")
	}
	output, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	digest := sha256.New()
	n, readErr := io.Copy(io.MultiWriter(output, digest), io.LimitReader(input, maxFrame+1))
	writeErr := output.Close()
	if readErr != nil || writeErr != nil || n != frame.Bytes || frame.Digest != hex.EncodeToString(digest.Sum(nil)) {
		return errors.New("frame differs from its receipt")
	}
	return nil
}
