package main

import (
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestONVIFReadOnlyMediaSelection(t *testing.T) {
	login := cameraLogin{Username: "fixture", Password: "fixture-password", AllowHTTP: true}
	const profile = "camera<&>"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var packet struct {
			Username string `xml:"Header>Security>UsernameToken>Username"`
			Password string `xml:"Header>Security>UsernameToken>Password"`
			Nonce    string `xml:"Header>Security>UsernameToken>Nonce"`
			Created  string `xml:"Header>Security>UsernameToken>Created"`
			Token    string `xml:"Body>GetStreamUri>ProfileToken"`
			Snapshot string `xml:"Body>GetSnapshotUri>ProfileToken"`
		}
		body, _ := io.ReadAll(r.Body)
		err := xml.Unmarshal(body, &packet)
		nonce, nonceErr := base64.StdEncoding.DecodeString(packet.Nonce)
		digest := sha1.Sum(append(nonce, []byte(packet.Created+login.Password)...))
		if err != nil || nonceErr != nil || len(nonce) != 16 || r.Method != "POST" || packet.Created == "" ||
			packet.Username != login.Username || packet.Password != base64.StdEncoding.EncodeToString(digest[:]) ||
			strings.Contains(string(body), login.Password) {
			t.Errorf("invalid camera authorization")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var response string
		action := r.Header.Get("Content-Type")
		switch {
		case strings.HasSuffix(action, `/GetCapabilities"`):
			response = fmt.Sprintf(`<d:GetCapabilitiesResponse><d:Capabilities><t:Media><t:XAddr>http://%s/media</t:XAddr></t:Media></d:Capabilities></d:GetCapabilitiesResponse>`, r.Host)
		case strings.HasSuffix(action, `/GetProfiles"`):
			response = `<m:GetProfilesResponse><m:Profiles token="camera&lt;&amp;&gt;"><t:Name>Main</t:Name><t:VideoEncoderConfiguration><t:Encoding>H264</t:Encoding><t:Resolution><t:Width>320</t:Width><t:Height>240</t:Height></t:Resolution></t:VideoEncoderConfiguration></m:Profiles></m:GetProfilesResponse>`
		case strings.HasSuffix(action, mediaService+`/GetSnapshotUri"`) && packet.Snapshot == profile:
			response = fmt.Sprintf("<m:GetSnapshotUriResponse><m:MediaUri><t:Uri>http://%s/snapshot.jpg</t:Uri></m:MediaUri></m:GetSnapshotUriResponse>", r.Host)
		case strings.HasSuffix(action, `/GetStreamUri"`) && packet.Token == profile:
			response = `<m:GetStreamUriResponse><m:MediaUri><t:Uri>rtsp://127.0.0.1/live</t:Uri></m:MediaUri></m:GetStreamUriResponse>`
			if r.URL.Path == "/cross-host" {
				response = strings.Replace(response, "127.0.0.1", "127.0.0.2", 1)
			}
			if r.URL.Path == "/redirect" {
				http.Redirect(w, r, "/should-not-follow", http.StatusTemporaryRedirect)
				return
			}
			if r.URL.Path == "/should-not-follow" {
				t.Error("camera redirect was followed")
			}
		default:
			t.Errorf("unexpected camera operation in %q", action)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		fmt.Fprintf(w, `<s:Envelope xmlns:s="%s" xmlns:d="%s" xmlns:m="%s" xmlns:t="http://www.onvif.org/ver10/schema"><s:Body>%s</s:Body></s:Envelope>`, soapSpace, deviceService, mediaService, response)
	}))
	defer server.Close()
	address := func(path string) *url.URL {
		uri, err := url.Parse(server.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		return uri
	}
	for _, test := range []struct {
		operation, path, token, want string
	}{
		{"services", "/device", "", server.URL + "/media"},
		{"profiles", "/media", "", "H264"},
		{"snapshot", "/media", profile, server.URL + "/snapshot.jpg"},
		{"stream", "/media", profile, "rtsp://127.0.0.1/live"},
		{"stream", "/cross-host", profile, ""},
		{"stream", "/redirect", profile, ""},
	} {
		result, err := requestONVIF(context.Background(), address(test.path), login, test.operation, test.token)
		if test.want == "" {
			if err == nil {
				t.Errorf("%s should fail, got %v", test.path, result)
			}
		} else if encoded, encodeErr := json.Marshal(result); err != nil || encodeErr != nil || !strings.Contains(string(encoded), test.want) {
			t.Errorf("%s returned %s, %v", test.operation, encoded, err)
		}
	}
	login.AllowHTTP = false
	if _, err := requestONVIF(context.Background(), address("/device"), login, "services", ""); err == nil {
		t.Fatal("ONVIF accepted HTTP without the credential file opt-in")
	}
}

func TestONVIFMedia2Selection(t *testing.T) {
	const token = "profile<&>"
	advertise := func(namespace, endpoint string, major, minor int) string {
		return fmt.Sprintf("<d:Service><d:Namespace>%s</d:Namespace><d:XAddr>%s</d:XAddr><d:Version><t:Major>%d</t:Major><t:Minor>%d</t:Minor></d:Version></d:Service>",
			namespace, endpoint, major, minor)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var wire string
		action := r.Header.Get("Content-Type")
		switch {
		case strings.HasSuffix(action, deviceService+`/GetServices"`):
			if !strings.Contains(string(body), "<m:IncludeCapability>false</m:IncludeCapability>") {
				t.Error("expected the metadata-only service request")
			}
			host := "http://" + r.Host
			wire = "<d:GetServicesResponse>" + advertise(mediaService, host+"/legacy", 9, 0) +
				advertise(media2Service, host+"/media2-old", 2, 0) +
				advertise(media2Service, host+"/media2", 2, 1) +
				advertise(media2Service, "http://127.0.0.2/unauthorized", 3, 0) +
				advertise(media2Service, "https://"+r.Host+"/wrong-scheme", 4, 0)
			if r.URL.Path == "/ambiguous" {
				wire += advertise(media2Service, host+"/alternate-media2", 2, 1)
			}
			wire += "</d:GetServicesResponse>"
		case strings.HasSuffix(action, media2Service+`/GetProfiles"`):
			for _, expected := range []string{"<m:Type>VideoEncoder</m:Type>", "<m:Type>AudioEncoder</m:Type>"} {
				if !strings.Contains(string(body), expected) {
					t.Errorf("missing requested %s", expected)
				}
			}
			wire = `<m:GetProfilesResponse><m:Profiles token="profile&lt;&amp;&gt;"><m:Name>Media2 main</m:Name><m:Configurations><m:VideoEncoder><t:Encoding>H265</t:Encoding><t:Resolution><t:Width>1280</t:Width><t:Height>720</t:Height></t:Resolution><t:RateControl><t:FrameRateLimit>29.97</t:FrameRateLimit></t:RateControl></m:VideoEncoder><m:AudioEncoder><t:Encoding>AAC</t:Encoding></m:AudioEncoder></m:Configurations></m:Profiles><m:Profiles token="invalid"/></m:GetProfilesResponse>`
		case strings.HasSuffix(action, media2Service+`/GetStreamUri"`):
			var packet struct {
				Protocol string `xml:"Body>GetStreamUri>Protocol"`
				Token    string `xml:"Body>GetStreamUri>ProfileToken"`
			}
			if xml.Unmarshal(body, &packet) != nil || packet.Protocol != "RTSP" || packet.Token != token {
				t.Error("invalid Media2 TCP stream request")
			}
			uri := "rtsp://127.0.0.1:554/live"
			switch r.URL.Path {
			case "/credentials":
				uri = "rtsp://fixture:secret@127.0.0.1/live"
			case "/query":
				uri += "?token=fixture"
			case "/other-host":
				uri = "rtsp://127.0.0.2/live"
			}
			wire = "<m:GetStreamUriResponse><m:Uri>" + xmlText(uri) + "</m:Uri></m:GetStreamUriResponse>"
			if r.URL.Path == "/legacy-response" {
				wire = strings.ReplaceAll(wire, "m:", "v:")
			}
		case strings.HasSuffix(action, media2Service+`/GetSnapshotUri"`):
			var packet struct {
				Token string `xml:"Body>GetSnapshotUri>ProfileToken"`
			}
			if xml.Unmarshal(body, &packet) != nil || packet.Token != token {
				t.Error("invalid Media2 snapshot profile token")
			}
			uri := "http://" + r.Host + "/snapshot.jpg"
			switch r.URL.Path {
			case "/snapshot-credentials":
				uri = "http://fixture:secret@" + r.Host + "/snapshot.jpg"
			case "/snapshot-query":
				uri += "?token=fixture"
			case "/snapshot-other-host":
				uri = "http://127.0.0.2/snapshot.jpg"
			case "/snapshot-other-scheme":
				uri = "https://" + r.Host + "/snapshot.jpg"
			}
			wire = "<m:GetSnapshotUriResponse><m:Uri>" + xmlText(uri) + "</m:Uri></m:GetSnapshotUriResponse>"
		default:
			t.Error("unrecognized Media2 HTTP request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		fmt.Fprintf(w, `<s:Envelope xmlns:s="%s" xmlns:d="%s" xmlns:m="%s" xmlns:v="%s" xmlns:t="http://www.onvif.org/ver10/schema"><s:Body>%s</s:Body></s:Envelope>`,
			soapSpace, deviceService, media2Service, mediaService, wire)
	}))
	defer server.Close()
	read := func(path, operation, profile string) (any, error) {
		t.Helper()
		uri, err := url.Parse(server.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		return requestONVIF(context.Background(), uri, cameraLogin{Username: "fixture", Password: "fixture-password", AllowHTTP: true}, operation, profile)
	}
	service, err := read("/device", "media2-services", "")
	if err != nil || service.(map[string]any)["media_endpoint"] != server.URL+"/media2" {
		t.Fatalf("Media2 service selection returned %v, %v", service, err)
	}
	result, err := read("/media2", "media2-profiles", "")
	if err != nil {
		t.Fatal(err)
	}
	profiles := result.(map[string]any)["profiles"].([]mediaProfile)
	if len(profiles) != 1 || profiles[0].Token != token || profiles[0].Name != "Media2 main" ||
		profiles[0].Video == nil || profiles[0].Video.Rate == nil || profiles[0].Video.Resolution == nil ||
		profiles[0].Video.Rate.FPS != 29.97 || profiles[0].Video.Resolution.Width != 1280 ||
		profiles[0].Video.Encoding != "H265" || profiles[0].Audio == nil || profiles[0].Audio.Encoding != "AAC" {
		t.Fatalf("unexpected Media2 profiles: %v", profiles)
	}
	stream, err := read("/media2", "media2-stream", token)
	if err != nil || stream.(map[string]string)["rtsp_endpoint"] != "rtsp://127.0.0.1:554/live" {
		t.Fatalf("unexpected Media2 stream: %v, %v", stream, err)
	}
	snapshot, err := read("/media2", "media2-snapshot", token)
	if err != nil || snapshot.(map[string]string)["snapshot_endpoint"] != server.URL+"/snapshot.jpg" {
		t.Fatalf("unexpected Media2 snapshot: %v, %v", snapshot, err)
	}
	if _, err := read("/ambiguous", "media2-services", ""); err == nil {
		t.Error("ambiguous Media2 service was accepted")
	}
	for _, path := range []string{"/credentials", "/query", "/other-host", "/legacy-response"} {
		if _, err := read(path, "media2-stream", token); err == nil {
			t.Errorf("unsupported Media2 response accepted: %s", path)
		}
	}
	for _, path := range []string{"/snapshot-credentials", "/snapshot-query", "/snapshot-other-host", "/snapshot-other-scheme"} {
		if _, err := read(path, "media2-snapshot", token); err == nil {
			t.Errorf("unsupported Media2 snapshot accepted: %s", path)
		}
	}
}
