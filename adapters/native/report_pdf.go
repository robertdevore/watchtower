package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func reportPDF(renderer, destination string, input io.Reader) error {
	if !filepath.IsAbs(renderer) || !filepath.IsAbs(destination) || strings.ToLower(filepath.Ext(destination)) != ".pdf" {
		return errors.New("use an absolute Chromium executable path and a new absolute PDF path")
	}
	if _, err := os.Lstat(destination); !errors.Is(err, os.ErrNotExist) {
		return errors.New("PDF destination already exists or is inaccessible")
	}
	const maxHTML = 4 << 20
	document, err := io.ReadAll(io.LimitReader(input, maxHTML+1))
	if err != nil || len(document) > maxHTML || !bytes.HasPrefix(document, []byte("<!doctype html>")) {
		return errors.New("invalid or oversized report HTML")
	}
	stage, err := os.MkdirTemp(filepath.Dir(destination), ".watchtower-report-")
	if err != nil {
		return errors.New("could not stage PDF beside the destination")
	}
	defer os.RemoveAll(stage)
	// Chromium uses Unix sockets whose path can be shorter than an export path.
	profile, err := os.MkdirTemp("/tmp", "wt-pdf-")
	if err != nil {
		return errors.New("could not create a private Chromium profile")
	}
	defer os.RemoveAll(profile)

	htmlPath := filepath.Join(stage, "report.html")
	output := filepath.Join(stage, "report.pdf")
	if err := os.WriteFile(htmlPath, document, 0600); err != nil {
		return errors.New("could not stage report HTML")
	}
	address := url.URL{Scheme: "file", Path: htmlPath}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	browser := exec.CommandContext(ctx, renderer,
		"--headless", "--no-first-run", "--no-default-browser-check", "--disable-background-networking",
		"--disable-component-update", "--disable-extensions", "--disable-sync", "--no-proxy-server",
		"--host-resolver-rules=MAP * ~NOTFOUND", "--no-pdf-header-footer", "--timeout=10000",
		"--user-data-dir="+filepath.Join(profile, "profile"), "--print-to-pdf="+output, address.String())
	browser.Dir = stage
	browser.Env = []string{"HOME=" + profile, "TMPDIR=" + profile, "PATH=" + os.Getenv("PATH")}
	browser.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	browser.Cancel = func() error { return syscall.Kill(-browser.Process.Pid, syscall.SIGKILL) }
	renderErr := browser.Run()
	info, err := os.Lstat(output)
	if err != nil || !info.Mode().IsRegular() || info.Size() < 16 || info.Size() > 16<<20 {
		if renderErr != nil {
			return errors.New("Chromium could not render the report PDF")
		}
		return errors.New("Chromium did not produce a bounded PDF file")
	}
	// Chromium can report a shutdown failure after writing a complete document.
	pdf, err := os.ReadFile(output)
	if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF-")) || !bytes.HasSuffix(bytes.TrimSpace(pdf), []byte("%%EOF")) ||
		!bytes.Contains(pdf, []byte("startxref")) {
		return errors.New("Chromium did not produce a complete PDF")
	}
	if err := os.Chmod(output, 0600); err != nil {
		return errors.New("could not restrict access to the report PDF")
	}
	if err := os.Link(output, destination); err != nil {
		return errors.New("could not publish the PDF without replacement")
	}
	return nil
}
