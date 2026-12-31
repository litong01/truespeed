package com.truespeed.app;

import org.json.JSONException;
import org.json.JSONObject;

import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.HttpURLConnection;
import java.net.URI;
import java.net.URISyntaxException;
import java.net.URL;
import java.nio.charset.StandardCharsets;

final class SpeedTestClient {
    private static final int DOWNLOAD_BYTES = 16 * 1024 * 1024;
    private static final int UPLOAD_BYTES = 4 * 1024 * 1024;
    private static final int TIMEOUT_MILLIS = 120_000;

    private final String baseUrl;

    SpeedTestClient(String configuredUrl) throws IOException {
        String value = configuredUrl == null ? "" : configuredUrl.trim();
        try {
            URI uri = new URI(value);
            String scheme = uri.getScheme();
            if (scheme == null
                    || !(scheme.equalsIgnoreCase("http") || scheme.equalsIgnoreCase("https"))
                    || uri.getHost() == null
                    || uri.getRawQuery() != null
                    || uri.getRawFragment() != null) {
                throw new IOException("The configured server URL must be an HTTP(S) base URL.");
            }
        } catch (URISyntaxException e) {
            throw new IOException("The configured server URL is invalid.", e);
        }
        this.baseUrl = value.replaceAll("/+$", "");
    }

    void checkServer() throws IOException {
        HttpURLConnection connection = open("/v1/health");
        try {
            int status = connection.getResponseCode();
            if (status != HttpURLConnection.HTTP_NO_CONTENT) {
                throw httpError(connection, status);
            }
        } finally {
            connection.disconnect();
        }
    }

    double downloadMbps() throws IOException {
        HttpURLConnection connection = open("/v1/download?bytes=" + DOWNLOAD_BYTES);
        long start = System.nanoTime();
        try {
            int status = connection.getResponseCode();
            if (status != HttpURLConnection.HTTP_OK) {
                throw httpError(connection, status);
            }

            long received = 0;
            byte[] buffer = new byte[32 * 1024];
            try (InputStream input = connection.getInputStream()) {
                int count;
                while ((count = input.read(buffer)) != -1) {
                    received += count;
                }
            }
            if (received != DOWNLOAD_BYTES) {
                throw new IOException("The server returned an incomplete download.");
            }
            return bitsPerSecond(received, System.nanoTime() - start) / 1_000_000;
        } finally {
            connection.disconnect();
        }
    }

    double uploadMbps() throws IOException {
        HttpURLConnection connection = open("/v1/upload");
        connection.setRequestMethod("POST");
        connection.setDoOutput(true);
        connection.setRequestProperty("Content-Type", "application/octet-stream");
        connection.setFixedLengthStreamingMode(UPLOAD_BYTES);

        try {
            byte[] buffer = new byte[32 * 1024];
            for (int i = 0; i < buffer.length; i++) {
                buffer[i] = (byte) ((i * 31 + 17) % 251);
            }
            try (OutputStream output = connection.getOutputStream()) {
                int remaining = UPLOAD_BYTES;
                while (remaining > 0) {
                    int count = Math.min(buffer.length, remaining);
                    output.write(buffer, 0, count);
                    remaining -= count;
                }
            }

            int status = connection.getResponseCode();
            if (status != HttpURLConnection.HTTP_OK) {
                throw httpError(connection, status);
            }

            JSONObject result;
            try (InputStream input = connection.getInputStream()) {
                result = new JSONObject(new String(readAll(input), StandardCharsets.UTF_8));
            } catch (JSONException e) {
                throw new IOException("The server returned an invalid upload result.", e);
            }
            long received = result.optLong("bytes", -1);
            double bitsPerSecond = result.optDouble("bitsPerSecond", -1);
            if (received != UPLOAD_BYTES || !Double.isFinite(bitsPerSecond) || bitsPerSecond <= 0) {
                throw new IOException("The server returned invalid upload measurements.");
            }
            return bitsPerSecond / 1_000_000;
        } finally {
            connection.disconnect();
        }
    }

    private HttpURLConnection open(String path) throws IOException {
        URL url = URI.create(baseUrl + path).toURL();
        HttpURLConnection connection = (HttpURLConnection) url.openConnection();
        connection.setConnectTimeout(10_000);
        connection.setReadTimeout(TIMEOUT_MILLIS);
        connection.setUseCaches(false);
        connection.setRequestProperty("Cache-Control", "no-cache");
        return connection;
    }

    private static IOException httpError(HttpURLConnection connection, int status) {
        String retryAfter = connection.getHeaderField("Retry-After");
        String message = "Speed-test server returned HTTP " + status;
        if (retryAfter != null) {
            message += " (retry after " + retryAfter + " seconds)";
        }
        return new IOException(message + ".");
    }

    private static byte[] readAll(InputStream input) throws IOException {
        ByteArrayOutputStream output = new ByteArrayOutputStream();
        byte[] buffer = new byte[1024];
        int count;
        while ((count = input.read(buffer)) != -1) {
            if (output.size() + count > 4096) {
                throw new IOException("The server returned an oversized upload result.");
            }
            output.write(buffer, 0, count);
        }
        return output.toByteArray();
    }

    private static double bitsPerSecond(long bytes, long elapsedNanos) throws IOException {
        if (elapsedNanos <= 0) {
            throw new IOException("The download completed too quickly to measure.");
        }
        return bytes * 8.0 / (elapsedNanos / 1_000_000_000.0);
    }
}
