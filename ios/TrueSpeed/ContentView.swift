import SwiftUI

struct ContentView: View {
    @StateObject private var model: DiagnosticsModel

    init() {
        let serverURL = Bundle.main.infoDictionary?["SpeedTestServerURL"] as? String
            ?? "https://example.invalid"
        _model = StateObject(wrappedValue: DiagnosticsModel(serverURL: serverURL))
    }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    GroupBox("Connection") {
                        VStack(alignment: .leading, spacing: 8) {
                            detailRow("Type", model.connectionType)
                            detailRow("Network name (SSID)", model.ssid)
                            detailRow("Access point (BSSID)", model.bssid)
                            detailRow("Wi-Fi signal", model.signalStrength)
                            Button {
                                model.refreshWiFiDetails()
                            } label: {
                                Label("Refresh Wi-Fi details", systemImage: "wifi")
                                    .frame(maxWidth: .infinity)
                            }
                            .buttonStyle(.bordered)
                            .controlSize(.large)
                            Text(model.wifiDetailsStatus)
                                .font(.footnote)
                                .foregroundStyle(.secondary)
                        }
                        .frame(maxWidth: .infinity, alignment: .leading)
                    }

                    GroupBox("Speed test") {
                        VStack(alignment: .leading, spacing: 8) {
                            detailRow("Download", speed(model.downloadMbps))
                            detailRow("Upload", speed(model.uploadMbps))
                            Button {
                                model.runSpeedTest()
                            } label: {
                                Label("Run speed test", systemImage: "speedometer")
                                    .frame(maxWidth: .infinity)
                            }
                            .buttonStyle(.borderedProminent)
                            .controlSize(.large)
                            .disabled(model.isBusy)
                            if model.isBusy {
                                ProgressView()
                            }
                            Text(model.testStatus)
                                .font(.footnote)
                                .foregroundStyle(.secondary)
                        }
                        .frame(maxWidth: .infinity, alignment: .leading)
                    }
                }
                .padding()
            }
            .navigationTitle("TrueSpeed")
        }
    }

    private func detailRow(_ label: String, _ value: String) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(label)
                .font(.caption)
                .foregroundStyle(.secondary)
            Text(value)
                .textSelection(.enabled)
        }
    }

    private func speed(_ value: Double?) -> String {
        guard let value else { return "—" }
        return String(format: "%.1f Mbps", value)
    }
}
