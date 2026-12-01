package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestAlertWebhookRefusesDestinations(t *testing.T) {
	for _, receiver := range []string{
		"http://localhost:8080/alerts",
		"http://192.0.2.1:8080/alerts",
		"http://127.0.0.1:08780/alerts",
		"http://user:pass@127.0.0.1:8080/alerts",
		"http://127.0.0.1:8080/alerts?key=value",
	} {
		err := alertWebhook(t.TempDir(), "8780", receiver)
		if err == nil || !strings.Contains(err.Error(), "literal loopback") {
			t.Fatalf("expected destination refusal for %q, got %v", receiver, err)
		}
	}
}

func TestAlertWebhookDoesNotFollowRedirect(t *testing.T) {
	var followed atomic.Bool
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		followed.Store(true)
	}))
	defer target.Close()
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer receiver.Close()
	client := &http.Client{CheckRedirect: rejectRedirect}
	delivered, err := sendAlertNotice(context.Background(), client, receiver.URL, alertNotice{ID: "fixture", Time: 1})
	if delivered || err == nil || followed.Load() {
		t.Fatalf("redirect was accepted: delivered=%t, error=%v, followed=%t", delivered, err, followed.Load())
	}
}
