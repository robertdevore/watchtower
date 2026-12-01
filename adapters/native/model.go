package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const modelLimit int64 = 96 * 1024 * 1024
const modelSlots = 4

var modelDigest = regexp.MustCompile(`^[a-f0-9]{64}$`)
var modelVersion = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,31}$`)
var modelLabel = regexp.MustCompile(`^[a-z0-9][a-z0-9 _-]{0,31}$`)

type modelReceipt struct {
	ID      string   `json:"id"`
	Version string   `json:"version"`
	License string   `json:"license"`
	Labels  []string `json:"labels"`
	Bytes   int64    `json:"bytes"`
}

func (m modelReceipt) valid() bool {
	if !modelDigest.MatchString(m.ID) || !modelVersion.MatchString(m.Version) ||
		strings.TrimSpace(m.License) == "" || len(m.License) > 120 || len(m.Labels) == 0 || len(m.Labels) > 80 {
		return false
	}
	seen := map[string]bool{}
	for _, label := range m.Labels {
		if !modelLabel.MatchString(label) || seen[label] {
			return false
		}
		seen[label] = true
	}
	return true
}

// The digest covers a deterministic sequence of relative names, lengths and
// content hashes. A copied destination is hashed separately before publication.
func modelTree(source, destination string) (string, int64, error) {
	info, err := os.Lstat(source)
	if err != nil || !info.IsDir() {
		return "", 0, errors.New("model must be a directory")
	}
	sum := sha256.New()
	canonical := json.NewEncoder(sum)
	var total int64
	entries := 0
	err = filepath.WalkDir(source, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relative, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		if relative == "." {
			return nil
		}
		entries++
		if entries > 256 || len(relative) > 300 || !utf8.ValidString(relative) {
			return errors.New("model tree exceeds entry limit")
		}
		if entry.IsDir() {
			if destination != "" {
				return os.Mkdir(filepath.Join(destination, relative), 0700)
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return errors.New("model contains a nonregular entry")
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		stat, err := f.Stat()
		before, entryErr := entry.Info()
		if err != nil || entryErr != nil || !os.SameFile(stat, before) || !stat.Mode().IsRegular() || stat.Size() > modelLimit-total {
			return errors.New("model exceeds byte limit")
		}
		h := sha256.New()
		var output io.Writer = h
		var copyFile *os.File
		if destination != "" {
			copyFile, err = os.OpenFile(filepath.Join(destination, relative), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if err != nil {
				return err
			}
			output = io.MultiWriter(h, copyFile)
		}
		n, err := io.Copy(output, io.LimitReader(f, stat.Size()+1))
		if copyFile != nil {
			err = errors.Join(err, copyFile.Close())
		}
		if err != nil || n != stat.Size() {
			return errors.New("model changed during read")
		}
		total += n
		return canonical.Encode(struct {
			Path   string `json:"path"`
			Bytes  int64  `json:"bytes"`
			SHA256 string `json:"sha256"`
		}{filepath.ToSlash(relative), n, hex.EncodeToString(h.Sum(nil))})
	})
	if err == nil && total == 0 {
		err = errors.New("empty model")
	}
	return hex.EncodeToString(sum.Sum(nil)), total, err
}

func installedModel(root, id string) (modelReceipt, error) {
	var m modelReceipt
	if !modelDigest.MatchString(id) {
		return m, errors.New("invalid model id")
	}
	base := filepath.Join(root, "models", id)
	for _, path := range []string{filepath.Join(root, "models"), base, filepath.Join(base, "network.mlmodelc")} {
		if err := privateDirectory(path); err != nil {
			return m, err
		}
	}
	f, err := readPrivate(filepath.Join(base, "receipt.json"))
	if err != nil {
		return m, err
	}
	defer f.Close()
	if err := json.NewDecoder(io.LimitReader(f, 8193)).Decode(&m); err != nil ||
		m.ID != id || !m.valid() || m.Bytes <= 0 || m.Bytes > modelLimit {
		return m, errors.New("invalid model receipt")
	}
	digest, size, err := modelTree(filepath.Join(base, "network.mlmodelc"), "")
	if err != nil || digest != id || size != m.Bytes {
		return m, errors.New("installed model integrity check failed")
	}
	return m, nil
}

func modelCommand(args []string) error {
	encoder := json.NewEncoder(os.Stdout)
	if len(args) == 2 && args[0] == "digest" {
		digest, size, err := modelTree(args[1], "")
		if err != nil {
			return err
		}
		return encoder.Encode(map[string]any{"sha256": digest, "bytes": size})
	}
	if len(args) == 2 && args[0] == "list" {
		receipts := []modelReceipt{}
		base := filepath.Join(args[1], "models")
		if privateDirectory(base) == nil {
			entries, err := os.ReadDir(base)
			if err != nil {
				return err
			}
			for _, entry := range entries {
				if len(receipts) >= modelSlots {
					break
				}
				if receipt, err := installedModel(args[1], entry.Name()); err == nil {
					receipts = append(receipts, receipt)
				}
			}
		}
		return encoder.Encode(receipts)
	}
	if len(args) == 3 && args[0] == "verify" {
		receipt, err := installedModel(args[1], args[2])
		if err != nil {
			return err
		}
		return encoder.Encode(receipt)
	}
	if len(args) == 4 && args[0] == "remove" && args[3] == "--confirm" && modelDigest.MatchString(args[2]) {
		root, id := args[1], args[2]
		lock, err := lockStation(root)
		if err != nil {
			return err
		}
		defer lock.Close()
		base := filepath.Join(root, "models")
		path := filepath.Join(base, id)
		if err := privateDirectory(base); err != nil {
			return err
		}
		if err := privateDirectory(path); err != nil {
			return err
		}
		if err := os.RemoveAll(path); err != nil {
			return err
		}
		return encoder.Encode(map[string]string{"removed": id})
	}
	if len(args) != 7 || args[0] != "install" {
		return errors.New("invalid model command")
	}
	root, source := args[1], args[2]
	m := modelReceipt{ID: args[3], Version: args[4], License: args[5], Labels: strings.Split(args[6], ",")}
	if !m.valid() || !filepath.IsAbs(source) || filepath.Ext(source) != ".mlmodelc" {
		return errors.New("expected an absolute .mlmodelc, pinned digest, version, license and label list")
	}
	lock, err := lockStation(root)
	if err != nil {
		return err
	}
	defer lock.Close()
	base := filepath.Join(root, "models")
	if err := os.Mkdir(base, 0700); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	if err := privateDirectory(base); err != nil {
		return err
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		return err
	}
	slots := 0
	for _, entry := range entries {
		if modelDigest.MatchString(entry.Name()) {
			slots++
		}
	}
	if slots >= modelSlots {
		return errors.New("model store has reached its limit")
	}
	stage, err := os.MkdirTemp(base, ".model-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	stagedModel := filepath.Join(stage, "network.mlmodelc")
	if err := os.Mkdir(stagedModel, 0700); err != nil {
		return err
	}
	digest, n, err := modelTree(source, stagedModel)
	if err != nil || digest != m.ID {
		return errors.New("source model did not match the pinned digest")
	}
	digest, size, err := modelTree(stagedModel, "")
	if err != nil || digest != m.ID || size != n {
		return errors.New("staged model failed verification")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	probe := exec.CommandContext(ctx, "./build/watchtower-vision", "--check", stagedModel)
	if err := probe.Run(); err != nil {
		return errors.New("local Vision adapter could not validate this compiled detector")
	}
	m.Bytes = n
	payload, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(stage, "receipt.json"), payload, 0600); err != nil {
		return err
	}
	if err := publishDirectory(stage, filepath.Join(base, m.ID)); err != nil {
		return err
	}
	return encoder.Encode(m)
}
