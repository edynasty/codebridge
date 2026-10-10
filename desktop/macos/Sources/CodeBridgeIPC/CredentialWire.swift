import Foundation

/// Local-UI vault wire shapes, frozen by schema/hostipc/v1/credential.json.
/// Username/password are request-only secrets; never log or persist these params.
public struct CredentialCreateParams: Codable, Equatable, Sendable {
    public var label: String
    public var origin: String
    public var username: String
    public var password: String
    public var project_id: String?

    public init(label: String, origin: String, username: String, password: String, projectID: String? = nil) {
        self.label = label
        self.origin = origin
        self.username = username
        self.password = password
        self.project_id = projectID
    }
}

public struct CredentialUpdateParams: Codable, Equatable, Sendable {
    public var credential_id: String
    public var expected_revision: Int64
    public var label: String
    public var origin: String
    public var username: String
    public var password: String

    public init(credentialID: String, expectedRevision: Int64, label: String, origin: String, username: String, password: String) {
        self.credential_id = credentialID
        self.expected_revision = expectedRevision
        self.label = label
        self.origin = origin
        self.username = username
        self.password = password
    }
}

public struct CredentialDeleteParams: Codable, Equatable, Sendable {
    public var credential_id: String
    public var expected_revision: Int64

    public init(credentialID: String, expectedRevision: Int64) {
        self.credential_id = credentialID
        self.expected_revision = expectedRevision
    }
}

public struct CredentialListParams: Codable, Equatable, Sendable {
    public var usable_only: Bool?

    public init(usableOnly: Bool? = nil) {
        self.usable_only = usableOnly
    }
}

public enum CredentialLifecycle: String, Codable, CaseIterable, Sendable {
    case staged, ready, updating, deleting, deleted, unavailable
}

/// Metadata only: deliberately has no username/password fields.
public struct CredentialMetadata: Codable, Equatable, Sendable {
    public var credential_id: String
    public var label: String
    public var origin: String
    public var revision: Int64
    public var lifecycle: CredentialLifecycle
    public var reason: String?
    public var created_ms: Int64
    public var updated_ms: Int64

    public init(credentialID: String, label: String, origin: String, revision: Int64, lifecycle: CredentialLifecycle, reason: String? = nil, createdMS: Int64, updatedMS: Int64) {
        self.credential_id = credentialID
        self.label = label
        self.origin = origin
        self.revision = revision
        self.lifecycle = lifecycle
        self.reason = reason
        self.created_ms = createdMS
        self.updated_ms = updatedMS
    }
}

public struct CredentialMetadataResult: Codable, Equatable, Sendable {
    public var credential: CredentialMetadata

    public init(credential: CredentialMetadata) {
        self.credential = credential
    }
}

public struct CredentialListResult: Codable, Equatable, Sendable {
    public var credentials: [CredentialMetadata]

    public init(credentials: [CredentialMetadata]) {
        self.credentials = credentials
    }
}
