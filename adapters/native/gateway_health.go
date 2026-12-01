package main

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"sync/atomic"
	"time"
)

type gatewayLoad struct {
	InFlight int    `json:"in_flight"`
	Capacity int    `json:"capacity"`
	Busy     uint64 `json:"busy_responses"`
}

type workerHealth struct {
	gatewayLoad
	Sampled        uint64            `json:"sampled"`
	Failed         uint64            `json:"failed"`
	FailureReasons map[string]uint64 `json:"failure_reasons,omitempty"`
}

type gatewayHealth struct {
	State          string        `json:"state"`
	Ingress        gatewayLoad   `json:"ingress"`
	VisionWorkers  *workerHealth `json:"vision_workers"`
	UpstreamErrors uint64        `json:"upstream_errors"`
}

type gatewayCounters struct {
	slots    chan struct{}
	busy     atomic.Uint64
	upstream atomic.Uint64
}

func (c *gatewayCounters) snapshot(worker *captureWorker) gatewayHealth {
	report := gatewayHealth{
		State: "online", Ingress: gatewayLoad{len(c.slots), cap(c.slots), c.busy.Load()},
		UpstreamErrors: c.upstream.Load(),
	}
	if worker != nil {
		vision := &workerHealth{
			gatewayLoad:    gatewayLoad{len(worker.slots), cap(worker.slots), worker.busy.Load()},
			Sampled:        worker.visionCounts[visionSampled].Load(),
			FailureReasons: make(map[string]uint64, visionOutcomeCount-1),
		}
		for reason := visionPreparationFailed; reason < visionOutcomeCount; reason++ {
			count := worker.visionCounts[reason].Load()
			vision.FailureReasons[visionFailureNames[reason]] = count
			vision.Failed += count
		}
		report.VisionWorkers = vision
		report.UpstreamErrors += worker.upstream.Load()
	}
	return report
}

func serveGatewayHealth(path string, counters *gatewayCounters, worker *captureWorker) (net.Listener, error) {
	listener, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0600); err != nil {
		listener.Close()
		return nil, err
	}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			conn.SetWriteDeadline(time.Now().Add(200 * time.Millisecond))
			json.NewEncoder(conn).Encode(counters.snapshot(worker))
			conn.Close()
		}
	}()
	return listener, nil
}

func readGatewayHealth(path string, output io.Writer) error {
	conn, err := net.DialTimeout("unix", path, 200*time.Millisecond)
	if err != nil {
		return err
	}
	defer conn.Close()
	conn.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	data, err := io.ReadAll(io.LimitReader(conn, 1025))
	var report gatewayHealth
	if err != nil || len(data) > 1024 || json.Unmarshal(data, &report) != nil || report.State != "online" {
		return errors.New("invalid gateway diagnostics")
	}
	return json.NewEncoder(output).Encode(report)
}
