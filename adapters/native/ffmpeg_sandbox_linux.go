package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"unsafe"

	"golang.org/x/sys/unix"
)

const landlockRuleNetPort = 2 // LANDLOCK_RULE_NET_PORT from linux/landlock.h.

type landlockNetPortAttr struct {
	allowedAccess uint64
	port          uint64
}

func confinedFFmpegCommand(ctx context.Context, ffmpeg *exec.Cmd, profile, source string) (*exec.Cmd, error) {
	if ffmpeg.Err != nil {
		return nil, errors.New("could not locate FFmpeg for the required sandbox")
	}
	program, err := os.Executable()
	if err != nil {
		return nil, errors.New("could not locate the FFmpeg sandbox launcher")
	}
	args := append([]string{"ffmpeg-sandbox", profile, source, ffmpeg.Path}, ffmpeg.Args[1:]...)
	command := exec.CommandContext(ctx, program, args...)
	command.Dir = ffmpeg.Dir
	command.Env = ffmpeg.Env
	return command, nil
}

func runConfinedFFmpeg(args []string) error {
	// Landlock restricts the calling thread. Exec on that same thread so the
	// entire new process and its descendants inherit the ruleset.
	runtime.LockOSThread()
	if err := restrictFFmpegProcess(args[2], args[0], args[1]); err != nil {
		return err
	}
	return unix.Exec(args[2], args[2:], os.Environ())
}

func restrictFFmpegProcess(executable, profile, source string) error {
	abi, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, 0, 0, unix.LANDLOCK_CREATE_RULESET_VERSION)
	if errno != 0 || abi < 4 {
		return errors.New("Linux Landlock ABI 4 or later is required")
	}
	const readFile = unix.LANDLOCK_ACCESS_FS_READ_FILE
	const readTree = readFile | unix.LANDLOCK_ACCESS_FS_READ_DIR
	const execute = unix.LANDLOCK_ACCESS_FS_EXECUTE
	const writeFile = unix.LANDLOCK_ACCESS_FS_WRITE_FILE | unix.LANDLOCK_ACCESS_FS_TRUNCATE
	policy := unix.LandlockRulesetAttr{
		Access_fs: readTree | execute | writeFile | unix.LANDLOCK_ACCESS_FS_REFER |
			unix.LANDLOCK_ACCESS_FS_REMOVE_DIR | unix.LANDLOCK_ACCESS_FS_REMOVE_FILE |
			unix.LANDLOCK_ACCESS_FS_MAKE_BLOCK | unix.LANDLOCK_ACCESS_FS_MAKE_CHAR |
			unix.LANDLOCK_ACCESS_FS_MAKE_DIR | unix.LANDLOCK_ACCESS_FS_MAKE_FIFO |
			unix.LANDLOCK_ACCESS_FS_MAKE_REG | unix.LANDLOCK_ACCESS_FS_MAKE_SOCK |
			unix.LANDLOCK_ACCESS_FS_MAKE_SYM,
		Access_net: unix.LANDLOCK_ACCESS_NET_BIND_TCP | unix.LANDLOCK_ACCESS_NET_CONNECT_TCP,
	}
	// Pass only the fields supported by ABI 4.
	fd, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, uintptr(unsafe.Pointer(&policy)), unsafe.Offsetof(policy.Scoped), 0)
	if errno != 0 {
		return errno
	}
	defer unix.Close(int(fd))
	paths := map[string]uint64{executable: execute | readFile}
	switch profile {
	case "clip":
		paths["."] = readTree
		paths["clip.mp4"] = writeFile
	case "file":
		if err := allowFFmpegPath(fd, source, readFile, unix.S_IFREG); err != nil {
			return err
		}
	case "v4l2":
		// FFmpeg opens the capture device read-write for streaming I/O.
		if err := allowFFmpegPath(fd, source, readFile|unix.LANDLOCK_ACCESS_FS_WRITE_FILE, unix.S_IFCHR); err != nil {
			return err
		}
	case "rtsp":
		port, err := strconv.ParseUint(source, 10, 16)
		if err != nil || port == 0 {
			return errors.New("invalid decoder relay port")
		}
		rule := landlockNetPortAttr{allowedAccess: unix.LANDLOCK_ACCESS_NET_CONNECT_TCP, port: port}
		if _, _, errno := unix.Syscall6(unix.SYS_LANDLOCK_ADD_RULE, fd, landlockRuleNetPort, uintptr(unsafe.Pointer(&rule)), 0, 0, 0); errno != 0 {
			return errno
		}
	default:
		return errors.New("unknown FFmpeg sandbox profile")
	}
	for path, access := range paths {
		if err := allowFFmpegPath(fd, path, access, 0); err != nil {
			return err
		}
	}
	for _, pattern := range []string{"/lib", "/lib32", "/lib64", "/usr/lib", "/usr/lib32", "/usr/lib64", "/usr/local/lib"} {
		if err := allowFFmpegPath(fd, pattern, readTree|execute, 0); err != nil && !errors.Is(err, unix.ENOENT) {
			return err
		}
	}
	if err := allowFFmpegPath(fd, "/etc/ld.so.cache", readFile, 0); err != nil && !errors.Is(err, unix.ENOENT) {
		return err
	}
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return err
	}
	if _, _, errno := unix.Syscall(unix.SYS_LANDLOCK_RESTRICT_SELF, fd, 0, 0); errno != 0 {
		return errno
	}
	return nil
}

func allowFFmpegPath(ruleset uintptr, path string, access uint64, requiredType uint32) error {
	// Resolve the actual executable and libraries on merged-/usr and similar systems.
	fd, err := unix.Open(filepath.Clean(path), unix.O_PATH|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	if requiredType != 0 {
		var info unix.Stat_t
		if err := unix.Fstat(fd, &info); err != nil {
			return err
		}
		if info.Mode&unix.S_IFMT != requiredType {
			return errors.New("unexpected FFmpeg input file type")
		}
	}
	rule := unix.LandlockPathBeneathAttr{Allowed_access: access, Parent_fd: int32(fd)}
	if _, _, errno := unix.Syscall6(unix.SYS_LANDLOCK_ADD_RULE, ruleset, unix.LANDLOCK_RULE_PATH_BENEATH, uintptr(unsafe.Pointer(&rule)), 0, 0, 0); errno != 0 {
		return errno
	}
	return nil
}
