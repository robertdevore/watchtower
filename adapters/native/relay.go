package main

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

var relayRanges = []netip.Prefix{
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("fc00::/7"),
	netip.MustParsePrefix("::1/128"),
}

func relayRange(address netip.Addr) netip.Prefix {
	for _, scope := range relayRanges {
		if scope.Contains(address) {
			return scope
		}
	}
	return netip.Prefix{}
}

func relayNetwork(bind, allowed string) (netip.Prefix, error) {
	host, port, err := net.SplitHostPort(bind)
	address, addressErr := netip.ParseAddr(host)
	if err != nil || addressErr != nil || !relayRange(address).IsValid() || !relayPort(port) {
		return netip.Prefix{}, errors.New("Relay requires a private interface IP and explicit port")
	}
	peers, err := netip.ParsePrefix(allowed)
	peerRange := relayRange(peers.Addr())
	if err != nil || !peerRange.IsValid() || peers != peers.Masked() || peers.Bits() < peerRange.Bits() ||
		address.BitLen() != peers.Addr().BitLen() || address.IsLoopback() != peers.Addr().IsLoopback() {
		return netip.Prefix{}, errors.New("Relay requires a canonical private peer CIDR in the listener's address family")
	}
	return peers, nil
}

func relayPort(port string) bool {
	number, err := strconv.ParseUint(port, 10, 16)
	return err == nil && number > 0
}

func relayAuthority(authority string) (*url.URL, error) {
	uri, err := url.Parse("https://" + authority)
	if err != nil || uri.User != nil || uri.Host != authority || uri.Hostname() == "" || uri.Path != "" ||
		uri.ForceQuery || uri.RawQuery != "" || uri.Fragment != "" || strings.HasSuffix(authority, ":") ||
		uri.Port() != "" && !relayPort(uri.Port()) {
		return nil, errors.New("Relay requires an explicit HTTPS host or host:port without a path")
	}
	return uri, nil
}

func relayCertificate(certPath, keyPath, hostname string) (tls.Certificate, error) {
	var certificate tls.Certificate
	if !filepath.IsAbs(certPath) || !filepath.IsAbs(keyPath) {
		return certificate, errors.New("Relay certificate and key paths must be absolute")
	}
	info, err := os.Stat(certPath)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 131072 {
		return certificate, errors.New("Relay certificate requires a regular PEM file")
	}
	cert, err := os.ReadFile(certPath)
	if err != nil {
		return certificate, errors.New("Relay certificate could not be read")
	}
	keyFile, err := readPrivate(keyPath)
	if err != nil {
		return certificate, errors.New("Relay requires a private regular PEM key file")
	}
	defer keyFile.Close()
	key, err := io.ReadAll(io.LimitReader(keyFile, 65537))
	if err != nil || len(key) > 65536 {
		return certificate, errors.New("Relay private key could not be read")
	}
	certificate, err = tls.X509KeyPair(cert, key)
	if err != nil {
		return certificate, errors.New("Relay certificate and private key are invalid or do not match")
	}
	leaf, err := x509.ParseCertificate(certificate.Certificate[0])
	now := time.Now()
	if err != nil || leaf.VerifyHostname(hostname) != nil || now.Before(leaf.NotBefore) || now.After(leaf.NotAfter) {
		return certificate, errors.New("Relay certificate must be current and cover the configured HTTPS host")
	}
	return certificate, nil
}

func relayPath(path, method string) (upstreamPath string, maxBody int64, allowed bool) {
	if method == http.MethodGet {
		switch path {
		case "/", "/app.css", "/app.js", "/cartographer.js", "/command-center.js", "/review.js", "/perimeter.js":
			return path, 0, true
		case "/v1/session", "/v1/capabilities", "/v1/cameras", "/v1/live",
			"/v1/recordings", "/v1/recordings/inspect", "/v1/recordings/frame", "/v1/events", "/v1/events/inspect":
			return "/_relay" + path, 0, true
		}
	}
	if method == http.MethodPost && path == "/v1/analyst" {
		return "/_relay" + path, 2048, true
	}
	return "", 0, false
}

func relayHandler(target *url.URL, authority string, peers netip.Prefix) http.Handler {
	transport := &http.Transport{
		DialContext:           (&net.Dialer{Timeout: 2 * time.Second}).DialContext,
		ResponseHeaderTimeout: 5 * time.Second,
		IdleConnTimeout:       20 * time.Second,
		MaxConnsPerHost:       6,
		MaxIdleConnsPerHost:   6,
	}
	origin := "https://" + strings.ToLower(authority)
	proxy := &httputil.ReverseProxy{
		Rewrite: func(request *httputil.ProxyRequest) {
			path, _, _ := relayPath(request.In.URL.Path, request.In.Method)
			request.SetURL(target)
			request.Out.URL.Path = path
			request.Out.Host = target.Host
			// Only authentication and the allowed JSON body need input headers.
			request.Out.Header = http.Header{}
			for _, name := range []string{"Authorization", "Content-Type"} {
				if value := request.In.Header.Get(name); value != "" {
					request.Out.Header.Set(name, value)
				}
			}
			request.Out.Trailer = nil
		},
		Transport: transport,
		ErrorLog:  log.New(io.Discard, "", 0),
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, "Watchtower station unavailable", http.StatusBadGateway)
		},
	}
	slots := make(chan struct{}, 6)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		peer, err := netip.ParseAddrPort(r.RemoteAddr)
		if err != nil || !peers.Contains(peer.Addr().Unmap()) {
			http.Error(w, "Relay peer denied", http.StatusForbidden)
			return
		}
		if !strings.EqualFold(r.Host, authority) || r.URL.IsAbs() ||
			(r.Header.Get("Origin") != "" && strings.ToLower(r.Header.Get("Origin")) != origin) {
			http.Error(w, "Relay origin denied", http.StatusForbidden)
			return
		}
		_, limit, allowed := relayPath(r.URL.Path, r.Method)
		if !allowed || r.URL.RawPath != "" {
			http.NotFound(w, r)
			return
		}
		if len(r.URL.RawQuery) > 2048 || r.ContentLength < 0 || r.ContentLength > limit {
			http.Error(w, "Relay request exceeds limits", http.StatusRequestEntityTooLarge)
			return
		}
		if len(r.Header.Values("Authorization")) > 1 {
			http.Error(w, "Invalid Relay authorization", http.StatusBadRequest)
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			http.Error(w, "Relay busy", http.StatusTooManyRequests)
			return
		}
		if limit > 0 {
			r.Body = http.MaxBytesReader(w, r.Body, limit)
		}
		proxy.ServeHTTP(w, r)
	})
}

func relayCommand(args []string) error {
	if len(args) != 7 || args[6] != "--confirm" || !relayPort(args[0]) {
		return errors.New("use watchtower relay LISTEN PEER_CIDR HTTPS_HOST CERT KEY --confirm")
	}
	peers, err := relayNetwork(args[1], args[2])
	if err != nil {
		return err
	}
	authority, err := relayAuthority(args[3])
	if err != nil {
		return err
	}
	certificate, err := relayCertificate(args[4], args[5], authority.Hostname())
	if err != nil {
		return err
	}
	target := &url.URL{Scheme: "http", Host: "127.0.0.1:" + args[0]}
	server := &http.Server{
		Addr: args[1], Handler: relayHandler(target, authority.Host, peers),
		TLSConfig:         &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{certificate}},
		ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 7 * time.Second,
		WriteTimeout: 10 * time.Second, IdleTimeout: 20 * time.Second, MaxHeaderBytes: 8192,
		ErrorLog: log.New(io.Discard, "", 0),
	}
	return server.ListenAndServeTLS("", "")
}
