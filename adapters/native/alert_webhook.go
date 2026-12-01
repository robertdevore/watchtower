package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type alertNotice struct {
	ID   string `json:"id"`
	Time int64  `json:"last_notice"`
}

func alertWebhook(root, stationPort, receiver string) error {
	destination, err := url.Parse(receiver)
	if err != nil || !relayPort(stationPort) {
		return errors.New("invalid alert webhook URL or station port")
	}
	address, err := netip.ParseAddr(destination.Hostname())
	receiverPort, _ := strconv.Atoi(destination.Port())
	corePort, _ := strconv.Atoi(stationPort)
	if err != nil || !address.IsLoopback() || address.Zone() != "" || destination.User != nil ||
		(destination.Scheme != "http" && destination.Scheme != "https") || destination.Fragment != "" ||
		destination.RawQuery != "" || destination.ForceQuery || !relayPort(destination.Port()) ||
		receiverPort == corePort {
		return errors.New("use a literal loopback HTTP or HTTPS URL with a separate explicit port")
	}
	keyFile, err := readPrivate(filepath.Join(root, "admin.token"))
	if err != nil {
		return errors.New("administrator credential is unavailable")
	}
	tokenBytes, readErr := io.ReadAll(io.LimitReader(keyFile, 128))
	keyFile.Close()
	token := strings.TrimSpace(string(tokenBytes))
	if readErr != nil || !validCredential(token) {
		return errors.New("invalid administrator credential")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	transport := &http.Transport{}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 3 * time.Second, CheckRedirect: rejectRedirect}
	source := "http://127.0.0.1:" + stationPort + "/v1/alerts/webhook-feed"
	var cursor alertNotice
	for ctx.Err() == nil {
		notices, baseline, err := queryAlertNotices(ctx, client, source, token, cursor)
		if err != nil {
			return err
		}
		if cursor.Time == 0 {
			cursor.Time = baseline
			fmt.Println("Alert webhook ready")
		}
		for _, notice := range notices {
			delivered, err := sendAlertNotice(ctx, client, destination.String(), notice)
			if err != nil {
				return err
			}
			if !delivered {
				break
			}
			cursor = notice
		}
		select {
		case <-ctx.Done():
		case <-time.After(3 * time.Second):
		}
	}
	return ctx.Err()
}

func queryAlertNotices(ctx context.Context, client *http.Client, source, token string, cursor alertNotice) ([]alertNotice, int64, error) {
	if cursor.Time != 0 {
		query := url.Values{"since": {strconv.FormatInt(cursor.Time, 10)}, "after": {cursor.ID}}
		source += "?" + query.Encode()
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return nil, 0, errors.New("invalid station alert feed URL")
	}
	request.Header.Set("Authorization", "Bearer "+token)
	response, err := client.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return nil, 0, ctx.Err()
		}
		return nil, 0, errors.New("station alert feed is unavailable")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, 0, errors.New("station refused the alert feed")
	}
	var feed struct {
		Since   int64         `json:"since"`
		Notices []alertNotice `json:"notices"`
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, 4097))
	if err != nil || len(body) > 4096 || json.Unmarshal(body, &feed) != nil || feed.Since <= 0 ||
		len(feed.Notices) > 16 || (cursor.Time == 0 && len(feed.Notices) != 0) ||
		(cursor.Time != 0 && feed.Since != cursor.Time) {
		return nil, 0, errors.New("invalid station alert feed")
	}
	for _, notice := range feed.Notices {
		if !validEncodedID(notice.ID, 22) || notice.Time < cursor.Time ||
			(notice.Time == cursor.Time && notice.ID <= cursor.ID) {
			return nil, 0, errors.New("invalid station alert cursor")
		}
		cursor = notice
	}
	return feed.Notices, feed.Since, nil
}

func sendAlertNotice(ctx context.Context, client *http.Client, receiver string, notice alertNotice) (bool, error) {
	const body = `{"schema":"watchtower.alert-notice/v1","message":"Open Command to review a new alert."}`
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, receiver, strings.NewReader(body))
	if err != nil {
		return false, errors.New("invalid alert webhook request")
	}
	key := sha256.Sum256([]byte("watchtower.alert-notice/v1/" + notice.ID + "/" + strconv.FormatInt(notice.Time, 10)))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Idempotency-Key", fmt.Sprintf("%x", key))
	response, err := client.Do(request)
	if err != nil {
		return false, ctx.Err()
	}
	response.Body.Close()
	code := response.StatusCode
	if code >= 200 && code < 300 {
		return true, nil
	}
	if code == http.StatusTooManyRequests || code == http.StatusRequestTimeout || code >= 500 {
		return false, nil
	}
	return false, errors.New("local webhook receiver refused the alert")
}
