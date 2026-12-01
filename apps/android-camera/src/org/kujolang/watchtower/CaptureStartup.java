package org.kujolang.watchtower;

import java.io.IOException;
import javax.net.ssl.SSLException;

final class CaptureStartup {
    static final long FIRST_RETRY_MS = 1000;

    private CaptureStartup() {}

    static boolean retryableStatus(int status) {
        return status == 429 || (status >= 500 && status <= 599);
    }

    static boolean retryableFailure(Exception failure) {
        return failure instanceof IOException && !(failure instanceof SSLException);
    }

    static long nextRetry(long delay) {
        return Math.min(delay * 2, 8000);
    }
}
