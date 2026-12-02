package org.kujolang.watchtower;

import android.Manifest;
import android.app.Activity;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.graphics.ImageFormat;
import android.graphics.SurfaceTexture;
import android.hardware.camera2.CameraCaptureSession;
import android.hardware.camera2.CameraDevice;
import android.hardware.camera2.CameraManager;
import android.hardware.camera2.CameraCharacteristics;
import android.media.Image;
import android.media.ImageReader;
import android.os.Bundle;
import android.os.Handler;
import android.os.HandlerThread;
import android.os.SystemClock;
import android.util.Size;
import android.view.Surface;
import android.view.TextureView;
import android.view.WindowManager;
import android.widget.Button;
import android.widget.LinearLayout;
import android.widget.TextView;
import java.nio.ByteBuffer;
import java.util.Arrays;
import java.util.Comparator;

public final class PairingQrActivity extends Activity implements TextureView.SurfaceTextureListener {
    private static final int CAMERA_PERMISSION = 1;
    private final HandlerThread thread = new HandlerThread("Watchtower pairing scanner");
    private Handler worker;
    private TextureView preview;
    private TextView status;
    private volatile int generation;
    private boolean resumed, starting, permissionAsked;
    private CameraDevice camera;
    private CameraCaptureSession session;
    private ImageReader reader;
    private Surface display;
    private long nextScan;

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        permissionAsked = state != null && state.getBoolean("permissionAsked");
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_SECURE);
        LinearLayout layout = new LinearLayout(this);
        layout.setOrientation(LinearLayout.VERTICAL);
        status = new TextView(this);
        status.setText("Point this camera at the Watchtower pairing code.");
        status.setAccessibilityLiveRegion(android.view.View.ACCESSIBILITY_LIVE_REGION_POLITE);
        layout.addView(status);
        preview = new TextureView(this);
        preview.setSurfaceTextureListener(this);
        layout.addView(preview, new LinearLayout.LayoutParams(-1, 0, 1));
        Button cancel = new Button(this);
        cancel.setText("Cancel scanning");
        cancel.setOnClickListener(button -> finish());
        layout.addView(cancel);
        setContentView(layout);
        thread.start();
        worker = new Handler(thread.getLooper());
    }

    @Override protected void onResume() {
        super.onResume();
        resumed = true;
        if (checkSelfPermission(Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED) begin();
        else if (!permissionAsked) {
            permissionAsked = true;
            requestPermissions(new String[]{Manifest.permission.CAMERA}, CAMERA_PERMISSION);
        }
    }

    @Override public void onRequestPermissionsResult(int request, String[] permissions, int[] granted) {
        super.onRequestPermissionsResult(request, permissions, granted);
        if (request != CAMERA_PERMISSION) return;
        if (granted.length == 1 && granted[0] == PackageManager.PERMISSION_GRANTED) begin();
        else status.setText("Camera permission is needed to scan. You can enter pairing information manually.");
    }

    private void begin() {
        if (!resumed || starting || !preview.isAvailable() || worker == null ||
                checkSelfPermission(Manifest.permission.CAMERA) != PackageManager.PERMISSION_GRANTED) return;
        starting = true;
        int run = ++generation;
        SurfaceTexture texture = preview.getSurfaceTexture();
        worker.post(() -> open(run, texture));
    }

    private static Size scanSize(Size[] sizes) {
        if (sizes == null) return null;
        return Arrays.stream(sizes).filter(s -> (long) s.getWidth() * s.getHeight() <= 2_073_600)
                .min(Comparator.comparingLong(s -> Math.abs((long) s.getWidth() * s.getHeight() - 960 * 720)))
                .orElse(null);
    }

    @SuppressWarnings("deprecation")
    private void open(int run, SurfaceTexture texture) {
        if (generation != run) return;
        try {
            CameraManager manager = getSystemService(CameraManager.class);
            String selected = null;
            Size scan = null, previewSize = null;
            for (String id : manager.getCameraIdList()) {
                CameraCharacteristics info = manager.getCameraCharacteristics(id);
                var map = info.get(CameraCharacteristics.SCALER_STREAM_CONFIGURATION_MAP);
                if (map == null) continue;
                Size candidate = scanSize(map.getOutputSizes(ImageFormat.YUV_420_888));
                Size candidatePreview = scanSize(map.getOutputSizes(SurfaceTexture.class));
                if (candidate == null || candidatePreview == null) continue;
                boolean back = Integer.valueOf(CameraCharacteristics.LENS_FACING_BACK)
                        .equals(info.get(CameraCharacteristics.LENS_FACING));
                if (selected == null || back) {
                    selected = id;
                    scan = candidate;
                    previewSize = candidatePreview;
                }
                if (back) break;
            }
            if (selected == null) { failed(run); return; }
            texture.setDefaultBufferSize(previewSize.getWidth(), previewSize.getHeight());
            display = new Surface(texture);
            reader = ImageReader.newInstance(scan.getWidth(), scan.getHeight(), ImageFormat.YUV_420_888, 2);
            reader.setOnImageAvailableListener(source -> frame(run, source), worker);
            nextScan = 0;
            manager.openCamera(selected, new CameraDevice.StateCallback() {
                @Override public void onOpened(CameraDevice device) {
                    if (generation != run) { device.close(); return; }
                    camera = device;
                    try {
                        var request = device.createCaptureRequest(CameraDevice.TEMPLATE_PREVIEW);
                        request.addTarget(display);
                        request.addTarget(reader.getSurface());
                        device.createCaptureSession(Arrays.asList(display, reader.getSurface()), new CameraCaptureSession.StateCallback() {
                            @Override public void onConfigured(CameraCaptureSession opened) {
                                if (generation != run) { opened.close(); return; }
                                session = opened;
                                try { opened.setRepeatingRequest(request.build(), null, worker); }
                                catch (Exception error) { failed(run); }
                            }
                            @Override public void onConfigureFailed(CameraCaptureSession opened) {
                                opened.close();
                                failed(run);
                            }
                        }, worker);
                    } catch (Exception error) { failed(run); }
                }
                @Override public void onDisconnected(CameraDevice device) { device.close(); failed(run); }
                @Override public void onError(CameraDevice device, int code) { device.close(); failed(run); }
            }, worker);
        } catch (Exception error) { failed(run); }
    }

    private void frame(int run, ImageReader source) {
        try (Image image = source.acquireLatestImage()) {
            long now = SystemClock.elapsedRealtime();
            if (image == null || generation != run || now < nextScan) return;
            nextScan = now + 220;
            var plane = image.getPlanes()[0];
            if (plane.getPixelStride() != 1) return;
            var crop = image.getCropRect();
            int width = crop.width(), height = crop.height(), stride = plane.getRowStride();
            ByteBuffer buffer = plane.getBuffer();
            int offset = buffer.position() + crop.top * stride + crop.left;
            if (width <= 0 || height <= 0 || offset + (height - 1) * stride + width > buffer.limit()) return;
            byte[] luminance = new byte[width * height];
            for (int row = 0; row < height; row++) {
                buffer.position(offset + row * stride);
                buffer.get(luminance, row * width, width);
            }
            String code = PairingQr.decode(luminance, width, height);
            if (code == null) return;
            nextScan = Long.MAX_VALUE;
            runOnUiThread(() -> {
                if (generation != run) return;
                setResult(RESULT_OK, new Intent().putExtra(PairingQr.EXTRA, code));
                finish();
            });
        } catch (IllegalStateException ignored) {
            // A late callback can outlive its closed reader.
        }
    }

    private void failed(int run) {
        if (generation != run) return;
        closeCamera();
        runOnUiThread(() -> {
            if (generation == run) status.setText("Scanner unavailable. Cancel to enter pairing information manually.");
        });
    }

    private void closeCamera() {
        if (session != null) session.close();
        if (camera != null) camera.close();
        if (reader != null) reader.close();
        if (display != null) display.release();
        session = null;
        camera = null;
        reader = null;
        display = null;
    }

    private void stop() {
        generation++;
        starting = false;
        worker.post(this::closeCamera);
    }

    @Override protected void onPause() { resumed = false; stop(); super.onPause(); }
    @Override protected void onSaveInstanceState(Bundle state) {
        state.putBoolean("permissionAsked", permissionAsked);
        super.onSaveInstanceState(state);
    }
    @Override protected void onDestroy() { thread.quitSafely(); super.onDestroy(); }
    @Override public void onSurfaceTextureAvailable(SurfaceTexture surface, int width, int height) { begin(); }
    @Override public void onSurfaceTextureSizeChanged(SurfaceTexture surface, int width, int height) {}
    @Override public void onSurfaceTextureUpdated(SurfaceTexture surface) {}
    @Override public boolean onSurfaceTextureDestroyed(SurfaceTexture surface) { stop(); return true; }
}
