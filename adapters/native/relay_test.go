package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
)

func TestRelayNetworkRequiresPrivateBindingAndPeers(t *testing.T) {
	for _, test := range []struct {
		bind, peers string
		allowed     bool
	}{
		{"127.0.0.1:8782", "127.0.0.1/32", true},
		{"10.24.0.2:8782", "10.24.0.10/32", true},
		{"100.70.0.2:8782", "100.70.0.10/32", true},
		{"[fd00::2]:8782", "fd00::/64", true},
		{"0.0.0.0:8782", "10.24.0.0/24", false},
		{"8.8.8.8:8782", "10.24.0.0/24", false},
		{"10.24.0.2:8782", "0.0.0.0/0", false},
		{"10.24.0.2:8782", "10.24.0.10/24", false},
		{"10.24.0.2:8782", "127.0.0.1/32", false},
		{"100.70.0.2:8782", "100.0.0.0/8", false},
		{"[fd00::2]:8782", "10.24.0.0/24", false},
		{"localhost:8782", "127.0.0.1/32", false},
		{"127.0.0.1:65536", "127.0.0.1/32", false},
	} {
		_, err := relayNetwork(test.bind, test.peers)
		if (err == nil) != test.allowed {
			t.Errorf("relayNetwork(%q, %q) returned %v", test.bind, test.peers, err)
		}
	}
}

func TestRelayRoutesUseOnlyScopedUpstream(t *testing.T) {
	var calls atomic.Int32
	const peer = "100.100.20.5:43333"
	const authority = "station.vpn.example:8782"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != "Bearer fixture" ||
			r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("Cookie") != "" {
			t.Error("Relay forwarded unexpected headers")
		}
		switch r.URL.Path {
		case "/_relay/v1/recordings/frame":
			if r.Method != http.MethodGet || r.URL.Query().Get("id") != "frame" {
				t.Error("Relay did not retain the selected recording query")
			}
		case "/_relay/v1/analyst":
			body, err := io.ReadAll(r.Body)
			if r.Method != http.MethodPost || err != nil || string(body) != `{"question":"Show activity"}` || r.Header.Get("Content-Type") != "application/json" {
				t.Error("Relay did not pass the supported Analyst query")
			}
		default:
			t.Errorf("Relay forwarded unexpected path %s", r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()
	target, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	handler := relayHandler(target, authority, netip.MustParsePrefix("100.100.20.5/32"))

	for _, test := range []struct {
		method, path, remote, host, origin, body string
		code                                     int
	}{
		{"GET", "/v1/recordings/frame?id=frame", peer, authority, "", "", 200},
		{"POST", "/v1/analyst", peer, authority, "https://" + authority, `{"question":"Show activity"}`, 200},
		{"GET", "/v1/recordings/frame?id=frame", "100.100.20.6:43333", authority, "", "", 403},
		{"GET", "/v1/recordings/frame?id=frame", peer, "other.vpn.example:8782", "", "", 403},
		{"POST", "/v1/analyst", peer, authority, "https://other.vpn.example:8782", "{}", 403},
		{"POST", "/v1/analyst", peer, authority, "", strings.Repeat("x", 2049), 413},
		{"GET", "/v1/recordings", peer, authority, "", "{}", 413},
		{"GET", "/v1/cameras?" + strings.Repeat("x", 2049), peer, authority, "", "", 413},
		{"GET", "/v1/%73ession", peer, authority, "", "", 404},
		{"GET", "/_relay/v1/session", peer, authority, "", "", 404},
		{"GET", "/v1/viewer-sessions", peer, authority, "", "", 404},
		{"POST", "/v1/cameras", peer, authority, "", "{}", 404},
		{"POST", "/v1/device/claim", peer, authority, "", "{}", 404},
		{"GET", "/v1/export/frame?id=frame", peer, authority, "", "", 404},
		{"POST", "/v1/export/clip", peer, authority, "", "{}", 404},
	} {
		r := httptest.NewRequest(test.method, test.path, strings.NewReader(test.body))
		r.Host = test.host
		r.RemoteAddr = test.remote
		r.Header.Set("Authorization", "Bearer fixture")
		r.Header.Set("Cookie", "fixture=value")
		r.Header.Set("X-Forwarded-For", "100.100.20.5")
		r.Header.Set("Origin", test.origin)
		r.Header.Set("Content-Type", "application/json")
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, r)
		if recorder.Code != test.code {
			t.Errorf("%s %s returned %d, wanted %d", test.method, test.path, recorder.Code, test.code)
		}
	}
	if calls.Load() != 2 {
		t.Fatalf("Relay passed %d requests upstream", calls.Load())
	}
}
