package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/icholy/digest"
)

func TestCameraDigestSnapshotAndMJPEG(t *testing.T) {
	var frame bytes.Buffer
	if err := jpeg.Encode(&frame, image.NewRGBA(image.Rect(0, 0, 12, 8)), nil); err != nil {
		t.Fatal(err)
	}
	for _, stream := range []bool{false, true} {
		kind := "snapshot"
		if stream {
			kind = "mjpeg"
		}
		t.Run(kind, func(t *testing.T) {
			var unauthenticated, authenticated atomic.Int32
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/camera" {
					t.Errorf("unexpected camera path %q", r.URL.Path)
				}
				auth := r.Header.Get("Authorization")
				if auth == "" {
					unauthenticated.Add(1)
					w.Header().Add("WWW-Authenticate", `Basic realm="camera"`)
					w.Header().Add("WWW-Authenticate", `Digest realm="camera", nonce="md5", qop="auth"`)
					w.Header().Add("WWW-Authenticate", `Digest realm="camera", nonce="sha", qop="auth-int, auth", algorithm=SHA-256`)
					w.WriteHeader(http.StatusUnauthorized)
					w.(http.Flusher).Flush()
					// The client must retry without waiting for this body to end.
					<-r.Context().Done()
					return
				}
				seq := authenticated.Add(1)
				credentials, err := digest.ParseCredentials(auth)
				if err != nil {
					t.Error("camera received something other than Digest authentication")
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				hash := func(value string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(value))) }
				count := fmt.Sprintf("%08x", seq)
				expected := hash(hash("operator:camera:fixture") + ":sha:" + count + ":" + credentials.Cnonce + ":auth:" + hash("GET:/camera"))
				if credentials.Username != "operator" || credentials.Nonce != "sha" ||
					credentials.Algorithm != "SHA-256" || credentials.Cnonce == "" || credentials.URI != "/camera" ||
					credentials.QOP != "auth" || credentials.Nc != int(seq) || credentials.Response != expected {
					t.Error("camera received an invalid SHA-256 Digest response")
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				if seq == 3 {
					http.Redirect(w, r, "/redirected", http.StatusTemporaryRedirect)
					return
				}
				if stream {
					w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary=frame")
					fmt.Fprintf(w, "--frame\r\nContent-Type: image/jpeg\r\n\r\n%s\r\n--frame--\r\n", frame.Bytes())
					return
				}
				w.Header().Set("Content-Type", "image/jpeg")
				w.Write(frame.Bytes())
			}))
			defer server.Close()

			path := filepath.Join(t.TempDir(), "login.json")
			if err := os.WriteFile(path, []byte(`{"username":"operator","password":"fixture","auth":"digest","allow_http":true}`), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := cameraHTTPClient("http://127.0.0.1/camera", path); err == nil {
				t.Fatal("Digest credentials were allowed over HTTP")
			}
			address := server.URL + "/camera"
			client, err := cameraHTTPClient(address, path)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := client.Get(address); err == nil {
				t.Fatal("accepted an untrusted camera certificate")
			}
			base := client.Transport.(cameraDigestTransport).client.Transport.(cameraDigestChallengeTransport).Transport
			base.TLSClientConfig = server.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()

			delivered := 0
			send := func(jpg []byte) (bool, error) {
				if !bytes.Equal(jpg, frame.Bytes()) {
					return false, fmt.Errorf("camera returned different JPEG bytes")
				}
				delivered++
				return true, nil
			}
			for i := 0; i < 2; i++ {
				if stream {
					if _, err := pullHTTPStream(ctx, client, address, send); err != nil {
						t.Fatal(err)
					}
				} else if err := pullSnapshot(ctx, client, address, send); err != nil {
					t.Fatal(err)
				}
			}
			if delivered != 2 || unauthenticated.Load() != 1 || authenticated.Load() != 2 {
				t.Fatalf("frames %d, challenges %d, Digest requests %d", delivered, unauthenticated.Load(), authenticated.Load())
			}
			for _, other := range []string{server.URL + "/other", "https://127.0.0.2/camera"} {
				if _, err := client.Get(other); err == nil {
					t.Fatal("approved login accepted a different camera endpoint")
				}
			}
			res, err := client.Get(address)
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			if res.StatusCode != http.StatusTemporaryRedirect || authenticated.Load() != 3 {
				t.Fatalf("redirect status %d, Digest requests %d", res.StatusCode, authenticated.Load())
			}
		})
	}
}

func TestCameraDigestRejectsBasicOnlyChallenge(t *testing.T) {
	header := http.Header{}
	header.Add("WWW-Authenticate", `Basic realm="camera"`)
	if _, err := cameraDigestChallenge(header); err == nil {
		t.Fatal("accepted Basic while Digest was selected")
	}
}
