package com.jarvislu.pebbleremotedesktop

import com.jarvislu.pebbleremotedesktop.data.AuthFailureCode
import com.jarvislu.pebbleremotedesktop.data.ControlPlaneCandidate
import com.jarvislu.pebbleremotedesktop.data.ControlPlaneCandidateSource
import com.jarvislu.pebbleremotedesktop.data.ControlPlaneFailover
import com.jarvislu.pebbleremotedesktop.data.ControlPlaneProbeOutcome
import com.jarvislu.pebbleremotedesktop.data.HostReachabilityState
import com.jarvislu.pebbleremotedesktop.data.PairingDirection
import com.jarvislu.pebbleremotedesktop.data.PairingNodeContext
import com.jarvislu.pebbleremotedesktop.data.PairingPreflight
import com.jarvislu.pebbleremotedesktop.data.PairingPreflightException
import com.jarvislu.pebbleremotedesktop.data.ParsedPairingUri
import com.jarvislu.pebbleremotedesktop.data.PullPreflightOptions
import com.jarvislu.pebbleremotedesktop.data.UnauthorizedScope
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class ControlPlaneFailoverTest {
    @Test
    fun tappingStandaloneRemotePeerDoesNotOverrideControlPlane() {
        assertFalse(
            ControlPlaneFailover.shouldOverrideControlPlane(
                currentControlPlaneUrl = "http://192.168.1.10:7890",
                tappedTargetUrl = "http://192.168.1.55:7890",
            ),
        )
        assertTrue(
            ControlPlaneFailover.shouldOverrideControlPlane(
                currentControlPlaneUrl = "",
                tappedTargetUrl = "http://192.168.1.55:7890",
            ),
        )
    }

    @Test
    fun singleHost401FailsOverToHealthySavedHostAndKeepsOtherPeersOnline() = runBlocking {
        val failed = "http://192.168.1.55:7890"
        val healthy = "http://192.168.1.10:7890"

        val outcome = ControlPlaneFailover.executeFailover(
            failedHostUrl = failed,
            failureCode = AuthFailureCode.MESH_PROFILE_SWITCHED,
            savedHosts = listOf(
                ControlPlaneCandidate(url = failed, source = ControlPlaneCandidateSource.SAVED_HOST, displayName = "LuzR9000P"),
                ControlPlaneCandidate(url = healthy, source = ControlPlaneCandidateSource.SAVED_HOST, displayName = "Mac Mini"),
            ),
            probe = { cand ->
                if (cand.normalizedUrl == healthy) ControlPlaneProbeOutcome.Healthy
                else ControlPlaneProbeOutcome.Unauthorized(AuthFailureCode.INVALID_TOKEN)
            },
        )

        assertTrue(outcome.scope is UnauthorizedScope.HostScopedUnauthorized)
        assertTrue(outcome.shouldPreserveOtherPeersOnline)
        assertFalse(outcome.shouldSetGlobalUnauthorized)
        assertNotNull(outcome.selectedCandidate)
        assertEquals(healthy, outcome.selectedCandidate?.normalizedUrl)
        assertEquals(
            HostReachabilityState.AUTH_EXPIRED,
            ControlPlaneFailover.resolveHostReachability(failed, outcome.newlyUnauthorizedHostUrls, peerOnline = true),
        )
        assertEquals(
            HostReachabilityState.ONLINE,
            ControlPlaneFailover.resolveHostReachability(healthy, outcome.newlyUnauthorizedHostUrls, peerOnline = true),
        )
    }

    @Test
    fun allCandidatesUnauthorizedTriggersGlobalUnauthorized() = runBlocking {
        val h1 = "http://192.168.1.55:7890"
        val h2 = "http://192.168.1.10:7890"

        val outcome = ControlPlaneFailover.executeFailover(
            failedHostUrl = h1,
            failureCode = AuthFailureCode.INVALID_TOKEN,
            savedHosts = listOf(
                ControlPlaneCandidate(url = h2, source = ControlPlaneCandidateSource.SAVED_HOST),
            ),
            probe = { ControlPlaneProbeOutcome.Unauthorized(AuthFailureCode.TOKEN_EXPIRED) },
        )

        assertTrue(outcome.shouldSetGlobalUnauthorized)
        assertNull(outcome.selectedCandidate)
        assertTrue(h1 in outcome.newlyUnauthorizedHostUrls)
        assertTrue(h2 in outcome.newlyUnauthorizedHostUrls)
    }

    @Test
    fun pairingPreflightBlocksStandaloneHostAndNonEmptyMeshWithoutConfirm() {
        val localMesh = PairingNodeContext(
            peerId = "peer_mac",
            meshId = "mesh_prod_001",
            meshSize = 3,
            peerCount = 2,
            pebbleLinked = true,
        )
        val standaloneWin = PairingNodeContext(
            peerId = "peer_win",
            meshId = "mesh_win_standalone",
            meshSize = 1,
            peerCount = 0,
            pebbleLinked = false,
        )
        val resStandalone = PairingPreflight.validatePullEnroll(localMesh, standaloneWin)
        assertTrue(resStandalone.isFailure)
        assertEquals(
            PairingPreflight.CODE_STANDALONE_PULL_UNSUPPORTED,
            (resStandalone.exceptionOrNull() as? PairingPreflightException)?.code,
        )
        assertEquals(PairingDirection.JoinTarget, PairingPreflight.resolveDirection(localMesh, standaloneWin))

        val healthyOther = PairingNodeContext(
            peerId = "peer_linux",
            meshId = "mesh_other_002",
            meshSize = 2,
            peerCount = 1,
            pebbleLinked = true,
        )
        val resNonEmpty = PairingPreflight.validatePullEnroll(localMesh, healthyOther)
        assertTrue(resNonEmpty.isFailure)
        val err = resNonEmpty.exceptionOrNull() as? PairingPreflightException
        assertEquals(PairingPreflight.CODE_NON_EMPTY_MESH_SWITCH_BLOCKED, err?.code)
        assertTrue(err?.requireConfirmation == true)

        val resConfirmed = PairingPreflight.validatePullEnroll(
            localMesh,
            healthyOther,
            PullPreflightOptions(allowReplaceNonEmptyMesh = true),
        )
        assertTrue(resConfirmed.isSuccess)
    }

    @Test
    fun parsedPairingUriExtractsPebbleLinkedAndPeerCount() {
        val uri = "pebble://pair?host=http%3A%2F%2F192.168.1.55%3A7890&token=tok123&peer=p_win&name=LuzR9000P&invite=inv1&mesh=mesh_win&size=2&pc=1&pl=0"
        val parsed = ParsedPairingUri.parse(uri).getOrThrow()
        assertEquals(false, parsed.pebbleLinked)
        assertEquals(1, parsed.peerCount)
        assertEquals("mesh_win", parsed.meshId)
    }
}
