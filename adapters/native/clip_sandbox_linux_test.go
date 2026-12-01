package main

import (
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"

	"golang.org/x/sys/unix"
)

func TestClipSandbox(t *testing.T) {
	if len(os.Args) == 5 && os.Args[2] == "clip-sandbox-probe" {
		port, err := strconv.Atoi(os.Args[4])
		if err != nil {
			t.Fatal(err)
		}
		probeClipSandbox(t, os.Args[3], port)
		return
	}
	abi, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, 0, 0, unix.LANDLOCK_CREATE_RULESET_VERSION)
	if errno != 0 || abi < 4 {
		t.Skipf("Landlock ABI 4 required for this test (ABI %d, errno %v)", abi, errno)
	}
	root := t.TempDir()
	stage := filepath.Join(root, "stage")
	if err := os.Mkdir(stage, 0700); err != nil {
		t.Fatal(err)
	}
	neighbor := filepath.Join(root, "neighbor")
	for _, name := range []string{neighbor, filepath.Join(stage, "frame.jpg"), filepath.Join(stage, "clip.mp4")} {
		if err := os.WriteFile(name, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
	command := exec.Command(program, "-test.run=^TestClipSandbox$", "clip-sandbox-probe", neighbor, port)
	command.Dir = stage
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("clip sandbox probe failed: %v\n%s", err, output)
	}
}

func probeClipSandbox(t *testing.T, neighbor string, port int) {
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	runtime.LockOSThread()
	if err := restrictFFmpegProcess(program, "clip", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadFile("frame.jpg"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("clip.mp4", []byte("output"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadFile(neighbor); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("neighbor read returned %v", err)
	}
	for _, name := range []string{neighbor, "frame.jpg", "extra"} {
		if err := os.WriteFile(name, []byte("denied"), 0600); !errors.Is(err, os.ErrPermission) {
			t.Fatalf("write to %s returned %v", name, err)
		}
	}
	socket, err := unix.Socket(unix.AF_INET, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(socket)
	loopback := unix.SockaddrInet4{Addr: [4]byte{127, 0, 0, 1}}
	if err := unix.Bind(socket, &loopback); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("TCP bind returned %v", err)
	}
	loopback.Port = port
	if err := unix.Connect(socket, &loopback); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("TCP connect returned %v", err)
	}
}
