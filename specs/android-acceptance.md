# Physical Android acceptance

Status pending operator access. Record model, Android and build versions, front/rear capabilities, advertised JPEG outputs and available video encoders before claiming compatibility.

1. Build and verify the APK. Connect a phone with USB debugging and approve the computer on the phone. Run `adb devices -l`, then `adb install -r build/watchtower-camera.apk`.
2. Open Watchtower Camera. Use an authorized nonsensitive test scene. Grant camera access and confirm there is no microphone prompt.
3. Start the workstation service with its gateway bound to the Mac's LAN address. Enter the HTTPS endpoint, fingerprint and generated pairing ticket on the phone. Check the pending request in Command and approve it.
4. Start preview and streaming. Match the visible preview and Command feed while moving a high-contrast object across the scene. Confirm camera health and start recording.
5. Verify a motion event and follow its recording reference. Play historical footage and verify the referenced frame digest.
6. Turn Wi-Fi off. Wait for the live view to retire the stale frame and report stale health. Re-enable Wi-Fi and confirm a fresh frame arrives.
7. Disconnect the router WAN while preserving LAN. Demonstrate streaming, recording and historical playback.
8. Stop capture. Confirm the preview closes and that the workstation receives no new frames. Revoke the device and confirm the phone cannot resume uploading.
9. Preserve sanitized receipts, dates and verdicts for each step. Keep footage, keys, device serials and LAN addresses out of source control.

Fixture receipts must be labeled synthetic.
