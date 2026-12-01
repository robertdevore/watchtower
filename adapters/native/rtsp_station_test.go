package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image/jpeg"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func checkRTSPStation(t *testing.T, ctx context.Context, config sourceConfig, camera *rtspTestCamera, recovery bool) {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().(*net.TCPAddr)
	listener.Close()
	data := t.TempDir()
	env := append(os.Environ(), "WATCHTOWER_DATA="+data, fmt.Sprintf("WATCHTOWER_PORT=%d", address.Port),
		"WATCHTOWER_LAN=", "WATCHTOWER_FRAME_WORKERS=0")
	command := func(args ...string) *exec.Cmd {
		child := exec.CommandContext(ctx, "./watchtower", args...)
		child.Dir, child.Env = root, env
		return child
	}
	run := func(args ...string) []byte {
		out, err := command(args...).Output()
		if err != nil {
			t.Fatalf("watchtower %s: %v", args[0], err)
		}
		return out
	}
	start := func(args ...string) {
		child := exec.Command("./watchtower", args...)
		child.Dir, child.Env = root, env
		if err := child.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_ = child.Process.Signal(syscall.SIGTERM)
			stopped := make(chan struct{})
			go func() {
				_ = child.Wait()
				close(stopped)
			}()
			select {
			case <-stopped:
			case <-time.After(6 * time.Second):
				_ = child.Process.Kill()
				<-stopped
			}
		})
	}
	run("init")
	token, err := os.ReadFile(filepath.Join(data, "admin.token"))
	if err != nil {
		t.Fatal(err)
	}
	start("start")
	endpoint := "http://" + address.String()
	httpClient := &http.Client{Timeout: 2 * time.Second}
	call := func(path string, body io.Reader) (int, []byte) {
		method := "GET"
		if body != nil {
			method = "POST"
		}
		req, err := http.NewRequestWithContext(ctx, method, endpoint+path, body)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(token)))
		req.Header.Set("Content-Type", "application/json")
		res, err := httpClient.Do(req)
		if err != nil {
			return 0, nil
		}
		defer res.Body.Close()
		data, err := io.ReadAll(io.LimitReader(res.Body, maxFrame+1))
		if err != nil {
			t.Fatal(err)
		}
		return res.StatusCode, data
	}
	await := func(path string, expected int, check func([]byte) bool) {
		for ctx.Err() == nil {
			if status, payload := call(path, nil); status == expected && check(payload) {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatalf("station fixture did not reach %s", strings.SplitN(path, "?", 2)[0])
	}
	await("/v1/health", 200, func([]byte) bool { return true })
	probe := run("adapter-probe", "rtsp", config.Input, config.AuthFile, "--confirm")
	var observed struct{ Decoded bool }
	if json.Unmarshal(probe, &observed) != nil || !observed.Decoded {
		t.Fatal("the confirmed RTSPS probe did not decode video")
	}
	adapter := filepath.Join(t.TempDir(), "adapter.json")
	result := run("adapter-enroll", "rtsp", config.Input, "TLS camera", adapter, config.AuthFile)
	var enrolled struct {
		ID string `json:"camera_id"`
	}
	if json.Unmarshal(result, &enrolled) != nil || enrolled.ID == "" {
		t.Fatal("RTSPS source was not enrolled")
	}
	for _, change := range []string{`"action":"approve"`, `"mode":"continuous"`} {
		if status, _ := call("/v1/cameras", strings.NewReader(fmt.Sprintf(`{"id":%q,%s}`, enrolled.ID, change))); status != 200 {
			t.Fatalf("camera change failed: %d", status)
		}
	}
	start("adapter", adapter)
	recordingsPath := "/v1/recordings?camera=" + enrolled.ID
	latest := func(data []byte) string {
		var recordings struct{ Frames []struct{ ID string } }
		if json.Unmarshal(data, &recordings) != nil || len(recordings.Frames) == 0 {
			return ""
		}
		return recordings.Frames[0].ID
	}
	var frame string
	await(recordingsPath, 200, func(data []byte) bool {
		frame = latest(data)
		return frame != ""
	})
	status, playback := call("/v1/recordings/frame?id="+frame, nil)
	stored, err := os.ReadFile(filepath.Join(data, "media", frame+".jpg"))
	_, decodeErr := jpeg.Decode(bytes.NewReader(playback))
	if status != 200 || err != nil || decodeErr != nil || !bytes.Equal(playback, stored) {
		t.Fatal("retained RTSPS playback did not match a valid stored JPEG")
	}
	if recovery {
		livePath := "/v1/live?camera=" + enrolled.ID
		validLiveJPEG := func(data []byte) bool {
			_, err := jpeg.Decode(bytes.NewReader(data))
			return err == nil
		}
		await(livePath, 200, validLiveJPEG)
		connection := camera.playing.Load()
		if connection == nil {
			t.Fatal("camera fixture did not observe a playing connection")
		}
		camera.paused.Store(true)
		defer camera.paused.Store(false)
		connection.Close()
		await(livePath, 404, func([]byte) bool { return true })
		status, history := call(recordingsPath, nil)
		last := latest(history)
		if status != 200 || last == "" {
			t.Fatal("recordings became unavailable during the camera outage")
		}
		if status, historical := call("/v1/recordings/frame?id="+frame, nil); status != 200 || !bytes.Equal(historical, stored) {
			t.Fatal("the outage changed previously retained footage")
		}
		camera.paused.Store(false)
		await(recordingsPath, 200, func(data []byte) bool {
			next := latest(data)
			return next != "" && next != last
		})
		await(livePath, 200, validLiveJPEG)
		if camera.playing.Load() == connection {
			t.Fatal("the adapter did not establish a new upstream connection")
		}
	}
}
