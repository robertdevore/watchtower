package org.kujolang.watchtower;

import java.util.HashMap;
import java.util.Map;

public final class UploadTimingTest {
    public static void main(String[] args) {
        verify(2, 12, 75, "75");
        verify(2, 12, 0, "0");
        verify(2, 12, 15000, "15000");
        verify(2, 12, 15001, null);
        verify(2, 12, -1, null);
        verify(3, 12, 75, null);
        verify(2, 13, 75, null);
        verify(2, 11, 75, null);
        System.out.println("Android upload acknowledgment timing tests passed");
    }

    private static void verify(int generation, long nextSequence, long elapsed, String expected) {
        Map<String, String> headers = new HashMap<>();
        new UploadTiming(2, 11, elapsed).addHeader(headers, generation, nextSequence);
        String actual = headers.get("X-Watchtower-Prior-Upload-Ms");
        if (!java.util.Objects.equals(actual, expected)) throw new AssertionError("Unexpected upload timing header");
    }
}
