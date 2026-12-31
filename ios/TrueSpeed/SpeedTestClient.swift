import Foundation

struct SpeedTestClient {
    private let baseURL: String
    private let dataSizeMiB: String

    init(baseURL: String, dataSizeMiB: String) {
        self.baseURL = baseURL.trimmingCharacters(in: .whitespacesAndNewlines)
            .trimmingCharacters(in: CharacterSet(charactersIn: "/"))
        self.dataSizeMiB = dataSizeMiB
    }

    func runSpeedTest() async throws -> (downloadMbps: Double, uploadMbps: Double) {
        guard let sizeMiB = Int(dataSizeMiB), (2...64).contains(sizeMiB) else {
            throw SpeedTestError.invalidDataSize
        }
        let uploadBytes = sizeMiB * 1024 * 1024
        let downloadBytes = uploadBytes / 2
        var request = URLRequest(url: try endpoint(
            "speed-test",
            queryItems: [URLQueryItem(name: "downloadBytes", value: "\(downloadBytes)")]
        ))
        request.httpMethod = "POST"
        request.timeoutInterval = 120
        request.setValue("application/octet-stream", forHTTPHeaderField: "Content-Type")
        request.setValue("no-store", forHTTPHeaderField: "Cache-Control")
        let payload = Data(repeating: 0x5A, count: uploadBytes)

        let delegate = SpeedTestTransferDelegate()
        let session = URLSession(
            configuration: .ephemeral,
            delegate: delegate,
            delegateQueue: nil
        )
        let transfer = try await delegate.perform(session: session, request: request, payload: payload)

        try requireStatus(transfer.response, expected: 200)
        guard
            let reportedUploadBytes = Int(transfer.response.value(forHTTPHeaderField: "X-Speed-Test-Upload-Bytes") ?? ""),
            reportedUploadBytes == uploadBytes,
            transfer.downloadBytesReceived == downloadBytes
        else {
            throw SpeedTestError.invalidSpeedTestResult
        }

        return (
            try measuredMbps(bytes: transfer.downloadBytesReceived, elapsedNanoseconds: transfer.downloadElapsedNanoseconds),
            try measuredMbps(bytes: reportedUploadBytes, elapsedNanoseconds: transfer.uploadElapsedNanoseconds)
        )
    }

    func userFriendlyErrorMessage(for error: Error) -> String {
        guard
            let speedTestError = error as? SpeedTestError,
            case let .serverStatus(status, retryAfter) = speedTestError,
            status == 429
        else {
            return "Internet error. Please try again later."
        }

        if let retryAfter, let seconds = Int(retryAfter), seconds > 0 {
            let unit = seconds == 1 ? "second" : "seconds"
            return "TrueSpeed service is busy. Please try again in \(seconds) \(unit)."
        }
        return "TrueSpeed service is busy. Please try again later."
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

    private func requireStatus(_ response: HTTPURLResponse, expected: Int) throws {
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

private struct SpeedTestTransfer {
    let response: HTTPURLResponse
    let downloadBytesReceived: Int
    let uploadElapsedNanoseconds: UInt64
    let downloadElapsedNanoseconds: UInt64
}

private final class SpeedTestTransferDelegate: NSObject, URLSessionDataDelegate {
    private var continuation: CheckedContinuation<SpeedTestTransfer, Error>?
    private var requestStartNanoseconds: UInt64 = 0
    private var responseStartNanoseconds: UInt64?
    private var firstUploadProgressNanoseconds: UInt64?
    private var lastUploadProgressNanoseconds: UInt64?
    private var response: HTTPURLResponse?
    private var downloadBytesReceived = 0

    func perform(
        session: URLSession,
        request: URLRequest,
        payload: Data
    ) async throws -> SpeedTestTransfer {
        try await withCheckedThrowingContinuation { continuation in
            self.continuation = continuation
            requestStartNanoseconds = DispatchTime.now().uptimeNanoseconds
            session.uploadTask(with: request, from: payload).resume()
        }
    }

    func urlSession(
        _ session: URLSession,
        dataTask: URLSessionDataTask,
        didReceive response: URLResponse,
        completionHandler: @escaping (URLSession.ResponseDisposition) -> Void
    ) {
        self.response = response as? HTTPURLResponse
        responseStartNanoseconds = DispatchTime.now().uptimeNanoseconds
        completionHandler(.allow)
    }

    func urlSession(
        _ session: URLSession,
        task: URLSessionTask,
        didSendBodyData bytesSent: Int64,
        totalBytesSent: Int64,
        totalBytesExpectedToSend: Int64
    ) {
        guard bytesSent > 0 else { return }
        let now = DispatchTime.now().uptimeNanoseconds
        if firstUploadProgressNanoseconds == nil {
            firstUploadProgressNanoseconds = now
        }
        lastUploadProgressNanoseconds = now
    }

    func urlSession(_ session: URLSession, dataTask: URLSessionDataTask, didReceive data: Data) {
        downloadBytesReceived += data.count
    }

    func urlSession(_ session: URLSession, task: URLSessionTask, didCompleteWithError error: Error?) {
        defer { session.finishTasksAndInvalidate() }
        guard let continuation else { return }
        self.continuation = nil

        if let error {
            continuation.resume(throwing: error)
            return
        }
        guard
            let response,
            let responseStartNanoseconds,
            responseStartNanoseconds > requestStartNanoseconds
        else {
            continuation.resume(throwing: SpeedTestError.invalidResponse)
            return
        }

        let completedNanoseconds = DispatchTime.now().uptimeNanoseconds
        guard completedNanoseconds > responseStartNanoseconds else {
            continuation.resume(throwing: SpeedTestError.measurementTooShort)
            return
        }
        let uploadElapsed: UInt64
        if let firstUploadProgressNanoseconds, let lastUploadProgressNanoseconds,
           lastUploadProgressNanoseconds > firstUploadProgressNanoseconds {
            uploadElapsed = lastUploadProgressNanoseconds - firstUploadProgressNanoseconds
        } else {
            uploadElapsed = responseStartNanoseconds - requestStartNanoseconds
        }
        continuation.resume(returning: SpeedTestTransfer(
            response: response,
            downloadBytesReceived: downloadBytesReceived,
            uploadElapsedNanoseconds: uploadElapsed,
            downloadElapsedNanoseconds: completedNanoseconds - responseStartNanoseconds
        ))
    }
}

private enum SpeedTestError: LocalizedError {
    case invalidServerURL
    case invalidResponse
    case invalidDataSize
    case invalidSpeedTestResult
    case measurementTooShort
    case serverStatus(Int, String?)

    var errorDescription: String? {
        switch self {
        case .invalidServerURL:
            return "The configured server URL is not a valid HTTP(S) base URL."
        case .invalidResponse:
            return "The server returned a non-HTTP response."
        case .invalidDataSize:
            return "DATA_SIZE must be an integer from 2 to 64 MiB."
        case .invalidSpeedTestResult:
            return "The server returned an invalid speed-test transfer."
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
