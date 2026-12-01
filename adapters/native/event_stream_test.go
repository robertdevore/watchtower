package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestEventStreamBoundsConcurrentSubscribers(t *testing.T) {
	camera := strings.Repeat("A", 22)
	token := "Bearer " + strings.Repeat("A", 43)
	core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != token || r.URL.Query().Get("camera") != camera {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		json.NewEncoder(w).Encode(eventFeed{Cursor: "start", Events: []eventObservation{}})
	}))
	defer core.Close()
	listener := httptest.NewServer(eventStreamHandler("127.0.0.1:9876", core.URL, core.Client()))
	defer listener.Close()
	client := &http.Client{Timeout: 5 * time.Second}

	open := func() *http.Response {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, listener.URL+eventStreamPath+"?camera="+url.QueryEscape(camera), nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = "127.0.0.1:9876"
		req.Header.Set("Authorization", token)
		response, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return response
	}
	for i := 0; i < 8; i++ {
		response := open()
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "text/event-stream" {
			t.Fatalf("subscriber %d returned %d", i+1, response.StatusCode)
		}
	}
	response := open()
	defer response.Body.Close()
	if response.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("ninth subscriber returned %d", response.StatusCode)
	}
}

func TestEventFeedRejectsAnotherCamera(t *testing.T) {
	wrong := strings.Repeat("B", 22)
	id := strings.Repeat("C", 22)
	core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		json.NewEncoder(w).Encode(eventFeed{Cursor: id, Events: []eventObservation{{ID: id, CameraID: wrong}}})
	}))
	defer core.Close()
	result, status := readEventFeed(context.Background(), core.Client(), core.URL, "Bearer fixture", strings.Repeat("A", 22), "start")
	if status != http.StatusBadGateway || len(result.Events) != 0 {
		t.Fatalf("feed from unexpected camera returned %d with %d events", status, len(result.Events))
	}
}

func TestEventStreamRejectsCredentialsInQuery(t *testing.T) {
	handler := eventStreamHandler("127.0.0.1:9876", "", nil)
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:9876"+eventStreamPath+"?camera="+strings.Repeat("A", 22)+"&token=x", nil)
	req.Header.Set("Authorization", "Bearer "+strings.Repeat("A", 43))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	body, _ := io.ReadAll(response.Result().Body)
	if response.Code != http.StatusBadRequest || !strings.Contains(string(body), "invalid_event_stream_request") {
		t.Fatalf("unexpected response: %d", response.Code)
	}
}
