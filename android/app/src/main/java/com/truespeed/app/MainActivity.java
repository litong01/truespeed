package com.truespeed.app;

import android.app.Activity;
import android.Manifest;
import android.annotation.SuppressLint;
import android.content.pm.PackageManager;
import android.net.ConnectivityManager;
import android.net.Network;
import android.net.NetworkCapabilities;
import android.net.wifi.WifiInfo;
import android.net.wifi.WifiManager;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.widget.Button;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import java.io.IOException;
import java.util.Locale;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

public final class MainActivity extends Activity {
    private static final int WIFI_PERMISSION_REQUEST = 1001;

    private final ExecutorService executor = Executors.newSingleThreadExecutor();
    private final Handler mainHandler = new Handler(Looper.getMainLooper());
    private TextView networkType;
    private TextView wifiDetails;
    private TextView downloadSpeed;
    private TextView uploadSpeed;
    private TextView testStatus;
    private Button runTestButton;
    private String currentTransport = "Checking connection…";
    private String configurationError;
    private SpeedTestClient speedTestClient;

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);

        try {
            speedTestClient = new SpeedTestClient(BuildConfig.SPEEDTEST_SERVER_URL);
        } catch (IOException e) {
            configurationError = e.getMessage();
        }

        int padding = (int) (20 * getResources().getDisplayMetrics().density);
        LinearLayout content = new LinearLayout(this);
        content.setOrientation(LinearLayout.VERTICAL);
        content.setPadding(padding, padding, padding, padding);

        addTitle(content, "TrueSpeed", 30);
        addTitle(content, "Network", 20);
        networkType = addText(content, "Checking connection…");
        wifiDetails = addText(content, "Tap Refresh Wi-Fi details to show the network name, AP address, and signal.");
        Button refreshButton = new Button(this);
        refreshButton.setText("Refresh Wi-Fi details");
        styleActionButton(refreshButton);
        refreshButton.setOnClickListener(view -> refreshWifiDetails(true));
        content.addView(refreshButton);

        addTitle(content, "Speed", 20);
        downloadSpeed = addText(content, "Download: —");
        uploadSpeed = addText(content, "Upload: —");
        TextView permissionHint = addText(content,
                "SSID/BSSID access uses the Nearby devices permission on Android 13+, "
                        + "or location permission on older versions. TrueSpeed does not collect location.");
        permissionHint.setTextSize(13);
        runTestButton = new Button(this);
        runTestButton.setText("Run speed test");
        styleActionButton(runTestButton);
        runTestButton.setOnClickListener(view -> runSpeedTest());
        content.addView(runTestButton);
        testStatus = addText(content, configurationError == null
                ? "Download and upload tests use the configured server."
                : configurationError);

        ScrollView scrollView = new ScrollView(this);
        scrollView.addView(content);
        setContentView(scrollView);
        refreshNetworkInfo();
    }

    @Override
    protected void onResume() {
        super.onResume();
        refreshNetworkInfo();
    }

    @Override
    protected void onDestroy() {
        executor.shutdownNow();
        super.onDestroy();
    }

    @Override
    public void onRequestPermissionsResult(int requestCode, String[] permissions, int[] grantResults) {
        super.onRequestPermissionsResult(requestCode, permissions, grantResults);
        if (requestCode == WIFI_PERMISSION_REQUEST) {
            if (grantResults.length > 0 && grantResults[0] == PackageManager.PERMISSION_GRANTED) {
                refreshNetworkInfo();
            } else {
                wifiDetails.setText("Wi-Fi details unavailable: permission was not granted.");
            }
        }
    }

    private void refreshNetworkInfo() {
        ConnectivityManager manager = getSystemService(ConnectivityManager.class);
        Network activeNetwork = manager == null ? null : manager.getActiveNetwork();
        NetworkCapabilities capabilities = manager == null || activeNetwork == null
                ? null
                : manager.getNetworkCapabilities(activeNetwork);

        if (capabilities == null) {
            currentTransport = "No active network";
        } else if (capabilities.hasTransport(NetworkCapabilities.TRANSPORT_WIFI)) {
            currentTransport = "Wi-Fi";
        } else if (capabilities.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET)) {
            currentTransport = "Ethernet";
        } else if (capabilities.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR)) {
            currentTransport = "Cellular";
        } else {
            currentTransport = "Other network";
        }
        if (networkType != null) {
            networkType.setText("Connection: " + currentTransport);
        }

        if (!"Wi-Fi".equals(currentTransport)) {
            if (wifiDetails != null) {
                wifiDetails.setText("Wi-Fi name, AP address, and signal: not connected by Wi-Fi.");
            }
            return;
        }
        if (hasWifiPermission()) {
            readWifiDetails();
        } else if (wifiDetails != null) {
            wifiDetails.setText("Tap Refresh Wi-Fi details to grant the permission needed to read SSID/BSSID.");
        }
    }

    private void refreshWifiDetails(boolean requestPermission) {
        refreshNetworkInfo();
        if (!"Wi-Fi".equals(currentTransport) || hasWifiPermission()) {
            return;
        }
        if (!requestPermission) {
            return;
        }
        String permission = Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU
                ? Manifest.permission.NEARBY_WIFI_DEVICES
                : Manifest.permission.ACCESS_FINE_LOCATION;
        requestPermissions(new String[]{permission}, WIFI_PERMISSION_REQUEST);
    }

    private boolean hasWifiPermission() {
        String permission = Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU
                ? Manifest.permission.NEARBY_WIFI_DEVICES
                : Manifest.permission.ACCESS_FINE_LOCATION;
        return checkSelfPermission(permission) == PackageManager.PERMISSION_GRANTED;
    }

    @SuppressWarnings("deprecation")
    @SuppressLint("MissingPermission")
    private void readWifiDetails() {
        try {
            WifiInfo info = connectedWifiInfo();
            if (info == null) {
                wifiDetails.setText("Wi-Fi details are unavailable on this device.");
                return;
            }

            String ssid = cleanWifiValue(info.getSSID(), WifiManager.UNKNOWN_SSID);
            String bssid = cleanWifiValue(info.getBSSID(), "02:00:00:00:00:00");
            int rssi = info.getRssi();
            String signal = rssi == WifiInfo.INVALID_RSSI ? "Unavailable" : rssi + " dBm";
            wifiDetails.setText("Network name (SSID): " + ssid
                    + "\nAccess point (BSSID): " + bssid
                    + "\nWi-Fi signal: " + signal);
        } catch (SecurityException e) {
            wifiDetails.setText("Wi-Fi details are unavailable. Check the Nearby devices permission.");
        }
    }

    @SuppressWarnings("deprecation")
    @SuppressLint("MissingPermission")
    private WifiInfo connectedWifiInfo() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            ConnectivityManager connectivity = getSystemService(ConnectivityManager.class);
            Network active = connectivity == null ? null : connectivity.getActiveNetwork();
            NetworkCapabilities capabilities = connectivity == null || active == null
                    ? null
                    : connectivity.getNetworkCapabilities(active);
            if (capabilities != null && capabilities.getTransportInfo() instanceof WifiInfo) {
                return (WifiInfo) capabilities.getTransportInfo();
            }
        }
        WifiManager manager = getApplicationContext().getSystemService(WifiManager.class);
        return manager == null ? null : manager.getConnectionInfo();
    }

    private static String cleanWifiValue(String value, String hiddenValue) {
        if (value == null || value.isEmpty() || value.equals(hiddenValue)) {
            return "Unavailable";
        }
        if (value.length() >= 2 && value.startsWith("\"") && value.endsWith("\"")) {
            return value.substring(1, value.length() - 1);
        }
        return value;
    }

    private void runSpeedTest() {
        if (!beginOperation()) {
            return;
        }
        downloadSpeed.setText("Download: —");
        uploadSpeed.setText("Upload: —");
        testStatus.setText("Checking server…");
        executor.execute(() -> {
            try {
                SpeedTestClient client = requireClient();
                client.checkServer();
                mainHandler.post(() -> testStatus.setText("Downloading…"));
                double downloadMbps = client.downloadMbps();
                mainHandler.post(() -> downloadSpeed.setText(formatSpeed("Download", downloadMbps)));
                mainHandler.post(() -> testStatus.setText("Uploading…"));
                double uploadMbps = client.uploadMbps();
                mainHandler.post(() -> {
                    uploadSpeed.setText(formatSpeed("Upload", uploadMbps));
                    testStatus.setText("Test complete");
                });
            } catch (IOException e) {
                mainHandler.post(() -> {
                    testStatus.setText("Test failed: " + e.getMessage());
                });
            } finally {
                mainHandler.post(this::endOperation);
            }
        });
    }

    private boolean beginOperation() {
        if (speedTestClient == null || runTestButton == null) {
            return false;
        }
        runTestButton.setEnabled(false);
        return true;
    }

    private void endOperation() {
        runTestButton.setEnabled(true);
    }

    private void styleActionButton(Button button) {
        int height = (int) (64 * getResources().getDisplayMetrics().density);
        LinearLayout.LayoutParams layoutParams = new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT,
                height);
        layoutParams.setMargins(0, height / 8, 0, height / 8);
        button.setLayoutParams(layoutParams);
        button.setTextSize(17);
    }

    private SpeedTestClient requireClient() throws IOException {
        if (speedTestClient == null) {
            throw new IOException("The configured server URL is invalid.");
        }
        return speedTestClient;
    }

    private static String formatSpeed(String label, double mbps) {
        return String.format(Locale.US, "%s: %.1f Mbps", label, mbps);
    }

    private void addTitle(LinearLayout parent, String value, float size) {
        TextView view = addText(parent, value);
        view.setTextSize(size);
        view.setPadding(0, 20, 0, 4);
    }

    private TextView addText(LinearLayout parent, String value) {
        TextView view = new TextView(this);
        view.setText(value);
        view.setTextSize(16);
        view.setPadding(0, 4, 0, 4);
        parent.addView(view);
        return view;
    }
}
