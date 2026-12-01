# Install the Watchtower station bundle

Use a bundle built for your operating system and CPU. Install Bash, OpenSSL, and Kujo 1.10.0 or newer separately. Verify the archive's SHA-256 digest against the value provided through a trusted channel, then unpack it into a directory accessible to the station account.

```sh
export WATCHTOWER_DATA=/absolute/private/watchtower-data
./watchtower preflight runtime
./watchtower init
./watchtower start
```

Run as an unprivileged account. Open the URL printed by `./watchtower dashboard` from the station and use the token printed by `./watchtower token` in a private terminal. The management listener binds to loopback. Use a service supervisor to run a headless deployment from this unpacked directory with the same `WATCHTOWER_DATA`. Stop the old station and create a verified offline backup before upgrading the bundle.

Install FFmpeg separately if you use file, RTSP, or webcam adapters or H.264 clip export. The archive includes the Kujo source, browser assets, and native station adapter. The Apple Vision adapter and Android APK are separate. `bundle.json` records the source commit, target, toolchain, native binary digest, and SHA-256 of each notice in `LICENSE` and `licenses/`.
