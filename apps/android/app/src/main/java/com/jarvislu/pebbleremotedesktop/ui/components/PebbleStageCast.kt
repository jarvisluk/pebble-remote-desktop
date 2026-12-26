package com.jarvislu.pebbleremotedesktop.ui.components

/**
 * Resolved visual identity (exact [pebbleParams] shape seed + official color hex)
 * for an offline host stage actor.
 */
data class StageActorAppearance(
    val seed: String,
    val colorHex: String,
)

/**
 * Deterministic, collision-free shape & color allocator for offline host stage actors.
 *
 * Mirrors Apple's `PebbleStageCast` 1:1:
 * - Guarantees all actors visible together (2 for 1 offline card, 3 for 2+ offline cards)
 *   have pairwise distinct polygon side counts (`n ∈ {4, 5, 6}`), distinct curated `PebbleCore`
 *   silhouettes, and distinct official Pebble colors.
 * - Different offline host IDs / host lists deterministically receive varied shape-family orders,
 *   silhouette variants, and color pairings.
 * - Surviving actors kept across stage reconciles preserve their identity unless a collision exists,
 *   in which case duplicates are repaired in place.
 */
object PebbleStageCast {
    /** Official 7-color Pebble companion palette (all 7 hues visually distinct). */
    val OFFICIAL_COLORS: List<String> = listOf(
        "#d9774b",
        "#e0a23a",
        "#7fa14a",
        "#7aaa98",
        "#5A8EC8",
        "#9a7bc0",
        "#c4605e",
    )

    /**
     * Curated `PebbleCore` seeds grouped by polygon side count (`n ∈ {4, 5, 6}`):
     * - 4-sided squircles: wide (`pebble-v6`), plump (`pebble-v37`), rounded (`pebble-v30`)
     * - 5-sided soft pentagons: broad (`pebble-v11`), tall pear (`pebble-v21`), wide (`pebble-v36`)
     * - 6-sided smooth river-stones: oval (`pebble-v17`), dome (`pebble-v15`), wide flat (`pebble-v14`)
     */
    val SHAPE_FAMILIES: List<Pair<Int, List<String>>> = listOf(
        4 to listOf("pebble-v6", "pebble-v37", "pebble-v30"),
        5 to listOf("pebble-v11", "pebble-v21", "pebble-v36"),
        6 to listOf("pebble-v17", "pebble-v15", "pebble-v14"),
    )

    private val validSides: Set<Int> = SHAPE_FAMILIES.map { it.first }.toSet()
    private val normalizedOfficialColors: Set<String> = OFFICIAL_COLORS.map { it.lowercase() }.toSet()

    fun familySides(seed: String): Int = pebbleParams(seed).n

    fun canonicalCardKey(cardIds: List<String>): String {
        val normalized = cardIds
            .map { it.trim() }
            .filter { it.isNotEmpty() }
            .sorted()
        return if (normalized.isEmpty()) "default" else normalized.joinToString("|")
    }

    fun reconcileAppearances(
        cardIds: List<String>,
        existing: List<StageActorAppearance> = emptyList(),
        targetCount: Int,
    ): List<StageActorAppearance> {
        if (targetCount <= 0) return emptyList()
        val key = canonicalCardKey(cardIds)
        val familyOrder = permutedFamilies(key)
        val colorOrder = permutedColors(key)
        val familyCount = SHAPE_FAMILIES.size

        val usedSeeds = HashSet<String>()
        val usedFamiliesInCycle = HashSet<Int>()
        val usedColorsInCycle = HashSet<String>()
        val result = ArrayList<StageActorAppearance>(targetCount)

        fun normHex(hex: String): String = hex.trim().lowercase()

        fun pickNextSeed(slotIndex: Int): String {
            if (usedFamiliesInCycle.size >= familyCount) {
                usedFamiliesInCycle.clear()
            }
            val targetFamily = familyOrder.firstOrNull { it.first !in usedFamiliesInCycle }
                ?: familyOrder[slotIndex % familyCount]
            usedFamiliesInCycle.add(targetFamily.first)

            val rng = PebbleRandom(pebbleHash("$key#shape#${targetFamily.first}#$slotIndex"))
            val available = targetFamily.second.filterNot { it in usedSeeds }
            val pool = available.ifEmpty { targetFamily.second }
            val idx = (rng.next() * pool.size).toInt() % pool.size
            val chosen = pool[idx]
            usedSeeds.add(chosen)
            return chosen
        }

        fun pickNextColor(slotIndex: Int): String {
            if (usedColorsInCycle.size >= colorOrder.size) {
                usedColorsInCycle.clear()
            }
            val lastColor = result.lastOrNull()?.let { normHex(it.colorHex) }
            val candidate = colorOrder.firstOrNull { hex ->
                val norm = normHex(hex)
                norm !in usedColorsInCycle && norm != lastColor
            } ?: colorOrder.firstOrNull { normHex(it) !in usedColorsInCycle }
                ?: colorOrder[slotIndex % colorOrder.size]
            usedColorsInCycle.add(normHex(candidate))
            return candidate
        }

        val keptCount = minOf(existing.size, targetCount)
        for (i in 0 until keptCount) {
            val current = existing[i]
            if (usedFamiliesInCycle.size >= familyCount) {
                usedFamiliesInCycle.clear()
            }
            if (usedColorsInCycle.size >= colorOrder.size) {
                usedColorsInCycle.clear()
            }

            val trimmedSeed = current.seed.trim()
            val currentSides = if (trimmedSeed.isEmpty()) 0 else familySides(trimmedSeed)
            val canKeepSeed = trimmedSeed.isNotEmpty() &&
                trimmedSeed !in usedSeeds &&
                currentSides !in usedFamiliesInCycle &&
                currentSides in validSides

            val finalSeed = if (canKeepSeed) {
                usedSeeds.add(trimmedSeed)
                usedFamiliesInCycle.add(currentSides)
                trimmedSeed
            } else {
                pickNextSeed(i)
            }

            val normColor = normHex(current.colorHex)
            val lastColor = result.lastOrNull()?.let { normHex(it.colorHex) }
            val canKeepColor = normColor in normalizedOfficialColors &&
                normColor !in usedColorsInCycle &&
                normColor != lastColor

            val finalColor = if (canKeepColor) {
                usedColorsInCycle.add(normColor)
                current.colorHex
            } else {
                pickNextColor(i)
            }

            result.add(StageActorAppearance(seed = finalSeed, colorHex = finalColor))
        }

        while (result.size < targetCount) {
            val idx = result.size
            result.add(
                StageActorAppearance(
                    seed = pickNextSeed(idx),
                    colorHex = pickNextColor(idx),
                ),
            )
        }

        return result
    }

    private fun permutedFamilies(key: String): List<Pair<Int, List<String>>> {
        val families = SHAPE_FAMILIES.toMutableList()
        val rng = PebbleRandom(pebbleHash("$key#families"))
        for (i in families.lastIndex downTo 1) {
            val j = (rng.next() * (i + 1)).toInt() % (i + 1)
            val tmp = families[i]
            families[i] = families[j]
            families[j] = tmp
        }
        return families
    }

    private fun permutedColors(key: String): List<String> {
        val colors = OFFICIAL_COLORS.toMutableList()
        val rng = PebbleRandom(pebbleHash("$key#colors"))
        for (i in colors.lastIndex downTo 1) {
            val j = (rng.next() * (i + 1)).toInt() % (i + 1)
            val tmp = colors[i]
            colors[i] = colors[j]
            colors[j] = tmp
        }
        return colors
    }
}
