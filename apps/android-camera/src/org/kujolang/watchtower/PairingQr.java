package org.kujolang.watchtower;

import com.google.zxing.BinaryBitmap;
import com.google.zxing.PlanarYUVLuminanceSource;
import com.google.zxing.ReaderException;
import com.google.zxing.common.HybridBinarizer;
import com.google.zxing.qrcode.QRCodeReader;
import java.net.URI;
import java.net.URISyntaxException;

final class PairingQr {
    private static final String VERSION = "watchtower-pair:v1";
    static final String EXTRA = "org.kujolang.watchtower.PAIRING_QR";

    record Data(String address, String fingerprint, String ticket) {}

    static URI gateway(String input) {
        try {
            URI address = new URI(input.trim());
            if ("https".equalsIgnoreCase(address.getScheme()) && address.getHost() != null
                    && address.getUserInfo() == null && address.getQuery() == null && address.getFragment() == null
                    && address.getRawPath().matches("/?") && address.getPort() != 0 && address.getPort() <= 65535
                    && !address.getRawAuthority().endsWith(":")) {
                return new URI("https", null, address.getHost(), address.getPort(), null, null, null);
            }
        } catch (URISyntaxException ignored) {}
        throw new IllegalArgumentException("Enter the HTTPS camera address shown by Watchtower");
    }

    static Data parse(String text) {
        if (text == null || text.length() > 512) throw new IllegalArgumentException("Invalid Watchtower pairing QR code");
        String[] parts = text.split("\n", -1);
        if (parts.length != 4 || !parts[0].equals(VERSION) || !parts[2].matches("[a-f0-9]{64}")
                || !parts[3].matches("[a-zA-Z0-9_-]{43}")) {
            throw new IllegalArgumentException("Invalid Watchtower pairing QR code");
        }
        return new Data(gateway(parts[1]).toString(), parts[2], parts[3]);
    }

    static String decode(byte[] luminance, int width, int height) {
        var source = new PlanarYUVLuminanceSource(luminance, width, height, 0, 0, width, height, false);
        try {
            String text = new QRCodeReader().decode(new BinaryBitmap(new HybridBinarizer(source))).getText();
            parse(text);
            return text;
        } catch (ReaderException | IllegalArgumentException ignored) {
            return null;
        }
    }
}
