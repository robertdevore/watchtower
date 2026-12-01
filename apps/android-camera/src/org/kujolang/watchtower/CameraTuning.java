package org.kujolang.watchtower;

import android.hardware.camera2.CameraCharacteristics;
import android.hardware.camera2.CaptureRequest;
import android.os.Build;
import android.util.Range;
import android.util.Rational;

import java.util.ArrayList;
import java.util.Arrays;
import java.util.List;

record CameraTuning(Integer focus, Float focusDistance, Integer exposure, Integer autoExposure,
                    Integer flash, List<String> unavailable) {
    record Capabilities(int[] focusModes, boolean adjustableFocus, int[] exposureModes, int minExposure,
                        int maxExposure, double evPerStep, boolean hasFlash, int apiLevel) {}

    static CameraTuning from(CameraCharacteristics camera, int focusChoice, int exposureChoice, int lightChoice) {
        Float minimumDistance = camera.get(CameraCharacteristics.LENS_INFO_MINIMUM_FOCUS_DISTANCE);
        Range<Integer> range = camera.get(CameraCharacteristics.CONTROL_AE_COMPENSATION_RANGE);
        Rational step = camera.get(CameraCharacteristics.CONTROL_AE_COMPENSATION_STEP);
        var capabilities = new Capabilities(camera.get(CameraCharacteristics.CONTROL_AF_AVAILABLE_MODES),
                minimumDistance != null && minimumDistance > 0, camera.get(CameraCharacteristics.CONTROL_AE_AVAILABLE_MODES),
                range == null ? 0 : range.getLower(), range == null ? 0 : range.getUpper(),
                step == null ? 0 : step.doubleValue(), Boolean.TRUE.equals(camera.get(CameraCharacteristics.FLASH_INFO_AVAILABLE)),
                Build.VERSION.SDK_INT);
        return select(capabilities, focusChoice, exposureChoice, lightChoice);
    }

    static CameraTuning select(Capabilities camera, int focusChoice, int exposureChoice, int lightChoice) {
        var unavailable = new ArrayList<String>();
        Integer focus = null;
        Float distance = null;
        if (focusChoice != 0) {
            int[] modes = camera.focusModes();
            if (focusChoice == 1 && supports(modes, CaptureRequest.CONTROL_AF_MODE_CONTINUOUS_PICTURE)) {
                focus = CaptureRequest.CONTROL_AF_MODE_CONTINUOUS_PICTURE;
            } else if (focusChoice == 2 && camera.adjustableFocus()
                    && supports(modes, CaptureRequest.CONTROL_AF_MODE_OFF)) {
                focus = CaptureRequest.CONTROL_AF_MODE_OFF;
                distance = 0f;
            } else {
                unavailable.add("Focus override");
            }
        }

        Integer exposure = null;
        if (exposureChoice != 0) {
            double step = camera.evPerStep();
            int sign = exposureChoice == 1 ? -1 : 1;
            if (step > 0 && Double.isFinite(step)) {
                long units = sign * Math.max(1L, Math.round(1.0 / step));
                int bounded = (int) Math.min(camera.maxExposure(), Math.max(camera.minExposure(), units));
                if (Integer.signum(bounded) == sign) exposure = bounded;
            }
            if (exposure == null) unavailable.add("Exposure compensation");
        }

        int[] modes = camera.exposureModes();
        Integer autoExposure = supports(modes, CaptureRequest.CONTROL_AE_MODE_ON) ? CaptureRequest.CONTROL_AE_MODE_ON : null;
        Integer flash = camera.hasFlash() ? CaptureRequest.FLASH_MODE_OFF : null;
        if (lightChoice == 1) {
            int boost = CaptureRequest.CONTROL_AE_MODE_ON_LOW_LIGHT_BOOST_BRIGHTNESS_PRIORITY;
            if (camera.apiLevel() >= 35 && supports(modes, boost)) autoExposure = boost;
            else unavailable.add("Low-light boost");
        } else if (lightChoice == 2) {
            if (autoExposure != null && camera.hasFlash()) flash = CaptureRequest.FLASH_MODE_TORCH;
            else unavailable.add("Torch");
        }
        return new CameraTuning(focus, distance, exposure, autoExposure, flash, unavailable);
    }

    void apply(CaptureRequest.Builder request) {
        if (focus != null) request.set(CaptureRequest.CONTROL_AF_MODE, focus);
        if (focusDistance != null) request.set(CaptureRequest.LENS_FOCUS_DISTANCE, focusDistance);
        if (autoExposure != null) request.set(CaptureRequest.CONTROL_AE_MODE, autoExposure);
        if (exposure != null) request.set(CaptureRequest.CONTROL_AE_EXPOSURE_COMPENSATION, exposure);
        if (flash != null) request.set(CaptureRequest.FLASH_MODE, flash);
    }

    private static boolean supports(int[] modes, int requested) {
        return modes != null && Arrays.stream(modes).anyMatch(mode -> mode == requested);
    }
}
