package org.kujolang.watchtower;

import java.util.Map;

record UploadTiming(int generation, long sequence, long elapsedMs) {
    void addHeader(Map<String, String> headers, int currentGeneration, long nextSequence) {
        if (generation == currentGeneration && sequence == nextSequence - 1 && elapsedMs >= 0 && elapsedMs <= 15000) {
            headers.put("X-Watchtower-Prior-Upload-Ms", Long.toString(elapsedMs));
        }
    }
}
