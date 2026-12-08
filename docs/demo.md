# Watchtower demonstration

## Synthetic station

1. Run `scripts/demo` from the checkout. Open the printed Command URL and use the token file from the temporary demo directory to sign in.
2. Open **Live view** and select the **Synthetic fixture** group. Show both labeled camera feeds and their freshness. The pattern changes every few seconds.
3. Open **Events** and select **Show frame** on a motion event. Note its time. In **Timeline**, expand **Timeline events**, find the matching motion event and select **Open event recording**. Use **Verify evidence** to check the stored frame. Choose **Return to recording results** to scrub the wider recording history. Open **Alerts** to show the local motion notices.
4. Open **Properties** and select **Synthetic workshop**. Show both camera placements and their estimated coverage.
5. For deterministic object-event and baseline evidence, run `python3 tests/perimeter_inference.py` and `KUJO_MODULE_PATH=. kujo run tests/intelligence.kujo`. Keep the object and baseline examples labeled as fixtures.
6. Stop the demo with Ctrl+C. The generated footage and local state stay in its private demo directory.

## Physical station

Use the [authorized Android acceptance procedure](../specs/android-acceptance.md) with a test scene you control. Record the installed APK digest and handset model first. Use the same scene and camera for pairing, live view, local recording, motion, playback, WAN-off operation and Wi-Fi recovery.

## Launch-video sequence

Keep the synthetic and physical sequences visibly labeled. Open with the two synthetic feeds, then show the captured motion event, its verified recording and the linked property layout. Show a successful object fixture only with its synthetic label. For the physical sequence, show app installation and pairing, move an object in the controlled scene, then follow its event into Timeline. Restore Wi-Fi and show a new frame after recovery. Keep tokens, certificate material, device serials and private network addresses out of the recording.
