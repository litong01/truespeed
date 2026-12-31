import SwiftUI

struct ContentView: View {
    @StateObject private var model: DiagnosticsModel

    init() {
        let serverURL = Bundle.main.infoDictionary?["SpeedTestServerURL"] as? String
            ?? "https://example.invalid"
        let dataSizeMiB = Bundle.main.infoDictionary?["SpeedTestDataSizeMiB"] as? String ?? "16"
        _model = StateObject(wrappedValue: DiagnosticsModel(serverURL: serverURL, dataSizeMiB: dataSizeMiB))
    }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    GroupBox {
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
                    } label: {
                        sectionTitle("Connection")
                    }

                    GroupBox {
                        VStack(alignment: .leading, spacing: 8) {
                            detailRow("Download", speed(model.downloadMbps), emphasized: true)
                            detailRow("Upload", speed(model.uploadMbps), emphasized: true)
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
                    } label: {
                        sectionTitle("Speed test")
                    }
                }
                .padding()
            }
            .navigationTitle("TrueSpeed")
        }
    }

    private func sectionTitle(_ title: String) -> some View {
        Text(title)
            .font(.title3.weight(.bold))
            .foregroundStyle(Color.accentColor)
    }

    private func detailRow(_ label: String, _ value: String, emphasized: Bool = false) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(label)
                .font(.subheadline.weight(.semibold))
                .foregroundStyle(Color.accentColor)
            Text(value)
                .font(emphasized ? .title2.weight(.bold) : .body.weight(.semibold))
                .textSelection(.enabled)
        }
    }

    private func speed(_ value: Double?) -> String {
        guard let value else { return "—" }
        return String(format: "%.1f Mbps", value)
    }
}
