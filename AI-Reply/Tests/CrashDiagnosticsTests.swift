import XCTest
@testable import AIReply

final class CrashDiagnosticsTests: XCTestCase {

    func testCodeNamesTheExceptionAndSignal() {
        XCTAssertEqual(CrashReport(exceptionType: 1, signal: 11, appVersion: "16", osVersion: "iPhone OS 18.1").code,
                       "EXC_BAD_ACCESS:SIGSEGV")
        XCTAssertEqual(CrashReport(exceptionType: 6, signal: 5, appVersion: "16", osVersion: "").code, "EXC_BREAKPOINT:SIGTRAP")
        XCTAssertEqual(CrashReport(exceptionType: nil, signal: nil, appVersion: "16", osVersion: "").code, "EXC_UNKNOWN")
        XCTAssertEqual(CrashReport(exceptionType: 99, signal: 31, appVersion: "16", osVersion: "").code, "EXC_99:SIG31")
    }

    func testTheSameCrashOfTheSameBuildIsOneReportWithACount() {
        let crash = CrashReport(exceptionType: 1, signal: 11, appVersion: "16", osVersion: "iPhone OS 18.1 (22B83)")
        let other = CrashReport(exceptionType: 10, signal: 6, appVersion: "16", osVersion: "iPhone OS 18.1 (22B83)")
        let grouped = CrashReport.grouped([crash, other, crash])
        XCTAssertEqual(grouped.count, 2)
        XCTAssertEqual(grouped.first?.count, 2)
    }

    func testOnlyFirstAppOffsetFromAttributedThreadIsReported() throws {
        let tree = """
        {"callStacks":[
            {"threadAttributed":false,"callStackRootFrames":[
                {"binaryName":"AIReply","offsetIntoBinaryTextSegment":100}
            ]},
            {"threadAttributed":true,"callStackRootFrames":[
                {"binaryName":"libswiftCore.dylib","offsetIntoBinaryTextSegment":200,"subFrames":[
                    {"binaryName":"AIReply","offsetIntoBinaryTextSegment":43981,
                     "address":4295011277,"binaryUUID":"private","subFrames":[
                        {"binaryName":"AIReply","offsetIntoBinaryTextSegment":300}
                    ]}
                ]}
            ]}
        ]}
        """
        for payload in [tree, "{\"callStackTree\":\(tree)}"] {
            let offset = try XCTUnwrap(CrashReport.firstAppOffset(in: Data(payload.utf8)))
            let report = CrashReport(exceptionType: 6, signal: 5, appVersion: "53", osVersion: "26.6.2",
                                     appOffset: offset)
            let json = try XCTUnwrap(JSONSerialization.jsonObject(with: JSONEncoder().encode(report.body)) as? [String: Any])
            XCTAssertEqual(json["detail"] as? String, "0xabcd")
            XCTAssertEqual(Set(json.keys), ["platform", "kind", "code", "app_version", "os_version", "count", "detail"])
        }
    }

    func testMissingOrInvalidFrameNeverFallsBackToAddressOrOtherThread() {
        XCTAssertNil(CrashReport.firstAppOffset(in: Data("invalid".utf8)))
        for (flag, binary, offset) in [("false", "AIReply", "4096"), ("true", "AIReplyVoiceWidgets", "4096"),
                                       ("true", "AIReply", "-1"), ("true", "AIReply", "4294967296"),
                                       ("true", "AIReply", "true"), ("true", "AIReply", "null"),
                                       ("true", "AIReply", "\"private\"")] {
            let tree = """
            {"callStacks":[{"threadAttributed":\(flag),"callStackRootFrames":[
                {"binaryName":"\(binary)","address":12345,"offsetIntoBinaryTextSegment":\(offset)}
            ]}]}
            """
            XCTAssertNil(CrashReport.firstAppOffset(in: Data(tree.utf8)))
        }
    }

    func testGroupingSeparatesOffsetsAndOSVersions() {
        func crash(_ offset: UInt32?, os: String = "26.6.2") -> CrashReport {
            CrashReport(exceptionType: 6, signal: 5, appVersion: "53", osVersion: os, appOffset: offset)
        }
        let reports = [crash(128), crash(256), crash(128, os: "27.2"), crash(nil), crash(128)]
        XCTAssertEqual(CrashReport.grouped(reports).map(\.count), [2, 1, 1, 1])
    }

    func testTheBodyMatchesTheServerContract() throws {
        let report = CrashReport(exceptionType: 1, signal: 11, appVersion: "16", osVersion: "iPhone OS 18.1 (22B83)\u{1F600}")
        let json = try XCTUnwrap(JSONSerialization.jsonObject(with: JSONEncoder().encode(report.body)) as? [String: Any])
        XCTAssertEqual(json["platform"] as? String, "ios")
        XCTAssertEqual(json["kind"] as? String, "crash")
        XCTAssertEqual(json["code"] as? String, "EXC_BAD_ACCESS:SIGSEGV")
        XCTAssertEqual(json["app_version"] as? String, "16")
        XCTAssertEqual(json["os_version"] as? String, "iPhone OS 18.1 (22B83)")
        XCTAssertEqual(json["count"] as? Int, 1)
        XCTAssertEqual(Set(json.keys), ["platform", "kind", "code", "app_version", "os_version", "count"])
    }
}
