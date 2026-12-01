package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestCaptureWorkerUsesStationCredentialAndBoundedOutput(t *testing.T) {
	secret := strings.Repeat("a", 64)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Watchtower-Internal") != secret ||
			r.Header.Get("Authorization") != "Bearer fixture" ||
			r.Header.Get("X-Untrusted") != "" {
			t.Error("capture worker forwarded incorrect credentials or untrusted headers")
		}
		w.WriteHeader(http.StatusForbidden)
	}))
	defer upstream.Close()
	target, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("WATCHTOWER_CAPTURE_KEY", "")
	t.Setenv("WATCHTOWER_FRAME_WORKERS", "")
	if worker, err := newCaptureWorker(target, &http.Transport{}); worker != nil || err != nil {
		t.Fatalf("capture workers must be disabled by default: %v", err)
	}
	t.Setenv("WATCHTOWER_FRAME_WORKERS", "1")
	if _, err := newCaptureWorker(target, &http.Transport{}); err == nil {
		t.Fatal("capture worker accepted an empty station credential")
	}
	t.Setenv("WATCHTOWER_CAPTURE_KEY", secret)
	t.Setenv("WATCHTOWER_FRAME_WORKERS", "5")
	if _, err := newCaptureWorker(target, &http.Transport{}); err == nil {
		t.Fatal("capture worker accepted above-capacity configuration")
	}
	t.Setenv("WATCHTOWER_FRAME_WORKERS", "1")
	worker, err := newCaptureWorker(target, &http.Transport{})
	if err != nil || cap(worker.slots) != 1 {
		t.Fatalf("could not configure a single worker: %v", err)
	}
	r := httptest.NewRequest(http.MethodPost, "/v1/device/frame", nil)
	r.Header.Set("Authorization", "Bearer fixture")
	r.Header.Set("X-Watchtower-Internal", strings.Repeat("0", 64))
	r.Header.Set("X-Untrusted", "fixture")
	status, _, _, err := worker.exchange(r, "/_capture/commit", nil, 8192)
	if err != nil || status != http.StatusForbidden {
		t.Fatalf("expected the upstream denial, got %d, %v", status, err)
	}

	output := &boundedCaptureOutput{}
	if _, err := io.Copy(output, bytes.NewReader(make([]byte, 32768))); err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(output, bytes.NewReader(make([]byte, 1))); err == nil {
		t.Fatal("oversize detector output escaped the bound")
	}
}
