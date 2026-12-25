package com.jarvislu.pebbleremotedesktop.ui.components

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class PebbleStageCastTest {
    @Test
    fun curatedShapeFamiliesMatchPebbleCoreSideCounts() {
        val allSeeds = mutableListOf<String>()
        for ((expectedSides, seeds) in PebbleStageCast.SHAPE_FAMILIES) {
            assertEquals("family $expectedSides should have 3 curated seeds", 3, seeds.size)
            for (seed in seeds) {
                assertEquals("seed $seed side count", expectedSides, pebbleParams(seed).n)
                allSeeds.add(seed)
            }
        }
        assertEquals("all curated seeds unique", allSeeds.size, allSeeds.toSet().size)
    }

    @Test
    fun officialColorsAreSevenDistinctHues() {
        val normalized = PebbleStageCast.OFFICIAL_COLORS.map { it.lowercase() }
        assertEquals(7, normalized.size)
        assertEquals(7, normalized.toSet().size)
    }

    @Test
    fun allSampleHostIdsProduceDistinctShapesAndColorsForPairsAndTrios() {
        val sampleCardLists = buildList {
            add(listOf("LuzR9000P"))
            add(listOf("LuzR9000P", "Junrongs-Mac-mini"))
            add(listOf("LuzR9000P", "predator", "Junrongs-Mac-mini"))
            add(listOf(""))
            add(listOf("   "))
            add(listOf("工作站-中文主机"))
            add(listOf("🖥️-studio"))
            repeat(500) { i -> add(listOf("host-$i")) }
            repeat(100) { i -> add(listOf("mesh-$i-a", "mesh-$i-b")) }
        }

        val pairSignatures = HashSet<String>()
        val trioSignatures = HashSet<String>()

        for (cards in sampleCardLists) {
            val pair = PebbleStageCast.reconcileAppearances(cardIds = cards, targetCount = 2)
            assertEquals(2, pair.size)
            val pairSides = pair.map { pebbleParams(it.seed).n }
            val pairSeeds = pair.map { it.seed }
            val pairColors = pair.map { it.colorHex.lowercase() }
            assertEquals("pair distinct polygon sides for $cards", 2, pairSides.toSet().size)
            assertEquals("pair distinct seeds for $cards", 2, pairSeeds.toSet().size)
            assertEquals("pair distinct colors for $cards", 2, pairColors.toSet().size)

            // Deterministic repeat
            assertEquals(pair, PebbleStageCast.reconcileAppearances(cardIds = cards, targetCount = 2))

            val trio = PebbleStageCast.reconcileAppearances(cardIds = cards, targetCount = 3)
            assertEquals(3, trio.size)
            val trioSides = trio.map { pebbleParams(it.seed).n }
            val trioSeeds = trio.map { it.seed }
            val trioColors = trio.map { it.colorHex.lowercase() }
            assertEquals("trio spans all 3 families {4,5,6} for $cards", setOf(4, 5, 6), trioSides.toSet())
            assertEquals("trio distinct seeds for $cards", 3, trioSeeds.toSet().size)
            assertEquals("trio distinct colors for $cards", 3, trioColors.toSet().size)

            pairSignatures.add("${pairSeeds.joinToString("+")}|${pairColors.joinToString("+")}")
            trioSignatures.add("${trioSeeds.joinToString("+")}|${trioColors.joinToString("+")}")
        }

        assertTrue("expected rich pair variety, got ${pairSignatures.size}", pairSignatures.size >= 20)
        assertTrue("expected rich trio variety, got ${trioSignatures.size}", trioSignatures.size >= 20)
    }

    @Test
    fun incrementalReconcilePreservesSurvivingActorsAndFillsRemainingFamily() {
        val initialPair = PebbleStageCast.reconcileAppearances(
            cardIds = listOf("LuzR9000P"),
            targetCount = 2,
        )
        val grownTrio = PebbleStageCast.reconcileAppearances(
            cardIds = listOf("LuzR9000P", "WorkPC"),
            existing = initialPair,
            targetCount = 3,
        )
        assertEquals(3, grownTrio.size)
        assertEquals(initialPair[0], grownTrio[0])
        assertEquals(initialPair[1], grownTrio[1])
        assertEquals(setOf(4, 5, 6), grownTrio.map { pebbleParams(it.seed).n }.toSet())
        assertEquals(3, grownTrio.map { it.colorHex.lowercase() }.toSet().size)
    }

    @Test
    fun defensiveRepairEliminatesCollidingExistingShapesAndColors() {
        val colliding = listOf(
            StageActorAppearance(seed = "pebble-v6", colorHex = "#5A8EC8"),
            StageActorAppearance(seed = "pebble-v1", colorHex = "#5a8ec8"),
        )
        val repaired = PebbleStageCast.reconcileAppearances(
            cardIds = listOf("LuzR9000P"),
            existing = colliding,
            targetCount = 2,
        )
        assertEquals("pebble-v6", repaired[0].seed)
        assertEquals(2, repaired.map { pebbleParams(it.seed).n }.toSet().size)
        assertEquals(2, repaired.map { it.colorHex.lowercase() }.toSet().size)
    }

    @Test
    fun extendedCastsKeepUniqueSeedsAndDistinctAdjacentPairs() {
        val cast7 = PebbleStageCast.reconcileAppearances(cardIds = listOf("cluster-a"), targetCount = 7)
        assertEquals(7, cast7.map { it.seed }.toSet().size)
        assertEquals(7, cast7.map { it.colorHex.lowercase() }.toSet().size)

        val cast9 = PebbleStageCast.reconcileAppearances(cardIds = listOf("cluster-b"), targetCount = 9)
        assertEquals(9, cast9.map { it.seed }.toSet().size)
        for (i in 0 until 8 step 2) {
            assertNotEquals(
                "adjacent pair ($i, ${i + 1}) must differ in polygon sides",
                pebbleParams(cast9[i].seed).n,
                pebbleParams(cast9[i + 1].seed).n,
            )
        }
    }
}
