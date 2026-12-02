package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type capturePlan struct {
	Pixels       json.RawMessage `json:"pixels"`
	Analysis     json.RawMessage `json:"analysis"`
	Rotation     int             `json:"rotation"`
	MediaPolicy  string          `json:"media_policy"`
	VisionPolicy string          `json:"vision_policy"`
	Model        string          `json:"model"`
	ReceivedAt   int64           `json:"received_at"`
	ReuseMS      int64           `json:"reuse_ms"`
}

type preparedCapture struct {
	Frame        normalizedFrame `json:"frame"`
	MediaPolicy  string          `json:"media_policy"`
	VisionPolicy string          `json:"vision_policy"`
	InputBytes   int             `json:"input_bytes"`
	PrepareMS    int64           `json:"prepare_ms"`
	ReceivedAt   int64           `json:"received_at"`
	Elapsed      int64           `json:"inference_elapsed"`
	State        string          `json:"inference_state"`
	Detection    json.RawMessage `json:"detection,omitempty"`
	ReusedPlan   bool            `json:"reused_plan,omitempty"`
}

const ordinaryPlanMaxLifetime = 2 * time.Second
const ordinaryPlanCapacity = 64

type ordinaryPlanKey struct {
	credential [sha256.Size]byte
	rotation   string
}

type ordinaryPlan struct {
	plan    capturePlan
	expires time.Time
}

type visionOutcome int

const (
	visionSampled visionOutcome = iota
	visionPreparationFailed
	visionModelVerificationFailed
	visionTimedOut
	visionCanceled
	visionExecutionFailed
	visionInvalidOutput
	visionOutcomeCount
)

var visionFailureNames = [visionOutcomeCount]string{
	visionPreparationFailed:       "preparation_failed",
	visionModelVerificationFailed: "model_verification_failed",
	visionTimedOut:                "timeout",
	visionCanceled:                "canceled",
	visionExecutionFailed:         "execution_failed",
	visionInvalidOutput:           "invalid_output",
}

type captureWorker struct {
	target       *url.URL
	client       *http.Client
	key          string
	root         string
	slots        chan struct{}
	busy         atomic.Uint64
	upstream     atomic.Uint64
	visionCounts [visionOutcomeCount]atomic.Uint64
	plansMu      sync.Mutex
	plans        map[ordinaryPlanKey]ordinaryPlan
}

func newCaptureWorker(target *url.URL, transport *http.Transport) (*captureWorker, error) {
	value := os.Getenv("WATCHTOWER_FRAME_WORKERS")
	if value == "" || value == "0" {
		return nil, nil
	}
	count, err := strconv.Atoi(value)
	if err != nil || count < 1 || count > 4 {
		return nil, errors.New("WATCHTOWER_FRAME_WORKERS must be between 0 and 4")
	}
	key := os.Getenv("WATCHTOWER_CAPTURE_KEY")
	if !validDigest(key) {
		return nil, errors.New("start the gateway with the Watchtower station launcher")
	}
	return &captureWorker{
		target: target, client: &http.Client{Transport: transport, CheckRedirect: rejectRedirect},
		key: key, root: os.Getenv("WATCHTOWER_DATA"), slots: make(chan struct{}, count),
		plans: make(map[ordinaryPlanKey]ordinaryPlan),
	}, nil
}

var captureHeaders = [...]string{
	"Authorization", "X-Watchtower-Sequence", "X-Watchtower-Rotation", "X-Watchtower-Captured-At",
	"X-Watchtower-Battery", "X-Watchtower-Charging", "X-Watchtower-Thermal", "X-Watchtower-Prior-Upload-Ms",
}

func (c *captureWorker) exchange(r *http.Request, path string, data []byte, limit int64) (int, []byte, string, error) {
	address := c.target.ResolveReference(&url.URL{Path: path})
	request, err := http.NewRequestWithContext(r.Context(), http.MethodPost, address.String(), bytes.NewReader(data))
	if err != nil {
		return 0, nil, "", err
	}
	for _, name := range captureHeaders {
		if value := r.Header.Get(name); value != "" {
			request.Header.Set(name, value)
		}
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Watchtower-Internal", c.key)
	response, err := c.client.Do(request)
	if err != nil {
		return 0, nil, "", err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err == nil && int64(len(body)) > limit {
		err = errors.New("station capture response exceeds limit")
	}
	return response.StatusCode, body, response.Header.Get("Server-Timing"), err
}

func captureResponse(w http.ResponseWriter, status int, body []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	w.Write(body)
}

func captureError(w http.ResponseWriter, status int, code string) {
	body, _ := json.Marshal(map[string]string{"error": code})
	captureResponse(w, status, body)
}

func captureTiming(name string, duration time.Duration) string {
	return name + ";dur=" + strconv.FormatFloat(float64(duration)/float64(time.Millisecond), 'f', 3, 64)
}

func (c *captureWorker) takeOrdinaryPlan(key ordinaryPlanKey, now time.Time) (capturePlan, bool) {
	c.plansMu.Lock()
	defer c.plansMu.Unlock()
	entry, ok := c.plans[key]
	if !ok || !now.Before(entry.expires) {
		delete(c.plans, key)
		return capturePlan{}, false
	}
	entry.plan.ReceivedAt = now.UnixMilli()
	return entry.plan, true
}

func (c *captureWorker) rememberOrdinaryPlan(key ordinaryPlanKey, plan capturePlan, fetched time.Time) {
	if plan.Model != "" || plan.ReuseMS < 1 || plan.ReuseMS > ordinaryPlanMaxLifetime.Milliseconds() {
		return
	}
	now := time.Now()
	expires := fetched.Add(time.Duration(plan.ReuseMS) * time.Millisecond)
	if !now.Before(expires) {
		return
	}
	c.plansMu.Lock()
	defer c.plansMu.Unlock()
	if len(c.plans) >= ordinaryPlanCapacity {
		for key, entry := range c.plans {
			if !now.Before(entry.expires) {
				delete(c.plans, key)
			}
		}
	}
	if len(c.plans) < ordinaryPlanCapacity {
		c.plans[key] = ordinaryPlan{plan: plan, expires: expires}
	}
}

func (c *captureWorker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	started := time.Now()
	if r.Header.Get("Content-Type") != "image/jpeg" {
		captureError(w, http.StatusForbidden, "device_unavailable")
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxFrame+1))
	if err != nil || len(raw) == 0 || len(raw) > maxFrame {
		captureError(w, http.StatusUnprocessableEntity, "unsupported_jpeg")
		return
	}
	bodyRead := time.Since(started)
	key := ordinaryPlanKey{
		credential: sha256.Sum256([]byte(r.Header.Get("Authorization"))),
		rotation:   r.Header.Get("X-Watchtower-Rotation"),
	}
	plan, reused := c.takeOrdinaryPlan(key, time.Now())
	if !reused {
		c.uploadFrame(w, r, raw, started, bodyRead, key, capturePlan{}, false)
		return
	}
	if c.uploadFrame(w, r, raw, started, bodyRead, key, plan, true) {
		c.plansMu.Lock()
		delete(c.plans, key)
		c.plansMu.Unlock()
		c.uploadFrame(w, r, raw, started, bodyRead, key, capturePlan{}, false)
	}
}

// uploadFrame returns true only when the station declined a reused plan before making changes.
func (c *captureWorker) uploadFrame(w http.ResponseWriter, r *http.Request, raw []byte, started time.Time,
	bodyRead time.Duration, key ordinaryPlanKey, plan capturePlan, reused bool) bool {
	planStarted := time.Now()
	var planElapsed time.Duration
	if !reused {
		status, body, _, err := c.exchange(r, "/_capture/prepare", nil, 65536)
		planElapsed = time.Since(planStarted)
		if err != nil {
			c.upstream.Add(1)
			captureError(w, http.StatusBadGateway, "station_unavailable")
			return false
		}
		if status != http.StatusOK {
			captureResponse(w, status, body)
			return false
		}
		if json.Unmarshal(body, &plan) != nil || !validDigest(plan.MediaPolicy) ||
			plan.ReceivedAt <= 0 || (plan.Model != "" && !validDigest(plan.VisionPolicy)) {
			captureError(w, http.StatusBadGateway, "invalid_capture_plan")
			return false
		}
	}
	if plan.Model != "" {
		select {
		case c.slots <- struct{}{}:
			defer func() { <-c.slots }()
		default:
			c.busy.Add(1)
			captureError(w, http.StatusTooManyRequests, "frame_workers_busy")
			return false
		}
	}
	masks, err := readMasks(string(plan.Pixels))
	if err != nil {
		captureError(w, http.StatusBadGateway, "invalid_capture_plan")
		return false
	}
	jpegStarted := time.Now()
	frame, err := normalizeFrame(raw, masks, plan.Rotation)
	jpegElapsed := time.Since(jpegStarted)
	if err != nil {
		captureError(w, http.StatusUnprocessableEntity, "unsupported_jpeg")
		return false
	}
	prepared := preparedCapture{
		Frame: frame, MediaPolicy: plan.MediaPolicy, VisionPolicy: plan.VisionPolicy,
		InputBytes: len(raw), ReceivedAt: plan.ReceivedAt, State: "disabled", ReusedPlan: reused,
	}
	var visionElapsed time.Duration
	if plan.Model != "" {
		visionStarted := time.Now()
		outcome := c.detect(r.Context(), raw, plan, &prepared)
		visionElapsed = time.Since(visionStarted)
		c.visionCounts[outcome].Add(1)
	}
	prepared.PrepareMS = time.Since(started).Milliseconds()
	data, err := json.Marshal(prepared)
	if err != nil {
		captureError(w, http.StatusBadGateway, "invalid_prepared_frame")
		return false
	}
	storeStarted := time.Now()
	status, body, coreTiming, err := c.exchange(r, "/_capture/commit", data, 8192)
	storeElapsed := time.Since(storeStarted)
	if err != nil {
		c.upstream.Add(1)
		captureError(w, http.StatusBadGateway, "station_unavailable")
		return false
	}
	if reused && status == http.StatusTooManyRequests {
		var failure struct {
			Code string `json:"error"`
		}
		if json.Unmarshal(body, &failure) == nil && failure.Code == "capture_plan_refresh" {
			return true
		}
	}
	if status == http.StatusCreated {
		if !reused {
			c.rememberOrdinaryPlan(key, plan, planStarted)
		}
		stages := []string{
			captureTiming("body", bodyRead), captureTiming("plan", planElapsed),
			captureTiming("jpeg", jpegElapsed), captureTiming("store", storeElapsed),
			captureTiming("gateway", time.Since(started)),
		}
		if plan.Model != "" {
			stages = append(stages, captureTiming("vision", visionElapsed))
		}
		if coreTiming != "" {
			stages = append(stages, coreTiming)
		}
		w.Header().Set("Server-Timing", strings.Join(stages, ", "))
	}
	captureResponse(w, status, body)
	return false
}

type boundedCaptureOutput struct{ data bytes.Buffer }

func (b *boundedCaptureOutput) Write(data []byte) (int, error) {
	if b.data.Len()+len(data) > 32768 {
		return 0, errors.New("detector output exceeds limit")
	}
	return b.data.Write(data)
}

func warmBuiltinVision(detector string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
	defer cancel()
	probe := exec.CommandContext(ctx, detector, "--capabilities")
	probe.Env = []string{}
	output := &boundedCaptureOutput{}
	probe.Stdout = output
	var capabilities struct {
		Warmup bool `json:"builtin_warmup"`
	}
	if probe.Run() != nil || json.Unmarshal(output.data.Bytes(), &capabilities) != nil || !capabilities.Warmup {
		return
	}
	warm := exec.CommandContext(ctx, detector, "--warm")
	warm.Env = []string{}
	// Warmup is best effort and receives no camera data.
	_ = warm.Run()
}

func (c *captureWorker) detect(ctx context.Context, raw []byte, plan capturePlan, prepared *preparedCapture) visionOutcome {
	start := time.Now()
	defer func() { prepared.Elapsed = time.Since(start).Milliseconds() }()
	prepared.State = "unavailable"
	analysis := prepared.Frame.JPEG
	if len(plan.Analysis) != 0 {
		masks, err := readMasks(string(plan.Analysis))
		if err != nil {
			return visionPreparationFailed
		}
		frame, err := normalizeFrame(raw, masks, plan.Rotation)
		if err != nil {
			return visionPreparationFailed
		}
		analysis = frame.JPEG
	}
	timeout := 1800 * time.Millisecond
	var args []string
	if plan.Model != "apple-vision" {
		if !validDigest(plan.Model) || !filepath.IsAbs(c.root) {
			prepared.State = "integrity_failed"
			return visionModelVerificationFailed
		}
		check, cancel := context.WithTimeout(ctx, 800*time.Millisecond)
		command := exec.CommandContext(check, "./build/watchtower-native", "model", "verify", c.root, plan.Model)
		command.Env = []string{}
		verified := command.Run()
		cancel()
		if verified != nil {
			prepared.State = "integrity_failed"
			return visionModelVerificationFailed
		}
		timeout = 2500 * time.Millisecond
		args = []string{"--model", filepath.Join(c.root, "models", plan.Model, "network.mlmodelc")}
	}
	run, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	command := exec.CommandContext(run, "./build/watchtower-vision", args...)
	// The detector needs the platform frameworks and frame bytes, not station secrets.
	command.Env = []string{}
	command.Stdin = bytes.NewReader(analysis)
	output := &boundedCaptureOutput{}
	command.Stdout = output
	if err := command.Run(); err != nil {
		switch run.Err() {
		case context.DeadlineExceeded:
			return visionTimedOut
		case context.Canceled:
			return visionCanceled
		default:
			return visionExecutionFailed
		}
	}
	if !json.Valid(output.data.Bytes()) || !strings.HasPrefix(strings.TrimSpace(output.data.String()), "{") {
		return visionInvalidOutput
	}
	prepared.Detection = output.data.Bytes()
	prepared.State = "sampled"
	return visionSampled
}
