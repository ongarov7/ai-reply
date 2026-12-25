import Foundation
import MetricKit

/// Crash summaries for the operator's alert channel.
///
/// MetricKit can deliver diagnostics from earlier runs. Only the exception,
/// signal, versions and an optional app-relative code offset are sent to
/// `POST /api/v1/client-errors`, where the server turns it into a Telegram
/// alert. No call stack, no user text, no token: the request is anonymous.
final class CrashDiagnostics: NSObject, MXMetricManagerSubscriber {

    static let shared = CrashDiagnostics()

    private var started = false

    /// Called once at launch; MetricKit delivers on a background queue later.
    func start() {
        guard !started else { return }
        started = true
        MXMetricManager.shared.add(self)
    }

    func didReceive(_ payloads: [MXDiagnosticPayload]) {
        let reports = payloads.flatMap { $0.crashDiagnostics ?? [] }.map {
            CrashReport(exceptionType: $0.exceptionType?.intValue, signal: $0.signal?.intValue,
                        appVersion: $0.metaData.applicationBuildVersion, osVersion: $0.metaData.osVersion,
                        appOffset: CrashReport.firstAppOffset(in: $0.callStackTree.jsonRepresentation()))
        }
        guard !reports.isEmpty, let baseURL = AIConfiguration.shared.backendBaseURL else { return }
        let client = APIClient(baseURL: baseURL)
        Task.detached(priority: .utility) {
            for report in CrashReport.grouped(reports) {
                let _: APIClient.Empty? = try? await client.post("/api/v1/client-errors", body: report.body)
            }
        }
    }
}

/// One crash as the server's client-errors endpoint takes it.
struct CrashReport: Equatable, Sendable {
    let exceptionType: Int?
    let signal: Int?
    let appVersion: String
    let osVersion: String
    var appOffset: UInt32?
    var count = 1

    /// Keep only the first AIReply frame of the attributed thread. The
    /// archived build's dSYM can resolve this offset without a load address.
    static func firstAppOffset(in data: Data) -> UInt32? {
        typealias Object = [String: Any]
        guard let root = try? JSONSerialization.jsonObject(with: data) as? Object else { return nil }
        let tree = root["callStackTree"] as? Object ?? root
        guard let stacks = tree["callStacks"] as? [Object],
              let thread = stacks.first(where: { stack in
                  guard let flag = stack["threadAttributed"] as? NSNumber else { return false }
                  return CFGetTypeID(flag) == CFBooleanGetTypeID() && flag.boolValue
              }),
              let roots = thread["callStackRootFrames"] as? [Object] else { return nil }

        var frames = Array(roots.reversed())
        while let frame = frames.popLast() {
            if frame["binaryName"] as? String == "AIReply" {
                guard let offset = frame["offsetIntoBinaryTextSegment"] as? NSNumber,
                      CFGetTypeID(offset) != CFBooleanGetTypeID() else { return nil }
                return offset as? UInt32
            }
            if let children = frame["subFrames"] as? [Object] {
                frames.append(contentsOf: children.reversed())
            }
        }
        return nil
    }

    /// "EXC_BAD_ACCESS:SIGSEGV", "EXC_BREAKPOINT:SIGTRAP" (a Swift trap), "EXC_CRASH:SIGABRT".
    var code: String {
        let exception: String
        switch exceptionType {
        case 1: exception = "EXC_BAD_ACCESS"
        case 2: exception = "EXC_BAD_INSTRUCTION"
        case 3: exception = "EXC_ARITHMETIC"
        case 5: exception = "EXC_SOFTWARE"
        case 6: exception = "EXC_BREAKPOINT"
        case 10: exception = "EXC_CRASH"
        case 11: exception = "EXC_RESOURCE"
        case 12: exception = "EXC_GUARD"
        case let other?: exception = "EXC_\(other)"
        case nil: exception = "EXC_UNKNOWN"
        }
        let name: String
        switch signal {
        case 4: name = "SIGILL"
        case 5: name = "SIGTRAP"
        case 6: name = "SIGABRT"
        case 8: name = "SIGFPE"
        case 9: name = "SIGKILL"
        case 10: name = "SIGBUS"
        case 11: name = "SIGSEGV"
        case let other?: name = "SIG\(other)"
        case nil: return exception
        }
        return exception + ":" + name
    }

    var body: ClientErrorBody {
        ClientErrorBody(code: code, appVersion: Self.clean(appVersion), osVersion: Self.clean(osVersion),
                        count: min(max(count, 1), 10_000), detail: appOffset.map { "0x" + String($0, radix: 16) })
    }

    /// The same crash of the same build is one report with a count.
    static func grouped(_ reports: [CrashReport]) -> [CrashReport] {
        var out: [CrashReport] = []
        for report in reports {
            if let index = out.firstIndex(where: {
                $0.code == report.code && $0.appVersion == report.appVersion &&
                $0.osVersion == report.osVersion && $0.appOffset == report.appOffset
            }) {
                out[index].count += report.count
            } else {
                out.append(report)
            }
        }
        return out
    }

    /// Only the characters the server accepts in a version, at most 40.
    private static func clean(_ value: String) -> String {
        let allowed = CharacterSet.alphanumerics.union(CharacterSet(charactersIn: " ._()+-"))
        return String(String(value.unicodeScalars.filter { allowed.contains($0) && $0.isASCII }).prefix(40))
    }
}

struct ClientErrorBody: Encodable, Sendable, Equatable {
    var platform = "ios"
    var kind = "crash"
    let code: String
    let appVersion: String
    let osVersion: String
    let count: Int
    let detail: String?

    enum CodingKeys: String, CodingKey {
        case platform, kind, code, count, detail
        case appVersion = "app_version"
        case osVersion = "os_version"
    }
}
