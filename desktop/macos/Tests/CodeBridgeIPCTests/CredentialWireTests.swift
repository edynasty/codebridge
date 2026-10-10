import Foundation
import XCTest
@testable import CodeBridgeIPC

final class CredentialWireTests: XCTestCase {
    private let credentialID = "sec_0123456789abcdef0123456789abcdef"

    private func roundTrip<T: Codable & Equatable>(_ value: T, keys: Set<String>, file: StaticString = #filePath, line: UInt = #line) throws -> JSONValue {
        let encoded = try JSONValue.from(value)
        XCTAssertEqual(Set(try XCTUnwrap(encoded.objectValue, file: file, line: line).keys), keys, file: file, line: line)
        XCTAssertEqual(try encoded.decoded(as: T.self), value, file: file, line: line)
        return encoded
    }

    private func metadata(lifecycle: CredentialLifecycle = .ready, reason: String? = nil) -> CredentialMetadata {
        CredentialMetadata(credentialID: credentialID, label: "Work", origin: "https://example.com:443", revision: 2, lifecycle: lifecycle, reason: reason, createdMS: 1_790_000_000_000, updatedMS: 1_790_000_000_001)
    }

    func testCreateParamsRoundTripSchemaKeys() throws {
        let params = CredentialCreateParams(label: "Work", origin: "https://example.com", username: "local-user", password: "local-password", projectID: "prj_1")
        let json = try roundTrip(params, keys: ["label", "origin", "username", "password", "project_id"])
        XCTAssertEqual(json["project_id"]?.stringValue, "prj_1")
        XCTAssertEqual(json["username"]?.stringValue, "local-user")
        XCTAssertEqual(json["password"]?.stringValue, "local-password")
        let noProject = CredentialCreateParams(label: "", origin: "https://example.com", username: "u", password: "p")
        _ = try roundTrip(noProject, keys: ["label", "origin", "username", "password"])
    }

    func testUpdateParamsRoundTripSchemaKeys() throws {
        let params = CredentialUpdateParams(credentialID: credentialID, expectedRevision: 2, label: "Updated", origin: "https://example.com", username: "u", password: "p")
        let json = try roundTrip(params, keys: ["credential_id", "expected_revision", "label", "origin", "username", "password"])
        XCTAssertEqual(json["credential_id"]?.stringValue, credentialID)
        XCTAssertEqual(json["expected_revision"]?.intValue, 2)
    }

    func testDeleteParamsRoundTripSchemaKeys() throws {
        let json = try roundTrip(CredentialDeleteParams(credentialID: credentialID, expectedRevision: 2), keys: ["credential_id", "expected_revision"])
        XCTAssertEqual(json["credential_id"]?.stringValue, credentialID)
        XCTAssertEqual(json["expected_revision"]?.intValue, 2)
    }

    func testListParamsRoundTripSchemaKeys() throws {
        _ = try roundTrip(CredentialListParams(), keys: [])
        for usableOnly in [true, false] {
            let json = try roundTrip(CredentialListParams(usableOnly: usableOnly), keys: ["usable_only"])
            XCTAssertEqual(json["usable_only"]?.boolValue, usableOnly)
        }
    }

    func testMetadataRoundTripSchemaKeysAndLifecycles() throws {
        let required: Set<String> = ["credential_id", "label", "origin", "revision", "lifecycle", "created_ms", "updated_ms"]
        for lifecycle in CredentialLifecycle.allCases {
            let json = try roundTrip(metadata(lifecycle: lifecycle), keys: required)
            XCTAssertEqual(json["lifecycle"]?.stringValue, lifecycle.rawValue)
            XCTAssertNil(json["username"])
            XCTAssertNil(json["password"])
        }
        let json = try roundTrip(metadata(lifecycle: .unavailable, reason: "keychain_locked"), keys: required.union(["reason"]))
        XCTAssertEqual(json["reason"]?.stringValue, "keychain_locked")
        XCTAssertEqual(Set(CredentialLifecycle.allCases.map(\.rawValue)), ["staged", "ready", "updating", "deleting", "deleted", "unavailable"])
    }

    func testMetadataResultRoundTripSchemaKeys() throws {
        let json = try roundTrip(CredentialMetadataResult(credential: metadata()), keys: ["credential"])
        XCTAssertEqual(json["credential"]?["credential_id"]?.stringValue, credentialID)
        XCTAssertNil(json["credential"]?["username"])
        XCTAssertNil(json["credential"]?["password"])
    }

    func testListResultRoundTripSchemaKeys() throws {
        let json = try roundTrip(CredentialListResult(credentials: [metadata()]), keys: ["credentials"])
        XCTAssertEqual(json["credentials"]?.arrayValue?.count, 1)
        _ = try roundTrip(CredentialListResult(credentials: []), keys: ["credentials"])
    }

    func testHelloRequestsCredentialsCapability() throws {
        let configurations = [HostIPCClient.Configuration().capabilities, HostIPCSession.Configuration().capabilities]
        for capabilities in configurations {
            let hello = HostHelloParams(protocol: .current, appVersion: "test", role: HostIPCRole.app, capabilities: capabilities, bundleIdentifier: "com.codebridge.app", pid: 1)
            let encoded = try JSONValue.from(hello)
            let decoded = try encoded.decoded(as: HostHelloParams.self)
            XCTAssertTrue(decoded.capabilities.contains("credentials"))
        }
        XCTAssertFalse(HostIPCClient.Configuration.phase0Diagnostics().capabilities.contains("credentials"))
    }

    func testCredentialMethodNamesMatchSchema() {
        XCTAssertEqual(HostIPCMethod.credentialCreate, "credential.create")
        XCTAssertEqual(HostIPCMethod.credentialUpdate, "credential.update")
        XCTAssertEqual(HostIPCMethod.credentialDelete, "credential.delete")
        XCTAssertEqual(HostIPCMethod.credentialList, "credential.list")
        XCTAssertEqual(HostIPCCapability.credentials, "credentials")
    }
}
