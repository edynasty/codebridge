import CodeBridgeIPC
import Foundation
import XCTest

final class HubWireTests: XCTestCase {
    func testHubMethodAndCapabilityConstantsMatchFrozenSchema() {
        XCTAssertEqual(HostIPCCapability.hub, "hub")
        XCTAssertEqual(HostIPCMethod.hubStatus, "hub.status")
        XCTAssertEqual(HostIPCMethod.hubConfigure, "hub.configure")
        XCTAssertEqual(HostIPCMethod.hubDisconnect, "hub.disconnect")
        XCTAssertEqual(HostIPCMethod.hubEmbeddedStatus, "hub.embedded_status")
        XCTAssertEqual(HostIPCMethod.hubEmbeddedConfigure, "hub.embedded_configure")
        XCTAssertEqual(HostIPCMethod.hubEmbeddedPeerEnroll, "hub.embedded_peer_enroll")
        XCTAssertEqual(HostIPCMethod.hubEmbeddedPeerRevoke, "hub.embedded_peer_revoke")
        XCTAssertEqual(HostIPCMethod.hubEmbeddedHostUpdate, "hub.embedded_host_update")
        XCTAssertEqual(HostIPCMethod.hubTokenRotate, "hub.token_rotate")
        XCTAssertEqual(HostIPCMethod.hubCloudflareStatus, "hub.cloudflare_status")
        XCTAssertEqual(HostIPCMethod.hubCloudflareConfigure, "hub.cloudflare_configure")
        XCTAssertEqual(HostIPCMethod.hubCloudflareProbe, "hub.cloudflare_probe")
        XCTAssertEqual(HostIPCMethod.hubOAuthClientCreate, "hub.oauth_client_create")
        XCTAssertEqual(HostIPCMethod.hubOAuthClientUpdate, "hub.oauth_client_update")
        XCTAssertEqual(HostIPCMethod.hubOAuthClientDelete, "hub.oauth_client_delete")
        XCTAssertEqual(HostIPCMethod.hubReconnect, "hub.reconnect")
        XCTAssertEqual(HostIPCMethod.hubExportPackage, "hub.export_package")
    }

    func testHubExportPackageWireRoundTrip() throws {
        let params = HubExportPackageParams(
            kind: "chatgpt_unified",
            outputPath: "/tmp/codebridge-unified.tar.gz",
            mcpURL: "https://cb.edynasty.asia/mcp",
            appID: "asdk_app_demo123",
            pluginName: "codebridge-unified",
            version: "1.0.23"
        )
        let encoded = try JSONEncoder().encode(params)
        let decodedParams = try JSONDecoder().decode(HubExportPackageParams.self, from: encoded)
        XCTAssertEqual(decodedParams, params)

        let resJSON = Data("""
        {
          "kind": "gemini_skills",
          "output_path": "/tmp/codebridge-gemini-skills.zip",
          "size_bytes": 12345,
          "sha256": "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
          "file_count": 9,
          "skills": ["codebridge-code", "codebridge-setup"],
          "version": "1.0.23",
          "mcp_url": "https://cb.edynasty.asia/mcp"
        }
        """.utf8)
        let decoded = try JSONDecoder().decode(HubExportPackageResult.self, from: resJSON)
        XCTAssertEqual(decoded.kind, "gemini_skills")
        XCTAssertEqual(decoded.output_path, "/tmp/codebridge-gemini-skills.zip")
        XCTAssertEqual(decoded.size_bytes, 12345)
        XCTAssertEqual(decoded.file_count, 9)
        XCTAssertEqual(decoded.skills, ["codebridge-code", "codebridge-setup"])
        XCTAssertEqual(decoded.mcp_url, "https://cb.edynasty.asia/mcp")
    }

    func testHubReconnectWireDecoding() throws {
        let params = HubReconnectParams(targets: ["cloudflare", "tunnel"], reason: "network_change")
        let encoded = try JSONEncoder().encode(params)
        let decodedParams = try JSONDecoder().decode(HubReconnectParams.self, from: encoded)
        XCTAssertEqual(decodedParams, params)

        let resJSON = Data("""
        {
          "reason": "network_change",
          "reconnected": ["cloudflare", "tunnel"],
          "skipped": ["hub_link"],
          "tunnel": {
            "configured": true,
            "supervised": true,
            "state": "restarting",
            "restarts": 0,
            "source": "override"
          },
          "cloudflare": {
            "enabled": true,
            "mode": "quick",
            "state": "starting",
            "restarts": 0,
            "binary_found": true,
            "has_token": false,
            "source": "override"
          },
          "hub_link": {
            "configured": false,
            "connected": false,
            "state": "not_configured",
            "restarts": 0,
            "allow_computer": false,
            "source": "none"
          }
        }
        """.utf8)
        let decoded = try JSONDecoder().decode(HubReconnectResult.self, from: resJSON)
        XCTAssertEqual(decoded.reason, "network_change")
        XCTAssertEqual(decoded.reconnected, ["cloudflare", "tunnel"])
        XCTAssertEqual(decoded.skipped, ["hub_link"])
        XCTAssertTrue(decoded.errors.isEmpty)
        XCTAssertEqual(decoded.tunnel?.state, "restarting")
        XCTAssertEqual(decoded.cloudflare?.state, "starting")
        XCTAssertEqual(decoded.hub_link?.state, "not_configured")
    }

    func testHubWireCodableRoundTrips() throws {
        let linkJSON = Data("""
        {
          "configured": true,
          "connected": true,
          "state": "connected",
          "hub_url": "https://hub.example.com",
          "hub_id": "hub_abc123",
          "hub_name": "Studio Hub",
          "principal_id": "hub:hub_abc123",
          "host_id": "mac-studio",
          "host_name": "Mac Studio",
          "allow_computer": false,
          "restarts": 1,
          "source": "override"
        }
        """.utf8)
        let link = try JSONDecoder().decode(HubLinkStatusResult.self, from: linkJSON)
        XCTAssertTrue(link.configured)
        XCTAssertTrue(link.connected)
        XCTAssertEqual(link.hub_id, "hub_abc123")
        XCTAssertEqual(link.principal_id, "hub:hub_abc123")

        let embJSON = Data("""
        {
          "enabled": true,
          "running": true,
          "listen_addr": "127.0.0.1:8090",
          "effective_addr": "127.0.0.1:8090",
          "auth_mode": "bearer",
          "accept_peers": true,
          "stateless": false,
          "allow_computer": false,
          "local_hub_id": "emb_xyz987",
          "principal_id": "hub:embedded:emb_xyz987",
          "host_id": "mac-local",
          "active_sessions": 2,
          "connected_clients": [
            {
              "session_id": "sess_a1b2c3d4e5f6",
              "client_name": "Muse",
              "client_version": "2.1.0",
              "transport": "streamable_http",
              "scope_channel": "local_mcp",
              "auth_kind": "bearer",
              "token_id": "tok_1",
              "token_label": "embedded-local",
              "connected_at": "2026-12-17T03:00:00Z",
              "last_active_at": "2026-12-17T03:01:00Z",
              "request_count": 7
            }
          ],
          "has_local_token": true,
          "local_token_id": "tok_1",
          "has_remote_token": true,
          "remote_token_count": 2,
          "active_token_count": 3,
          "oauth_enabled": true,
          "oauth_issuer": "https://quick-demo-123.trycloudflare.com",
          "oauth_username": "admin",
          "oauth_has_password": true,
          "oauth_clients": [
            {
              "client_id": "cb-client-gemini01",
              "name": "Gemini Web",
              "kind": "static",
              "redirect_uris": ["https://gemini.google.com/oauth/callback"],
              "has_secret": true,
              "created_at": "2026-12-17T03:00:00Z"
            }
          ],
          "source": "override"
        }
        """.utf8)
        let emb = try JSONDecoder().decode(EmbeddedHubStatusResult.self, from: embJSON)
        XCTAssertTrue(emb.running)
        XCTAssertTrue(emb.accept_peers)
        XCTAssertEqual(emb.local_hub_id, "emb_xyz987")
        XCTAssertEqual(emb.principal_id, "hub:embedded:emb_xyz987")
        XCTAssertEqual(emb.connected_clients.count, 1)
        XCTAssertEqual(emb.connected_clients[0].client_name, "Muse")
        XCTAssertEqual(emb.connected_clients[0].client_version, "2.1.0")
        XCTAssertEqual(emb.connected_clients[0].transport, "streamable_http")
        XCTAssertEqual(emb.connected_clients[0].token_label, "embedded-local")
        XCTAssertEqual(emb.connected_clients[0].request_count, 7)
        XCTAssertTrue(emb.oauth_enabled)
        XCTAssertTrue(emb.has_remote_token)
        XCTAssertEqual(emb.remote_token_count, 2)
        XCTAssertEqual(emb.oauth_issuer, "https://quick-demo-123.trycloudflare.com")
        XCTAssertEqual(emb.oauth_username, "admin")
        XCTAssertTrue(emb.oauth_has_password)
        XCTAssertEqual(emb.oauth_clients.count, 1)
        XCTAssertEqual(emb.oauth_clients[0].client_id, "cb-client-gemini01")
        XCTAssertEqual(emb.oauth_clients[0].kind, "static")
        XCTAssertTrue(emb.oauth_clients[0].has_secret)

        // Backwards compatibility when older daemon omits connected_clients and OAuth fields.
        let legacyEmbJSON = Data("""
        {
          "enabled": true,
          "running": true,
          "active_sessions": 0
        }
        """.utf8)
        let legacyEmb = try JSONDecoder().decode(EmbeddedHubStatusResult.self, from: legacyEmbJSON)
        XCTAssertTrue(legacyEmb.connected_clients.isEmpty)
        XCTAssertFalse(legacyEmb.has_remote_token)
        XCTAssertEqual(legacyEmb.remote_token_count, 0)
        XCTAssertFalse(legacyEmb.oauth_enabled)
        XCTAssertFalse(legacyEmb.oauth_has_password)
        XCTAssertTrue(legacyEmb.oauth_clients.isEmpty)
        XCTAssertTrue(legacyEmb.peers.isEmpty)

        // Embedded peer host list & enroll/revoke round-trips.
        let peerJSON = Data("""
        {
          "enrollment_code": "enr_abc123",
          "expires_at": "2026-12-26T02:00:00Z",
          "hub_id": "emb_xyz987",
          "hub_url": "https://mcp.example.com",
          "embedded_status": {
            "enabled": true,
            "running": true,
            "accept_peers": true,
            "local_host": {
              "host_id": "mac-studio",
              "name": "主力 Mac",
              "reported_name": "Mac-Studio.local",
              "note": "本地开发机",
              "os": "darwin",
              "arch": "arm64",
              "online": true,
              "is_local": true,
              "is_default": true,
              "tool_count": 24,
              "capabilities": {
                "files": true,
                "shell": true,
                "browser": true,
                "computer": true
              }
            },
            "peers": [
              {
                "host_id": "arm-free-1",
                "name": "OCI ARM 节点",
                "reported_name": "OCI ARM",
                "note": "后端与 Docker",
                "account_id": "default",
                "os": "linux",
                "arch": "arm64",
                "daemon_version": "0.4.4-ffb0a23",
                "online": true,
                "is_local": false,
                "is_default": false,
                "connected_at": "2026-12-26T06:41:22Z",
                "last_seen": "2026-12-26T06:41:25Z",
                "tool_count": 18,
                "capabilities": {
                  "files": true,
                  "shell": true,
                  "browser": false,
                  "computer": false
                }
              }
            ]
          }
        }
        """.utf8)
        let enrollRes = try JSONDecoder().decode(HubEmbeddedPeerEnrollResult.self, from: peerJSON)
        XCTAssertEqual(enrollRes.enrollment_code, "enr_abc123")
        XCTAssertEqual(enrollRes.hub_url, "https://mcp.example.com")
        XCTAssertEqual(enrollRes.embedded_status.local_host?.host_id, "mac-studio")
        XCTAssertEqual(enrollRes.embedded_status.local_host?.name, "主力 Mac")
        XCTAssertEqual(enrollRes.embedded_status.local_host?.reported_name, "Mac-Studio.local")
        XCTAssertEqual(enrollRes.embedded_status.local_host?.note, "本地开发机")
        XCTAssertEqual(enrollRes.embedded_status.local_host?.is_local, true)
        XCTAssertEqual(enrollRes.embedded_status.peers.count, 1)
        XCTAssertEqual(enrollRes.embedded_status.peers[0].host_id, "arm-free-1")
        XCTAssertEqual(enrollRes.embedded_status.peers[0].name, "OCI ARM 节点")
        XCTAssertEqual(enrollRes.embedded_status.peers[0].reported_name, "OCI ARM")
        XCTAssertEqual(enrollRes.embedded_status.peers[0].note, "后端与 Docker")
        XCTAssertTrue(enrollRes.embedded_status.peers[0].online)
        XCTAssertFalse(enrollRes.embedded_status.peers[0].is_local)
        XCTAssertFalse(enrollRes.embedded_status.peers[0].is_default)
        XCTAssertEqual(enrollRes.embedded_status.peers[0].tool_count, 18)
        XCTAssertEqual(
            enrollRes.embedded_status.peers[0].capabilities,
            EmbeddedHubPeerCapabilities(files: true, shell: true, browser: false, computer: false)
        )

        let hostUpdateJSON = Data("""
        {
          "host_id": "arm-free-1",
          "name": "Oracle ARM",
          "note": "CI Runner",
          "embedded_status": {
            "enabled": true,
            "running": true,
            "accept_peers": true
          }
        }
        """.utf8)
        let hostUpdateRes = try JSONDecoder().decode(HubEmbeddedHostUpdateResult.self, from: hostUpdateJSON)
        XCTAssertEqual(hostUpdateRes.host_id, "arm-free-1")
        XCTAssertEqual(hostUpdateRes.name, "Oracle ARM")
        XCTAssertEqual(hostUpdateRes.note, "CI Runner")

        // OAuth static client create & delete wire round-trips.
        let createParams = HubOAuthClientCreateParams(
            name: "Gemini Web",
            redirectURIs: ["https://gemini.google.com/oauth/callback"]
        )
        let encodedCreate = try JSONEncoder().encode(createParams)
        let decodedCreateParams = try JSONDecoder().decode(HubOAuthClientCreateParams.self, from: encodedCreate)
        XCTAssertEqual(decodedCreateParams, createParams)

        let createResJSON = Data("""
        {
          "client": {
            "client_id": "cb-client-gemini02",
            "name": "Gemini Web",
            "kind": "static",
            "redirect_uris": ["https://gemini.google.com/oauth/callback"],
            "has_secret": true
          },
          "client_secret": "cbs_one_time_secret",
          "embedded_status": {
            "enabled": true,
            "running": true,
            "oauth_enabled": true,
            "oauth_has_password": true
          }
        }
        """.utf8)
        let createRes = try JSONDecoder().decode(HubOAuthClientCreateResult.self, from: createResJSON)
        XCTAssertEqual(createRes.client.client_id, "cb-client-gemini02")
        XCTAssertEqual(createRes.client_secret, "cbs_one_time_secret")
        XCTAssertTrue(createRes.embedded_status.oauth_enabled)

        let deleteResJSON = Data("""
        {
          "deleted": true,
          "embedded_status": {
            "enabled": true,
            "running": true,
            "oauth_enabled": true,
            "oauth_clients": []
          }
        }
        """.utf8)
        let deleteRes = try JSONDecoder().decode(HubOAuthClientDeleteResult.self, from: deleteResJSON)
        XCTAssertTrue(deleteRes.deleted)
        XCTAssertTrue(deleteRes.embedded_status.oauth_clients.isEmpty)

        let principalsJSON = Data("""
        {
          "principals": [
            {
              "caller_class": "local_mcp",
              "principal_id": "uid:501:local_mcp",
              "label": "Local MCP clients",
              "kind": "local_mcp",
              "active": true
            },
            {
              "caller_class": "remote_ai",
              "principal_id": "hub:hub_abc123",
              "label": "Universal MCP Hub (hub_abc123)",
              "kind": "hub_split",
              "active": true
            }
          ]
        }
        """.utf8)
        let list = try JSONDecoder().decode(PrincipalsListResult.self, from: principalsJSON)
        XCTAssertEqual(list.principals.count, 2)
        XCTAssertEqual(list.principals[1].kind, "hub_split")

        // Backwards-compatible decoding when an older daemon omits connected/restarts/source
        // and uses state="disabled" + reconnect_count.
        let legacyLinkJSON = Data("""
        {
          "configured": false,
          "state": "disabled",
          "allow_computer": false,
          "reconnect_count": 3
        }
        """.utf8)
        let legacyLink = try JSONDecoder().decode(HubLinkStatusResult.self, from: legacyLinkJSON)
        XCTAssertFalse(legacyLink.configured)
        XCTAssertFalse(legacyLink.connected)
        XCTAssertEqual(legacyLink.state, "not_configured")
        XCTAssertEqual(legacyLink.restarts, 3)
        XCTAssertEqual(legacyLink.source, "none")

        // Connected state inferred when connected key is omitted.
        let inferredConnectedJSON = Data("""
        {
          "configured": true,
          "state": "connected",
          "hub_id": "hub_legacy",
          "reconnect_count": 2
        }
        """.utf8)
        let inferredLink = try JSONDecoder().decode(HubLinkStatusResult.self, from: inferredConnectedJSON)
        XCTAssertTrue(inferredLink.configured)
        XCTAssertTrue(inferredLink.connected)
        XCTAssertEqual(inferredLink.restarts, 2)
        XCTAssertEqual(inferredLink.source, "override")

        let cfJSON = Data("""
        {
          "enabled": true,
          "mode": "quick",
          "state": "running",
          "pid": 12345,
          "restarts": 0,
          "binary": "/opt/homebrew/bin/cloudflared",
          "binary_found": true,
          "target_url": "http://127.0.0.1:8090",
          "detected_url": "https://quick-demo-123.trycloudflare.com",
          "effective_url": "https://quick-demo-123.trycloudflare.com",
          "has_token": false,
          "ready_connections": 4,
          "protocol": "http2",
          "configured_protocol": "http2",
          "edge_ip_version": "4",
          "proxy_url": "http://127.0.0.1:7897",
          "edge_locations": ["NRT05", "NRT07"],
          "source": "override"
        }
        """.utf8)
        let cf = try JSONDecoder().decode(CloudflareTunnelStatusResult.self, from: cfJSON)
        XCTAssertTrue(cf.enabled)
        XCTAssertEqual(cf.mode, "quick")
        XCTAssertEqual(cf.state, "running")
        XCTAssertEqual(cf.effective_url, "https://quick-demo-123.trycloudflare.com")
        XCTAssertEqual(cf.ready_connections, 4)
        XCTAssertEqual(cf.transport_protocol, "http2")
        XCTAssertEqual(cf.configured_protocol, "http2")
        XCTAssertEqual(cf.edge_ip_version, "4")
        XCTAssertEqual(cf.proxy_url, "http://127.0.0.1:7897")
        XCTAssertEqual(cf.edge_locations, ["NRT05", "NRT07"])
        XCTAssertTrue(cf.binary_found)

        let cfgParams = CloudflareTunnelConfigureParams(
            enabled: true,
            mode: "named",
            publicURL: "https://cb.example.com",
            transportProtocol: "http2",
            edgeIPVersion: "4",
            proxyURL: "socks5://127.0.0.1:7897"
        )
        let encoded = try JSONEncoder().encode(cfgParams)
        let encodedObj = try JSONSerialization.jsonObject(with: encoded) as? [String: Any]
        XCTAssertEqual(encodedObj?["protocol"] as? String, "http2")
        XCTAssertEqual(encodedObj?["edge_ip_version"] as? String, "4")
        XCTAssertEqual(encodedObj?["proxy_url"] as? String, "socks5://127.0.0.1:7897")

        let minimalCF = try JSONDecoder().decode(CloudflareTunnelStatusResult.self, from: Data("{}".utf8))
        XCTAssertFalse(minimalCF.enabled)
        XCTAssertEqual(minimalCF.mode, "quick")
        XCTAssertEqual(minimalCF.state, "stopped")
        XCTAssertNil(minimalCF.ready_connections)
        XCTAssertNil(minimalCF.transport_protocol)
        XCTAssertNil(minimalCF.proxy_url)
        XCTAssertNil(minimalCF.edge_locations)
    }

    func testToolCallSummaryAndStatsDecodePrincipalID() throws {
        let pageJSON = Data("""
        {
          "runtime_view_version": 1,
          "server_time": "2026-12-17T03:00:00Z",
          "calls": [
            {
              "id": 10,
              "call_id": "call_10",
              "at": "2026-12-17T02:59:59Z",
              "caller_class": "remote_ai",
              "principal_id": "hub:hub_abc123",
              "client_name": "gemini-mcp",
              "tool_name": "health",
              "status": "ok",
              "duration_ms": 5
            }
          ],
          "stats": {
            "total_count": 1,
            "ok_count": 1,
            "distinct_tools": ["health"],
            "distinct_principals": ["hub:hub_abc123", "uid:501:local_mcp"]
          },
          "has_more": false,
          "next_cursor": 0,
          "latest_id": 10
        }
        """.utf8)
        let page = try JSONDecoder().decode(RuntimeToolCallsPage.self, from: pageJSON)
        try page.validate()
        XCTAssertEqual(page.calls.first?.principal_id, "hub:hub_abc123")
        XCTAssertEqual(page.stats.distinct_principals, ["hub:hub_abc123", "uid:501:local_mcp"])
    }

    func testConnectedMCPClientSessionCountOAuthClientIDAndDeleteWire() throws {
        let modernJSON = Data("""
        {
          "session_id": "sess_new",
          "session_count": 4,
          "client_name": "Muse",
          "client_version": "1.2.0",
          "transport": "streamable_http",
          "scope_channel": "remote_ai",
          "auth_kind": "oauth",
          "oauth_client_id": "cb-muse-123",
          "subject": "owner",
          "request_count": 19
        }
        """.utf8)
        let modern = try JSONDecoder().decode(ConnectedMCPClient.self, from: modernJSON)
        XCTAssertEqual(modern.session_count, 4)
        XCTAssertEqual(modern.oauth_client_id, "cb-muse-123")
        XCTAssertEqual(modern.request_count, 19)

        // Legacy payload without session_count or oauth_client_id defaults session_count to 1.
        let legacyJSON = Data("""
        {
          "session_id": "sess_legacy",
          "client_name": "Gemini Web",
          "transport": "streamable_http",
          "scope_channel": "remote_ai",
          "auth_kind": "oauth",
          "request_count": 3
        }
        """.utf8)
        let legacy = try JSONDecoder().decode(ConnectedMCPClient.self, from: legacyJSON)
        XCTAssertEqual(legacy.session_count, 1)
        XCTAssertNil(legacy.oauth_client_id)

        // Tool call stats distinct_clients + delete response round-trip.
        let statsJSON = Data("""
        {
          "total_count": 3,
          "distinct_tools": ["read"],
          "distinct_principals": ["hub:embedded:emb_1"],
          "distinct_clients": ["Muse 1.0", "Gemini Web"]
        }
        """.utf8)
        let stats = try JSONDecoder().decode(RuntimeToolCallStats.self, from: statsJSON)
        XCTAssertEqual(stats.distinct_clients, ["Muse 1.0", "Gemini Web"])

        let delJSON = Data("""
        {
          "runtime_view_version": 1,
          "server_time": "2026-12-18T12:00:00Z",
          "deleted_count": 5,
          "remaining_count": 12
        }
        """.utf8)
        let delResp = try JSONDecoder().decode(RuntimeToolCallsDeleteResponse.self, from: delJSON)
        XCTAssertEqual(delResp.deleted_count, 5)
        XCTAssertEqual(delResp.remaining_count, 12)

        let minimalDelResp = try JSONDecoder().decode(RuntimeToolCallsDeleteResponse.self, from: Data("{\"deleted_count\": 2}".utf8))
        XCTAssertEqual(minimalDelResp.deleted_count, 2)
        XCTAssertEqual(minimalDelResp.remaining_count, 0)

        // OAuthPublicClient authorized flag decoding (modern + legacy omission).
        let authClientJSON = Data("""
        {
          "client_id": "cb-muse-1",
          "name": "Muse",
          "kind": "dcr",
          "redirect_uris": ["https://agent.meta.ai/api/hatch/oauth/callback"],
          "has_secret": false,
          "authorized": true
        }
        """.utf8)
        let authClient = try JSONDecoder().decode(OAuthPublicClient.self, from: authClientJSON)
        XCTAssertTrue(authClient.authorized)

        let legacyClientJSON = Data("""
        {
          "client_id": "cb-gemini-1",
          "name": "Gemini Web",
          "kind": "static",
          "redirect_uris": ["https://oauth-redirect.googleusercontent.com/r/test"],
          "has_secret": true
        }
        """.utf8)
        let legacyClient = try JSONDecoder().decode(OAuthPublicClient.self, from: legacyClientJSON)
        XCTAssertFalse(legacyClient.authorized)
        XCTAssertNil(legacyClient.note)

        // OAuth client account note + update wire round-trip.
        let noteCreate = HubOAuthClientCreateParams(
            name: "Gemini Web",
            note: "Work Account",
            redirectURIs: ["https://oauth-redirect.googleusercontent.com/r/work"]
        )
        let decodedNoteCreate = try JSONDecoder().decode(HubOAuthClientCreateParams.self, from: try JSONEncoder().encode(noteCreate))
        XCTAssertEqual(decodedNoteCreate, noteCreate)

        let updateParams = HubOAuthClientUpdateParams(clientID: "cb-gemini-1", name: nil, note: "Personal")
        let decodedUpdateParams = try JSONDecoder().decode(HubOAuthClientUpdateParams.self, from: try JSONEncoder().encode(updateParams))
        XCTAssertEqual(decodedUpdateParams, updateParams)

        let updateResJSON = Data("""
        {
          "client": {
            "client_id": "cb-gemini-1",
            "name": "Gemini Web",
            "note": "Personal",
            "kind": "static",
            "redirect_uris": ["https://oauth-redirect.googleusercontent.com/r/test"],
            "has_secret": true,
            "authorized": true
          },
          "embedded_status": {
            "enabled": true,
            "running": true,
            "oauth_enabled": true
          }
        }
        """.utf8)
        let updateRes = try JSONDecoder().decode(HubOAuthClientUpdateResult.self, from: updateResJSON)
        XCTAssertEqual(updateRes.client.note, "Personal")
        XCTAssertTrue(updateRes.client.authorized)
        XCTAssertTrue(updateRes.embedded_status.oauth_enabled)

        // RuntimeRunsDeleteResponse decoding (full + minimal).
        let delRunsJSON = Data("""
        {
          "runtime_view_version": 1,
          "server_time": "2026-12-18T14:00:00Z",
          "deleted_count": 2,
          "skipped_active_count": 1,
          "remaining_count": 1
        }
        """.utf8)
        let delRuns = try JSONDecoder().decode(RuntimeRunsDeleteResponse.self, from: delRunsJSON)
        XCTAssertEqual(delRuns.deleted_count, 2)
        XCTAssertEqual(delRuns.skipped_active_count, 1)
        XCTAssertEqual(delRuns.remaining_count, 1)

        // CloudflareLatencyProbeParams + CloudflareLatencyProbeResult wire round-trips.
        let probeParams = CloudflareLatencyProbeParams(
            publicURL: "https://cb.example.com",
            proxyURL: "http://127.0.0.1:7897",
            samples: 3
        )
        let decodedProbeParams = try JSONDecoder().decode(
            CloudflareLatencyProbeParams.self,
            from: try JSONEncoder().encode(probeParams)
        )
        XCTAssertEqual(decodedProbeParams, probeParams)

        let probeResJSON = Data("""
        {
          "ok": true,
          "checked_at": "2026-12-18T14:05:00Z",
          "local_url": "http://127.0.0.1:8090",
          "local_ok": true,
          "local_status": 200,
          "local_ms": 2,
          "public_url": "https://cb.example.com",
          "public_ok": true,
          "public_status": 200,
          "public_cold_ms": 385,
          "public_warm_ms": 142,
          "public_min_ms": 138,
          "public_max_ms": 385,
          "public_samples_ms": [385, 146, 138],
          "cf_ray": "8f1234567890abcd-LAX",
          "cf_pop": "LAX",
          "tunnel_protocol": "quic",
          "edge_locations": ["LAX07", "LAX12"],
          "used_proxy": false
        }
        """.utf8)
        let probeRes = try JSONDecoder().decode(CloudflareLatencyProbeResult.self, from: probeResJSON)
        XCTAssertTrue(probeRes.ok)
        XCTAssertTrue(probeRes.local_ok)
        XCTAssertEqual(probeRes.local_ms, 2)
        XCTAssertTrue(probeRes.public_ok)
        XCTAssertEqual(probeRes.public_cold_ms, 385)
        XCTAssertEqual(probeRes.public_warm_ms, 142)
        XCTAssertEqual(probeRes.public_samples_ms, [385, 146, 138])
        XCTAssertEqual(probeRes.cf_pop, "LAX")
        XCTAssertEqual(probeRes.edge_locations, ["LAX07", "LAX12"])
        XCTAssertFalse(probeRes.used_proxy)

        let minimalProbeRes = try JSONDecoder().decode(CloudflareLatencyProbeResult.self, from: Data("{}".utf8))
        XCTAssertFalse(minimalProbeRes.ok)
        XCTAssertFalse(minimalProbeRes.local_ok)
        XCTAssertFalse(minimalProbeRes.public_ok)
        XCTAssertFalse(minimalProbeRes.used_proxy)
    }
}
