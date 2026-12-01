# Authorized peer exchange

Watchtower operates without Overwatch or Citadel. Use the local station administrator account to select a report for export. Review the scope, classification, and recipient before approving. The commands use local files and an explicitly chosen peer executable. They have no scheduled sender or live-feed destination.

## Export and verify

Use a separate shared secret per recipient alias. Generate 32 random bytes with `openssl rand -hex 32` and save the lowercase hex text to an owner-only regular file with mode `0600` or `0400`. Keep that file separate from the packet and use a trusted channel to give the recipient the secret. Use absolute file paths in the commands. Packet files contain readable report and attachment content and need private custody.

Send this approval object through standard input to `./watchtower exchange export /path/to/recipient.key /path/to/new-packet.json`. Replace the sample camera ID and Unix millisecond timestamps with the reviewed values.

```json
{
  "approved": true,
  "recipient": "overwatch",
  "recipient_id": "site-operations",
  "classification": 2,
  "redaction": "identifiers",
  "report": {
    "kind": "infrastructure",
    "camera_id": "0123456789012345678901",
    "from": 1795996800000,
    "to": 1796083200000
  }
}
```

An Overwatch export selects one registered camera and one of `weekly-health`, `coverage`, `infrastructure`, or `performance`. It includes redacted operational report rows. Camera aliases are local to each packet. Any cross-system mapping must be confirmed by the operator. A Citadel export may select any [Watchtower report kind](operations.md#reports-and-review-briefs) and may specify `"camera_id": null` to explicitly cover the property. Set `"redaction": "none"` and classification 2 to 4 to attach up to three explicitly named JPEG frame IDs in the optional `frames` array. Each file must match the report's camera and time scope and the recorded checksum. Identifier redaction withholds camera and zone names and evidence identifiers. Timing and counts remain private operational data.

`./watchtower exchange verify overwatch site-operations /path/to/recipient.key /path/to/new-packet.json` authenticates the packet and prints its metadata receipt without requiring a running station. Use `citadel` in place of `overwatch` for a Citadel packet, and pass the alias the sender selected.

## Export a selected recording clip

Run `./watchtower exchange export-clip /path/to/recipient.key /path/to/new-packet.json` and send an explicit approval over standard input. Set `recipient` to `citadel`, choose a recipient alias, set classification to 2–4, and set redaction to `none`. The `report` must name the same camera as `clip`. Use inclusive `from` and exclusive `to` epoch milliseconds for the reviewed recording range.

```json
{
  "approved": true,
  "recipient": "citadel",
  "recipient_id": "ordered-evidence",
  "classification": 2,
  "redaction": "none",
  "report": {
    "kind": "evidence",
    "camera_id": "0123456789012345678901",
    "from": 1795996800000,
    "to": 1795996830000
  },
  "clip": {
    "camera_id": "0123456789012345678901",
    "from": 1795996800000,
    "to": 1795996830000
  }
}
```

A clip uses the existing FFmpeg adapter to turn 2–250 checksum-verified, contiguous frames into a silent H.264 MP4. The selected range must fit inside the report and span at most 60 seconds. A gap over five seconds or an MP4 over 2 MiB rejects the export. The packet carries the clip checksum, exact selected interval, and the ordered source frame IDs, receive times, sizes and checksums. The MP4 is a derived recording. The source frames remain the underlying evidence.

Use the same `exchange verify` and `exchange import-citadel` commands for this packet. To extract the MP4, pass the receipt's `clip_id` to `exchange extract-citadel` and approve the returned packet file digest. Use a new destination path.

## Correlate Overwatch observations

Use `./watchtower exchange correlate-overwatch /path/to/overwatch /path/to/overwatch.key /path/to/overwatch-packet.json`. Send `approved: true`, the reviewed `expected_overwatch_digest`, the registered Watchtower `camera_ids` (up to 8), the zero-based `record_indices` (up to 16), and optionally `window_seconds` (0–300, default 30) as JSON on standard input.

Watchtower invokes Overwatch's native `citadel-verify` command and accepts selected network or Wi-Fi observations from authenticated `events` or `findings` packets. The private result lists retained-frame gaps and camera outage observations at overlapping times. Linked observations use one-second resolution. Coarse observations use one-minute resolution. A match is evidence of temporal overlap. Establishing cause requires independent evidence. Keep the original authenticated Overwatch packet and the Watchtower source observations to substantiate any claim.

The existing Overwatch CLI authenticates its own packet format. Use the Watchtower verifier for Watchtower-produced exports.

## Import into Citadel

Use `./watchtower exchange import-citadel /path/to/citadel ordered-evidence /path/to/citadel.key /path/to/citadel-packet.json`. Send the following fields in an approval object through standard input using a protected input source.

- `approved` is `true`.
- `expected_file_sha256` is the exact packet checksum from the verification receipt.
- `vault` and `compartment` are the destination Citadel IDs.
- `title` is the local evidence title and `passphrase` unlocks the destination.

The bridge authenticates the packet locally and sends the exact verified bytes to Citadel's encrypted file import. Citadel applies the destination classification floor. Watchtower checks the returned file digest and classification, then requests Citadel's evidence verification for the imported original. Keep the returned record ID. If a receipt has `imported: true` and `verified: false`, inspect that record in Citadel before attempting another import.

To recover one selected attachment from an authenticated packet, use `./watchtower exchange extract-citadel ordered-evidence /path/to/citadel.key /path/to/citadel-packet.json FRAME_ID /path/to/new-frame.jpg`. Supply `approved: true` and the reviewed `expected_file_sha256` on standard input. Citadel holds the bundle as one evidence original. The Watchtower extractor verifies its contents before writing the requested JPEG.

## Shared contracts

`watchtower.exchange/v1` uses the same outer field structure as `overwatch.citadel-exchange/v1` with separate schema, producer, key identifier, and authentication domain. It carries UTF-8 compact, key-sorted JSON as `payload_json`. The envelope carries `schema`, `digest_algorithm`, `digest`, `mac_algorithm`, `mac`, and `payload_json`. The digest is lowercase SHA-256 of the exact payload string. The MAC is lowercase HMAC-SHA-256 of `watchtower-exchange/v1/envelope/` followed by that digest, using the 64-character lowercase key text as the HMAC key. The `key_id` is HMAC-SHA-256 of `watchtower-exchange/v1/recipient/<recipient>/<recipient_id>` with the same key. `file_sha256` in the receipt includes framing and the trailing newline. It binds approval to the exact file for Citadel import and JPEG extraction. The envelope limit is 5,000,000 bytes.

| Concept | Compatibility |
| --- | --- |
| Observation | Keep producer, timestamp, source, and resolution. Overwatch uses seconds and Watchtower uses milliseconds. |
| Event | Retain the source event reference for an authorized correlation. A retained gap describes available footage between timestamps. |
| Finding | Preserve supporting observations and uncertainty. A correlation does not establish a new causal finding. |
| Evidence | Bind every selected file to its SHA-256 and byte count. Citadel verifies the complete imported original and Watchtower verifies attachments. |
| Report | Preserve the native report schema, period, camera scope, limitations, and redaction policy. |
| Asset | Use operator-confirmed mappings. Watchtower camera IDs are local, and exported aliases are packet-specific. |
| Authorization | Approve the selected scope and recipient. A packet key authenticates exchange bytes, while application credentials grant local access. |
| Provenance | Preserve producer, schema, times, digests, recipient alias, and the applicable evidence classification. |

Clip packets use `watchtower.exchange/v2` with one `video/mp4` attachment and the version-specific `watchtower-exchange/v2/` HMAC domain. Version 1 remains the format for reports and JPEG attachments. Citadel holds the verified packet as the encrypted evidence original.
