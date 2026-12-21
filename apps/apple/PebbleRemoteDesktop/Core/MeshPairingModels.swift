import Foundation
import PebbleDesktopKit

// MARK: - Mesh Pairing Models (delegated to PebbleDesktopKit)

typealias MeshInvite = PebbleMeshInvite
typealias PendingHostJoinRequest = PebbleMeshJoinRequest
typealias MeshPeer = PebbleMeshPeer
typealias MeshJoinBootstrap = PebbleMeshJoinBootstrap
typealias PairingDirection = PebblePairingDirection
typealias ParsedPairingURI = PebbleParsedPairingURI
typealias ParsedMeshInviteURI = PebbleParsedMeshInviteURI
typealias MeshDateParser = PebbleMeshDateParser

/// Decides automatic pairing direction from both sides' Mesh identity and peer counts (matches pebble-kit ResolvePairingDirection).
func resolvePairingDirection(
    localMeshID: String,
    localMeshSize: Int,
    targetMeshID: String,
    targetMeshSize: Int
) -> PairingDirection {
    PebblePairingDirection.resolve(
        localMeshID: localMeshID,
        localMeshSize: localMeshSize,
        targetMeshID: targetMeshID,
        targetMeshSize: targetMeshSize
    )
}
