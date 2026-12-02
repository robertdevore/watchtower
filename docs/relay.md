# Relay

Relay is an optional HTTPS listener for scoped viewing over a network the operator manages. The station and camera gateway continue to use their existing local interfaces. Relay starts only when invoked and can be stopped independently. The default local deployment needs no VPN, account, or remote service.

## Start a private listener

Build the native adapter and start Watchtower as usual. Choose a local address on an operator-controlled private network and allow only the viewer's assigned address or a dedicated viewer subnet. Set a browser hostname or IP covered by a current TLS certificate trusted by the viewer device. Keep the PEM key in a regular owner-only file. The host and port must match the authority in the viewer's URL.

```sh
./watchtower relay 10.24.0.2:8782 10.24.0.10/32 station.example.internal:8782 \
  /absolute/relay-cert.pem /absolute/relay-key.pem --confirm
```

On the private network, the viewer opens `https://station.example.internal:8782` and pastes a camera-scoped, expiring viewer token issued on the station. Open only this private listener in host firewall rules for the authorized peer. Keep Watchtower's management port local. Avoid public forwarding, public proxies, or subnet routes that make Relay reachable outside the approved network.

Relay checks the socket peer against the configured CIDR and checks the requested host. Viewer authentication, camera grants and revocation are enforced by the station on each request. Live grants allow masked live frames. Review and export grants allow review and linked retained playback on Relay. Protected evidence verification, dedicated export, station administration, and camera enrollment are available through their original local surfaces. A revoked or rotated viewer token loses future Relay access. Previously viewed media remains with the viewer.

A review or export viewer can inspect a known recording or event ID with the same camera scope as the listing routes. Discover the available paths with the viewer credential. [Local API](protocol.md)

## Transport options

Relay has no hosted service fee. The operator supplies the transport and certificates. Network operators can observe connection endpoints, timing, and transfer volumes.

| Transport | Setup and boundaries |
| --- | --- |
| User-managed WireGuard or equivalent private VPN | Bind the assigned VPN address and admit the exact authorized peer IP or dedicated subnet. Keep peer/public-key routing and host firewall rules under operator control. Watchtower adds no hosted coordination dependency. A self-hosted VPN endpoint may incur hosting and traffic costs. [WireGuard cryptokey routing](https://www.wireguard.com/#cryptokey-routing) |
| Tailscale private tailnet | Bind an assigned tailnet IP that the OS makes available locally. Relay accepts the IPv4 shared address range and IPv6 unique local addresses. Restrict the listener in the tailnet access policy as well as in Relay. Tailscale may relay encrypted overlay traffic and collect device and connection metadata. Provider terms and pricing apply. Keep public Funnel disabled for this service. [Reserved IP addresses](https://tailscale.com/docs/reference/reserved-ip-addresses) · [Tailscale encryption](https://tailscale.com/docs/concepts/tailscale-encryption) · [Privacy policy](https://tailscale.com/legal/privacy-policy) · [Pricing](https://tailscale.com/pricing) |
| Authenticated SSH forward | Bind Relay to `127.0.0.1:8782` and admit `127.0.0.1/32`. Set `127.0.0.1:8782` as the HTTPS authority and use a viewer-trusted certificate with a matching IP SAN. On the viewer, forward local loopback to the station's Relay over an existing authorized SSH account. Use host key verification and limit this account's forwarding destinations on the SSH server. [OpenSSH manual](https://man.openbsd.org/ssh) |
| WebRTC and self-hosted TURN | These remain alternative transports for a future streaming architecture. They would require authenticated signaling, separate peer admission, media permissions, and a policy for ICE address disclosure. TURN adds a relay host, traffic costs and connection metadata. Relay currently carries the same masked JPEG view and playback as local Command. [WebRTC privacy considerations](https://www.w3.org/TR/webrtc/) |

For the loopback SSH option, connect to the station's approved SSH address.

```sh
ssh -NT -o ExitOnForwardFailure=yes -L 127.0.0.1:8782:127.0.0.1:8782 relayuser@station
```

Then open `https://127.0.0.1:8782`. Relay sees the station-side loopback peer in this mode. SSH authenticates and admits the forwarding account, and the viewer token still determines camera access. The operator manages the tunnel or VPN and any host network rules. Stop the Relay process when remote viewing is finished.

Loopback TLS fixtures verify the browser, scope, and route boundaries. An isolated OpenSSH fixture also verified an authenticated forward with independent Relay TLS trust. Validate the chosen transport on its actual private network before relying on remote operation.

## Linux private-network playback result

On December 1, 2026, the verified Linux x86-64 station bundle from candidate `cd094b3c0170` and two private peers ran on an isolated Debian 12 bridge with no default route or published ports. The authorized peer used two concurrent HTTPS connections, each targeting four retained JPEGs per second for five minutes. The other peer was denied with HTTP 403 even with the same valid test credential. The management and camera gateway listeners refused connections from the viewer network.

The two viewers together retrieved and verified all 2,400 scheduled JPEGs against the retained files. Three exceeded the 250 ms frame deadline, so the strict pacing check failed. The scheduled-to-verified p95 was 60.71 ms and 60.46 ms, with maxima of 362.62 ms and 255.04 ms. The workload used four small generated 640 × 360 JPEGs recorded before playback. Operator-network, larger-frame, and concurrent-recording performance remain unverified. [Benchmark receipt](benchmarks/linux-2026-12-01-relay-private-playback.json)

## Reproduce the private-network playback test

Run the [private-network fixture](../tests/relay_private_network.py) on disposable peers of an isolated private network with Python 3. Use a built station bundle, Kujo, OpenSSL, and synthetic JPEGs on the station. Substitute the station and viewer addresses for the example addresses. Put the fixture and its companion `core_install.py` in the same directory on each peer. Create a fresh exchange directory with mode 0700 on each peer.

On the station at `172.29.187.10`, admit only the viewer at `172.29.187.11`. The fixture starts a fresh station, records the supplied JPEGs, and issues a temporary camera-scoped review credential.

```sh
python3 tests/relay_private_network.py station /path/to/bundle /path/to/exchange \
  172.29.187.10 172.29.187.11/32 /path/to/generated/*.jpg
```

Once `viewer.json` appears, copy it and `relay.pem` through a local test transport to the viewer's private exchange directory. The JSON contains the temporary viewer credential. Keep it private and leave the TLS private key on the station. Verify pacing with one or more concurrent viewer processes.

```sh
python3 tests/relay_private_network.py viewer /path/to/exchange --seconds 300 --fps 4
```

From a disposable peer outside the allowed CIDR on the same test network, copy the same test files and run the viewer with `--denied`. That peer must receive HTTP 403 even with the valid credential. Touch `stop` in the station exchange directory when both checks finish, then remove all temporary exchange directories. The station fixture also expires after 15 minutes.

The viewer verifies that the station's management and camera gateway ports are unreachable from its network, checks that a credential is required, and hashes each returned JPEG against the retained file. For full cadence, require `verified_frames` to equal `seconds * fps` and `beyond_frame_deadline` to be zero. The latency starts at the scheduled request time and ends when the JPEG digest has been verified. This measures HTTP playback delivery through Relay with a generated workload.
