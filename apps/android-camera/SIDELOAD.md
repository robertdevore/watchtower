# Install Watchtower Camera

Use this package with an Android phone or tablet you control. Use development-signed builds for supervised testing. You need an Android 8.0 or newer device with a camera, Android Platform Tools on your workstation, and a running Watchtower station.

1. Extract the ZIP. Confirm the APK SHA-256 and signer fingerprint against values supplied by the operator through a trusted channel. The build includes a verification receipt.
2. Connect the Android device over USB. Enable USB debugging and approve the workstation on the device. Run `adb devices -l` to identify the authorized device, then run `adb -s SERIAL install -r watchtower-camera.apk`.
3. Open **Watchtower Camera**, allow camera access, and follow [Pair Android](https://github.com/robertdevore/watchtower#pair-android). Scan a code displayed by the station or enter the pairing fields manually. Verify the TLS fingerprint before requesting pairing and approve the camera in Command.
4. Start foreground capture and confirm the camera is receiving frames in Command. Use **Stop** when finished. Follow the [physical acceptance procedure](https://github.com/robertdevore/watchtower/blob/main/specs/android-acceptance.md) for release testing.

Use the same signing identity for upgrades. If Android reports a signer mismatch, keep the installed app until you have confirmed which build to use. Uninstalling removes its existing pairing and local settings.
