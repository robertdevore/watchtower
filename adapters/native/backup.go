package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

const backupSchema = "watchtower.backup/v1"
const databaseName = "state.sqlite"
const manifestName = "manifest.json"

type receipt struct {
	Bytes  int64  `json:"bytes"`
	Digest string `json:"sha256"`
}

type backupManifest struct {
	Schema string             `json:"schema"`
	Files  map[string]receipt `json:"files"`
}

type indexEntry struct {
	ID     string `json:"id"`
	Digest string `json:"digest"`
	Bytes  int64  `json:"bytes"`
	Purge  int    `json:"purge"`
}

type storageReport struct {
	Indexed     int64    `json:"indexed"`
	Verified    int64    `json:"verified"`
	Missing     int64    `json:"missing"`
	Changed     int64    `json:"changed"`
	Pending     int64    `json:"pending_purge"`
	Unindexed   int64    `json:"unindexed"`
	Interrupted int64    `json:"interrupted_writes"`
	Unknown     int64    `json:"unknown_entries"`
	Sample      []string `json:"sample_frame_ids"`
	leftovers   []string
}

func (report storageReport) healthy() bool {
	return report.Missing == 0 && report.Changed == 0 && report.Unindexed == 0 && report.Interrupted == 0 && report.Unknown == 0
}

func privateDirectory(path string) error {
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		return errors.New("expected a station directory with mode 0700")
	}
	return nil
}

func readPrivate(path string) (*os.File, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("expected a private regular file")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	actual, err := file.Stat()
	if err != nil || !os.SameFile(info, actual) {
		file.Close()
		return nil, errors.New("file changed during open")
	}
	return file, nil
}

// receive hashes the exact bytes it optionally copies to a fresh staging file.
func receive(source, destination string, limit int64) (receipt, error) {
	input, err := readPrivate(source)
	if err != nil {
		return receipt{}, err
	}
	defer input.Close()
	return receiveFile(input, destination, limit)
}

func receiveFile(input *os.File, destination string, limit int64) (receipt, error) {
	hash := sha256.New()
	var output io.Writer = hash
	var file *os.File
	if destination != "" {
		var err error
		file, err = os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return receipt{}, err
		}
		defer file.Close()
		output = io.MultiWriter(hash, file)
	}
	var reader io.Reader = input
	if limit > 0 {
		reader = io.LimitReader(input, limit+1)
	}
	bytes, err := io.Copy(output, reader)
	if err != nil || limit > 0 && bytes > limit {
		return receipt{}, errors.New("file unreadable or exceeds size limit")
	}
	if file != nil {
		if err := file.Sync(); err != nil {
			return receipt{}, err
		}
	}
	return receipt{Bytes: bytes, Digest: hex.EncodeToString(hash.Sum(nil))}, nil
}

func sqliteOperation(ctx context.Context, runtime string, args ...string) *exec.Cmd {
	flags := []string{"run", "--isolated-imports", "--scheduler-no-timeout", "--untrusted", "--allow-database", "--allow-fs-read", "--allow-fs-write", "src/storage.kujo", "--"}
	cmd := exec.CommandContext(ctx, runtime, append(flags, args...)...)
	cmd.Stderr = io.Discard
	return cmd
}

func scanRecordingIndex(ctx context.Context, runtime, action, database string, apply func(indexEntry) error) error {
	cmd := sqliteOperation(ctx, runtime, action, database)
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return errors.New("could not start Kujo storage verifier")
	}
	scanner := bufio.NewScanner(pipe)
	scanner.Buffer(make([]byte, 512), 4096)
	for scanner.Scan() {
		var entry indexEntry
		if json.Unmarshal(scanner.Bytes(), &entry) != nil || !frameID.MatchString(entry.ID) ||
			(entry.Purge != 1 && (!validDigest(entry.Digest) || entry.Bytes <= 0 || entry.Bytes > maxFrame)) {
			err = errors.New("invalid recording index entry")
			break
		}
		if err = apply(entry); err != nil {
			break
		}
	}
	if err == nil {
		err = scanner.Err()
	}
	if err != nil {
		cmd.Process.Kill()
		cmd.Wait()
		return err
	}
	if cmd.Wait() != nil {
		return errors.New("SQLite schema, integrity, or references failed validation")
	}
	return nil
}

func validDigest(value string) bool {
	_, err := hex.DecodeString(value)
	return len(value) == 64 && err == nil && strings.ToLower(value) == value
}

func traverseDirectory(path string, visit func(string)) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return visitDirectory(dir, visit)
}

func visitDirectory(dir *os.File, visit func(string)) error {
	for {
		entries, err := dir.Readdirnames(512)
		for _, entry := range entries {
			visit(entry)
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func receiveRecording(media *os.File, name, destination string, limit int64) (receipt, error) {
	fd, err := unix.Openat(int(media.Fd()), name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if err != nil {
		return receipt{}, err
	}
	input := os.NewFile(uintptr(fd), name)
	defer input.Close()
	info, err := input.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return receipt{}, errors.New("expected a private regular recording")
	}
	return receiveFile(input, destination, limit)
}

// walkMedia compares the database index against the volume. Copy and verify
// modes abort on any changed or missing referenced image.
func walkMedia(ctx context.Context, runtime, action, database string, media *os.File, target string, allowExtras bool, maxBytes int64, bound bool) (storageReport, error) {
	report := storageReport{Sample: []string{}}
	if target != "" {
		if err := os.Mkdir(target, 0700); err != nil {
			return report, err
		}
	}
	station := action == "station-index"
	var known map[string]struct{}
	if station {
		known = make(map[string]struct{})
	}
	sample := func(id string) {
		if len(report.Sample) < 12 {
			report.Sample = append(report.Sample, id)
		}
	}
	var indexedBytes int64
	err := scanRecordingIndex(ctx, runtime, action, database, func(entry indexEntry) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		indexedBytes += entry.Bytes
		if maxBytes > 0 && indexedBytes > maxBytes {
			return errors.New("scheduled backup recording byte limit exceeded")
		}
		name := entry.ID + ".jpg"
		if station {
			known[name] = struct{}{}
		}
		if entry.Purge == 1 {
			report.Pending++
			return nil
		}
		report.Indexed++
		var destination string
		if target != "" {
			destination = filepath.Join(target, name)
		}
		actual, err := receiveRecording(media, name, destination, entry.Bytes)
		if err == nil && actual == (receipt{Bytes: entry.Bytes, Digest: entry.Digest}) {
			report.Verified++
			return nil
		}
		if !station {
			return errors.New("recording missing or failed integrity verification: " + entry.ID)
		}
		if errors.Is(err, os.ErrNotExist) {
			report.Missing++
		} else {
			report.Changed++
		}
		sample(entry.ID)
		return nil
	})
	if err != nil || allowExtras {
		return report, err
	}
	var count int64
	err = visitDirectory(media, func(name string) {
		if station && bound && name == mediaMarkerName {
			return
		}
		count++
		if station {
			var info unix.Stat_t
			if unix.Fstatat(int(media.Fd()), name, &info, unix.AT_SYMLINK_NOFOLLOW) != nil {
				report.Unknown++
				return
			}
			mode := info.Mode & (unix.S_IFMT | 0777)
			if name == recoveryDirectory && mode == unix.S_IFDIR|0700 {
				return
			}
			regular := mode&unix.S_IFMT == unix.S_IFREG
			id := strings.TrimSuffix(name, ".jpg")
			if regular && interruptedRecording.MatchString(name) {
				report.Interrupted++
			} else if !regular || id+".jpg" != name || !frameID.MatchString(id) {
				report.Unknown++
				return
			} else if _, exists := known[name]; !exists {
				report.Unindexed++
				sample(id)
			} else {
				return
			}
			if len(report.leftovers) < recoveryBatchLimit && mode == unix.S_IFREG|0600 && info.Size <= maxFrame {
				report.leftovers = append(report.leftovers, name)
			}
		}
	})
	if err == nil && !station && count != report.Verified {
		err = errors.New("backup contains unindexed media")
	}
	return report, err
}

func acceptedFiles(files map[string]receipt) bool {
	_, db := files[databaseName]
	_, admin := files["admin.token"]
	_, cert := files["device.crt"]
	_, key := files["device.key"]
	return db && admin && cert == key && (len(files) == 2 || len(files) == 4 && cert)
}

func loadManifest(root string) (backupManifest, error) {
	var manifest backupManifest
	if err := privateDirectory(root); err != nil {
		return manifest, err
	}
	file, err := readPrivate(filepath.Join(root, manifestName))
	if err != nil {
		return manifest, errors.New("backup manifest unavailable")
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 4097))
	if err != nil || len(data) > 4096 || json.Unmarshal(data, &manifest) != nil ||
		manifest.Schema != backupSchema || !acceptedFiles(manifest.Files) {
		return manifest, errors.New("invalid backup manifest")
	}
	count := 0
	if err := traverseDirectory(root, func(string) { count++ }); err != nil || count != len(manifest.Files)+2 {
		return manifest, errors.New("unexpected entries in backup")
	}
	for name, sum := range manifest.Files {
		if !validDigest(sum.Digest) || sum.Bytes <= 0 || sum.Bytes == math.MaxInt64 || name != databaseName && sum.Bytes > 32768 {
			return manifest, errors.New("invalid backup receipt")
		}
	}
	return manifest, nil
}

func verifyCredentials(root string, entries map[string]receipt) error {
	file, err := readPrivate(filepath.Join(root, "admin.token"))
	if err != nil {
		return errors.New("invalid administrator credential file")
	}
	token, err := io.ReadAll(io.LimitReader(file, 128))
	file.Close()
	if err != nil || !validCredential(strings.TrimSpace(string(token))) {
		return errors.New("invalid administrator credential file")
	}
	if _, present := entries["device.crt"]; present {
		if _, err := tls.LoadX509KeyPair(filepath.Join(root, "device.crt"), filepath.Join(root, "device.key")); err != nil {
			return errors.New("invalid TLS identity files")
		}
	}
	return nil
}

func readBackup(runtime, root, stage string) (storageReport, error) {
	return readBackupWithin(context.Background(), runtime, root, stage, 0)
}

func readBackupWithin(ctx context.Context, runtime, root, stage string, maxBytes int64) (storageReport, error) {
	manifest, err := loadManifest(root)
	if err != nil {
		return storageReport{}, err
	}
	if maxBytes > 0 {
		maxBytes -= manifest.Files[databaseName].Bytes
		if maxBytes < 1 {
			return storageReport{}, errors.New("scheduled backup database byte limit exceeded")
		}
	}
	for name, expected := range manifest.Files {
		if err := ctx.Err(); err != nil {
			return storageReport{}, err
		}
		var destination string
		if stage != "" {
			destination = filepath.Join(stage, name)
		}
		actual, err := receive(filepath.Join(root, name), destination, expected.Bytes)
		if err != nil || actual != expected {
			return storageReport{}, errors.New("backup checksum failed: " + name)
		}
	}
	databaseRoot := root
	var target string
	if stage != "" {
		databaseRoot = stage
		target = filepath.Join(stage, "media")
	}
	if err := verifyCredentials(databaseRoot, manifest.Files); err != nil {
		return storageReport{}, err
	}
	media, err := openMedia(root, "")
	if err != nil {
		return storageReport{}, err
	}
	defer media.Close()
	report, err := walkMedia(ctx, runtime, "backup-index", filepath.Join(databaseRoot, databaseName), media, target, false, maxBytes, false)
	if err != nil {
		return report, err
	}
	return report, confirmMedia(root, "", media)
}

func stageBackup(source, destination string) (string, error) {
	parent, err := filepath.EvalSymlinks(filepath.Dir(destination))
	if err != nil {
		return "", errors.New("destination parent is unavailable")
	}
	base, err := filepath.EvalSymlinks(source)
	if err != nil {
		return "", errors.New("source directory is unavailable")
	}
	target := filepath.Join(parent, filepath.Base(destination))
	relative, err := filepath.Rel(base, target)
	if err != nil || relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", errors.New("destination must be outside the source directory")
	}
	if _, err := os.Lstat(destination); !errors.Is(err, os.ErrNotExist) {
		return "", errors.New("destination already exists or is inaccessible")
	}
	return os.MkdirTemp(parent, ".watchtower-stage-")
}

func syncPaths(paths ...string) error {
	for _, path := range paths {
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		err = file.Sync()
		file.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func publishDirectory(stage, destination string) error {
	if err := renameWithoutReplacement(stage, destination); err != nil {
		if errors.Is(err, os.ErrExist) {
			return errors.New("destination already exists")
		}
		return errors.New("could not publish staged directory without replacement")
	}
	if err := syncPaths(filepath.Dir(destination)); err != nil {
		return errors.New("published directory durability could not be confirmed; verify the destination")
	}
	return nil
}

func stationDatabase(root string) (string, error) {
	path := filepath.Join(root, databaseName)
	file, err := readPrivate(path)
	if err != nil {
		return "", errors.New("station database is unavailable or not private")
	}
	return path, file.Close()
}

func createBackup(ctx context.Context, runtime, root, stage string, maxBytes int64) (storageReport, error) {
	expected, err := mediaBinding(root)
	if err != nil {
		return storageReport{}, err
	}
	media, err := openMedia(root, expected)
	if err != nil {
		return storageReport{}, err
	}
	defer media.Close()
	database, err := stationDatabase(root)
	if err != nil {
		return storageReport{}, err
	}
	snapshot := filepath.Join(stage, databaseName)
	operation := []string{"snapshot", database, snapshot}
	if maxBytes > 0 {
		operation = append(operation, "bounded")
	}
	if sqliteOperation(ctx, runtime, operation...).Run() != nil {
		return storageReport{}, errors.New("could not validate and snapshot the station database")
	}
	if err := os.Chmod(snapshot, 0600); err != nil {
		return storageReport{}, err
	}
	manifest := backupManifest{Schema: backupSchema, Files: map[string]receipt{}}
	sum, err := receive(snapshot, "", maxBytes)
	if err != nil {
		return storageReport{}, err
	}
	manifest.Files[databaseName] = sum
	for _, name := range []string{"admin.token", "device.crt", "device.key"} {
		sum, err := receive(filepath.Join(root, name), filepath.Join(stage, name), 32768)
		if errors.Is(err, os.ErrNotExist) && name != "admin.token" {
			continue
		}
		if err != nil {
			return storageReport{}, errors.New("could not back up " + name)
		}
		manifest.Files[name] = sum
	}
	if !acceptedFiles(manifest.Files) {
		return storageReport{}, errors.New("station has an incomplete TLS identity")
	}
	if err := verifyCredentials(stage, manifest.Files); err != nil {
		return storageReport{}, err
	}
	mediaLimit := maxBytes
	if maxBytes > 0 {
		mediaLimit -= sum.Bytes
		if mediaLimit < 1 {
			return storageReport{}, errors.New("scheduled backup database byte limit exceeded")
		}
	}
	report, err := walkMedia(ctx, runtime, "backup-index", snapshot, media, filepath.Join(stage, "media"), true, mediaLimit, false)
	if err != nil {
		return report, err
	}
	if err := confirmMedia(root, expected, media); err != nil {
		return report, err
	}
	encoded, err := json.Marshal(manifest)
	if err != nil {
		return report, err
	}
	path := filepath.Join(stage, manifestName)
	if err := os.WriteFile(path, encoded, 0600); err != nil {
		return report, err
	}
	return report, syncPaths(snapshot, path)
}

const scheduledBackupLimit = 256 << 20
const scheduledBackupEntries = 7

func scheduledBackup(runtime, root, run string) error {
	if !frameID.MatchString(run) {
		return errors.New("invalid scheduled backup identifier")
	}
	parent := filepath.Join(root, "backups")
	if err := os.Mkdir(parent, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	if err := privateDirectory(parent); err != nil {
		return err
	}
	entries, err := os.Open(parent)
	if err != nil {
		return err
	}
	existing, err := entries.ReadDir(scheduledBackupEntries)
	entries.Close()
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	if len(existing) >= scheduledBackupEntries {
		return errors.New("scheduled backup directory limit reached")
	}
	destination := filepath.Join(parent, run)
	stage, err := os.MkdirTemp(parent, ".watchtower-stage-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	report, err := createBackup(ctx, runtime, root, stage, scheduledBackupLimit)
	if err != nil {
		return err
	}
	if err := syncPaths(filepath.Join(stage, "media"), stage); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := publishDirectory(stage, destination); err != nil {
		return err
	}
	return writeScheduledBackupReceipt(run, report)
}

func writeScheduledBackupReceipt(run string, report storageReport) error {
	return json.NewEncoder(os.Stdout).Encode(map[string]any{"schema": backupSchema, "recordings_verified": report.Verified, "directory": "backups/" + run})
}

func backupCommand(runtime, action, root, destination string) error {
	if action == "scheduled-create" {
		return scheduledBackup(runtime, root, destination)
	}
	if action == "scheduled-verify" {
		if !frameID.MatchString(destination) {
			return errors.New("invalid scheduled backup identifier")
		}
		parent := filepath.Join(root, "backups")
		if err := privateDirectory(parent); err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		report, err := readBackupWithin(ctx, runtime, filepath.Join(parent, destination), "", scheduledBackupLimit)
		if err != nil {
			return err
		}
		return writeScheduledBackupReceipt(destination, report)
	}
	if action == "create" || action == "audit" {
		lock, err := lockStation(root)
		if err != nil {
			return err
		}
		defer lock.Close()
	}
	if action == "audit" {
		expected, err := mediaBinding(root)
		if err != nil {
			return err
		}
		media, err := openMedia(root, expected)
		if err != nil {
			return err
		}
		defer media.Close()
		database, err := stationDatabase(root)
		if err != nil {
			return err
		}
		report, err := walkMedia(context.Background(), runtime, "station-index", database, media, "", false, 0, expected != "")
		if err != nil {
			return err
		}
		if err := confirmMedia(root, expected, media); err != nil {
			return err
		}
		healthy := report.healthy()
		if err := json.NewEncoder(os.Stdout).Encode(map[string]any{"schema": "watchtower.storage-check/v1", "sqlite_valid": true, "healthy": healthy, "media": report}); err != nil {
			return err
		}
		if !healthy {
			return errors.New("storage discrepancies found")
		}
		return nil
	}
	if action == "verify" {
		report, err := readBackup(runtime, root, "")
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]any{"schema": backupSchema, "verified": true, "recordings_verified": report.Verified})
	}
	if action != "create" && action != "restore" {
		return errors.New("unknown backup action")
	}
	stage, err := stageBackup(root, destination)
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	var report storageReport
	if action == "create" {
		report, err = createBackup(context.Background(), runtime, root, stage, 0)
	} else {
		report, err = readBackup(runtime, root, stage)
		if err == nil {
			spool := filepath.Join(stage, "spool")
			if err = os.Mkdir(spool, 0700); err == nil {
				err = syncPaths(spool)
			}
		}
	}
	if err != nil {
		return err
	}
	if err := syncPaths(filepath.Join(stage, "media"), stage); err != nil {
		return err
	}
	if err := publishDirectory(stage, destination); err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{"schema": backupSchema, "action": action, "recordings_verified": report.Verified})
}
