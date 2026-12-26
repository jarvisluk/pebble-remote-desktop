import Foundation
import PebbleDesktopKit
#if os(iOS) && canImport(PebbleTunnelC)
import PebbleTunnelC
#endif

/// Bridge to the embedded Go Mesh / relay tunnel kernel (`PebbleTunnel.xcframework`).
/// When a target URL uses a non-HTTP transport scheme (`pebble://mesh/...`, `mesh://...`,
/// `tailcat://...`, or `tailscale://...`), `MobileTunnelBridge` starts a local loopback
/// reverse proxy (`http://127.0.0.1:<port>`) so `URLSession` and `URLSessionWebSocketTask`
/// communicate seamlessly over the Mesh tunnel.
enum MobileTunnelBridge {
    struct TunnelEndpoint: Equatable, Sendable {
        let localURL: URL
        let token: String
        let matchedLink: String
    }

    enum TunnelError: LocalizedError, Equatable {
        case unavailable(String)
        case failed(String)
        case invalidCandidates

        var errorDescription: String? {
            switch self {
            case .unavailable(let detail):
                return detail
            case .failed(let message):
                return message
            case .invalidCandidates:
                return "No reachable Pebble Mesh address was found in this invite."
            }
        }
    }

    static var isAvailable: Bool {
        #if os(iOS) && canImport(PebbleTunnelC)
        return true
        #else
        return false
        #endif
    }

    /// Returns true if the URL requires the local Go tunnel loopback proxy instead of direct `URLSession`.
    static func isTunnelURL(_ raw: String) -> Bool {
        let lower = raw.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        return lower.hasPrefix("pebble://mesh/")
            || lower.hasPrefix("pebble://mesh?")
            || lower.hasPrefix("mesh://")
            || lower.hasPrefix("tailcat://")
            || lower.hasPrefix("tailscale://")
    }

    /// Builds ordered candidate tunnel/direct URLs from a parsed `pebble://join?...` invite.
    /// Order: direct `addrs` (converted to `pebble://mesh/...` when `peerId` is present),
    /// then `relay`, then `tailcat`.
    static func buildCandidateLinks(from invite: ParsedMeshInviteURI) -> [String] {
        var candidates: [String] = []
        var seen: Set<String> = []
        func appendUnique(_ value: String) {
            let trimmed = value.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !trimmed.isEmpty, seen.insert(trimmed.lowercased()).inserted else { return }
            candidates.append(trimmed)
        }

        let cleanPeerID = invite.peerId.trimmingCharacters(in: .whitespacesAndNewlines)
        let cleanRelay = invite.relay.trimmingCharacters(in: .whitespacesAndNewlines)
        let cleanTailcat = invite.tailcat.trimmingCharacters(in: .whitespacesAndNewlines)

        func encodeQuery(_ value: String) -> String {
            var allowed = CharacterSet.urlQueryAllowed
            allowed.remove(charactersIn: "&+=?#")
            return value.addingPercentEncoding(withAllowedCharacters: allowed) ?? value
        }

        for addr in invite.addrs {
            let cleanAddr = addr.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !cleanAddr.isEmpty else { continue }
            if cleanAddr.lowercased().hasPrefix("http://") || cleanAddr.lowercased().hasPrefix("https://") {
                appendUnique(cleanAddr)
            } else if !cleanPeerID.isEmpty {
                var queryParts: [String] = []
                if !cleanRelay.isEmpty {
                    queryParts.append("relay=\(encodeQuery(cleanRelay))")
                }
                if !cleanTailcat.isEmpty {
                    queryParts.append("tailcat=\(encodeQuery(cleanTailcat))")
                }
                let q = queryParts.isEmpty ? "" : "?\(queryParts.joined(separator: "&"))"
                appendUnique("pebble://mesh/\(cleanPeerID)@\(cleanAddr)\(q)")
            } else {
                appendUnique("http://\(cleanAddr)")
            }
        }

        if !cleanPeerID.isEmpty && !cleanRelay.isEmpty {
            var queryParts = ["relay=\(encodeQuery(cleanRelay))"]
            if !cleanTailcat.isEmpty {
                queryParts.append("tailcat=\(encodeQuery(cleanTailcat))")
            }
            appendUnique("pebble://mesh/\(cleanPeerID)?\(queryParts.joined(separator: "&"))")
        }

        if !cleanTailcat.isEmpty {
            if cleanTailcat.lowercased().hasPrefix("tailcat://") {
                appendUnique(cleanTailcat)
            } else if !cleanPeerID.isEmpty {
                appendUnique("pebble://mesh/\(cleanPeerID)?tailcat=\(encodeQuery(cleanTailcat))")
            } else {
                appendUnique("tailcat://connect/\(cleanTailcat)?port=7890")
            }
        }

        return candidates
    }

    /// Returns the preferred canonical non-ephemeral host URL to store in Keychain/UserDefaults.
    /// Prefers a WAN-capable `pebble://mesh/...` tunnel candidate when available (which already
    /// carries LAN direct addresses plus relay/tailcat fallbacks for cellular roaming) instead of
    /// locking the saved host onto a LAN-only `http://192.168.x.x` address.
    static func preferredHostURL(from invite: ParsedMeshInviteURI) -> String? {
        let candidates = buildCandidateLinks(from: invite)
        if let firstTunnel = candidates.first(where: { isTunnelURL($0) }) {
            return firstTunnel
        }
        if let firstDirect = invite.addrs.first(where: { !$0.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }) {
            let trimmed = firstDirect.trimmingCharacters(in: .whitespacesAndNewlines)
            if trimmed.lowercased().hasPrefix("http://") || trimmed.lowercased().hasPrefix("https://") {
                return trimmed
            }
            return "http://\(trimmed)"
        }
        return candidates.first
    }

    static func start(link: String, token: String = "") async throws -> TunnelEndpoint {
        #if os(iOS) && canImport(PebbleTunnelC)
        let json: String = await Task.detached(priority: .userInitiated) {
            let cLink = strdup(link)
            let cTok = strdup(token)
            defer {
                free(cLink)
                free(cTok)
            }
            guard let raw = PebbleTunnelStart(cLink, cTok) else { return "" }
            defer { PebbleTunnelFreeString(raw) }
            return String(cString: raw)
        }.value
        return try parseResponse(json, fallbackMatchedLink: link)
        #else
        throw TunnelError.unavailable("Embedded mobile tunnel is not linked in this build.")
        #endif
    }

    static func startRace(
        candidates: [(link: String, token: String)],
        defaultToken: String = "",
        directTimeoutMs: Int = 1500,
        staggerMs: Int = 180,
        directOnly: Bool = false,
        onCellular: Bool = false,
        probePath: String? = "/api/health"
    ) async throws -> TunnelEndpoint {
        guard !candidates.isEmpty else {
            throw TunnelError.invalidCandidates
        }
        #if os(iOS) && canImport(PebbleTunnelC)
        var payload: [String: Any] = [
            "candidates": candidates.map { ["link": $0.link, "token": $0.token] },
            "directTimeoutMs": directTimeoutMs,
            "staggerMs": staggerMs,
            "directOnly": directOnly,
            "onCellular": onCellular
        ]
        if let probePath, !probePath.isEmpty {
            payload["probePath"] = probePath
        }
        guard let data = try? JSONSerialization.data(withJSONObject: payload),
              let spec = String(data: data, encoding: .utf8) else {
            throw TunnelError.invalidCandidates
        }
        let json: String = await Task.detached(priority: .userInitiated) {
            let cSpec = strdup(spec)
            let cTok = strdup(defaultToken)
            defer {
                free(cSpec)
                free(cTok)
            }
            guard let raw = PebbleTunnelStart(cSpec, cTok) else { return "" }
            defer { PebbleTunnelFreeString(raw) }
            return String(cString: raw)
        }.value
        return try parseResponse(json, fallbackMatchedLink: candidates[0].link)
        #else
        throw TunnelError.unavailable("Embedded mobile tunnel is not linked in this build.")
        #endif
    }

    static func stop() async {
        #if os(iOS) && canImport(PebbleTunnelC)
        await Task.detached(priority: .utility) {
            PebbleTunnelStop()
        }.value
        #endif
    }

    private static func parseResponse(_ json: String, fallbackMatchedLink: String) throws -> TunnelEndpoint {
        guard let data = json.data(using: .utf8),
              let obj = (try? JSONSerialization.jsonObject(with: data)) as? [String: Any] else {
            throw TunnelError.failed("Invalid response from mobile tunnel kernel.")
        }
        if let err = obj["error"] as? String, !err.isEmpty {
            throw TunnelError.failed(err)
        }
        guard let urlStr = obj["url"] as? String,
              let url = URL(string: urlStr),
              !urlStr.isEmpty else {
            throw TunnelError.failed("Mobile tunnel did not return a local loopback URL.")
        }
        let token = (obj["token"] as? String) ?? ""
        let matched = (obj["matchedLink"] as? String) ?? fallbackMatchedLink
        return TunnelEndpoint(localURL: url, token: token, matchedLink: matched)
    }
}
