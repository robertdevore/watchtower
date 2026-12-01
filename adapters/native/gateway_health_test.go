package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestGatewayHealthLifetimeAndCounters(t *testing.T) {
	directory, err := os.MkdirTemp("/tmp", "watchtower-health-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(directory) })
	path := filepath.Join(directory, "health.sock")
	counters := &gatewayCounters{slots: make(chan struct{}, 8)}
	worker := &captureWorker{slots: make(chan struct{}, 2)}
	listener, err := serveGatewayHealth(path, counters, worker)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("gateway health socket is not private: %v", err)
	}
	counters.slots <- struct{}{}
	counters.busy.Add(2)
	counters.upstream.Add(1)
	worker.slots <- struct{}{}
	worker.failed.Add(1)
	var encoded bytes.Buffer
	if err := readGatewayHealth(path, &encoded); err != nil {
		t.Fatal(err)
	}
	var snapshot gatewayHealth
	if err := json.Unmarshal(encoded.Bytes(), &snapshot); err != nil {
		t.Fatal(err)
	}
	if snapshot.Ingress != (gatewayLoad{1, 8, 2}) || snapshot.UpstreamErrors != 1 ||
		snapshot.VisionWorkers == nil || *snapshot.VisionWorkers != (workerHealth{gatewayLoad{1, 2, 0}, 0, 1}) {
		t.Fatalf("unexpected gateway health: %s", encoded.Bytes())
	}
	listener.Close()
	if err := readGatewayHealth(path, &encoded); err == nil {
		t.Fatal("closed gateway still returned health")
	}
}
