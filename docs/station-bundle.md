# Install the Watchtower station bundle

Use a bundle built for your operating system and CPU. Install Bash, OpenSSL, and Kujo 1.10.0 or newer separately. Verify the archive's SHA-256 digest against the value provided through a trusted channel, then unpack it into a directory accessible to the station account.

```sh
export WATCHTOWER_DATA=/absolute/private/watchtower-data
./watchtower preflight runtime
./watchtower init
./watchtower start
```

Run as an unprivileged account. Open the URL printed by `./watchtower dashboard` from the station and use the token printed by `./watchtower token` in a private terminal. The management listener binds to loopback. Stop the old station and create a verified offline backup before upgrading the bundle.

Install FFmpeg separately if you use file, RTSP, or webcam adapters or H.264 clip export. The archive includes the Kujo source, browser assets, and native station adapter. The Apple Vision adapter and Android APK are separate. `bundle.json` records the source commit, target, toolchain, native binary digest, and SHA-256 of each notice in `LICENSE` and `licenses/`.

## Run under a local service manager

Install Python 3 for the configuration generator. Initialize and test the station in the foreground, then stop it before starting the service. Use the same absolute `WATCHTOWER_DATA` and Kujo executable as the foreground test. Add `--port PORT` if you use a nondefault management port. Add `--lan PRIVATE_IP:PORT` to enroll cameras through the TLS gateway on an approved private interface. The default enables loopback management.

### Linux systemd user service

From the unpacked bundle, run these commands as the station account.

```sh
umask 077
mkdir -p "$HOME/.config/systemd/user"
scripts/station-service systemd --data "$WATCHTOWER_DATA" --kujo "$(command -v kujo)" \
  > "$HOME/.config/systemd/user/watchtower.service"
systemctl --user daemon-reload
systemctl --user enable --now watchtower.service
journalctl --user -u watchtower.service -n 30
```

For a headless station that must start before login and survive logout, ask the host administrator to enable systemd lingering for the station account. Before an upgrade or offline backup, run `systemctl --user stop watchtower.service`. If the bundle path changes, regenerate the definition and reload the user manager before restarting. To uninstall, run `systemctl --user disable --now watchtower.service`, remove the unit file, and reload the user manager. Apply the recording owner's retention policy to the station data. [systemd service documentation](https://www.freedesktop.org/software/systemd/man/latest/systemd.service.html) · [loginctl documentation](https://www.freedesktop.org/software/systemd/man/latest/loginctl.html)

### macOS LaunchAgent

From the unpacked bundle, run these commands as the station account in its login session.

```sh
umask 077
mkdir -p "$HOME/Library/LaunchAgents"
agent="$HOME/Library/LaunchAgents/org.kujolang.watchtower.station.plist"
scripts/station-service launchd --data "$WATCHTOWER_DATA" --kujo "$(command -v kujo)" \
  > "$agent"
plutil -lint "$agent"
launchctl bootstrap "gui/$(id -u)" "$agent"
```

The LaunchAgent runs during that account's login session. Logs are in `station.log` and `station-errors.log` in the private station data directory. Before replacing the bundle or making an offline backup, unload it with `launchctl bootout "gui/$(id -u)/org.kujolang.watchtower.station"`. Regenerate the definition if the bundle path changes, then bootstrap it again. To uninstall, unload the service and remove the plist. Apply the recording owner's retention policy to the station data. [Apple launchd documentation](https://developer.apple.com/library/archive/documentation/MacOSX/Conceptual/BPSystemStartup/Chapters/CreatingLaunchdJobs.html)
