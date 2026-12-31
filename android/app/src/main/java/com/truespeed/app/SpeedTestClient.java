package com.truespeed.app;

import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.HttpURLConnection;
import java.net.URI;
import java.net.URISyntaxException;
import java.net.URL;

final class SpeedTestClient {
    private static final int MEBIBYTE = 1024 * 1024;
    private static final int TIMEOUT_MILLIS = 120_000;

    private final String baseUrl;
    private final int downloadBytes;
    private final int uploadBytes;

    SpeedTestClient(String configuredUrl, int dataSizeMiB) throws IOException {
        String value = configuredUrl == null ? "" : configuredUrl.trim();
        if (dataSizeMiB < 2 || dataSizeMiB > 64) {
            throw new IOException("DATA_SIZE must be an integer from 2 to 64 MiB.");
        }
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
        this.uploadBytes = dataSizeMiB * MEBIBYTE;
        this.downloadBytes = uploadBytes / 2;
    }

    SpeedTestResult runSpeedTest() throws IOException {
        HttpURLConnection connection = open("/v1/speed-test?downloadBytes=" + downloadBytes);
        connection.setRequestMethod("POST");
        connection.setDoOutput(true);
        connection.setRequestProperty("Content-Type", "application/octet-stream");
        connection.setFixedLengthStreamingMode(uploadBytes);

        try {
            byte[] buffer = new byte[32 * 1024];
            for (int i = 0; i < buffer.length; i++) {
                buffer[i] = (byte) ((i * 31 + 17) % 251);
            }
            OutputStream output = connection.getOutputStream();
            long uploadStart = System.nanoTime();
            try (output) {
                int remaining = uploadBytes;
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

            long uploadElapsed = System.nanoTime() - uploadStart;
            long uploadedBytes;
            try {
                uploadedBytes = Long.parseLong(connection.getHeaderField("X-Speed-Test-Upload-Bytes"));
            } catch (NumberFormatException e) {
                throw new IOException("The server returned an invalid upload byte count.", e);
            }

            long downloadStart = System.nanoTime();
            long downloadedBytes = 0;
            byte[] downloadBuffer = new byte[32 * 1024];
            try (InputStream input = connection.getInputStream()) {
                int count;
                while ((count = input.read(downloadBuffer)) != -1) {
                    downloadedBytes += count;
                }
            }
            long downloadElapsed = System.nanoTime() - downloadStart;
            if (uploadedBytes != uploadBytes || downloadedBytes != downloadBytes) {
                throw new IOException("The server returned an incomplete speed-test transfer.");
            }
            return new SpeedTestResult(
                    bitsPerSecond(downloadedBytes, downloadElapsed) / 1_000_000,
                    bitsPerSecond(uploadedBytes, uploadElapsed) / 1_000_000);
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
        if (status == 429) {
            return new RateLimitException(connection.getHeaderField("Retry-After"));
        }
        return new IOException("Speed-test request failed.");
    }

    static final class RateLimitException extends IOException {
        private final String retryAfter;

        RateLimitException(String retryAfter) {
            super("Rate limited");
            this.retryAfter = retryAfter;
        }

        String userFriendlyMessage() {
            if (retryAfter != null) {
                try {
                    int seconds = Integer.parseInt(retryAfter);
                    if (seconds > 0) {
                        String unit = seconds == 1 ? "second" : "seconds";
                        return "TrueSpeed service is busy. Please try again in " + seconds + " " + unit + ".";
                    }
                } catch (NumberFormatException ignored) {
                }
            }
            return "TrueSpeed service is busy. Please try again later.";
        }
    }

    private static double bitsPerSecond(long bytes, long elapsedNanos) throws IOException {
        if (elapsedNanos <= 0) {
            throw new IOException("The transfer completed too quickly to measure.");
        }
        return bytes * 8.0 / (elapsedNanos / 1_000_000_000.0);
    }

    static final class SpeedTestResult {
        final double downloadMbps;
        final double uploadMbps;

        SpeedTestResult(double downloadMbps, double uploadMbps) {
            this.downloadMbps = downloadMbps;
            this.uploadMbps = uploadMbps;
        }
    }
}
