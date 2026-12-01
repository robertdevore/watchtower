package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestWarmBuiltinVisionRequiresDetectorCapability(t *testing.T) {
	t.Setenv("WATCHTOWER_DATA", "/private/fixture")
	for _, capability := range []string{"false", "true"} {
		t.Run(capability, func(t *testing.T) {
			detector := filepath.Join(t.TempDir(), "vision")
			script := `#!/bin/sh
case "$1" in
--capabilities) printf '%s' '{"builtin_warmup":` + capability + `}' ;;
--warm)
	test -z "${WATCHTOWER_DATA:-}" && printf '%s' warmed > "$0.warmed"
	exit 1
	;;
esac
`
			if err := os.WriteFile(detector, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			warmBuiltinVision(detector)
			output, err := os.ReadFile(detector + ".warmed")
			if capability == "true" {
				if err != nil || string(output) != "warmed" {
					t.Fatalf("expected a warmup without the station environment: %v", err)
				}
			} else if !os.IsNotExist(err) {
				t.Fatalf("unexpected warmup on an unsupported detector: %v", err)
			}
		})
	}
}

func TestVisionFailuresKeepExistingInferenceState(t *testing.T) {
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	for _, fixture := range []struct {
		name    string
		ctx     context.Context
		plan    capturePlan
		outcome visionOutcome
		state   string
	}{
		{"invalid preparation", context.Background(), capturePlan{Model: "apple-vision", Analysis: []byte("bad masks")}, visionPreparationFailed, "unavailable"},
		{"invalid model", context.Background(), capturePlan{Model: "not a digest"}, visionModelVerificationFailed, "integrity_failed"},
		{"canceled", canceled, capturePlan{Model: "apple-vision"}, visionCanceled, "unavailable"},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			var prepared preparedCapture
			var worker captureWorker
			if outcome := worker.detect(fixture.ctx, nil, fixture.plan, &prepared); outcome != fixture.outcome ||
				prepared.State != fixture.state || len(prepared.Detection) != 0 {
				t.Fatalf("unexpected outcome %d with inference state %q", outcome, prepared.State)
			}
		})
	}
}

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

func TestSourceStatusConfirmsOnlyExactUpload(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/status" || r.Header.Get("Authorization") != "Bearer fixture" {
			t.Errorf("unexpected status request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusForbidden)
			return
		}
		io.WriteString(w, `{"state":"active","sequence":41,"last_upload":{"id":"frame","sequence":41,"captured_at":1001,"recorded":true}}`)
	}))
	defer server.Close()

	reply, err := readSourceStatus(context.Background(), server.Client(), server.URL+"/", "fixture")
	if err != nil {
		t.Fatal(err)
	}
	if !reply.confirmed(41, 1001) || reply.confirmed(42, 1001) || reply.confirmed(41, 1000) {
		t.Fatal("status did not distinguish the exact upload from unrelated receipts")
	}
	reply.LastUpload = nil
	if reply.confirmed(41, 1001) {
		t.Fatal("a sequence without a receipt is insufficient")
	}
}

func TestLiveSourceWaitsForStartingCore(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		io.WriteString(w, `{"state":"active","sequence":41}`)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	sequence, err := initialSequence(ctx, server.Client(), server.URL+"/", "fixture", true)
	if err != nil || sequence != 41 || requests.Load() != 2 {
		t.Fatalf("initial sequence = %d, requests = %d, error = %v", sequence, requests.Load(), err)
	}
}

func TestSourceStartupDoesNotRetryDeniedOrFiniteInputs(t *testing.T) {
	for _, test := range []struct {
		name   string
		status int
		retry  bool
		want   error
	}{
		{"denied live source", http.StatusUnauthorized, true, errDeviceUnavailable},
		{"temporarily unavailable finite source", http.StatusServiceUnavailable, false, errSourceCoreUnavailable},
	} {
		t.Run(test.name, func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				w.WriteHeader(test.status)
			}))
			defer server.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_, err := initialSequence(ctx, server.Client(), server.URL+"/", "fixture", test.retry)
			if !errors.Is(err, test.want) || requests.Load() != 1 {
				t.Fatalf("requests = %d, error = %v, want %v", requests.Load(), err, test.want)
			}
		})
	}
}
