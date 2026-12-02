# Physical Android acceptance

Status pending operator access. Record model, Android and build versions, front/rear capabilities, advertised JPEG outputs and available video encoders before claiming compatibility.

1. Build and verify the APK. Connect a phone with USB debugging and approve the computer on the phone. Run `adb devices -l`, then `adb install -r build/watchtower-camera.apk`.
2. Open Watchtower Camera. Use an authorized nonsensitive test scene. Grant camera access and confirm there is no microphone prompt.
3. Start the workstation service with its gateway bound to the Mac's LAN address. Enter the HTTPS endpoint, fingerprint and generated pairing ticket on the phone. Check the pending request in Command and approve it.
4. Start preview and streaming. Match the visible preview and Command feed while moving a high-contrast object across the scene. Confirm camera health and start recording.
5. Verify a motion event and follow its recording reference. Play historical footage and verify the referenced frame digest.
6. Turn Wi-Fi off. Wait for the live view to retire the stale frame and report stale health. Re-enable Wi-Fi and confirm a fresh frame arrives.
7. Disconnect the router WAN while preserving LAN. Demonstrate streaming, recording and historical playback.
8. Stop capture. Confirm the preview closes and that uploads cease. An upload sent before Stop may finish at the station. Revoke the device and confirm the phone cannot resume uploading.
9. Repeat capture with the second lens if available. Confirm the foreground controls, screen dimming and restore, and optional sensor settings. Record unavailable settings with the advertised capabilities. Lock the phone or leave the activity during capture and verify that uploads stop.
10. Preserve sanitized receipts, dates and verdicts for each step. Keep footage, keys, device serials and LAN addresses out of source control.

Fixture receipts must be labeled synthetic.

## Run receipt

Record the Watchtower commit, APK SHA-256 and signature result, test date, phone model and OS version, approved test scene, and evidence location. Use a private run copy of this checklist. Status is **pending** for all scenarios until an authorized handset run supplies evidence.

| ID | Observation to record |
| --- | --- |
| 01 | APK installs with the expected signature and application version. |
| 02 | App opens and remains usable. |
| 03 | Camera permission is granted for the test. |
| 04 | Microphone stays off and no microphone prompt appears. |
| 05 | Command generates a fresh pairing ticket. |
| 06 | Handset pairs with the verified station TLS fingerprint. |
| 07 | Device is registered and upload follows operator approval. |
| 08 | Foreground capture sends fresh frames. |
| 09 | Mac displays the matching live test scene. |
| 10 | Selected recording mode retains new footage. |
| 11 | The operator introduces controlled motion. |
| 12 | Command shows a motion event at the observed time. |
| 13 | Historical playback shows the retained scene. |
| 14 | The event's recording reference resolves and its digest verifies. |
| 15 | The test handset disconnects from Wi-Fi. |
| 16 | Command retires the stale frame and reports the outage. |
| 17 | The handset rejoins the authorized test LAN. |
| 18 | New live capture resumes under the existing grant. |
| 19 | The operator disconnects WAN while preserving LAN. |
| 20 | Upload and recording continue without WAN access. |
| 21 | Historical playback works with WAN disconnected. |
| 22 | The operator stops the camera. |
| 23 | Preview closes and the station receives no newly captured frames after Stop. |
| 24 | Command revokes the handset credential. |
| 25 | The prior credential is refused on a reconnect attempt. |
| 26 | During capture the app shows the confirmed camera and station, JPEG format, target rate, acknowledgment latency and a measured upload rate after repeated acknowledgments. |
| 27 | Dim display keeps status, preview and Stop camera visible. Restore display brightness and stopping capture both restore the prior brightness. |
| 28 | For each available lens, exercise the focus, exposure and lighting choices or record the device's reported limitation. Use a marked nonsensitive scene to confirm a quarter-turn override in Command. Confirm the torch goes out on stop. |
| 29 | Lock the screen or leave the app during capture. Confirm the station receives no fresh uploads and returning to the app requires manually restarting capture. |
| 30 | Create a private QR code in Command. Scan it with the handset and confirm that the address, certificate pin and ticket are filled locally. Cancel or background the scanner and confirm it stops. Scan again, explicitly request pairing, confirm operator approval is required, and verify that the used or expired ticket is refused on a second attempt. Compare the manual fallback. |
