package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPairingAddress(t *testing.T) {
	for _, value := range []string{"http://camera.local:8781", "https://user@camera.local",
		"https://camera.local:0", "https://camera.local:", "https://camera.local:70000",
		"https://camera.local/#", "https://camera.local?", "https://camera.local/path", "https://::1"} {
		if _, ok := pairingAddress(value); ok {
			t.Errorf("accepted invalid address %s", value)
		}
	}
	for _, value := range []string{"https://camera.local:8781", "https://192.168.2.3:8781", "https://[fd00::2]:8781"} {
		if actual, ok := pairingAddress(value + "/"); !ok || actual != value {
			t.Errorf("normalizing %s yielded %q", value, actual)
		}
	}
}

func TestPairingCode(t *testing.T) {
	server := httptest.NewTLSServer(http.NotFoundHandler())
	defer server.Close()
	cert := filepath.Join(t.TempDir(), "device.crt")
	body := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	if err := os.WriteFile(cert, body, 0600); err != nil {
		t.Fatal(err)
	}
	ticket := strings.Repeat("a", 43)
	payload, err := json.Marshal(map[string]string{"address": server.URL, "ticket": ticket})
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := pairingCode(cert, bytes.NewReader(payload), &output); err != nil {
		t.Fatal(err)
	}
	var reply map[string]string
	if err := json.Unmarshal(output.Bytes(), &reply); err != nil {
		t.Fatal(err)
	}
	encoded, err := base64.StdEncoding.DecodeString(reply["png"])
	if len(reply) != 1 || err != nil {
		t.Fatal("expected a single encoded pairing image")
	}
	config, err := png.DecodeConfig(bytes.NewReader(encoded))
	if err != nil || config.Width != 360 || config.Height != 360 {
		t.Fatal("expected the QR image dimensions")
	}
}
