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
