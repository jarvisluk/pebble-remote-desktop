# Changelog

All notable changes to Pebble Remote Desktop will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [v1.1.5] - 2026-12-17

### Features
- **motion**: unify Pebble Motion System, 3-node connect progress, and native Stage collapse (`ffcff03`)

### Bug Fixes
- **discovery**: evict stale LAN cache and clear peers on rescan (`0ca9260`)
- **web**: prevent host-card and vault-row badge flex overflow on narrow pseudo-locale viewports (`fc8fff9`)
- **ci**: gate embedded ui/dist asset check behind PEBBLE_REQUIRE_WEB_DIST in parallel CI (`c3548bc`)
- **ci**: eliminate Server TempDir cleanup race and cross-OS ICO/SYSO check drift (`35f39d6`)

## [v1.1.3] - 2026-12-17

### Features
- **telemetry**: sync diaglog/perf telemetry and add remote desktop speedtest debug (`aadb861`)
- **mascot**: lock primary & opening Pebble to canonical App Icon silhouette (`9004276`)
- **windows**: frameless Win11 chrome, Fluent caption controls, and full Cobalt Sky Stone icon sync (`eb4c716`)
- **ui**: add host pairing approval modal and surface 6-digit SAS on iOS/Android (`b51cf70`)
- **discovery,mesh**: add LAN mDNS advertiser, SWR mesh peer cache, /api/peers & /api/hosts aliases, and fix GET SSE broadcast loop (`ca55a48`)

### Bug Fixes
- **apple**: enforce Mesh SAS pairing onboarding and align macOS sidebar UI with Pebble (`cc0cfce`)
- **build**: remove duplicate test-web target and align Apple CI cache paths (`1fb782b`)
- **discovery**: filter local host from LAN discovery on Apple and Android (`f999e9c`)
- **web**: harden Windows/Web font-metric layout & add zero-dep layout audit (`eb6c4c2`)
- **icons,theme**: add macOS squircle + MenuBar + Android legacy/splash icons, unify Cobalt accent, and verify .syso in CI (`b63845f`)
- guard macOS permissions & platform leaks on Windows/Linux, default 60fps and audio on (`2e4cf73`)
- **android**: pass hostUrl to withBearerAuth and clear per-host tokens in SecureStorage (`b7b373a`)
- **windows**: detect WebView2 shell and send wails:runtime:ready for caption controls (`b4ec0b8`)
- **ci**: use JDK 21 for Android release and disable xcodebuild signing in make app (`431f3c3`)
- **icons**: upgrade Android adaptive icons to safe-zone PNGs and Cobalt Sky Stone (`6e392fe`)
- **clients**: clean LAN hostnames, fix iPhone Air QR button shift, hydrate Pebble Mesh, and speed up discovery (`47d4f8e`)

### Performance
- **build**: 5-track full build & compilation acceleration (L1/L2 APFS cache, parallel Vite/TS, parallel Xcode+CAS, Gradle cache, CI/Release) (`8b1f812`)
- **clients**: fix iOS close button stall and make all remote desktop buttons 0ms instant across Apple, Android, and Web (`833c3d4`)
- **apple**: add parallel/CAS build-macos-app.sh and optimize iOS archive/package builds (`5ee7359`)
- **ci,release**: parallelize desktop builds, add path gating, and maximize toolchain caching (`7b05d86`)
- **mdns**: eliminate LAN double-advertising, deduplicate Bonjour (2), and cache mDNS packets (`1023625`)
- **server**: accelerate pairing, long-poll approval, and lock-free peer auth (`908fc80`)

### Maintenance
- **android**: add shared Gradle build cache, fastRelease, and L1/L2 cached APK build script (`2286b7b`)
- **web**: enable incremental tsc, parallel build, and optimized Vite/esbuild config (`b789342`)
- **web**: rebuild embedded ui/dist after layout and icon updates (`08f4dec`)
- **sync**: refresh icons.manifest.json and version targets after main merge (`3d1bb49`)
- add L1/L2 content-addressed cache, APFS worktree bootstrap, and Makefile acceleration (`a1b4a12`)
- **audit**: upgrade static guards, icon sync SSOT, CI/release gates, and docs (`c2b1af5`)
- bump pebble-kit to 60111e7 (Windows mDNS discovery fix) (`60feaf1`)
- **release**: switch Apple release runners from macos-26 to xcode-27 (`858cfd7`)
- bump pebble-kit to 5286ef5 (dedup macOS Bonjour mDNS) (`a82e135`)
- bump pebble-kit to ecaaf39 for fast Bonjour mDNS discovery (`956b5a2`)
- enforce host confirmation, OS owner auth, and close P0/P1 gaps (`7212b4a`)

## [v1.1.0] - 2026-12-17

### Features
- **mascot**: give Pebble Remote Desktop cobalt sky-stone color and per-launch unique Pebble silhouettes (`d104627`)
- **mascot**: adopt shared pebble-kit Living Soft-Stone motion core on Apple and Android (`25183dc`)
- **mesh**: add secure Leave Network endpoint and cross-client UI (`8239c05`)
- **web**: rebuild Web UI with React 19, 4-layer Pebble CSS, and WebCodecs V2 (`b2d2a1c`)
- **apple**: align single-source iOS/iPadOS/macOS SwiftUI with Pebble HIG standards (`08cc650`)
- **standards**: adopt Route B architecture, i18n SSOT, Wails v3 shell, and static guards (`56827ac`)
- **ui**: refactor fullscreen remote desktop bars to native standards across iOS, Android, and Web (`7ee5969`)
- **server**: add mobile auth middleware, settings, bootstrap, diagnostics, SSE events, and remote proxy contracts (`cc0ee58`)
- **android**: native Material 3 refactor, keystore security, and on-demand streaming (`f7990c1`)
- **ios,android**: vault credential detail/reveal view and 3-tab bottom bar with Settings (`4bb5f87`)
- **mesh**: proxy V2 desktop streams/input via Pebble with hop loop guard (`37ebdac`)
- **desktop,vault,ui**: live Mesh previews, pebble-kit permissions, Vault 2-step delete, bigger random Pebbles, unified Web/Desktop UI & AGENTS.md (`cd21336`)
- **mesh,vault**: link local Pebble daemon for Mesh peer sync and Vault proxy (`68fe200`)
- **icons**: finalize Variant 3 icon with white screen in dark mode (`6042bbe`)
- **ui**: turn offline screen tiles into hopping Pebble stage and refine layered icon (`04bd826`)
- **icons**: generate Pebble + desktop screen AppIcon via CoreGraphics script (`1b2f0e6`)
- complete V2 convergence across Go server, Apple v3 UI, and Android MediaCodec/V2; remove legacy /ws/desktop JPEG loop (`7bf0860`)
- switch to pebble-kit V2 HEVC/H.264 hardware streaming and PebbleDesktopKit native rendering (`4674b2a`)
- add Pebble QR mesh pairing across Apple/Android/Go and Pebble-Bot vault/mesh interop (`9d28eb5`)
- add 100% native 3-platform Pebble Remote Desktop apps (iOS/iPadOS, macOS, Android) reusing Pebble design & mascot (`3dd5f84`)
- **ios**: add native SwiftUI Pebble Remote Desktop iOS client and LAN host binding (`49318d9`)
- initial standalone pebble-remote desktop app with zero-clipboard vault autofill (`6ff47b8`)

### Bug Fixes
- **apple**: use AppFont.mono(.caption) in RemoteDesktopView telemetry pill (`f794c39`)
- **android**: align local-only biometric session cache and Pebble onboarding hero UX (`d9d974a`)
- **ios**: polish nav bar, vault layout, Pebble pairing onboarding, and local Face ID (`02a00c2`)
- **server**: allow private LAN compatibility when no paired session tokens exist (`73c1fa3`)
- **apple**: keep raw mDNS LAN spam off Computers Home and deduplicate in Add sheet (`8d72150`)
- **apple**: fix iOS 26 Liquid Glass nav bar overlap & bottom dock spacing + add UI walkthrough AGENTS.md (`fb52eee`)

### Performance
- **mesh**: optimize POST /api/mesh/leave hot path by 380x-2280x (`1ed0e6a`)
- **proxy**: lock-free TTL caches, SWR singleflight frame cache, and pooled ReverseProxy (`1e2e5ba`)

### Refactoring
- **ui**: adopt shared PebbleStageChromeLayout from pebble-kit (`53e4fe4`)
- **ios**: 100% native iOS/iPadOS Settings, Diagnostics, Keychain/Biometric security, and full desktop parity (`53e109b`)
- **ios,android**: native SwiftUI & Material 3 Vault UI overhaul (`5a0d7ed`)
- **ui**: implement Plan A immersive remote desktop hierarchy across Apple, Android, and Web UI (`e7f84ac`)

### Maintenance
- **release**: sync Pebble version control and auto-release pipeline (`7442f9b`)
- **release**: configure Pebble-spec CI and multi-platform auto-release pipeline (`3f86505`)
- **ios**: prepare TestFlight release compliance, opaque icons, and archive script (`64f35c9`)
- rename repo and app bundle to Pebble Remote Desktop (`7390f50`)

## [v1.0.0] - 2026-12-17

### Features
- Initial release of Pebble Remote Desktop with V2 hardware streaming, Pebble Mesh QR pairing, and zero-clipboard credential vault autofill across macOS/Windows/Linux, iOS/iPadOS, and Android.
