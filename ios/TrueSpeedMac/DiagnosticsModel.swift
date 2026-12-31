import Combine
import CoreLocation
import CoreWLAN
import Foundation
import Network

@MainActor
final class DiagnosticsModel: NSObject, ObservableObject, @preconcurrency CLLocationManagerDelegate {
    @Published private(set) var connectionType = "Checking connection…"
    @Published private(set) var ssid = "Unavailable"
    @Published private(set) var bssid = "Unavailable"
    @Published private(set) var wifiDetailsStatus = "Refresh to request Wi-Fi details."
    @Published private(set) var downloadMbps: Double?
    @Published private(set) var uploadMbps: Double?
    @Published private(set) var testStatus = "Run a test to measure this connection."
    @Published private(set) var isBusy = false

    private let client: SpeedTestClient
    private let locationManager = CLLocationManager()
    private let pathMonitor = NWPathMonitor()
    private var hasWiFiConnection = false
    private var waitingForLocationPermission = false
    private var didAutoRefreshWiFiDetails = false

    init(serverURL: String, dataSizeMiB: String) {
        client = SpeedTestClient(baseURL: serverURL, dataSizeMiB: dataSizeMiB)
        super.init()
        locationManager.delegate = self

        pathMonitor.pathUpdateHandler = { [weak self] path in
            let type = Self.connectionType(for: path)
            let usesWiFi = path.status == .satisfied && path.usesInterfaceType(.wifi)
            Task { @MainActor [weak self] in
                guard let self else { return }
                connectionType = type
                hasWiFiConnection = usesWiFi
                if !usesWiFi {
                    ssid = "Not applicable"
                    bssid = "Not applicable"
                    wifiDetailsStatus = "Wi-Fi details are not applicable when not connected by Wi-Fi."
                }
                if usesWiFi && !didAutoRefreshWiFiDetails {
                    didAutoRefreshWiFiDetails = true
                    refreshWiFiDetails()
                }
            }
        }
        pathMonitor.start(queue: DispatchQueue(label: "com.truespeed.macos-network-path"))
    }

    deinit {
        pathMonitor.cancel()
    }

    func runSpeedTest() {
        guard !isBusy else { return }
        isBusy = true
        downloadMbps = nil
        uploadMbps = nil
        testStatus = "Running speed test…"

        Task {
            defer { isBusy = false }
            do {
                let result = try await client.runSpeedTest()
                downloadMbps = result.downloadMbps
                uploadMbps = result.uploadMbps
                testStatus = "Test complete"
            } catch {
                testStatus = client.userFriendlyErrorMessage(for: error)
            }
        }
    }

    func refreshWiFiDetails() {
        guard hasWiFiConnection else {
            wifiDetailsStatus = "This Mac is not currently using Wi-Fi."
            return
        }

        waitingForLocationPermission = true
        switch locationManager.authorizationStatus {
        case .authorizedAlways, .authorizedWhenInUse:
            fetchWiFiDetails()
        case .notDetermined:
            wifiDetailsStatus = "Allow location access so macOS can provide Wi-Fi details."
            locationManager.requestWhenInUseAuthorization()
        case .denied, .restricted:
            waitingForLocationPermission = false
            wifiDetailsStatus = "Location permission is required by macOS to show SSID/BSSID."
        @unknown default:
            waitingForLocationPermission = false
            wifiDetailsStatus = "Wi-Fi details are unavailable."
        }
    }

    func locationManagerDidChangeAuthorization(_ manager: CLLocationManager) {
        guard waitingForLocationPermission else { return }
        switch manager.authorizationStatus {
        case .authorizedAlways, .authorizedWhenInUse:
            fetchWiFiDetails()
        case .denied, .restricted:
            waitingForLocationPermission = false
            wifiDetailsStatus = "Location permission is required by macOS to show SSID/BSSID."
        case .notDetermined:
            break
        @unknown default:
            waitingForLocationPermission = false
            wifiDetailsStatus = "Wi-Fi details are unavailable."
        }
    }

    private func fetchWiFiDetails() {
        wifiDetailsStatus = "Reading current Wi-Fi details…"
        guard let interface = CWWiFiClient.shared().interface(),
              let currentSSID = interface.ssid(),
              let currentBSSID = interface.bssid() else {
            waitingForLocationPermission = false
            wifiDetailsStatus = "macOS did not provide Wi-Fi details. Check Location Services and confirm Wi-Fi is connected."
            return
        }

        waitingForLocationPermission = false
        ssid = currentSSID.isEmpty ? "Unavailable" : currentSSID
        bssid = currentBSSID.isEmpty ? "Unavailable" : currentBSSID
        wifiDetailsStatus = "Wi-Fi details updated."
    }

    nonisolated private static func connectionType(for path: Network.NWPath) -> String {
        guard path.status == .satisfied else {
            return "No network"
        }
        if path.usesInterfaceType(.wifi) {
            return "Wi-Fi"
        }
        if path.usesInterfaceType(.wiredEthernet) {
            return "Ethernet"
        }
        if path.usesInterfaceType(.cellular) {
            return "Cellular"
        }
        return "Other network"
    }
}
