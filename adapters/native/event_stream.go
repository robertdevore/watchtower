package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	eventFeedPath   = "/v1/events/feed"
	eventStreamPath = "/v1/events/stream"
	eventFeedLimit  = 512 * 1024
)

type eventObservation struct {
	ID               string `json:"id"`
	CameraID         string `json:"camera_id"`
	Time             int64  `json:"time"`
	FrameID          string `json:"frame_id"`
	Kind             string `json:"kind"`
	Detail           string `json:"detail"`
	Acknowledged     int    `json:"acknowledged"`
	Source           string `json:"source"`
	FootageAvailable int    `json:"footage_available"`
}

type eventFeed struct {
	Cursor string             `json:"cursor"`
	Events []eventObservation `json:"events"`
}

func eventCursor(value string) bool {
	return value == "start" || validEncodedID(value, 22)
}

func eventLoopback(address string) bool {
	host, port, err := net.SplitHostPort(address)
	return err == nil && host == "127.0.0.1" && relayPort(port)
}

func streamEvents(bind, core string) error {
	if !eventLoopback(bind) || !eventLoopback(core) || bind == core {
		return errors.New("event streams require a separate 127.0.0.1 port")
	}
	transport := &http.Transport{MaxIdleConnsPerHost: 8, IdleConnTimeout: 15 * time.Second}
	client := &http.Client{Transport: transport, Timeout: 2 * time.Second, CheckRedirect: rejectRedirect}
	server := &http.Server{
		Addr:              bind,
		Handler:           eventStreamHandler(bind, "http://"+core+eventFeedPath, client),
		ReadHeaderTimeout: 3 * time.Second,
		IdleTimeout:       5 * time.Second,
		MaxHeaderBytes:    8192,
	}
	return server.ListenAndServe()
}

func readEventFeed(ctx context.Context, client *http.Client, endpoint, token, camera, after string) (eventFeed, int) {
	var feed eventFeed
	query := url.Values{"camera": {camera}}
	if after != "" {
		query.Set("after", after)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?"+query.Encode(), nil)
	if err != nil {
		return feed, http.StatusBadGateway
	}
	req.Header.Set("Authorization", token)
	response, err := client.Do(req)
	if err != nil {
		return feed, http.StatusBadGateway
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusGone:
		return feed, response.StatusCode
	case http.StatusOK:
	default:
		return feed, http.StatusBadGateway
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, eventFeedLimit+1))
	if err != nil || len(data) > eventFeedLimit || json.Unmarshal(data, &feed) != nil ||
		!eventCursor(feed.Cursor) || len(feed.Events) > 32 ||
		(after == "" && len(feed.Events) != 0) ||
		(after != "" && len(feed.Events) == 0 && feed.Cursor != after) {
		return eventFeed{}, http.StatusBadGateway
	}
	previous := after
	for _, event := range feed.Events {
		if !validEncodedID(event.ID, 22) || event.CameraID != camera || event.ID == previous {
			return eventFeed{}, http.StatusBadGateway
		}
		previous = event.ID
	}
	if len(feed.Events) > 0 && feed.Cursor != previous {
		return eventFeed{}, http.StatusBadGateway
	}
	return feed, http.StatusOK
}

func eventStreamHandler(authority, upstream string, client *http.Client) http.Handler {
	slots := make(chan struct{}, 8)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.URL.Path != eventStreamPath || r.URL.EscapedPath() != eventStreamPath {
			eventStreamError(w, http.StatusNotFound, "stream_unavailable")
			return
		}
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			eventStreamError(w, http.StatusMethodNotAllowed, "method_not_allowed")
			return
		}
		if r.Host != authority || (r.Header.Get("Origin") != "" && r.Header.Get("Origin") != "http://"+authority) {
			eventStreamError(w, http.StatusForbidden, "invalid_local_origin")
			return
		}
		token := r.Header.Get("Authorization")
		if !strings.HasPrefix(token, "Bearer ") || !validCredential(strings.TrimPrefix(token, "Bearer ")) {
			eventStreamError(w, http.StatusUnauthorized, "session_required")
			return
		}
		values, queryErr := url.ParseQuery(r.URL.RawQuery)
		camera := values.Get("camera")
		after := values.Get("after")
		resume := r.Header.Get("Last-Event-ID")
		if queryErr != nil || !validEncodedID(camera, 22) || len(values["camera"]) != 1 ||
			len(values["after"]) > 1 || (len(values) != 1 && (!values.Has("after") || len(values) != 2)) ||
			(values.Has("after") && !eventCursor(after)) ||
			(resume != "" && (!eventCursor(resume) || (after != "" && resume != after))) ||
			r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
			eventStreamError(w, http.StatusBadRequest, "invalid_event_stream_request")
			return
		}
		if resume != "" {
			after = resume
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			eventStreamError(w, http.StatusServiceUnavailable, "stream_capacity")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
		defer cancel()
		feed, status := readEventFeed(ctx, client, upstream, token, camera, after)
		if status != http.StatusOK {
			code := "feed_unavailable"
			switch status {
			case http.StatusUnauthorized:
				code = "session_required"
			case http.StatusForbidden:
				code = "permission_required"
			case http.StatusNotFound:
				code = "camera_unavailable"
			case http.StatusGone:
				code = "event_cursor_expired"
			}
			eventStreamError(w, status, code)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		controller := http.NewResponseController(w)
		lastWrite := time.Now()
		if after == "" {
			if !writeEventStream(w, controller, "id: "+feed.Cursor+"\nevent: checkpoint\ndata: {}\n\n") {
				return
			}
		} else if len(feed.Events) == 0 {
			if !writeEventStream(w, controller, ": connected\n\n") {
				return
			}
		}
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			if len(feed.Events) > 0 {
				if !writeFeedEvents(w, controller, feed.Events) {
					return
				}
				lastWrite = time.Now()
			}
			after = feed.Cursor
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
			feed, status = readEventFeed(ctx, client, upstream, token, camera, after)
			if status != http.StatusOK {
				return
			}
			if len(feed.Events) == 0 && time.Since(lastWrite) >= 10*time.Second {
				if !writeEventStream(w, controller, ": keepalive\n\n") {
					return
				}
				lastWrite = time.Now()
			}
		}
	})
}

func eventStreamError(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": code})
}

func writeFeedEvents(w http.ResponseWriter, controller *http.ResponseController, events []eventObservation) bool {
	var chunk strings.Builder
	for _, event := range events {
		payload, err := json.Marshal(event)
		if err != nil {
			return false
		}
		fmt.Fprintf(&chunk, "id: %s\nevent: observation\ndata: %s\n\n", event.ID, payload)
	}
	return writeEventStream(w, controller, chunk.String())
}

func writeEventStream(w http.ResponseWriter, controller *http.ResponseController, content string) bool {
	if controller.SetWriteDeadline(time.Now().Add(3*time.Second)) != nil {
		return false
	}
	defer func() { _ = controller.SetWriteDeadline(time.Time{}) }()
	if _, err := io.WriteString(w, content); err != nil {
		return false
	}
	return controller.Flush() == nil
}
