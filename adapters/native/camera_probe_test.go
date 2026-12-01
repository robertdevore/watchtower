package main

import (
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestCameraBasicAuthStaysOnApprovedHTTPSOrigin(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		user, password, ok := r.BasicAuth()
		if !ok || user != "operator" || password != "fixture" {
			t.Error("camera did not receive the approved login")
		}
		http.Redirect(w, r, "/redirected", http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "login.json")
	if err := os.WriteFile(path, []byte(`{"username":"operator","password":"fixture"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := cameraHTTPClient("http://127.0.0.1/snapshot", path); err == nil {
		t.Fatal("Basic credentials were allowed over HTTP")
	}
	client, err := cameraHTTPClient(server.URL, path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Get(server.URL); err == nil {
		t.Fatal("accepted an untrusted camera certificate")
	}
	encoded, err := json.Marshal(cameraLogin{Username: "operator", Password: "fixture",
		CAPEM: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}))})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, encoded, 0600); err != nil {
		t.Fatal(err)
	}
	client, err = cameraHTTPClient(server.URL, path)
	if err != nil {
		t.Fatal(err)
	}
	res, err := client.Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusTemporaryRedirect || requests.Load() != 1 {
		t.Fatalf("unexpected camera status or follow-up: %d and %d requests", res.StatusCode, requests.Load())
	}
	if _, err := client.Get("https://127.0.0.2/other-camera"); err == nil {
		t.Fatal("approved login accepted a different camera")
	}
}
