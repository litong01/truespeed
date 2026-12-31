import Foundation

struct SpeedTestClient {
    private let baseURL: String
    private let downloadBytes = 16 * 1024 * 1024
    private let uploadBytes = 4 * 1024 * 1024

    init(baseURL: String) {
        self.baseURL = baseURL.trimmingCharacters(in: .whitespacesAndNewlines)
            .trimmingCharacters(in: CharacterSet(charactersIn: "/"))
    }

    func checkServer() async throws {
        var request = URLRequest(url: try endpoint("health"))
        request.timeoutInterval = 10
        let (_, response) = try await URLSession.shared.data(for: request)
        try requireStatus(response, expected: 204)
    }

    func downloadMbps() async throws -> Double {
        var request = URLRequest(
            url: try endpoint("download", queryItems: [URLQueryItem(name: "bytes", value: "\(downloadBytes)")])
        )
        request.timeoutInterval = 120
        request.cachePolicy = .reloadIgnoringLocalCacheData
        let start = DispatchTime.now().uptimeNanoseconds
        let (data, response) = try await URLSession.shared.data(for: request)
        let elapsed = DispatchTime.now().uptimeNanoseconds - start

        try requireStatus(response, expected: 200)
        guard data.count == downloadBytes else {
            throw SpeedTestError.incompleteDownload
        }
        return try measuredMbps(bytes: data.count, elapsedNanoseconds: elapsed)
    }

    func uploadMbps() async throws -> Double {
        var request = URLRequest(url: try endpoint("upload"))
        request.httpMethod = "POST"
        request.timeoutInterval = 120
        request.setValue("application/octet-stream", forHTTPHeaderField: "Content-Type")
        let payload = Data(repeating: 0x5A, count: uploadBytes)
        let (data, response) = try await URLSession.shared.upload(for: request, from: payload)

        try requireStatus(response, expected: 200)
        guard
            let result = try JSONSerialization.jsonObject(with: data) as? [String: Any],
            let bytes = (result["bytes"] as? NSNumber)?.intValue,
            let bitsPerSecond = (result["bitsPerSecond"] as? NSNumber)?.doubleValue,
            bytes == uploadBytes,
            bitsPerSecond.isFinite,
            bitsPerSecond > 0
        else {
            throw SpeedTestError.invalidUploadResult
        }
        return bitsPerSecond / 1_000_000
    }

    private func endpoint(_ path: String, queryItems: [URLQueryItem] = []) throws -> URL {
        guard
            var components = URLComponents(string: baseURL),
            let scheme = components.scheme?.lowercased(),
            ["http", "https"].contains(scheme),
            components.host != nil,
            components.query == nil,
            components.fragment == nil
        else {
            throw SpeedTestError.invalidServerURL
        }

        let basePath = components.path.trimmingCharacters(in: CharacterSet(charactersIn: "/"))
        components.path = "/" + [basePath, "v1", path]
            .filter { !$0.isEmpty }
            .joined(separator: "/")
        components.queryItems = queryItems.isEmpty ? nil : queryItems
        guard let url = components.url else {
            throw SpeedTestError.invalidServerURL
        }
        return url
    }

    private func requireStatus(_ response: URLResponse, expected: Int) throws {
        guard let response = response as? HTTPURLResponse else {
            throw SpeedTestError.invalidResponse
        }
        guard response.statusCode == expected else {
            let retryAfter = response.value(forHTTPHeaderField: "Retry-After")
            throw SpeedTestError.serverStatus(response.statusCode, retryAfter)
        }
    }

    private func measuredMbps(bytes: Int, elapsedNanoseconds: UInt64) throws -> Double {
        guard elapsedNanoseconds > 0 else {
            throw SpeedTestError.measurementTooShort
        }
        let seconds = Double(elapsedNanoseconds) / 1_000_000_000
        return Double(bytes) * 8 / seconds / 1_000_000
    }
}

private enum SpeedTestError: LocalizedError {
    case invalidServerURL
    case invalidResponse
    case incompleteDownload
    case invalidUploadResult
    case measurementTooShort
    case serverStatus(Int, String?)

    var errorDescription: String? {
        switch self {
        case .invalidServerURL:
            return "The configured server URL is not a valid HTTP(S) base URL."
        case .invalidResponse:
            return "The server returned a non-HTTP response."
        case .incompleteDownload:
            return "The server returned an incomplete download."
        case .invalidUploadResult:
            return "The server returned an invalid upload measurement."
        case .measurementTooShort:
            return "The transfer completed too quickly to measure."
        case let .serverStatus(status, retryAfter):
            if let retryAfter {
                return "The server returned HTTP \(status). Retry after \(retryAfter) seconds."
            }
            return "The server returned HTTP \(status)."
        }
    }
}
