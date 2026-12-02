package org.kujolang.watchtower;

import android.Manifest;
import android.app.Activity;
import android.content.Intent;
import android.content.IntentFilter;
import android.content.pm.PackageManager;
import android.graphics.Color;
import android.graphics.ImageFormat;
import android.graphics.SurfaceTexture;
import android.hardware.camera2.*;
import android.media.ExifInterface;
import android.media.Image;
import android.media.ImageReader;
import android.os.*;
import android.text.InputType;
import android.util.Size;
import android.view.Surface;
import android.view.TextureView;
import android.view.View;
import android.view.ViewGroup;
import android.view.WindowManager;
import android.view.inputmethod.InputMethodManager;
import android.widget.*;
import org.json.JSONObject;

import java.io.ByteArrayInputStream;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.util.ArrayDeque;
import java.util.Arrays;
import java.util.LinkedHashMap;
import java.util.Locale;
import java.util.Map;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.RejectedExecutionException;
import java.util.concurrent.atomic.AtomicBoolean;
import java.util.concurrent.atomic.AtomicLong;
import javax.net.ssl.SSLException;

public final class CameraActivity extends Activity implements TextureView.SurfaceTextureListener {
    private static final int PAIRING_SCAN = 21;
    private final ExecutorService network = Executors.newSingleThreadExecutor();
    private final AtomicBoolean busy = new AtomicBoolean();
    private final AtomicLong sequence = new AtomicLong();
    private final Handler startupRetry = new Handler(Looper.getMainLooper());
    private final ArrayDeque<Long> acknowledgments = new ArrayDeque<>();
    private volatile int generation;
    private volatile boolean streaming;
    private volatile long retryAt;
    private HandlerThread worker;
    private Handler captureHandler;
    private CameraDevice camera;
    private CameraCaptureSession session;
    private ImageReader reader;
    private Surface previewSurface;
    private TextureView preview;
    private View previewCover;
    private ScrollView scroll;
    private LinearLayout settings;
    private TextView state;
    private TextView health;
    private TextView station;
    private TextView format;
    private TextView connection;
    private TextView tuningStatus;
    private EditText address, pin, ticket, name;
    private Spinner lens, resolution, fps, quality, rotation, focus, exposure, lighting;
    private Button scan, pair, start, stop, dim;
    private DeviceLink link;
    private String credential = "";
    private String pairedName = "";
    private CameraTuning tuning;
    private Float previousBrightness;
    private int interval;
    private int jpegQuality;
    private int orientation;
    private int streamRotation;

    @Override public void onCreate(Bundle saved) {
        super.onCreate(saved);
        worker = new HandlerThread("Watchtower Camera2");
        worker.start();
        captureHandler = new Handler(worker.getLooper());

        LinearLayout form = new LinearLayout(this);
        form.setOrientation(LinearLayout.VERTICAL);
        int pad = getResources().getDisplayMetrics().densityDpi / 10;
        form.setPadding(pad, pad, pad, pad);
        scroll = new ScrollView(this);
        scroll.addView(form);
        setContentView(scroll);
        TextView title = label(form, "WATCHTOWER CAMERA");
        title.setTextSize(24);
        label(form, "Share video from this visible screen with your own Watchtower. Capture stops when you leave the app. Audio is off.");
        state = label(form, "Camera stopped");
        station = label(form, "Pairing · Not paired");
        health = label(form, "");
        refreshHealth();
        format = label(form, "");
        connection = label(form, "");
        tuningStatus = label(form, "");
        stop = button(form, "Stop camera", view -> stopCapture("Camera stopped"));
        dim = button(form, "Dim display", view -> toggleDimming());
        stop.setEnabled(false);
        for (View control : new View[]{format, connection, tuningStatus, stop, dim}) control.setVisibility(View.GONE);
        preview = new TextureView(this);
        preview.setSurfaceTextureListener(this);
        FrameLayout previewBox = new FrameLayout(this);
        previewBox.addView(preview, new FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT));
        previewCover = new View(this);
        previewCover.setBackgroundColor(Color.BLACK);
        previewBox.addView(previewCover, new FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT));
        int height = (int) (240 * getResources().getDisplayMetrics().density);
        form.addView(previewBox, new LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, height));
        settings = new LinearLayout(this);
        settings.setOrientation(LinearLayout.VERTICAL);
        form.addView(settings);
        name = input(settings, "Camera name", false);
        name.setText("Android camera");
        address = input(settings, "HTTPS camera address", false);
        address.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_URI);
        pin = input(settings, "Certificate SHA-256 fingerprint", false);
        ticket = input(settings, "Single-use pairing ticket", true);
        ticket.setSaveEnabled(false);
        scan = button(settings, "Scan pairing QR code", view -> openPairingScanner());
        pair = button(settings, "Request pairing", view -> requestPairing());
        lens = options(settings, "Camera", "Rear", "Front");
        resolution = options(settings, "Maximum capture size", "640 × 480", "1280 × 720");
        fps = options(settings, "Target frame rate", "2 fps", "4 fps");
        quality = options(settings, "JPEG quality", "60%", "80%");
        rotation = options(settings, "Stream rotation", "Camera orientation", "+90°", "+180°", "+270°");
        focus = options(settings, "Focus", "Camera default", "Continuous autofocus", "Fixed at infinity");
        exposure = options(settings, "Exposure", "Automatic", "Darker", "Brighter");
        lighting = options(settings, "Lighting", "Automatic", "Low-light boost (if supported)", "Torch (if supported)");
        start = button(settings, "Start camera", view -> requestCapture());
        label(settings, "Android " + Build.VERSION.RELEASE + " · " + Build.MANUFACTURER + " " + Build.MODEL);
        try {
            JSONObject savedPair = DeviceLink.load(this);
            if (savedPair.has("credential")) {
                link = new DeviceLink(savedPair.getString("address"), savedPair.getString("pin"));
                credential = savedPair.getString("credential");
                pairedName = savedPair.getString("name");
                name.setText(pairedName);
                address.setText(link.address());
                pin.setText(link.fingerprint);
                showPairing("Pairing saved");
            }
        } catch (Exception ignored) {
            state.setText("Pairing could not be read. Request a new pairing.");
        }
    }

    private TextView label(LinearLayout layout, String text) {
        TextView view = new TextView(this);
        view.setText(text);
        view.setPadding(0, 8, 0, 8);
        layout.addView(view);
        return view;
    }

    private EditText input(LinearLayout layout, String label, boolean secret) {
        EditText edit = new EditText(this);
        edit.setHint(label);
        edit.setSingleLine();
        edit.setInputType(InputType.TYPE_CLASS_TEXT | (secret ? InputType.TYPE_TEXT_VARIATION_PASSWORD : InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS));
        edit.setSaveEnabled(false);
        layout.addView(edit);
        return edit;
    }

    private Spinner options(LinearLayout layout, String title, String... options) {
        TextView label = label(layout, title);
        Spinner spinner = new Spinner(this);
        spinner.setId(android.view.View.generateViewId());
        label.setLabelFor(spinner.getId());
        ArrayAdapter<String> values = new ArrayAdapter<>(this, android.R.layout.simple_spinner_dropdown_item, options);
        spinner.setAdapter(values);
        layout.addView(spinner);
        return spinner;
    }

    private Button button(LinearLayout layout, String text, android.view.View.OnClickListener handler) {
        Button button = new Button(this);
        button.setText(text);
        button.setOnClickListener(handler);
        layout.addView(button);
        return button;
    }

    @SuppressWarnings("deprecation")
    private void openPairingScanner() {
        startActivityForResult(new Intent(this, PairingQrActivity.class), PAIRING_SCAN);
    }

    @SuppressWarnings("deprecation")
    @Override protected void onActivityResult(int request, int result, Intent data) {
        super.onActivityResult(request, result, data);
        if (request != PAIRING_SCAN || result != RESULT_OK || data == null) return;
        try {
            PairingQr.Data pairing = PairingQr.parse(data.getStringExtra(PairingQr.EXTRA));
            address.setText(pairing.address());
            pin.setText(pairing.fingerprint());
            ticket.setText(pairing.ticket());
            state.setText("Pairing code read · Check the address and fingerprint, then request pairing");
        } catch (IllegalArgumentException error) {
            state.setText("Invalid Watchtower pairing QR code");
        }
    }

    private void requestPairing() {
        String server = address.getText().toString();
        String expected = pin.getText().toString();
        String code = ticket.getText().toString().trim();
        String cameraName = name.getText().toString().trim();
        if (cameraName.isEmpty() || cameraName.length() > 80 || !code.matches("[a-zA-Z0-9_-]{43}")) {
            state.setText("Enter a camera name and the complete pairing ticket.");
            return;
        }
        scan.setEnabled(false);
        pair.setEnabled(false);
        start.setEnabled(false);
        state.setText("Requesting pairing…");
        network.execute(() -> {
            try {
                DeviceLink candidate = new DeviceLink(server, expected);
                JSONObject payload = new JSONObject().put("name", cameraName).put("ticket", code);
                DeviceLink.Reply reply = candidate.post("/v1/device/claim", "", "application/json",
                        payload.toString().getBytes(StandardCharsets.UTF_8), new LinkedHashMap<>());
                if (reply.status() != 201) throw new IllegalStateException("Pairing refused (" + reply.status() + "). Create a new ticket.");
                String newCredential = reply.json().getString("credential");
                DeviceLink.save(this, new JSONObject().put("credential", newCredential).put("address", candidate.address())
                        .put("pin", candidate.fingerprint).put("name", cameraName));
                runOnUiThread(() -> {
                    link = candidate;
                    credential = newCredential;
                    pairedName = cameraName;
                    showPairing("Approval pending");
                    ticket.setText("");
                    state.setText("Pairing pending · Approve this camera in Command");
                });
            } catch (IllegalArgumentException | IllegalStateException error) {
                runOnUiThread(() -> state.setText(error.getMessage()));
            } catch (Exception error) {
                runOnUiThread(() -> state.setText("Pairing failed. Check the HTTPS address, fingerprint and network."));
            } finally {
                runOnUiThread(() -> { scan.setEnabled(true); pair.setEnabled(true); start.setEnabled(true); });
            }
        });
    }

    private void requestCapture() {
        if (link == null || credential.isEmpty()) {
            state.setText("Pair this phone before starting capture.");
            return;
        }
        if (checkSelfPermission(Manifest.permission.CAMERA) != PackageManager.PERMISSION_GRANTED) {
            requestPermissions(new String[]{Manifest.permission.CAMERA}, 10);
            return;
        }
        start.setEnabled(false);
        scan.setEnabled(false);
        pair.setEnabled(false);
        final int run = ++generation;
        DeviceLink configuredLink = link;
        String configuredCredential = credential;
        enterDedicatedMode();
        state.setText("Checking pairing…");
        awaitStation(run, configuredLink, configuredCredential, CaptureStartup.FIRST_RETRY_MS);
    }

    private void awaitStation(int run, DeviceLink configuredLink, String configuredCredential, long delay) {
        network.execute(() -> {
            if (run != generation) return;
            try {
                DeviceLink.Reply reply = configuredLink.post("/v1/device/status", configuredCredential,
                        "application/json", new byte[]{'{', '}'}, new LinkedHashMap<>());
                if (CaptureStartup.retryableStatus(reply.status())) {
                    retryStation(run, configuredLink, configuredCredential, delay);
                    return;
                }
                String pairing = reply.status() == 200 ? reply.json().optString("state") : "";
                if (!"active".equals(pairing)) {
                    runOnUiThread(() -> {
                        if (run != generation) return;
                        showPairing("pending".equals(pairing) ? "Approval pending" : "Pairing unavailable");
                        stopCapture("Camera unavailable · Check approval in Command");
                    });
                    return;
                }
                long initialSequence = reply.json().getLong("sequence");
                runOnUiThread(() -> {
                    if (run != generation) return;
                    sequence.set(initialSequence);
                    showPairing("Approved");
                    openCamera(run, configuredLink, configuredCredential);
                });
            } catch (Exception error) {
                if (CaptureStartup.retryableFailure(error)) {
                    retryStation(run, configuredLink, configuredCredential, delay);
                } else if (error instanceof SSLException) {
                    fail(run, "Secure connection failed · Check the server certificate and fingerprint");
                } else {
                    fail(run, "Could not check pairing · Check the server address");
                }
            }
        });
    }

    private void retryStation(int run, DeviceLink configuredLink, String configuredCredential, long delay) {
        runOnUiThread(() -> {
            if (run != generation) return;
            state.setText("Waiting for Watchtower · Camera off");
            connection.setText("Retrying in " + (delay / 1000) + (delay == 1000 ? " second" : " seconds"));
            startupRetry.postDelayed(() -> {
                if (run == generation) {
                    awaitStation(run, configuredLink, configuredCredential, CaptureStartup.nextRetry(delay));
                }
            }, delay);
        });
    }

    @Override public void onRequestPermissionsResult(int code, String[] permissions, int[] grants) {
        super.onRequestPermissionsResult(code, permissions, grants);
        if (code == 10 && grants.length > 0) {
            if (grants[0] == PackageManager.PERMISSION_GRANTED) requestCapture();
            else state.setText("Camera permission is required to stream.");
        }
    }

    private void openCamera(int run, DeviceLink configuredLink, String configuredCredential) {
        if (!preview.isAvailable()) {
            stopCapture("Preview unavailable. Try starting again.");
            return;
        }
        final int facing = lens.getSelectedItemPosition() == 0 ? CameraCharacteristics.LENS_FACING_BACK : CameraCharacteristics.LENS_FACING_FRONT;
        final boolean large = resolution.getSelectedItemPosition() == 1;
        final int focusChoice = focus.getSelectedItemPosition();
        final int exposureChoice = exposure.getSelectedItemPosition();
        final int lightChoice = lighting.getSelectedItemPosition();
        final int requestedRotation = rotation.getSelectedItemPosition() * 90;
        interval = fps.getSelectedItemPosition() == 0 ? 500 : 250;
        jpegQuality = quality.getSelectedItemPosition() == 0 ? 60 : 80;
        SurfaceTexture texture = preview.getSurfaceTexture();
        state.setText("Starting camera…");
        captureHandler.post(() -> {
            if (run != generation) return;
            try {
                CameraManager manager = getSystemService(CameraManager.class);
                for (String id : manager.getCameraIdList()) {
                    CameraCharacteristics capabilities = manager.getCameraCharacteristics(id);
                    if (!Integer.valueOf(facing).equals(capabilities.get(CameraCharacteristics.LENS_FACING))) continue;
                    android.hardware.camera2.params.StreamConfigurationMap config = capabilities.get(CameraCharacteristics.SCALER_STREAM_CONFIGURATION_MAP);
                    if (config == null) continue;
                    Size size = selectSize(config.getOutputSizes(ImageFormat.JPEG), large ? 1280 : 640, large ? 720 : 480);
                    Size display = selectSize(config.getOutputSizes(SurfaceTexture.class), 1280, 720);
                    Integer sensorOrientation = capabilities.get(CameraCharacteristics.SENSOR_ORIENTATION);
                    orientation = sensorOrientation == null ? 0 : sensorOrientation;
                    streamRotation = requestedRotation;
                    tuning = CameraTuning.from(capabilities, focusChoice, exposureChoice, lightChoice);
                    texture.setDefaultBufferSize(display.getWidth(), display.getHeight());
                    previewSurface = new Surface(texture);
                    reader = ImageReader.newInstance(size.getWidth(), size.getHeight(), ImageFormat.JPEG, 2);
                    int selectedRate = 1000 / interval;
                    String dimensions = size.getWidth() + " × " + size.getHeight() + " JPEG · Target " + selectedRate + " fps";
                    String unavailable = String.join(", ", tuning.unavailable());
                    runOnUiThread(() -> {
                        if (run != generation) return;
                        format.setText(dimensions);
                        tuningStatus.setText("Unavailable on this camera · " + unavailable);
                        tuningStatus.setVisibility(unavailable.isEmpty() ? View.GONE : View.VISIBLE);
                    });
                    reader.setOnImageAvailableListener(source -> sendFrame(run, source, configuredLink, configuredCredential), captureHandler);
                    manager.openCamera(id, new CameraDevice.StateCallback() {
                        @Override public void onOpened(CameraDevice device) {
                            if (run != generation) { device.close(); return; }
                            camera = device;
                            createSession(run);
                        }
                        @Override public void onDisconnected(CameraDevice device) {
                            device.close();
                            fail(run, "Camera disconnected");
                        }
                        @Override public void onError(CameraDevice device, int error) {
                            device.close();
                            fail(run, "Camera hardware error " + error);
                        }
                    }, captureHandler);
                    return;
                }
                fail(run, "Selected camera is unavailable");
            } catch (Exception error) {
                fail(run, "Camera could not open");
            }
        });
    }

    private Size selectSize(Size[] sizes, int width, int height) {
        if (sizes == null) throw new IllegalArgumentException("No camera output sizes");
        return Arrays.stream(sizes)
                .filter(size -> size.getWidth() <= width && size.getHeight() <= height)
                .filter(size -> size.getWidth() >= 32 && size.getHeight() >= 24)
                .max((a, b) -> Integer.compare(a.getWidth() * a.getHeight(), b.getWidth() * b.getHeight()))
                .orElseThrow(() -> new IllegalArgumentException("No supported output size"));
    }

    @SuppressWarnings("deprecation")
    private void createSession(int run) {
        try {
            camera.createCaptureSession(Arrays.asList(previewSurface, reader.getSurface()), new CameraCaptureSession.StateCallback() {
                @Override public void onConfigured(CameraCaptureSession configured) {
                    if (run != generation) { configured.close(); return; }
                    session = configured;
                    try {
                        CaptureRequest.Builder request = camera.createCaptureRequest(CameraDevice.TEMPLATE_PREVIEW);
                        request.addTarget(previewSurface);
                        tuning.apply(request);
                        session.setRepeatingRequest(request.build(), null, captureHandler);
                        if (run != generation) return;
                        streaming = true;
                        retryAt = 0;
                        runOnUiThread(() -> {
                            if (run != generation) return;
                            previewCover.setVisibility(View.GONE);
                            state.setText("Preview active · Waiting for first frame");
                        });
                        captureNext(run);
                    } catch (CameraAccessException error) {
                        fail(run, "Camera preview failed");
                    }
                }
                @Override public void onConfigureFailed(CameraCaptureSession configured) {
                    configured.close();
                    fail(run, "Camera cannot combine preview and the selected JPEG size");
                }
            }, captureHandler);
        } catch (Exception error) {
            fail(run, "Camera session could not start");
        }
    }

    private void captureNext(int run) {
        if (run != generation || !streaming || session == null) return;
        try {
            if (!busy.get() && SystemClock.elapsedRealtime() >= retryAt) {
                CaptureRequest.Builder request = camera.createCaptureRequest(CameraDevice.TEMPLATE_STILL_CAPTURE);
                request.addTarget(reader.getSurface());
                request.set(CaptureRequest.JPEG_QUALITY, (byte) jpegQuality);
                request.set(CaptureRequest.JPEG_ORIENTATION, orientation);
                tuning.apply(request);
                session.capture(request.build(), null, captureHandler);
            }
            captureHandler.postDelayed(() -> captureNext(run), interval);
        } catch (Exception error) {
            fail(run, "Frame capture failed");
        }
    }

    // Accessed only by the serialized upload worker.
    private UploadTiming priorUpload;

    private void sendFrame(int run, ImageReader source, DeviceLink configuredLink, String configuredCredential) {
        try (Image image = source.acquireLatestImage()) {
            if (image == null || run != generation || !streaming) return;
            var plane = image.getPlanes()[0].getBuffer();
            if (plane.remaining() > 1048576) {
                update(run, "Frame exceeds limit · Lower the JPEG quality or size");
                return;
            }
            if (!busy.compareAndSet(false, true)) return;
            byte[] jpg = new byte[plane.remaining()];
            plane.get(jpg);
            long id = sequence.incrementAndGet();
            Map<String, String> metadata = healthHeaders();
            metadata.put("X-Watchtower-Sequence", String.valueOf(id));
            metadata.put("X-Watchtower-Rotation", String.valueOf((jpegRotation(jpg) + streamRotation) % 360));
            long capturedAt = System.currentTimeMillis();
            metadata.put("X-Watchtower-Captured-At", String.valueOf(capturedAt));
            network.execute(() -> {
                try {
                    if (run != generation) return;
                    if (priorUpload != null) priorUpload.addHeader(metadata, run, id);
                    priorUpload = null;
                    long sentAt = SystemClock.elapsedRealtime();
                    DeviceLink.Reply result = configuredLink.post("/v1/device/frame", configuredCredential, "image/jpeg", jpg, metadata);
                    long receivedAt = SystemClock.elapsedRealtime();
                    if (run != generation) return;
                    if (result.status() == 201) {
                        priorUpload = new UploadTiming(run, id, receivedAt - sentAt);
                        runOnUiThread(() -> frameAcknowledged(run, sentAt, receivedAt, metadata));
                    } else if (result.status() == 401 || result.status() == 403) captureRefused(run);
                    else if ((result.status() == 502 || result.status() == 504) &&
                            reconcileUpload(run, configuredLink, configuredCredential, id, capturedAt, metadata)) return;
                    else if (result.status() == 409) fail(run, "Frame sequence rejected · Restart the camera to synchronize");
                    else {
                        retryAt = SystemClock.elapsedRealtime() + 1500;
                        update(run, "Server could not accept frame (" + result.status() + ") · Retrying");
                    }
                } catch (Exception error) {
                    if (run != generation) return;
                    if (!reconcileUpload(run, configuredLink, configuredCredential, id, capturedAt, metadata)) {
                        retryAt = SystemClock.elapsedRealtime() + 1500;
                        update(run, "Connection interrupted · Retrying");
                    }
                } finally {
                    busy.set(false);
                }
            });
        } catch (RejectedExecutionException error) {
            busy.set(false);
            fail(run, "Upload worker unavailable");
        } catch (IllegalStateException ignored) {
            // Reader may have closed during a lifecycle transition.
        }
    }

    private void captureRefused(int run) {
        runOnUiThread(() -> {
            if (run != generation) return;
            showPairing("Pairing unavailable");
            stopCapture("Connection refused · Check camera approval");
        });
    }

    private boolean reconcileUpload(int run, DeviceLink configuredLink, String configuredCredential,
                                    long id, long capturedAt, Map<String, String> metadata) {
        if (run != generation) return true;
        try {
            DeviceLink.Reply status = configuredLink.post("/v1/device/status", configuredCredential,
                    "application/json", new byte[]{'{', '}'}, new LinkedHashMap<>());
            if (run != generation) return true;
            if (status.status() == 401 || status.status() == 403 ||
                    (status.status() == 200 && !"active".equals(status.json().optString("state")))) {
                captureRefused(run);
                return true;
            }
            JSONObject receipt = status.json().optJSONObject("last_upload");
            if (status.status() != 200 || status.json().optLong("sequence", -1) != id || receipt == null ||
                    receipt.optLong("sequence", -1) != id || receipt.optLong("captured_at", -1) != capturedAt ||
                    receipt.optString("id").isEmpty()) return false;
            runOnUiThread(() -> {
                if (run != generation) return;
                connection.setText(receipt.optBoolean("recorded")
                        ? "Recording confirmed after connection interruption"
                        : "Frame acceptance confirmed after connection interruption");
                state.setText("Streaming");
                refreshHealth(metadata);
            });
            return true;
        } catch (Exception unavailable) {
            return false;
        }
    }

    private int jpegRotation(byte[] data) {
        try {
            ExifInterface exif = new ExifInterface(new ByteArrayInputStream(data));
            return switch (exif.getAttributeInt(ExifInterface.TAG_ORIENTATION, ExifInterface.ORIENTATION_NORMAL)) {
                case ExifInterface.ORIENTATION_ROTATE_90 -> 90;
                case ExifInterface.ORIENTATION_ROTATE_180 -> 180;
                case ExifInterface.ORIENTATION_ROTATE_270 -> 270;
                default -> 0;
            };
        } catch (IOException ignored) {
            return 0;
        }
    }

    private Map<String, String> healthHeaders() {
        var output = new LinkedHashMap<String, String>();
        Intent battery = registerReceiver(null, new IntentFilter(Intent.ACTION_BATTERY_CHANGED));
        if (battery != null) {
            int level = battery.getIntExtra(BatteryManager.EXTRA_LEVEL, -1);
            int scale = battery.getIntExtra(BatteryManager.EXTRA_SCALE, 100);
            if (level >= 0 && scale > 0) output.put("X-Watchtower-Battery", String.valueOf(100 * level / scale));
            int status = battery.getIntExtra(BatteryManager.EXTRA_STATUS, -1);
            if (status == BatteryManager.BATTERY_STATUS_CHARGING || status == BatteryManager.BATTERY_STATUS_FULL) {
                output.put("X-Watchtower-Charging", "1");
            } else if (status == BatteryManager.BATTERY_STATUS_DISCHARGING || status == BatteryManager.BATTERY_STATUS_NOT_CHARGING) {
                output.put("X-Watchtower-Charging", "0");
            }
        }
        if (Build.VERSION.SDK_INT >= 29) {
            output.put("X-Watchtower-Thermal", String.valueOf(getSystemService(PowerManager.class).getCurrentThermalStatus()));
        }
        return output;
    }

    private void refreshHealth() {
        refreshHealth(healthHeaders());
    }

    private void refreshHealth(Map<String, String> values) {
        String battery = values.get("X-Watchtower-Battery");
        String thermal = values.get("X-Watchtower-Thermal");
        String suffix = "1".equals(values.get("X-Watchtower-Charging")) ? " · Charging" : "";
        if (thermal != null && Integer.parseInt(thermal) >= PowerManager.THERMAL_STATUS_MODERATE) suffix += " · High temperature";
        health.setText((battery == null ? "Battery unavailable" : "Battery " + battery + "%") + suffix);
    }

    private void update(int run, String text) {
        runOnUiThread(() -> {
            if (run != generation) return;
            acknowledgments.clear();
            connection.setText("Waiting for an upload acknowledgment");
            state.setText(text);
            refreshHealth();
        });
    }

    private void frameAcknowledged(int run, long sentAt, long receivedAt, Map<String, String> values) {
        if (run != generation) return;
        acknowledgments.addLast(receivedAt);
        while (receivedAt - acknowledgments.getFirst() > 5000) acknowledgments.removeFirst();
        long span = receivedAt - acknowledgments.getFirst();
        String rate = span == 0 ? "" : String.format(Locale.getDefault(), " · %.1f acknowledged fps", 1000.0 * (acknowledgments.size() - 1) / span);
        connection.setText("Upload acknowledged in " + (receivedAt - sentAt) + " ms" + rate);
        state.setText("Streaming");
        refreshHealth(values);
    }

    private void showPairing(String status) {
        station.setText(pairedName + " · " + status + "\n" + link.address());
    }

    private void enterDedicatedMode() {
        getSystemService(InputMethodManager.class).hideSoftInputFromWindow(scroll.getWindowToken(), 0);
        settings.setVisibility(View.GONE);
        stop.setVisibility(View.VISIBLE);
        stop.setEnabled(true);
        dim.setVisibility(View.VISIBLE);
        format.setText("");
        format.setVisibility(View.VISIBLE);
        connection.setText("Waiting for an upload acknowledgment");
        connection.setVisibility(View.VISIBLE);
        scroll.smoothScrollTo(0, 0);
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
    }

    private void toggleDimming() {
        if (previousBrightness != null) {
            restoreBrightness();
            return;
        }
        WindowManager.LayoutParams attributes = getWindow().getAttributes();
        previousBrightness = attributes.screenBrightness;
        attributes.screenBrightness = 0.15f;
        getWindow().setAttributes(attributes);
        dim.setText("Restore display brightness");
    }

    private void restoreBrightness() {
        if (previousBrightness == null) return;
        WindowManager.LayoutParams attributes = getWindow().getAttributes();
        attributes.screenBrightness = previousBrightness;
        getWindow().setAttributes(attributes);
        previousBrightness = null;
        dim.setText("Dim display");
    }

    private void fail(int run, String text) {
        runOnUiThread(() -> { if (run == generation) stopCapture(text); });
    }

    private void stopCapture(String reason) {
        generation++;
        startupRetry.removeCallbacksAndMessages(null);
        streaming = false;
        if (start != null) {
            state.setText(reason);
            start.setEnabled(true);
            scan.setEnabled(true);
            pair.setEnabled(true);
            stop.setEnabled(false);
            for (View control : new View[]{format, connection, tuningStatus, stop, dim}) control.setVisibility(View.GONE);
            settings.setVisibility(View.VISIBLE);
            previewCover.setVisibility(View.VISIBLE);
            acknowledgments.clear();
        }
        restoreBrightness();
        getWindow().clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
        captureHandler.post(() -> {
            if (session != null) session.close();
            if (camera != null) camera.close();
            if (reader != null) reader.close();
            if (previewSurface != null) previewSurface.release();
            session = null;
            camera = null;
            reader = null;
            previewSurface = null;
        });
    }

    @Override protected void onPause() {
        if (stop.isEnabled()) stopCapture("Camera stopped · App left foreground");
        else generation++;
        super.onPause();
    }
    @Override protected void onDestroy() {
        stopCapture("Camera stopped");
        worker.quitSafely();
        network.shutdown();
        super.onDestroy();
    }
    @Override public void onSurfaceTextureAvailable(SurfaceTexture surface, int w, int h) {}
    @Override public void onSurfaceTextureSizeChanged(SurfaceTexture surface, int w, int h) {}
    @Override public void onSurfaceTextureUpdated(SurfaceTexture surface) {}
    @Override public boolean onSurfaceTextureDestroyed(SurfaceTexture surface) {
        if (streaming || stop.isEnabled()) stopCapture("Camera stopped · Preview closed");
        return true;
    }
}
