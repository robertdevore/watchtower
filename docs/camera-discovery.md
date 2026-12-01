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

The RTSP adapter accepts anonymous RTSP at a private IP and a URI without a query. Snapshot and MJPEG adapters support anonymous HTTP(S) and optional HTTPS Basic authentication. Pass the absolute credential-file path after the input for `adapter-probe` and after the new adapter config path for `adapter-enroll`. Camera credentials stay in the local file, separate from the station ingestion credential. The single-frame probe reports decoded JPEG dimensions and timing and leaves the station registry and media untouched. Enrollment creates a pending adapter that still needs administrator approval.

The fixture verification covers WS-Discovery reply parsing, ONVIF Device and Media v1 responses, endpoint restrictions, and a file-to-JPEG connection test. Hardware compatibility requires a test with the selected physical camera. The adapter catalog reports video paths only. Camera control, audio, Media2, and upstream authentication for RTSP are outside the implemented subset.
