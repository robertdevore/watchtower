package org.kujolang.watchtower;

import static android.hardware.camera2.CaptureRequest.*;

import java.util.List;
import java.util.Objects;

public final class CameraTuningTest {
    public static void main(String[] args) {
        int boost = CONTROL_AE_MODE_ON_LOW_LIGHT_BOOST_BRIGHTNESS_PRIORITY;
        int[] autoExposure = {CONTROL_AE_MODE_ON, boost};
        int[] focus = {CONTROL_AF_MODE_OFF, CONTROL_AF_MODE_CONTINUOUS_PICTURE};
        var adjustable = new CameraTuning.Capabilities(focus, true, autoExposure, -4, 2, 0.25, true, 35);

        var defaults = CameraTuning.select(adjustable, 0, 0, 0);
        equal(defaults.focus(), null);
        equal(defaults.exposure(), null);
        equal(defaults.flash(), FLASH_MODE_OFF);

        var brighter = CameraTuning.select(adjustable, 1, 2, 1);
        equal(brighter.focus(), CONTROL_AF_MODE_CONTINUOUS_PICTURE);
        equal(brighter.exposure(), 2);
        equal(brighter.autoExposure(), boost);
        equal(brighter.flash(), FLASH_MODE_OFF);
        equal(brighter.unavailable(), List.of());

        var torch = CameraTuning.select(adjustable, 2, 1, 2);
        equal(torch.focus(), CONTROL_AF_MODE_OFF);
        equal(torch.focusDistance(), 0f);
        equal(torch.exposure(), -4);
        equal(torch.autoExposure(), CONTROL_AE_MODE_ON);
        equal(torch.flash(), FLASH_MODE_TORCH);

        var basic = new CameraTuning.Capabilities(null, false, autoExposure, 0, 0, 0, false, 34);
        var fallbacks = CameraTuning.select(basic, 2, 2, 1);
        equal(fallbacks.focus(), null);
        equal(fallbacks.exposure(), null);
        equal(fallbacks.autoExposure(), CONTROL_AE_MODE_ON);
        equal(fallbacks.flash(), null);
        equal(fallbacks.unavailable(), List.of("Focus override", "Exposure compensation", "Low-light boost"));
        equal(CameraTuning.select(basic, 0, 0, 2).unavailable(), List.of("Torch"));
        System.out.println("Android camera tuning capability tests passed");
    }

    private static void equal(Object actual, Object expected) {
        if (!Objects.equals(actual, expected)) throw new AssertionError("expected " + expected + ", got " + actual);
    }
}
