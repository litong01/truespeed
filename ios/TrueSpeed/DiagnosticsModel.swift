import CoreLocation
import Combine
import Foundation
import Network
import NetworkExtension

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
        pathMonitor.start(queue: DispatchQueue(label: "com.truespeed.network-path"))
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
            wifiDetailsStatus = "This device is not currently using Wi-Fi."
            return
        }

        waitingForLocationPermission = true
        switch locationManager.authorizationStatus {
        case .authorizedAlways, .authorizedWhenInUse:
            requestPreciseLocationOrFetchWiFi()
        case .notDetermined:
            wifiDetailsStatus = "Allow location access so iOS can provide Wi-Fi details."
            locationManager.requestWhenInUseAuthorization()
        case .denied, .restricted:
            waitingForLocationPermission = false
            wifiDetailsStatus = "Location permission is required by iOS to show SSID/BSSID."
        @unknown default:
            waitingForLocationPermission = false
            wifiDetailsStatus = "Wi-Fi details are unavailable."
        }
    }

    func locationManagerDidChangeAuthorization(_ manager: CLLocationManager) {
        guard waitingForLocationPermission else { return }
        switch manager.authorizationStatus {
        case .authorizedAlways, .authorizedWhenInUse:
            requestPreciseLocationOrFetchWiFi()
        case .denied, .restricted:
            waitingForLocationPermission = false
            wifiDetailsStatus = "Location permission is required by iOS to show SSID/BSSID."
        case .notDetermined:
            break
        @unknown default:
            waitingForLocationPermission = false
            wifiDetailsStatus = "Wi-Fi details are unavailable."
        }
    }

    private func requestPreciseLocationOrFetchWiFi() {
        if #available(iOS 14.0, *), locationManager.accuracyAuthorization != .fullAccuracy {
            wifiDetailsStatus = "Requesting temporary precise location permission…"
            locationManager.requestTemporaryFullAccuracyAuthorization(withPurposeKey: "WiFiNetworkDetails") {
                [weak self] error in
                Task { @MainActor [weak self] in
                    guard let self else { return }
                    if let error {
                        waitingForLocationPermission = false
                        wifiDetailsStatus = error.localizedDescription
                    } else {
                        fetchWiFiDetails()
                    }
                }
            }
            return
        }
        fetchWiFiDetails()
    }

    private func fetchWiFiDetails() {
        wifiDetailsStatus = "Reading current Wi-Fi details…"
        NEHotspotNetwork.fetchCurrent { [weak self] network in
            Task { @MainActor [weak self] in
                guard let self else { return }
                waitingForLocationPermission = false
                guard let network else {
                    wifiDetailsStatus = "iOS did not provide Wi-Fi details. This may be unavailable in the simulator or without the required entitlement."
                    return
                }
                ssid = network.ssid.isEmpty ? "Unavailable" : network.ssid
                bssid = network.bssid.isEmpty ? "Unavailable" : network.bssid
                wifiDetailsStatus = "Wi-Fi details updated."
            }
        }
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
