# Camera discovery and connection tests

Use an interface and camera network you are authorized to inspect. In Command Center, open **Cameras** and expand **Discover ONVIF cameras**. Load eligible interfaces, review the interface and IPv4 subnet, confirm authorization, and send the probe. The equivalent station commands are:

```sh
./watchtower discover-interfaces
./watchtower discover en0 192.168.10.0/24 --confirm
./watchtower adapter-capabilities
```

The station sends one link-local ONVIF WS-Discovery Probe to UDP multicast on the selected interface, with TTL 1. The canonical private IPv4 subnet must be /16 through /30 and inside the interface’s directly connected network. Multicast reaches the local link. The selected subnet filters replies. The station accepts replies correlated to the current Probe and keeps literal HTTP(S) endpoints whose IP matches the sender. It displays up to 24 candidates as text. Discovery neither contacts the advertised endpoints nor enrolls cameras. [ONVIF Profile S client test specification](https://www.onvif.org/wp-content/uploads/2022/07/ONVIF_Profile_S_Client_Test_Specification_22.06.pdf#page=88)

Administrator API endpoints are available on loopback. `GET /v1/camera-discovery` lists interfaces and `POST /v1/camera-discovery` takes `{"interface":"en0","subnet":"192.168.10.0/24","confirmed":true}`. `GET /v1/camera-adapters` reports input types, runtime availability, supported authentication, and the station JPEG limits. Camera configuration accepts a `tags` array of up to eight unique trimmed strings of up to 32 characters.

## Read a camera profile

Use credentials issued by the camera owner. Store them in an absolute regular JSON file with access restricted to the station owner (`chmod 600`). Use a trusted HTTPS endpoint with a certificate valid for its IP. An authorized isolated camera network may require explicitly setting `allow_http` to `true` for ONVIF.

```json
{"username":"operator","password":"CAMERA_PASSWORD","allow_http":false}
```

Run a separate confirmed operation for each address or profile you review. The Device capability and Media v1 calls use WS-Security UsernameToken PasswordDigest. The commands return metadata only and refuse redirects and returned addresses on other hosts. [ONVIF Core Specification](https://www.onvif.org/onvif/specs/core/ONVIF-Core-Specification.pdf) · [ONVIF Operation Index](https://www.onvif.org/onvif/ver20/util/operationIndex.html)

```sh
./watchtower onvif-services "$DEVICE_ENDPOINT" "$AUTH_FILE" --confirm
./watchtower onvif-profiles "$MEDIA_ENDPOINT" "$AUTH_FILE" --confirm
./watchtower onvif-stream "$MEDIA_ENDPOINT" "$AUTH_FILE" "$PROFILE_TOKEN" --confirm
./watchtower adapter-probe rtsp "$RTSP_ENDPOINT" --confirm
./watchtower adapter-enroll rtsp "$RTSP_ENDPOINT" "Driveway" "$ADAPTER_CONFIG"
```

The RTSP recording adapter reads the first video track over TCP from a private RTSP or RTSPS endpoint. It refuses redirects and confines control traffic to the selected host, port, and scheme. FFmpeg decodes video from a short-lived local relay. Snapshot and MJPEG adapters support anonymous HTTP(S), HTTPS Basic, and HTTPS Digest. Pass the absolute credential-file path after the input for `adapter-probe` and after the new adapter config path for `adapter-enroll`. Camera credentials stay in the local file, separate from the station ingestion credential. The single-frame probe reports decoded JPEG dimensions and timing and leaves the station registry and media untouched. Enrollment creates a pending adapter that still needs administrator approval.

Synthetic fixtures verify AVC (H.264) and HEVC (H.265) decoding and historical JPEG playback from RTSPS sources. Decoding depends on the installed FFmpeg build. Use the confirmed probe with each camera profile before enrolling it. The HEVC fixture supplies video parameter sets in its RTSP description. [HEVC RTP payload specification](https://www.rfc-editor.org/rfc/rfc7798)

The running adapter retries interrupted connections. During an outage, live viewing becomes unavailable after its freshness window, while retained recordings remain playable. When the camera returns, the adapter can resume recording under the existing enrollment.

Live adapters can also start before the Watchtower station is ready. They retry a transport failure, HTTP 429 or a server error with delays from one to eight seconds. The adapter waits for the station to confirm an active enrollment before opening the camera feed. Revoked, pending or rejected credentials stop the adapter. Finite file imports report a startup failure immediately.

### Inspect an RTSP stream description

Run `./watchtower rtsp-describe "$RTSP_ENDPOINT" "$AUTH_FILE" --confirm` for a camera you are authorized to inspect. Omit the auth file for anonymous metadata. The command sends RTSP DESCRIBE to the selected private IP and returns declared track kinds and codec names. It refuses redirects and ignores track control addresses. To test decoding on the same endpoint, use `./watchtower adapter-probe rtsp "$RTSP_ENDPOINT" "$AUTH_FILE" --confirm`.

For a camera with a trusted TLS certificate valid for its IP, use an `rtsps://` endpoint. Credential files use Digest by default. The recording path supports SHA-256 and legacy MD5 Digest. Set `"auth":"basic"` only for a TLS camera that requires Basic. On an isolated authorized camera network with plain RTSP, the file must explicitly include `"auth":"digest","allow_http":true`. Plain RTSP leaves metadata, the Digest exchange, and video unencrypted.

For HTTPS or RTSPS cameras managed by a private certificate authority, include that authority's PEM certificate as the optional `ca_pem` string in the existing private credential JSON. This replaces system roots for that camera connection only. The camera certificate must still be valid for the selected IP, and the credential document must fit within 4 KiB. Obtain the certificate through a trusted administrative channel.

For HTTPS Digest, add `"auth":"digest"` to the camera credential file. The adapter selects the strongest supported Digest algorithm across separate challenge headers (SHA-512/256, SHA-256, then legacy MD5). Digest applies to GET requests at the configured URL only, requires a trusted certificate valid for the camera IP, and refuses redirects. Set `"auth":"basic"` or omit `auth` for Basic. The `allow_http` setting applies to ONVIF metadata calls only. ONVIF uses WS-Security regardless of this HTTP adapter setting. [RFC 7616](https://www.rfc-editor.org/rfc/rfc7616)

## Read a Media2 profile

Media2 uses a separate authorized path through the same private credential file. Review the highest advertised Media2 version on the selected camera and scheme before issuing the next command. The Media2 profile response includes configured encoder details when the camera returns them. The stream command requests RTSP over TCP and returns a URI for review before you start the adapter. [ONVIF Media2 specification](https://www.onvif.org/specs/srv/media/ONVIF-Media2-Service-Spec.pdf)

```sh
./watchtower onvif-media2-services "$DEVICE_ENDPOINT" "$AUTH_FILE" --confirm
./watchtower onvif-media2-profiles "$MEDIA2_ENDPOINT" "$AUTH_FILE" --confirm
./watchtower onvif-media2-stream "$MEDIA2_ENDPOINT" "$AUTH_FILE" "$PROFILE_TOKEN" --confirm
```

Media v1 and Media2 operations have read-only loopback fixture coverage for profile metadata and endpoint restrictions. Physical ONVIF compatibility requires testing the selected device. The station ingests video. Audio encoding is reported as profile metadata when available. Camera controls and audio capture remain outside the implemented subset.

## Test a JPEG snapshot

Resolve the selected profile's snapshot URI with the command for its media service. Review the returned `snapshot_endpoint` before probing. Lookup keeps the selected camera IP and HTTP(S) scheme and rejects credentials or query parameters in the returned URI. [ONVIF Media v1 WSDL](https://www.onvif.org/ver10/media/wsdl/media.wsdl) · [ONVIF Media2 specification](https://www.onvif.org/specs/srv/media/ONVIF-Media2-Service-Spec.pdf)

```sh
./watchtower onvif-snapshot "$MEDIA_ENDPOINT" "$AUTH_FILE" "$PROFILE_TOKEN" --confirm
./watchtower onvif-media2-snapshot "$MEDIA2_ENDPOINT" "$AUTH_FILE" "$PROFILE_TOKEN" --confirm
./watchtower adapter-probe snapshot "$SNAPSHOT_ENDPOINT" --confirm
```

The lookup reads metadata. The separately confirmed probe fetches and validates one JPEG. For a camera that requires Basic or Digest credentials for the JPEG endpoint, pass its private credential-file path before `--confirm` in the probe. To begin using a verified snapshot source, enroll it with `adapter-enroll snapshot` and approve it in Command.
