package org.kujolang.watchtower;

import java.io.IOException;
import java.net.SocketTimeoutException;
import javax.net.ssl.SSLHandshakeException;

public final class CaptureStartupTest {
    public static void main(String[] args) {
        for (int status : new int[]{429, 500, 502, 503, 504}) {
            require(CaptureStartup.retryableStatus(status), "Expected retry for HTTP " + status);
        }
        for (int status : new int[]{200, 301, 401, 403, 404, 409}) {
            require(!CaptureStartup.retryableStatus(status), "Unexpected retry for HTTP " + status);
        }
        require(CaptureStartup.retryableFailure(new SocketTimeoutException()), "Expected retry for timeout");
        require(CaptureStartup.retryableFailure(new IOException()), "Expected retry for network I/O");
        require(!CaptureStartup.retryableFailure(new SSLHandshakeException("changed pin")), "TLS failure must stop capture startup");
        require(!CaptureStartup.retryableFailure(new IllegalArgumentException()), "Invalid status must stop capture startup");

        long delay = CaptureStartup.FIRST_RETRY_MS;
        for (long expected : new long[]{1000, 2000, 4000, 8000, 8000}) {
            require(delay == expected, "Incorrect startup retry delay " + delay);
            delay = CaptureStartup.nextRetry(delay);
        }
        System.out.println("Android capture startup retry tests passed");
    }

    private static void require(boolean ok, String message) {
        if (!ok) throw new AssertionError(message);
    }
}
