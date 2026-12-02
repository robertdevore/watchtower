package org.kujolang.watchtower;

import com.google.zxing.BarcodeFormat;
import com.google.zxing.qrcode.QRCodeWriter;
import java.io.File;
import java.util.Arrays;
import javax.imageio.ImageIO;

public final class PairingQrTest {
    private static final String PIN = "01".repeat(32);
    private static final String TICKET = "a".repeat(43);
    private static final String GATEWAY = "https://192.168.8.4:8781";
    private static final String CODE = "watchtower-pair:v1\n" + GATEWAY + "\n" + PIN + "\n" + TICKET;

    private static void check(boolean value) {
        if (!value) throw new AssertionError("pairing QR expectation failed");
    }

    private static void rejects(String value) {
        try {
            PairingQr.parse(value);
            throw new AssertionError("accepted malformed pairing QR code");
        } catch (IllegalArgumentException expected) {}
    }

    public static void main(String[] args) throws Exception {
        PairingQr.Data values = PairingQr.parse(CODE);
        check(values.address().equals(GATEWAY) && values.fingerprint().equals(PIN) && values.ticket().equals(TICKET));
        check(PairingQr.parse(CODE.replace(GATEWAY, "https://[fd00::1]:8781/")).address().equals("https://[fd00::1]:8781"));
        for (String value : new String[]{"https://localhost:70000", "https://camera.local:", "https://user@camera.local",
                "http://camera.local", "https://camera.local/#", "https://camera.local/?x", "https://camera.local/elsewhere"}) {
            rejects(CODE.replace(GATEWAY, value));
        }
        rejects(CODE.replace("v1", "v2"));
        rejects(CODE.replace(TICKET, TICKET.substring(1)));
        rejects(CODE + "\nextra");
        var matrix = new QRCodeWriter().encode(CODE, BarcodeFormat.QR_CODE, 300, 300);
        byte[] pixels = new byte[300 * 300];
        Arrays.fill(pixels, (byte) 255);
        for (int y = 0; y < 300; y++) {
            for (int x = 0; x < 300; x++) {
                if (matrix.get(x, y)) pixels[x * 300 + 299 - y] = 0;
            }
        }
        check(CODE.equals(PairingQr.decode(pixels, 300, 300)));
        Arrays.fill(pixels, (byte) 255);
        check(PairingQr.decode(pixels, 300, 300) == null);
        if (args.length == 2) {
            var picture = ImageIO.read(new File(args[0]));
            int width = picture.getWidth(), height = picture.getHeight();
            byte[] station = new byte[width * height];
            for (int y = 0; y < height; y++) {
                for (int x = 0; x < width; x++) station[y * width + x] = (byte) picture.getRGB(x, y);
            }
            checkStation(PairingQr.parse(PairingQr.decode(station, width, height)), args[1]);
        }
        System.out.println("Android pairing QR tests passed");
    }

    private static void checkStation(PairingQr.Data fields, String fingerprint) {
        check(fields.address().equals(GATEWAY) && fields.fingerprint().equals(fingerprint) && fields.ticket().equals(TICKET));
    }
}
