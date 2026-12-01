package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/icholy/digest"
)

func TestRTSPDigestDescription(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	endpoint := &url.URL{Scheme: "rtsp", Host: listener.Addr().String(), Path: "/main"}
	done := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			done <- err
			return
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(4 * time.Second))
		input := textproto.NewReader(bufio.NewReader(conn))
		for seq := 1; seq <= 2; seq++ {
			start, err := input.ReadLine()
			if err != nil || start != "DESCRIBE "+endpoint.String()+" RTSP/1.0" {
				done <- fmt.Errorf("unexpected request: %q", start)
				return
			}
			header, err := input.ReadMIMEHeader()
			if err != nil || header.Get("Cseq") != fmt.Sprint(seq) {
				done <- fmt.Errorf("unexpected request sequence")
				return
			}
			if seq == 1 {
				if header.Get("Authorization") != "" {
					done <- fmt.Errorf("sent authentication before a challenge")
					return
				}
				_, err = io.WriteString(conn, "RTSP/1.0 401 Unauthorized\r\nCSeq: 1\r\n"+
					"WWW-Authenticate: Digest realm=\"camera\",nonce=\"known-nonce\",algorithm=SHA-256,qop=\"auth\"\r\n\r\n")
				if err == nil {
					continue
				}
				done <- err
				return
			}
			got, err := digest.ParseCredentials(header.Get("Authorization"))
			if err != nil {
				done <- err
				return
			}
			hash := func(value string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(value))) }
			expected := hash(hash("owner:camera:private-pass") + ":known-nonce:00000001:" + got.Cnonce +
				":auth:" + hash("DESCRIBE:"+endpoint.String()))
			if got.Response != expected || got.URI != endpoint.String() || got.Algorithm != "SHA-256" {
				done <- fmt.Errorf("unexpected Digest response")
				return
			}
		}
		sdp := "v=0\r\nm=video 0 RTP/AVP 96\r\na=rtpmap:96 H264/90000\r\n" +
			"a=control:rtsp://93.184.216.34/remote\r\nm=audio 0 RTP/AVP 97\r\na=rtpmap:97 opus/48000/2\r\n"
		_, err = fmt.Fprintf(conn, "RTSP/1.0 200 OK\r\nCSeq: 2\r\nContent-Type: application/sdp\r\nContent-Length: %d\r\n\r\n%s", len(sdp), sdp)
		done <- err
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	if _, err := describeRTSP(ctx, endpoint, cameraLogin{Username: "owner", Password: "private-pass", Auth: "basic", AllowHTTP: true}, nil); err == nil {
		t.Fatal("accepted Basic authentication over plaintext")
	}
	tracks, err := describeRTSP(ctx, endpoint, cameraLogin{Username: "owner", Password: "private-pass", Auth: "digest", AllowHTTP: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if len(tracks) != 2 || tracks[0].Kind != "video" || strings.Join(tracks[0].Codecs, ",") != "H264" ||
		tracks[1].Kind != "audio" || strings.Join(tracks[1].Codecs, ",") != "opus" {
		t.Fatalf("unexpected tracks: %+v", tracks)
	}
}

func TestRTSPSRejectsUntrustedCertificateAndRedirect(t *testing.T) {
	certificate := httptest.NewTLSServer(nil)
	identity := certificate.TLS.Certificates
	roots := certificate.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	certificate.Close()
	listener, err := tls.Listen("tcp4", "127.0.0.1:0", &tls.Config{Certificates: identity, MinVersion: tls.VersionTLS12})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	endpoint := &url.URL{Scheme: "rtsps", Host: listener.Addr().String(), Path: "/main"}
	done := make(chan error, 1)
	go func() {
		for i := 0; i < 2; i++ {
			conn, err := listener.Accept()
			if err != nil {
				done <- err
				return
			}
			conn.SetDeadline(time.Now().Add(4 * time.Second))
			reader := textproto.NewReader(bufio.NewReader(conn))
			if _, err = reader.ReadLine(); err == nil {
				var header textproto.MIMEHeader
				header, err = reader.ReadMIMEHeader()
				if err == nil && header.Get("Authorization") != "Basic b3duZXI6Zml4dHVyZQ==" {
					err = fmt.Errorf("trusted TLS connection did not receive Basic authentication")
				}
				if err == nil {
					_, err = io.WriteString(conn, "RTSP/1.0 302 Found\r\nCSeq: 1\r\nLocation: rtsp://127.0.0.2:1/other\r\n\r\n")
				}
			}
			conn.Close()
			if i == 1 {
				done <- err
			}
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := describeRTSP(ctx, endpoint, cameraLogin{}, nil); err == nil || !strings.Contains(err.Error(), "could not connect") {
		t.Fatalf("accepted untrusted camera certificate: %v", err)
	}
	login := cameraLogin{Username: "owner", Password: "fixture", Auth: "basic"}
	if _, err := describeRTSP(ctx, endpoint, login, &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}); err == nil || !strings.Contains(err.Error(), "status 302") {
		t.Fatalf("unexpected redirect result: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
