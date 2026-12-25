import Foundation

// Standalone unit tests for PebbleStageCast.swift + PebbleCore.swift shape/color distinctness contracts.
// Run with:
//   swiftc -parse-as-library \
//     ../pebble-kit/sdk/apple/PebbleDesktopKit/Sources/PebbleDesktopKit/PebbleCore.swift \
//     apps/apple/PebbleRemoteDesktop/Core/PebbleStageCast.swift \
//     apps/apple/Tests/PebbleStageCastTests.swift \
//     -o /tmp/pebble_stage_cast_tests && /tmp/pebble_stage_cast_tests

private func expectEqual<T: Equatable>(_ actual: T, _ expected: T, _ label: String) {
    guard actual == expected else {
        fputs("FAIL [\(label)]: got \(actual), want \(expected)\n", stderr)
        exit(1)
    }
}

private func expectTrue(_ condition: Bool, _ label: String) {
    guard condition else {
        fputs("FAIL [\(label)]: expected true\n", stderr)
        exit(1)
    }
}

@main
struct PebbleStageCastTests {
    static func main() {
        // 1. Every curated seed matches its declared polygon side count (4, 5, or 6).
        for family in PebbleStageCast.shapeFamilies {
            expectEqual(family.seeds.count, 3, "family \(family.sides) has 3 curated variants")
            for seed in family.seeds {
                let actualSides = pebbleParams(seed).n
                expectEqual(actualSides, family.sides, "seed \(seed) sides")
            }
        }
        let allCuratedSeeds = PebbleStageCast.shapeFamilies.flatMap(\.seeds)
        expectEqual(Set(allCuratedSeeds).count, allCuratedSeeds.count, "all curated seeds unique")

        // 2. Official 7-color palette has 7 distinct normalized colors (no duplicate blues).
        let normColors = PebbleStageCast.officialColors.map { $0.lowercased() }
        expectEqual(normColors.count, 7, "7 official colors")
        expectEqual(Set(normColors).count, 7, "all 7 official colors unique")

        // 3. Exhaustive check across 500+ host IDs (including LuzR9000P, empty, Unicode, UUIDs, multi-card).
        var sampleCardLists: [[String]] = [
            ["LuzR9000P"],
            ["LuzR9000P", "Junrongs-Mac-mini"],
            ["LuzR9000P", "predator", "Junrongs-Mac-mini"],
            [""],
            ["   "],
            ["工作站-中文主机"],
            ["🖥️-studio"],
        ]
        for i in 0..<500 {
            sampleCardLists.append(["host-\(i)"])
        }
        for i in 0..<100 {
            sampleCardLists.append(["mesh-\(i)-a", "mesh-\(i)-b"])
        }

        var observedPairSignatures = Set<String>()
        var observedTrioSignatures = Set<String>()

        for cards in sampleCardLists {
            // Single-card duet (2 actors)
            let pair = PebbleStageCast.reconcileAppearances(cardIDs: cards, existing: [], targetCount: 2)
            expectEqual(pair.count, 2, "pair count for \(cards)")
            let pairSides = pair.map { pebbleParams($0.seed).n }
            let pairSeeds = pair.map(\.seed)
            let pairColors = pair.map { $0.colorHex.lowercased() }
            expectEqual(Set(pairSides).count, 2, "pair distinct polygon sides for \(cards): \(pairSides)")
            expectEqual(Set(pairSeeds).count, 2, "pair distinct seeds for \(cards): \(pairSeeds)")
            expectEqual(Set(pairColors).count, 2, "pair distinct colors for \(cards): \(pairColors)")

            // Deterministic on repeat calls
            let pairRepeat = PebbleStageCast.reconcileAppearances(cardIDs: cards, existing: [], targetCount: 2)
            expectEqual(pairRepeat, pair, "deterministic pair for \(cards)")

            // Multi-card trio (3 actors)
            let trio = PebbleStageCast.reconcileAppearances(cardIDs: cards, existing: [], targetCount: 3)
            expectEqual(trio.count, 3, "trio count for \(cards)")
            let trioSides = trio.map { pebbleParams($0.seed).n }
            let trioSeeds = trio.map(\.seed)
            let trioColors = trio.map { $0.colorHex.lowercased() }
            expectEqual(Set(trioSides), Set([4, 5, 6]), "trio covers all 3 families {4,5,6} for \(cards)")
            expectEqual(Set(trioSeeds).count, 3, "trio distinct seeds for \(cards)")
            expectEqual(Set(trioColors).count, 3, "trio distinct colors for \(cards)")

            observedPairSignatures.insert("\(pairSeeds.joined(separator: "+"))|\(pairColors.joined(separator: "+"))")
            observedTrioSignatures.insert("\(trioSeeds.joined(separator: "+"))|\(trioColors.joined(separator: "+"))")
        }

        // 4. Variety across different host IDs (not stuck on one static pair/trio).
        expectTrue(observedPairSignatures.count >= 20, "rich pair variety (\(observedPairSignatures.count))")
        expectTrue(observedTrioSignatures.count >= 20, "rich trio variety (\(observedTrioSignatures.count))")

        // 5. Incremental reconcile: 1 card (2 bots) -> 2 cards (3 bots) keeps surviving pair and fills remaining family.
        let initialPair = PebbleStageCast.reconcileAppearances(cardIDs: ["LuzR9000P"], existing: [], targetCount: 2)
        let grownTrio = PebbleStageCast.reconcileAppearances(
            cardIDs: ["LuzR9000P", "WorkPC"],
            existing: initialPair,
            targetCount: 3
        )
        expectEqual(grownTrio.count, 3, "grown trio count")
        expectEqual(grownTrio[0], initialPair[0], "surviving actor 0 preserved")
        expectEqual(grownTrio[1], initialPair[1], "surviving actor 1 preserved")
        expectEqual(Set(grownTrio.map { pebbleParams($0.seed).n }), Set([4, 5, 6]), "grown trio spans {4,5,6}")
        expectEqual(Set(grownTrio.map { $0.colorHex.lowercased() }).count, 3, "grown trio distinct colors")

        // 6. Defensive collision repair: colliding existing actors (both n=4 + same color) are repaired.
        let colliding = [
            PebbleStageActorAppearance(seed: "pebble-v6", colorHex: "#5A8EC8"),
            PebbleStageActorAppearance(seed: "pebble-v1", colorHex: "#5a8ec8"),
        ]
        let repaired = PebbleStageCast.reconcileAppearances(
            cardIDs: ["LuzR9000P"],
            existing: colliding,
            targetCount: 2
        )
        expectEqual(repaired[0].seed, "pebble-v6", "first valid actor kept")
        expectEqual(Set(repaired.map { pebbleParams($0.seed).n }).count, 2, "colliding sides repaired")
        expectEqual(Set(repaired.map { $0.colorHex.lowercased() }).count, 2, "colliding colors repaired")

        // 7. Extended casts (up to 9 bots) keep all seeds unique and all 7 colors distinct for count <= 7.
        let cast7 = PebbleStageCast.reconcileAppearances(cardIDs: ["cluster-a"], existing: [], targetCount: 7)
        expectEqual(Set(cast7.map(\.seed)).count, 7, "7-actor cast has 7 unique seeds")
        expectEqual(Set(cast7.map { $0.colorHex.lowercased() }).count, 7, "7-actor cast has 7 unique colors")

        let cast9 = PebbleStageCast.reconcileAppearances(cardIDs: ["cluster-b"], existing: [], targetCount: 9)
        expectEqual(Set(cast9.map(\.seed)).count, 9, "9-actor cast has 9 unique seeds")
        for i in stride(from: 0, to: 8, by: 2) {
            expectTrue(
                pebbleParams(cast9[i].seed).n != pebbleParams(cast9[i + 1].seed).n,
                "adjacent pair (\(i),\(i + 1)) has distinct polygon sides"
            )
        }

        print("PASS: PebbleStageCastTests (all assertions passed across \(sampleCardLists.count) host sets)")
    }
}
