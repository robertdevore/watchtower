package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

const deviceService = "http://www.onvif.org/ver10/device/wsdl"
const mediaService = "http://www.onvif.org/ver10/media/wsdl"
const media2Service = "http://www.onvif.org/ver20/media/wsdl"
const wsseNamespace = "http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-wssecurity-secext-1.0.xsd"
const wsuNamespace = "http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-wssecurity-utility-1.0.xsd"
const passwordDigestType = "http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-username-token-profile-1.0#PasswordDigest"
const nonceEncoding = "http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-soap-message-security-1.0#Base64Binary"

type cameraLogin struct {
	Username  string `json:"username"`
	Password  string `json:"password"`
	Auth      string `json:"auth"`
	CAPEM     string `json:"ca_pem"`
	AllowHTTP bool   `json:"allow_http"`
}

func readCameraLogin(path string) (cameraLogin, error) {
	var login cameraLogin
	if !filepath.IsAbs(path) {
		return login, errors.New("credentials require an absolute private file")
	}
	file, err := readPrivate(path)
	if err != nil {
		return login, errors.New("camera credential file could not be read privately")
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 4097))
	if err != nil || len(data) > 4096 {
		return login, errors.New("invalid camera credential document")
	}
	parse := json.NewDecoder(bytes.NewReader(data))
	parse.DisallowUnknownFields()
	if parse.Decode(&login) != nil || parse.Decode(new(any)) != io.EOF ||
		!cleanText(login.Username, 128) || !cleanText(login.Password, 512) ||
		(login.Auth != "" && login.Auth != "basic" && login.Auth != "digest") {
		return login, errors.New("invalid camera credential document")
	}
	return login, nil
}

func cleanText(value string, limit int) bool {
	return strings.TrimSpace(value) != "" && len(value) <= limit && strings.IndexFunc(value, unicode.IsControl) < 0
}

func xmlText(value string) string {
	var escaped bytes.Buffer
	xml.EscapeText(&escaped, []byte(value))
	return escaped.String()
}

func usernameToken(login cameraLogin, nonce []byte, created string) string {
	digest := sha1.New() // ONVIF UsernameToken PasswordDigest interoperability.
	digest.Write(nonce)
	io.WriteString(digest, created)
	io.WriteString(digest, login.Password)
	return fmt.Sprintf(`<wsse:Security><wsse:UsernameToken><wsse:Username>%s</wsse:Username><wsse:Password Type="%s">%s</wsse:Password><wsse:Nonce EncodingType="%s">%s</wsse:Nonce><wsu:Created>%s</wsu:Created></wsse:UsernameToken></wsse:Security>`,
		xmlText(login.Username), passwordDigestType, base64.StdEncoding.EncodeToString(digest.Sum(nil)), nonceEncoding, base64.StdEncoding.EncodeToString(nonce), created)
}

type mediaProfile struct {
	Token string   `xml:"token,attr" json:"token"`
	Name  string   `xml:"http://www.onvif.org/ver10/schema Name" json:"name"`
	Video *encoder `xml:"http://www.onvif.org/ver10/schema VideoEncoderConfiguration" json:"video,omitempty"`
	Audio *encoder `xml:"http://www.onvif.org/ver10/schema AudioEncoderConfiguration" json:"audio,omitempty"`
}

type encoder struct {
	Encoding   string `xml:"http://www.onvif.org/ver10/schema Encoding" json:"encoding"`
	Resolution *struct {
		Width  int `xml:"http://www.onvif.org/ver10/schema Width" json:"width"`
		Height int `xml:"http://www.onvif.org/ver10/schema Height" json:"height"`
	} `xml:"http://www.onvif.org/ver10/schema Resolution" json:"resolution,omitempty"`
	Rate *struct {
		FPS float64 `xml:"http://www.onvif.org/ver10/schema FrameRateLimit" json:"fps"`
	} `xml:"http://www.onvif.org/ver10/schema RateControl" json:"rate,omitempty"`
}

type media2Profile struct {
	Token  string `xml:"token,attr"`
	Name   string `xml:"http://www.onvif.org/ver20/media/wsdl Name"`
	Config struct {
		Video *encoder `xml:"http://www.onvif.org/ver20/media/wsdl VideoEncoder"`
		Audio *encoder `xml:"http://www.onvif.org/ver20/media/wsdl AudioEncoder"`
	} `xml:"http://www.onvif.org/ver20/media/wsdl Configurations"`
}

type advertisedService struct {
	Namespace string `xml:"http://www.onvif.org/ver10/device/wsdl Namespace"`
	Address   string `xml:"http://www.onvif.org/ver10/device/wsdl XAddr"`
	Version   struct {
		Major int `xml:"http://www.onvif.org/ver10/schema Major"`
		Minor int `xml:"http://www.onvif.org/ver10/schema Minor"`
	} `xml:"http://www.onvif.org/ver10/device/wsdl Version"`
}

func selectMedia2Service(services []advertisedService, endpoint *url.URL) (any, error) {
	var chosen *advertisedService
	ambiguous := false
	for _, service := range services {
		service.Address = strings.TrimSpace(service.Address)
		if strings.TrimSpace(service.Namespace) != media2Service || service.Version.Major < 0 || service.Version.Minor < 0 ||
			!sameCameraAddress(service.Address, endpoint, endpoint.Scheme) {
			continue
		}
		if chosen == nil || service.Version.Major > chosen.Version.Major ||
			(service.Version.Major == chosen.Version.Major && service.Version.Minor > chosen.Version.Minor) {
			selected := service
			chosen, ambiguous = &selected, false
		} else if service.Version == chosen.Version && service.Address != chosen.Address {
			ambiguous = true
		}
	}
	if chosen == nil || ambiguous {
		return nil, errors.New("ONVIF device did not advertise an unambiguous same-camera Media2 service")
	}
	return map[string]any{"media_endpoint": chosen.Address, "namespace": media2Service,
		"version": map[string]int{"major": chosen.Version.Major, "minor": chosen.Version.Minor}}, nil
}

type mediaURIResponse struct {
	Media struct {
		URI string `xml:"http://www.onvif.org/ver10/schema Uri"`
	} `xml:"http://www.onvif.org/ver10/media/wsdl MediaUri"`
}

type media2URIResponse struct {
	URI string `xml:"http://www.onvif.org/ver20/media/wsdl Uri"`
}

type onvifResponse struct {
	XMLName xml.Name `xml:"http://www.w3.org/2003/05/soap-envelope Envelope"`
	Body    struct {
		Fault        *struct{} `xml:"http://www.w3.org/2003/05/soap-envelope Fault"`
		Capabilities *struct {
			Value struct {
				Media struct {
					Address string `xml:"http://www.onvif.org/ver10/schema XAddr"`
				} `xml:"http://www.onvif.org/ver10/schema Media"`
			} `xml:"http://www.onvif.org/ver10/device/wsdl Capabilities"`
		} `xml:"http://www.onvif.org/ver10/device/wsdl GetCapabilitiesResponse"`
		Profiles *struct {
			Values []mediaProfile `xml:"http://www.onvif.org/ver10/media/wsdl Profiles"`
		} `xml:"http://www.onvif.org/ver10/media/wsdl GetProfilesResponse"`
		Stream   *mediaURIResponse `xml:"http://www.onvif.org/ver10/media/wsdl GetStreamUriResponse"`
		Snapshot *mediaURIResponse `xml:"http://www.onvif.org/ver10/media/wsdl GetSnapshotUriResponse"`
		Services *struct {
			Values []advertisedService `xml:"http://www.onvif.org/ver10/device/wsdl Service"`
		} `xml:"http://www.onvif.org/ver10/device/wsdl GetServicesResponse"`
		Media2Profiles *struct {
			Values []media2Profile `xml:"http://www.onvif.org/ver20/media/wsdl Profiles"`
		} `xml:"http://www.onvif.org/ver20/media/wsdl GetProfilesResponse"`
		Media2Stream   *media2URIResponse `xml:"http://www.onvif.org/ver20/media/wsdl GetStreamUriResponse"`
		Media2Snapshot *media2URIResponse `xml:"http://www.onvif.org/ver20/media/wsdl GetSnapshotUriResponse"`
	} `xml:"http://www.w3.org/2003/05/soap-envelope Body"`
}

func onvifNeedsProfile(kind string) bool {
	return kind == "stream" || kind == "media2-stream" || kind == "snapshot" || kind == "media2-snapshot"
}

func requestONVIF(ctx context.Context, endpoint *url.URL, login cameraLogin, kind, profile string) (any, error) {
	if endpoint.Scheme == "http" && !login.AllowHTTP {
		return nil, errors.New("HTTP ONVIF requires allow_http in the private credential file")
	}
	if !authorizedLocalURL(endpoint, "http", "https") || endpoint.Path == "" {
		return nil, errors.New("provide an explicit private-IP ONVIF service endpoint")
	}
	if onvifNeedsProfile(kind) && !cleanText(profile, 128) {
		return nil, errors.New("invalid ONVIF profile token")
	}
	var service, method, body string
	switch kind {
	case "services":
		service, method = deviceService, "GetCapabilities"
		body = "<m:GetCapabilities><m:Category>Media</m:Category></m:GetCapabilities>"
	case "profiles":
		service, method, body = mediaService, "GetProfiles", "<m:GetProfiles/>"
	case "media2-services":
		service, method = deviceService, "GetServices"
		body = "<m:GetServices><m:IncludeCapability>false</m:IncludeCapability></m:GetServices>"
	case "media2-profiles":
		service, method = media2Service, "GetProfiles"
		body = "<m:GetProfiles><m:Type>VideoEncoder</m:Type><m:Type>AudioEncoder</m:Type></m:GetProfiles>"
	case "media2-stream":
		service, method = media2Service, "GetStreamUri"
		body = "<m:GetStreamUri><m:Protocol>RTSP</m:Protocol><m:ProfileToken>" + xmlText(profile) + "</m:ProfileToken></m:GetStreamUri>"
	case "stream":
		service, method = mediaService, "GetStreamUri"
		body = "<m:GetStreamUri><m:StreamSetup><t:Stream>RTP-Unicast</t:Stream><t:Transport><t:Protocol>RTSP</t:Protocol></t:Transport></m:StreamSetup><m:ProfileToken>" +
			xmlText(profile) + "</m:ProfileToken></m:GetStreamUri>"
	case "snapshot", "media2-snapshot":
		service, method = mediaService, "GetSnapshotUri"
		if kind == "media2-snapshot" {
			service = media2Service
		}
		body = "<m:GetSnapshotUri><m:ProfileToken>" + xmlText(profile) + "</m:ProfileToken></m:GetSnapshotUri>"
	default:
		return nil, errors.New("unknown ONVIF operation")
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return nil, err
	}
	security := usernameToken(login, nonce[:], time.Now().UTC().Format(time.RFC3339))
	packet := fmt.Sprintf(`<s:Envelope xmlns:s="%s" xmlns:m="%s" xmlns:t="http://www.onvif.org/ver10/schema" xmlns:wsse="%s" xmlns:wsu="%s"><s:Header>%s</s:Header><s:Body>%s</s:Body></s:Envelope>`,
		soapSpace, service, wsseNamespace, wsuNamespace, security, body)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), strings.NewReader(packet))
	if err != nil {
		return nil, errors.New("invalid ONVIF endpoint")
	}
	request.Header.Set("Content-Type", `application/soap+xml; charset=utf-8; action="`+service+"/"+method+`"`)
	config, err := cameraTLSConfig(endpoint, login.CAPEM)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: rejectRedirect,
		Transport: &http.Transport{DisableKeepAlives: true, DisableCompression: true, TLSClientConfig: config}}
	response, err := client.Do(request)
	if err != nil {
		return nil, errors.New("ONVIF endpoint connection failed")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ONVIF endpoint returned HTTP %d", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, 65537))
	var decoded onvifResponse
	if err != nil || len(data) > 65536 || xml.Unmarshal(data, &decoded) != nil || decoded.Body.Fault != nil {
		return nil, errors.New("ONVIF endpoint returned an invalid response or SOAP fault")
	}
	switch kind {
	case "services":
		if decoded.Body.Capabilities == nil {
			return nil, errors.New("ONVIF device did not return capabilities")
		}
		address := strings.TrimSpace(decoded.Body.Capabilities.Value.Media.Address)
		if !sameCameraAddress(address, endpoint, endpoint.Scheme) {
			return nil, errors.New("ONVIF media address does not match the selected camera and scheme")
		}
		return map[string]string{"media_endpoint": address}, nil
	case "profiles":
		if decoded.Body.Profiles == nil || len(decoded.Body.Profiles.Values) > 40 {
			return nil, errors.New("ONVIF media service returned an invalid profile list")
		}
		profiles := []mediaProfile{}
		for _, value := range decoded.Body.Profiles.Values {
			if cleanText(value.Token, 128) && cleanText(value.Name, 128) {
				profiles = append(profiles, value)
			}
		}
		return map[string]any{"profiles": profiles}, nil
	case "media2-services":
		if decoded.Body.Services == nil || len(decoded.Body.Services.Values) > 128 {
			return nil, errors.New("ONVIF device returned an invalid service list")
		}
		return selectMedia2Service(decoded.Body.Services.Values, endpoint)
	case "media2-profiles":
		if decoded.Body.Media2Profiles == nil || len(decoded.Body.Media2Profiles.Values) > 40 {
			return nil, errors.New("ONVIF Media2 service returned an invalid profile list")
		}
		profiles := []mediaProfile{}
		for _, value := range decoded.Body.Media2Profiles.Values {
			if cleanText(value.Token, 128) && cleanText(value.Name, 128) {
				profiles = append(profiles, mediaProfile{Token: value.Token, Name: value.Name, Video: value.Config.Video, Audio: value.Config.Audio})
			}
		}
		return map[string]any{"profiles": profiles}, nil
	case "snapshot", "media2-snapshot":
		var address string
		if kind == "media2-snapshot" && decoded.Body.Media2Snapshot != nil {
			address = strings.TrimSpace(decoded.Body.Media2Snapshot.URI)
		} else if kind == "snapshot" && decoded.Body.Snapshot != nil {
			address = strings.TrimSpace(decoded.Body.Snapshot.Media.URI)
		}
		if !sameCameraAddress(address, endpoint, endpoint.Scheme) {
			return nil, errors.New("ONVIF snapshot URI must match the selected camera and scheme with no credentials or query")
		}
		return map[string]string{"snapshot_endpoint": address, "profile": profile}, nil
	default:
		var address string
		if kind == "media2-stream" && decoded.Body.Media2Stream != nil {
			address = strings.TrimSpace(decoded.Body.Media2Stream.URI)
		} else if kind == "stream" && decoded.Body.Stream != nil {
			address = strings.TrimSpace(decoded.Body.Stream.Media.URI)
		}
		if !sameCameraAddress(address, endpoint, "rtsp") {
			return nil, errors.New("ONVIF stream URI must be RTSP at the selected camera with no credentials or query")
		}
		return map[string]string{"rtsp_endpoint": address, "profile": profile}, nil
	}
}

func sameCameraAddress(address string, original *url.URL, scheme string) bool {
	uri, err := url.Parse(address)
	return err == nil && len(address) <= 1024 && authorizedLocalURL(uri, scheme) && uri.Hostname() == original.Hostname() && uri.Path != ""
}

func onvifCommand(args []string) error {
	if len(args) < 4 || len(args) > 5 || args[len(args)-1] != "--confirm" {
		return errors.New("explicit camera endpoint, private credentials and --confirm required")
	}
	if onvifNeedsProfile(args[0]) != (len(args) == 5) {
		return errors.New("explicit camera endpoint, private credentials and --confirm required")
	}
	endpoint, err := url.Parse(args[1])
	if err != nil {
		return errors.New("invalid ONVIF service endpoint")
	}
	login, err := readCameraLogin(args[2])
	if err != nil {
		return err
	}
	profile := ""
	if len(args) == 5 {
		profile = args[3]
	}
	result, err := requestONVIF(context.Background(), endpoint, login, args[0], profile)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(result)
}
