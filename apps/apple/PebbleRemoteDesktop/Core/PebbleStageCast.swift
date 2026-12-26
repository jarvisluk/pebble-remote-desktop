import Foundation
#if canImport(PebbleDesktopKit)
import PebbleDesktopKit
#endif

/// Resolved visual identity (exact PebbleCore shape seed + official color hex) for an offline stage actor.
struct PebbleStageActorAppearance: Equatable, Sendable {
    let seed: String
    let colorHex: String
}

/// Deterministic, collision-free shape & color allocator for offline host stage actors.
///
/// Guarantees that:
/// - All actors visible together on the stage (2 for a single offline card, 3 for 2+ offline cards)
///   have pairwise distinct polygon side counts (`n ∈ {4, 5, 6}`), distinct curated `PebbleCore`
///   silhouettes, and distinct official Pebble colors.
/// - Different offline host IDs / host lists deterministically receive varied shape-family orders,
///   silhouette variants, and color pairings so multiple cards feel lively and distinct.
/// - Surviving actors kept across stage reconciles preserve their identity unless a collision exists,
///   in which case duplicates are repaired in place.
enum PebbleStageCast {
    /// Official 7-color Pebble companion palette (all 7 hues visually distinct).
    static let officialColors: [String] = [
        "#d9774b",
        "#e0a23a",
        "#7fa14a",
        "#7aaa98",
        "#5A8EC8",
        "#9a7bc0",
        "#c4605e",
    ]

    /// Curated `PebbleCore` seeds grouped by polygon side count (`n ∈ {4, 5, 6}`).
    /// Each group contains 3 visually distinct silhouettes verified against `pebbleParams(seed).n`:
    /// - 4-sided squircles: wide (`pebble-v6`), plump (`pebble-v37`), rounded (`pebble-v30`)
    /// - 5-sided soft pentagons: broad (`pebble-v11`), tall pear (`pebble-v21`), wide (`pebble-v36`)
    /// - 6-sided smooth river-stones: oval (`pebble-v17`), dome (`pebble-v15`), wide flat (`pebble-v14`)
    static let shapeFamilies: [(sides: Int, seeds: [String])] = [
        (4, ["pebble-v6", "pebble-v37", "pebble-v30"]),
        (5, ["pebble-v11", "pebble-v21", "pebble-v36"]),
        (6, ["pebble-v17", "pebble-v15", "pebble-v14"]),
    ]

    static func familySides(forSeed seed: String) -> Int {
        pebbleParams(seed).n
    }

    static func canonicalCardKey(_ cardIDs: [String]) -> String {
        let normalized = cardIDs
            .map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }
            .filter { !$0.isEmpty }
            .sorted()
        return normalized.isEmpty ? "default" : normalized.joined(separator: "|")
    }

    /// Reconciles surviving appearances and spawns missing ones up to `targetCount` with
    /// guaranteed distinct polygon side counts (for up to 3 actors), distinct seeds (up to 9),
    /// and distinct official colors (up to 7).
    static func reconcileAppearances(
        cardIDs: [String],
        existing: [PebbleStageActorAppearance] = [],
        targetCount: Int
    ) -> [PebbleStageActorAppearance] {
        guard targetCount > 0 else { return [] }
        let key = canonicalCardKey(cardIDs)
        let familyOrder = permutedFamilies(forKey: key)
        let colorOrder = permutedColors(forKey: key)
        let familyCount = shapeFamilies.count

        var usedSeeds = Set<String>()
        var usedFamiliesInCycle = Set<Int>()
        var usedColorsInCycle = Set<String>()
        var result: [PebbleStageActorAppearance] = []
        result.reserveCapacity(targetCount)

        func normalizedHex(_ hex: String) -> String {
            hex.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        }

        func pickNextSeed(slotIndex: Int) -> String {
            if usedFamiliesInCycle.count >= familyCount {
                usedFamiliesInCycle.removeAll()
            }
            let targetFamily = familyOrder.first(where: { !usedFamiliesInCycle.contains($0.sides) })
                ?? familyOrder[slotIndex % familyCount]
            usedFamiliesInCycle.insert(targetFamily.sides)

            var rng = PebbleRandom(seed: pebbleHash("\(key)#shape#\(targetFamily.sides)#\(slotIndex)"))
            let available = targetFamily.seeds.filter { !usedSeeds.contains($0) }
            let pool = available.isEmpty ? targetFamily.seeds : available
            let idx = Int(rng.next() * Double(pool.count)) % pool.count
            let chosen = pool[idx]
            usedSeeds.insert(chosen)
            return chosen
        }

        func pickNextColor(slotIndex: Int) -> String {
            if usedColorsInCycle.count >= colorOrder.count {
                usedColorsInCycle.removeAll()
            }
            let lastColor = result.last.map { normalizedHex($0.colorHex) }
            let candidate = colorOrder.first { hex in
                let norm = normalizedHex(hex)
                return !usedColorsInCycle.contains(norm) && norm != lastColor
            } ?? colorOrder.first { !usedColorsInCycle.contains(normalizedHex($0)) }
              ?? colorOrder[slotIndex % colorOrder.count]
            usedColorsInCycle.insert(normalizedHex(candidate))
            return candidate
        }

        let keptCount = min(existing.count, targetCount)
        for i in 0..<keptCount {
            let current = existing[i]
            if usedFamiliesInCycle.count >= familyCount {
                usedFamiliesInCycle.removeAll()
            }
            if usedColorsInCycle.count >= colorOrder.count {
                usedColorsInCycle.removeAll()
            }

            let trimmedSeed = current.seed.trimmingCharacters(in: .whitespacesAndNewlines)
            let currentSides = trimmedSeed.isEmpty ? 0 : familySides(forSeed: trimmedSeed)
            let canKeepSeed = !trimmedSeed.isEmpty
                && !usedSeeds.contains(trimmedSeed)
                && !usedFamiliesInCycle.contains(currentSides)
                && shapeFamilies.contains(where: { $0.sides == currentSides })

            let finalSeed: String
            if canKeepSeed {
                finalSeed = trimmedSeed
                usedSeeds.insert(trimmedSeed)
                usedFamiliesInCycle.insert(currentSides)
            } else {
                finalSeed = pickNextSeed(slotIndex: i)
            }

            let normColor = normalizedHex(current.colorHex)
            let lastColor = result.last.map { normalizedHex($0.colorHex) }
            let isKnownColor = officialColors.contains { normalizedHex($0) == normColor }
            let canKeepColor = isKnownColor && !usedColorsInCycle.contains(normColor) && normColor != lastColor

            let finalColor: String
            if canKeepColor {
                finalColor = current.colorHex
                usedColorsInCycle.insert(normColor)
            } else {
                finalColor = pickNextColor(slotIndex: i)
            }

            result.append(PebbleStageActorAppearance(seed: finalSeed, colorHex: finalColor))
        }

        while result.count < targetCount {
            let idx = result.count
            let seed = pickNextSeed(slotIndex: idx)
            let color = pickNextColor(slotIndex: idx)
            result.append(PebbleStageActorAppearance(seed: seed, colorHex: color))
        }

        return result
    }

    private static func permutedFamilies(forKey key: String) -> [(sides: Int, seeds: [String])] {
        var families = shapeFamilies
        var rng = PebbleRandom(seed: pebbleHash("\(key)#families"))
        for i in stride(from: families.count - 1, through: 1, by: -1) {
            let j = Int(rng.next() * Double(i + 1)) % (i + 1)
            families.swapAt(i, j)
        }
        return families
    }

    private static func permutedColors(forKey key: String) -> [String] {
        var colors = officialColors
        var rng = PebbleRandom(seed: pebbleHash("\(key)#colors"))
        for i in stride(from: colors.count - 1, through: 1, by: -1) {
            let j = Int(rng.next() * Double(i + 1)) % (i + 1)
            colors.swapAt(i, j)
        }
        return colors
    }
}
