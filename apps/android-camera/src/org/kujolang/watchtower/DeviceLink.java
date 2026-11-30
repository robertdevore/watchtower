package org.kujolang.watchtower;

import android.content.Context;
import android.security.keystore.KeyGenParameterSpec;
import android.security.keystore.KeyProperties;
import android.util.Base64;
import org.json.JSONObject;

import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.URI;
import java.security.KeyStore;
import java.security.MessageDigest;
import java.security.cert.CertificateException;
import java.security.cert.X509Certificate;
import java.util.Locale;
import java.util.Map;
import javax.crypto.Cipher;
import javax.crypto.KeyGenerator;
import javax.crypto.SecretKey;
import javax.crypto.spec.GCMParameterSpec;
import javax.net.ssl.HttpsURLConnection;
import javax.net.ssl.SSLContext;
import javax.net.ssl.TrustManager;
import javax.net.ssl.X509TrustManager;

final class DeviceLink {
    private static final String KEY_ALIAS = "watchtower-device-link";
    private final URI endpoint;
    private final SSLContext tls;
    final String fingerprint;

    record Reply(int status, JSONObject json) {}

    DeviceLink(String address, String pin) throws Exception {
        URI supplied = new URI(address.trim());
        if (!"https".equalsIgnoreCase(supplied.getScheme()) || supplied.getHost() == null
                || supplied.getUserInfo() != null || supplied.getQuery() != null
                || supplied.getFragment() != null || !supplied.getPath().matches("/?")) {
            throw new IllegalArgumentException("Enter the HTTPS camera address shown by Watchtower");
        }
        endpoint = new URI("https", null, supplied.getHost(), supplied.getPort(), null, null, null);
        fingerprint = pin.replace(":", "").replace(" ", "").toLowerCase(Locale.ROOT);
        if (!fingerprint.matches("[a-f0-9]{64}")) throw new IllegalArgumentException("Enter the full SHA-256 certificate fingerprint");
        tls = SSLContext.getInstance("TLS");
        tls.init(null, new TrustManager[]{new X509TrustManager() {
            @Override public X509Certificate[] getAcceptedIssuers() { return new X509Certificate[0]; }
            @Override public void checkClientTrusted(X509Certificate[] chain, String authType) throws CertificateException {
                throw new CertificateException("Client certificate was not requested");
            }
            @Override public void checkServerTrusted(X509Certificate[] chain, String authType) throws CertificateException {
                if (chain == null || chain.length == 0) throw new CertificateException("Missing server certificate");
                chain[0].checkValidity();
                try {
                    byte[] actual = MessageDigest.getInstance("SHA-256").digest(chain[0].getEncoded());
                    byte[] expected = new byte[32];
                    for (int i = 0; i < expected.length; i++) {
                        expected[i] = (byte) Integer.parseInt(fingerprint.substring(2 * i, 2 * i + 2), 16);
                    }
                    if (!MessageDigest.isEqual(actual, expected)) throw new CertificateException("Watchtower certificate fingerprint changed");
                } catch (java.security.GeneralSecurityException problem) {
                    throw new CertificateException("Watchtower certificate could not be authenticated", problem);
                }
            }
        }}, null);
    }

    String address() { return endpoint.toString(); }

    Reply post(String path, String credential, String mime, byte[] body, Map<String, String> headers) throws Exception {
        HttpsURLConnection request = (HttpsURLConnection) endpoint.resolve(path).toURL().openConnection();
        request.setSSLSocketFactory(tls.getSocketFactory());
        // The leaf pin authenticates the instance, including privately issued
        // certificates bound to an IP that may change.
        request.setHostnameVerifier((name, session) -> endpoint.getHost().equalsIgnoreCase(name));
        request.setInstanceFollowRedirects(false);
        request.setRequestMethod("POST");
        request.setConnectTimeout(3500);
        request.setReadTimeout(4500);
        request.setUseCaches(false);
        request.setDoOutput(true);
        request.setFixedLengthStreamingMode(body.length);
        request.setRequestProperty("Content-Type", mime);
        if (!credential.isEmpty()) request.setRequestProperty("Authorization", "Bearer " + credential);
        for (Map.Entry<String, String> header : headers.entrySet()) request.setRequestProperty(header.getKey(), header.getValue());
        try {
            try (OutputStream out = request.getOutputStream()) { out.write(body); }
            int status = request.getResponseCode();
            InputStream response = status < 400 ? request.getInputStream() : request.getErrorStream();
            if (response == null) return new Reply(status, new JSONObject());
            try (InputStream in = response; ByteArrayOutputStream out = new ByteArrayOutputStream()) {
                byte[] buffer = new byte[1024];
                int n;
                while ((n = in.read(buffer)) != -1) {
                    if (out.size() + n > 8192) throw new IOException("Watchtower reply is too large");
                    out.write(buffer, 0, n);
                }
                String text = out.toString("UTF-8");
                return new Reply(status, text.trim().startsWith("{") ? new JSONObject(text) : new JSONObject());
            }
        } finally {
            request.disconnect();
        }
    }

    static void save(Context context, JSONObject data) throws Exception {
        Cipher cipher = Cipher.getInstance("AES/GCM/NoPadding");
        cipher.init(Cipher.ENCRYPT_MODE, secretKey());
        String iv = Base64.encodeToString(cipher.getIV(), Base64.NO_WRAP);
        String sealed = Base64.encodeToString(cipher.doFinal(data.toString().getBytes("UTF-8")), Base64.NO_WRAP);
        if (!context.getSharedPreferences("device", Context.MODE_PRIVATE).edit().putString("pair", iv + "." + sealed).commit()) {
            throw new IOException("Failed to save pairing");
        }
    }

    static JSONObject load(Context context) throws Exception {
        String[] data = context.getSharedPreferences("device", Context.MODE_PRIVATE).getString("pair", "").split("\\.");
        if (data.length != 2) return new JSONObject();
        Cipher cipher = Cipher.getInstance("AES/GCM/NoPadding");
        cipher.init(Cipher.DECRYPT_MODE, secretKey(), new GCMParameterSpec(128, Base64.decode(data[0], Base64.NO_WRAP)));
        return new JSONObject(new String(cipher.doFinal(Base64.decode(data[1], Base64.NO_WRAP)), "UTF-8"));
    }

    private static SecretKey secretKey() throws Exception {
        KeyStore store = KeyStore.getInstance("AndroidKeyStore");
        store.load(null);
        if (store.containsAlias(KEY_ALIAS)) return (SecretKey) store.getKey(KEY_ALIAS, null);
        KeyGenerator key = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore");
        key.init(new KeyGenParameterSpec.Builder(KEY_ALIAS, KeyProperties.PURPOSE_ENCRYPT | KeyProperties.PURPOSE_DECRYPT)
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                .build());
        return key.generateKey();
    }
}
