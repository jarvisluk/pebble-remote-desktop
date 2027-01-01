# Changelog

All notable changes to Pebble Remote Desktop will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [v1.2.63] - 2027-01-01

### Features
- **server**: add sync/cache/mDNS telemetry and live E2E smoke script (`0f0859b`)
- **desktop**: integrate discrete line scroll and trackpad phase mapping across Go, Web, Apple, and Android (`f4294f3`)
- **desktop**: auto-reconnect Web/Apple/Android when offline host recovers (`92cf5dd`)
- **desktop**: recover macOS privacy curtain brightness after abnormal exit (`ddd2100`)

### Bug Fixes
- **android**: revert generated PebbleStageChromeLayout mirror edit to satisfy sync guard (`afa40e1`)
- **ci**: pin pebble-kit checkout to go.mod SHA and drop redundant web build (`f6bd11d`)
- **mesh**: preserve cached peers or return 503 when pebble host-daemon is unreachable (`180188c`)
- **apple**: guard decoder callbacks by generation and stream epoch (`6a22f48`)
- **deps**: sync pebble-kit to 0cfdcd9 (lock-screen fail-fast, LAN routing, ABR) (`ffed83f`)
- **desktop**: pause background streams/thumbnails and sync pebble-kit 3aead7b (`bc96ac9`)
- **desktop**: bump pebble-kit to 511472d to stop passive display wake loops (`42c8cf5`)
- **server**: clear cached lanAdvMeshID when mDNS advertiser restart fails (`d92050c`)
- **bridge**: avoid double drain/close of 401 WS proxy response body (`b37cc24`)
- **deps**: bump pebble-kit to 0614a3b (AVX2 cross-lane permute fix) (`4a5689e`)
- **deps**: bump pebble-kit to c40c1d5 (`d5aad63`)
- **daemon**: add exclusive dataDir lock, reload vault on profile switch, and harden update CLI/state (`9bf326c`)
- **site**: publish .well-known files and auto-sync static versions to latest public release (`7927cfa`)
- **server**: stop and flush mesh peer persist timer on Server.Close (`49a64bc`)

### Performance
- **android**: isolate high-frequency Compose state and enable R8 + profileinstaller (`3ba801b`)
- **web**: split xterm chunk, lazy modal, parallel E2E, and precomputed health headers (`3bff829`)
- **apple**: make shared JSON codecs thread-safe and cut redundant main-thread hops (`21f2a6b`)
- **server**: precompute frame Content-Length and reuse daemon input URL (`8e58109`)
- **apple**: cancel keepalive ping timeout immediately and reuse shared JSONDecoder (`3532724`)
- **internal**: single-pass frame cache eviction, fast concurrent settings sync, direct-read input proxy (`bf1d937`)
- **server**: eliminate envelopeDigestHex reflection allocs and add SSE nil fast path (`6b927d6`)
- **bridge**: move small video copy/release outside mutex and optimize frame/vault decode (`cb9ae23`)
- **server**: eliminate lastFrame wrapper alloc, reuse input JSON header, and fix truncated proxy read (`844a3d3`)
- **server**: consolidate frame target checks and batch ws proxy counters (`baa41b9`)
- **server**: make active video stream target lookups lock-free via atomic snapshot (`17d1438`)
- **server**: snapshot active video targets only on frame cache eviction (`062f799`)
- **deps**: bump pebble-kit to 67b85cd (C++20 SIMD color conversion & RAII audio DSP) (`3826b5b`)
- **server**: pool JSON desktop frame buffers and drain peer offer bodies (`9a10178`)

### Documentation
- add first-principles testing rules and AGENTS routing (`a382d45`)
- **seo**: align source-available wording and Pebble disambiguation (`5086619`)

### Maintenance
- **deps**: bump pebble-kit to 0.14.7 (2b7e4dc) (`702c7c9`)
- land P0/P1/P2 first-principles tests across Apple, Android, and Go (`4560aef`)
- **server**: use ticker instead of time.Sleep in settings sync poll (`c363358`)
- **desktop**: extract offline reconnect state machine with diagnostics and unit tests (Web/Android) (`e64d93b`)
- **apple**: add guard unit tests, diagnostics, thread-safe decoder lock, and wire CI (`72dbc98`)
- **chaos**: add host-daemon disconnect and recovery test for mesh peers (`9353099`)
- **deps**: bump pebble-kit to e8f5706c74d9 (0.14.5) (`2812173`)
- **deps**: bump pebble-kit to cd2f36d33f3c (0.14.3) (`1b8f782`)
- **deps**: bump pebble-kit to 59493f6b485e (0.14.2) (`e6a0b43`)
- **e2e**: align mouse_wheel deltaMode assertions with dy wire field (`8611436`)
- **web**: align mouse_wheel encoder expectations with dx/dy wire fields (`8d3b896`)
- **sync**: sync generated pebble-kit mirrors (b108bc4) (`b4888a7`)
- **deps**: bump pebble-kit to b108bc442feb (0.14.1) (`c80775e`)
- **deps**: bump pebble-kit to 2363461 (`252f53e`)
- **deps**: bump pebble-kit to 646d7ce (`4950158`)
- **deps**: bump pebble-kit to 50def04 (`d025566`)
- **deps**: bump pebble-kit to 8c835b9 (relayserver/pathmgr/mediaqueue perf) (`c414c2a`)
- **deps**: bump pebble-kit to 3dfbb18 (mesh/desktop perf + AVX2 fix) (`ea5be17`)
- **deps**: bump pebble-kit to 2b9ddc2 (`df3e263`)
- **deps**: sync pebble-kit@49f0794389f0 and enable Vault RequireRuntimeLock (`6ada488`)

## [v1.2.46] - 2026-12-29

### Features
- **desktop**: add Web audio playback, Android 1Hz qos_feedback, and Web/Android cursor_shape sync (`be074f0`)
- **stage**: polish offline waiting animation and sync pebble-v37 across Apple, Android & Web (`283b02d`)

### Bug Fixes
- **android**: guard still-JPEG executor epoch with bitmap recycle and trim SSE query alloc (`67cdced`)
- **apple**: sync pebble-kit 460b869 and disable hit-testing on decorative stroke overlays (`6353d4c`)
- **desktop**: bind remote desktop and terminal keyboard bars strictly to actual soft keyboard (`c27e73d`)
- **server**: recheck bootstrap cache inside singleflight to avoid duplicate cold builds (`edf46ef`)
- **apple**: avoid hardcoding Local/LAN connect route on tunnel or WAN and sync pebble-kit e288753 (`b0be9b2`)
- **apple**: avoid stealing first responder on canvas tap while soft keyboard is open (`0e7be94`)
- **apple**: tighten benign video WS text frame fast-skip guard (`89dfd22`)
- **compat**: preserve lastMeshID, refresh mDNS on linked mesh_id convergence, and scan lowercase pebble XDG dir (`356994c`)
- **mobile**: prefer mesh tunnel URLs, upgrade LAN hosts, and failover on cellular timeout (`910f64e`)

### Performance
- **server**: reuse HTTP clients, drain keep-alive bodies, and track settings sync goroutine (`7f5e22a`)
- **server**: zero-reflection SSE events, RWMutex owner auth cache, and WS proxy fast paths (`d6133d5`)
- **server**: pool bounded body reads, replace query params in-place, and trim bridge/header allocs (`73ab866`)
- **bridge**: eliminate io.LimitReader and scratch allocs, pool bounded body reads, drain non-2xx keep-alive bodies (`342bb6b`)
- **bridge**: bypass url.Parse in ping/vault reads, drop LimitReader alloc and fix non-canonical Content-Type lookup (`2e39b85`)
- **bridge**: bypass url.Parse on frame fetch, drop LimitReader alloc and fix non-canonical Content-Type lookup (`2925928`)
- **web**: avoid per-packet PCM copy and array allocs in WebDesktopAudioPlayer.enqueuePacket (`5b196b7`)
- **bridge**: eliminate WS proxy header canonicalization/allocs and fix non-canonical client-net lookup (`ea7c7b5`)
- **bridge**: recycle dropped video queue slices via OnDrop and trim WS header allocs (`75bfa13`)
- **bridge**: pool small video WS slices and avoid LimitedReader heap escape (`6f84ea8`)
- **server**: recheck caches inside singleflight across server and bridge (`a30d075`)
- **server**: O(1) zero-alloc isTrustedPeerID via peerIDIndex and precompute authMiddleware headers (`c6cbd0b`)
- **server**: stack-buffer mapped daemon SSE JSON and avoid double TrimSpace (`68ceeac`)
- **guestguard**: lock-free HitGuard, ClipboardGuard, and OwnerPriorityGuard with zero-alloc ASCII matching (`a48a112`)
- **guestguard**: lock-free PrivacyShutter snapshots and zero-alloc ASCII matching (`645c959`)
- **clients**: fast-skip benign video WS text frames and hoist APK filename regex (`7e21eca`)
- **clients**: hoist mascot prop allocs, parallelize cellular failover probes, and dedupe token stats (`72666eb`)
- **apple**: cache ISO8601DateFormatter/JSON coders and guard unchanged CATransaction frames (`0a39210`)
- **clients**: scope Android viewport state reads & remove iOS touch-move dict allocs (`8772f8f`)

### Maintenance
- **deps**: bump pebble-kit to 674ea41 (`e0a26d2`)
- **deps**: bump pebble-kit to 0fbc378 (`d1e191b`)
- **deps**: bump pebble-kit to ee8974c (`050ad0d`)
- **deps**: bump pebble-kit to 0ac9173 (`f1e49b2`)
- **deps**: bump pebble-kit to 4521a71 (`8d04e97`)
- **deps**: bump pebble-kit to 599ac08 (`4370531`)
- **deps**: bump pebble-kit to 5cc2886 (`4aa7db3`)
- **deps**: bump pebble-kit to 6859c11 (`3f473d3`)
- **deps**: bump pebble-kit to 0543243 (`2e2b18d`)
- **android**: disable shared Gradle/Kotlin daemons and serialize builds via host lock (`1ed2d5f`)
- **android**: stabilize PebbleStageBenchmarkTest with interleaved median sampling (`505f13b`)
- **deps**: bump pebble-kit to cb1c4ef (`5182c33`)
- **deps**: bump pebble-kit to cd4b67e (`db8687c`)
- **deps**: bump pebble-kit to 5185d0c (`193d531`)
- **deps**: bump pebble-kit to 37a532c (`ea2842d`)
- **deps**: bump pebble-kit to 8496719 (`a649773`)
- **deps**: bump pebble-kit to 9221ff1 (`1f9a228`)
- **deps**: bump pebble-kit to 0c297de (`7be72f7`)
- **deps**: bump pebble-kit to 01a08bf (`5a17220`)
- **deps**: bump pebble-kit to ba51094 (`b8c89ff`)
- **sync**: sync DesktopHealthDock from pebble-kit c9dc1ff (`8337478`)
- **deps**: bump pebble-kit to c9dc1ff (`5d5b2f8`)
- **apple**: bump PebbleDesktopKit SPM pin to 52d3737 (pebble-v37) (`7911746`)
- bump version to v1.2.27 (`b2b4e16`)
- **sync**: sync stage-chrome Android UI from pebble-kit f448d83 (`25de728`)
- **deps**: bump pebble-kit to f448d83 (`ada1c6d`)
- **testflight**: also attach latest valid build to internal beta groups (`0ef629a`)
- **testflight**: trigger public sync via workflow_run after Release (`88171c3`)
- **deps**: bump pebble-kit to 340d5e1 (`f362d3d`)

## [v1.2.24] - 2026-12-26

### Features
- **i18n**: add 9-language SSOT, full-client switcher, and overflow fixes (`449f2f9`)

### Bug Fixes
- **desktop**: sync pebble-kit tablet mobile HUD and true clientTs RTT (`3d784ef`)
- **ios**: verify live App Store version via iTunes Lookup and decouple update channels (`e6cc175`)

### Performance
- **remote**: cancel MacOwnerAuthBridge timer, avoid Android touch iterator allocs & guard Web health state updates (`c52bc52`)
- **remote**: throttle Apple polling preview cache, cancel keepalive timer & fix Android stall metric races (`5686e40`)
- **remote**: throttle Apple JPEG preview cache, fix Android visibility race & Web stale locale ref (`68821cc`)
- **i18n**: lazy-chunk 8 non-EN web locales and cache Apple activeLocale (`afedcf5`)

### Maintenance
- **deps**: bump pebble-kit to 526c4be (`13b517b`)
- **apple**: replace flaky 50ms RunLoop sleep with bounded polling in DesktopWindowSizingTests (`69316d7`)
- **deps**: bump pebble-kit to 4659dc4 (`bd61d3a`)
- **appstore**: auto-resolve rejected review items and refresh whatsNew on resubmit (`a6c0588`)
- **ci**: auto-distribute latest valid TestFlight build to Public group (`8c1bc26`)

## [v1.2.17] - 2026-12-25

### Bug Fixes
- **desktop**: close remote window and return to Computers on Exit Session (`1712416`)

## [v1.2.16] - 2026-12-25

### Features
- **desktop**: upgrade pebble-kit to v0.11.0 and map desktop trackpad pinch to remote host (`8937f26`)

### Bug Fixes
- **macos**: preserve traffic-light buttons in remote desktop window (`e0c517a`)
- **native**: guarantee distinct mascot shapes and colors on offline host cards (`cebc928`)
- **conn**: preserve mesh hints on 401/transient errors and persist bootstrap hints (`14c942c`)
- **desktop**: enforce single-instance guard and window wakeup on macOS and Wails (`7fc6305`)

### Performance
- **server**: pool desktop input body buffer and isolate json.Unmarshal fallback (`26946b5`)

### Maintenance
- **mesh**: bump pebble-kit to 7140e54 (`602d14b`)
- **deps**: bump pebble-kit to 6c21d78 (`582d065`)

## [v1.2.15] - 2026-12-25

### Bug Fixes
- **apple**: render macOS drawer header inline and fix segmented option clipping (`689edc6`)

### Maintenance
- **ios**: bump pebble-kit for Scheme A pill hit-testing fix (`7cb5210`)

## [v1.2.14] - 2026-12-25

### Bug Fixes
- **desktop**: preserve window size, position, and maximized state across tray hide/reopen and restarts (`7fdfd65`)
- **apple**: defer viewport reclamp publish out of updateUIView (`1738dca`)
- **ci**: populate whatsNew and reuse open reviewSubmission in App Store submit (`d48998e`)

### Maintenance
- **i18n**: polish defensive copy and localize Apple/Android strings (`a8c32bf`)

## [v1.2.13] - 2026-12-25

### Features
- **mobile-remote**: Scheme A top micro-pill, 3-finger tap & free-pan viewport (`b13ff4b`)
- **mesh**: upgrade pebble-kit to v0.8.0 with circuit breaker, two-phase profile switch, and control-plane failover (`bc969d1`)
- **guest**: native grouped form refactor, instant code/QR, deep links, and rendezvous wiring (`6e66c28`)
- **vault**: auto-trigger biometric unlock on Vault entry for Apple and Android (`59afed6`)

### Bug Fixes
- **mobile-remote**: preserve 1x free-pan, reclamp keyboard inset & guard revoked SSE peers (`372df8f`)
- **server**: register SSE peer session before flushing connected header (`f7e9d11`)
- **bridge**: write 502 on ProxyDesktopRequest early returns and optimize guest API (`cdcc5ed`)
- **auth**: delegate macOS owner auth to native app and polish cross-platform prompts (`7b5dcc0`)
- **test**: scrub inherited PEBBLE_*/PRD_*/proxy host env in Go tests (`405b52d`)
- **vault**: collapse title, tabs, search, and filters on iOS and Android scroll (`510282d`)
- **apple**: use rounded glass panel and narrow-viewport guards for StageConnectingBanner (`a24bf6a`)
- **server**: prevent mesh punch double-write on proxy error and avoid WS query allocs (`247c5e8`)

### Performance
- **deps**: upgrade pebble-kit to v0.10.0 for isolated Linux NVENC subprocess (`0661a6f`)
- **wails**: lazy-create and destroy WebView window in tray to eliminate idle WebView2 memory (`3fb3e3c`)
- **memory**: upgrade pebble-kit to v0.9.0 and wire idle cache & stage animation hooks (`5863c56`)
- **memory**: slash background memory across macOS, Wails, Go sidecar, iOS, and Android (`342c5ec`)

### Maintenance
- **deps**: bump pebble-kit to v0.7.3 (418822c) and version to 1.2.7 (`cca3b63`)
- **deps**: bump pebble-kit to 155d00b (Windows MF 0x8000FFFF fix & FFmpeg fallback, v1.2.6) (`4d04f42`)
- **apple**: bump PebbleDesktopKit pin to d2e1c0c for autoUnlockIfNeeded (`8d1c981`)

## [v1.2.10] - 2026-12-25

### Performance
- **wails**: lazy-create and destroy WebView window in tray to eliminate idle WebView2 memory (`3fb3e3c`)
- **memory**: upgrade `pebble-kit` to `v0.9.0` and wire idle cache & stage animation hooks (`5863c56`)
- **memory**: slash background memory across macOS, Wails, Go sidecar, iOS, and Android (`342c5ec`)

### Bug Fixes
- **server**: register SSE peer session before flushing connected header (`f7e9d11`)

## [v1.2.4] - 2026-12-24

### Features
- **mesh**: complete Pebble Desktop network parity (kit 87ba41b, Apple Bonjour mesh links, Android tunnel race/hints/cellular) (`370b678`)
- **mesh**: bump pebble-kit to ba10e71 and wire punch, cellular filter, and hints (`428575c`)
- **ios**: route in-app client updates directly to App Store (`ceec134`)
- **update**: implement cross-platform Mesh self-bundle, LRU relay cache, peer-offer, macOS/Windows swap, Android relay, and iOS redirect UX (`c0382fd`)
- **desktop**: sync pebble-kit 3d3e99c, reuse SSOT connect_stage parser, wire onLowerQuality + progress actions, and localize overlay/permission strings (`423dda2`)
- **desktop**: wire intermediate connection stages and diagnostics across Apple, Android, and Web (`ed97f96`)
- **ui**: refactor offline stage animation with spring physics, 7-color cast, and unified cross-card hopping (`1e5cb9a`)
- **settings**: live Android update manifest URL and 3-group Settings IA refactor (`85adf24`)

### Bug Fixes
- **i18n**: bundle Apple strings JSON, fix key leaks/reuse, hide duplicate Picker labels, and add guards (`54d6c78`)
- **server**: proxy POST /api/mesh/punch to linked Pebble daemon when local mesh node is absent (`ca54b6f`)
- **apple**: clear stale cached online state and race tunnel candidates concurrently (`ec680ef`)
- **update**: harden Windows deferred binary swap and preserve staged artifact (`792614e`)
- **update**: harden singleflight ctx, lock-free cache, offer dedup, swap retries, android range resume (`8c4dd40`)
- **desktop**: localize ffmpeg_missing & health dock labels and stop autoPop on fatal error (`e5fef0d`)
- **update**: stub deferred Windows binary swap in unit tests for synchronous verification (`3157ea4`)
- **update**: satisfy archcheck HideWindow and sleep:allow guards (`2afe04e`)
- **a11y**: enforce 44pt iOS keyboard switcher targets and 24px terminal tab close button (`f187db0`)
- **tests**: append .exe to temp __perm-probe test binaries on Windows (`11f353b`)
- **daemon**: handle __perm-probe subcommand before binding socket or touching tokens (`2ffae38`)
- **daemon**: bind socket before vault init and guard local-session.token publishing (`51d5471`)
- **e2e**: ignore transient ENOTEMPTY during Chromium userDataDir cleanup (`001db70`)
- **apple**: live update-manifest/GitHub check with banner & fix Settings flicker (`fe10fe3`)
- **apple**: wire Signing.xcconfig and gitignore Signing.local.xcconfig (`100b1b7`)
- **ui**: native SwiftUI Form, Material 3 controls, and semantic Web stage drawer (`edcde2e`)
- **release**: build PebbleTunnel.xcframework before packaging iOS IPA (`b2213f8`)

### Performance
- **bridge**: pool raw video byte slices via lock-free channel to avoid per-frame bytes.Buffer allocs (`c84f5cf`)
- **update**: accelerate cross-platform mesh auto-update hot paths (`4b17a54`)
- **bridge**: transfer pooled video frame slices into videoQ to cut EnqueuePop allocs by 99% (`d711748`)
- **web**: lazy-load route views to cut initial entry bundle by 77% (`62d35a4`)
- **bridge**: avoid video frame double-copy in wsProxyQueue and share test daemon binary (`80d71cd`)
- **ui**: add stage animation benchmarks and optimize Apple/Android rendering pipeline (`7a8f221`)
- **macos**: forward mouse_move directly to off-MainActor HID dispatcher without main-thread double coalescing (`0c9c86c`)

### Documentation
- **site**: point Pebble Desktop iOS download link to App Store (`23955aa`)
- **site**: sync website metadata and capabilities to v1.2.3 (`c46113b`)

### Maintenance
- **deps**: bump pebble-kit to 6cc1417 (native Windows/Linux capture & HW encoding, v1.2.4) (`b43326a`)
- **sync**: sync WinWindowControls mirror from pebble-kit (`dc0d747`)
- **server**: set loopback RemoteAddr/Origin on invalid-JSON punch test request (`782568d`)
- **release**: switch auto-release to direct-to-main without PR churn (`f209d35`)
- **deps**: bump pebble-kit to 7371c68 and add wails __perm-probe test (`2646a7d`)
- **server**: bound TestR21E2EBootstrapSWRAndCoherence P50 threshold under contention (`51ef84d`)
- **deps**: bump pebble-kit to b2b429b (warm-TTFF IDR + TUN liveness) (`26d618c`)
- **release**: add Xcode Cloud ci_post_clone.sh and weekly App Store auto-submit (`8560cc1`)
- **appstore**: default releaseType to AFTER_APPROVAL in upload_asc.py (`302ea40`)

## [v1.2.3] - 2026-12-22

### Features
- **native**: add Apple (SwiftUI) and Android (Compose) guest assist UI and unit tests (`607d804`)
- **guest**: wire /api/guest/session host API and Web guest assist modal & security bar (`5fa4b4e`)
- **guest**: add host UI self-protection guardrails and bilingual guest i18n keys (`f3b9c1f`)
- **compat**: cross-version pairing metadata, concrete client banners & matrix tests (`16cbee4`)
- **update**: add signed Go auto-updater, HTTP API, CLI, manifest, and web UI (`a88f9c1`)
- **native**: add Apple and Android auto-update UI, API client, and APK self-updater (`8f13931`)
- **mobile**: integrate embedded Go Mesh tunnel kernel (PebbleTunnel.xcframework) for iOS (`e3f7268`)
- **parity**: add /healthz, align Android manifest, wire checkkit dual-app gates (`a3f80d9`)
- **desktop**: single-layer floating Pebble pill, 4-row panel, and dual-mode keyboard (`4b20e6f`)
- **stage-chrome**: sync pebble-kit 4cb5d8a and bump go.mod (`74897a0`)
- **stage-chrome**: sync pebble-kit 305d744 and wire mobile compactTopPill (`25a2951`)
- **site**: add light/dark showcase gallery, privacy pages, and 4K Apple bezel composer (`90270b1`)

### Bug Fixes
- **a11y**: raise Guest Assist Android/Apple hit targets and add Android tiny-clickable guard (`2aff4c8`)
- **server**: check s == nil before closing s.diagLogs in Server.Close (`45aed22`)
- **server**: close diagLogs store in Server.Close to release debug-logs.jsonl on Windows (`4eb58e3`)
- **mesh**: dynamically refresh mDNS mesh= TXT and speed up bridge -race tests (`921f061`)
- **ci**: restore PebbleI18n import in HostsScreen and skip POSIX 0600 check on Windows (`4f73cab`)
- **web**: guard status.config fields in UpdateSection to prevent hydration crash (`b6f4c85`)
- **ci**: remove duplicate PebbleI18n import and guard status.config in UpdateSection (`bb38c01`)
- **a11y**: raise macOS platformControlSize to .regular, remove raw small button sizes, and add nativecheck guard (`3891a4f`)
- **update**: align native drain/isApplying schema and sync update-manifest.py from pebble-kit (`c88bf5a`)
- **web**: use --busy CSS token in compatibility banner (`4e33457`)
- **i18n**: localize pairing/discovery leaks and InfoPlist permissions, tighten i18ncheck (`3701f2c`)
- **windows**: bump pebble-kit to 31194d8 and hide cmd window on browser open (`cac93fc`)
- **macos**: avoid NSWindow.m:1086 fullscreen exit freeze and safely exit fullscreen on dismiss (`c47cafb`)
- **desktop**: sync pebble-kit 5c701ad and omit hover buttonsSet clobber in SmoothHardwareDesktopView (`fb48a74`)
- **vault**: ignore resign-active during biometric auth prompt (`f48da3b`)
- **apple**: add explicit danger tint on swipeActions delete and nativecheck contrast guards (`a358f09`)
- **android**: fix back-handler hierarchy, pin exit session, and adopt native M3 controls (`8399c6a`)
- **apple**: native controls, pinned exit action, and sheet pairing overlay (`49e6922`)
- **ui**: fix dark-mode button contrast in Terminal and Vault delete dialog (`18e3dc3`)
- **desktop**: fix macOS press-and-hold & repeat, iOS stationary long-press right-click, and Android/Web drag buttons (`3199a13`)
- **apple**: guard AppShowcaseFixtures in FastLANDiscovery under DEBUG for Release archives (`ea6f957`)
- **desktop**: resolve local Pebble :3789 direct token, coalesce double-click connect, and bump pebble-kit (`a9adb8c`)
- **pairing**: atomically enforce maxUses under lock and assert P1 rebind pending (`58f9e48`)
- **pairing**: normalize SAS spacing and handle pebble://join in Apple clients (`6839346`)
- **pairing**: support rebind, idempotent pending replay, cross-app URIs, and Web SAS polling (`9eb6f1f`)
- **desktop**: display localized not_required permissions across all clients (`91f7cde`)

### Performance
- **desktop**: isolate Apple touch overlay, offload Android StillJPEG, sync web SDK (`f7644ab`)
- **native/desktop**: sync optimized PebbleStageChromeLayout and remove dead 1Hz measuredFps recomposition (`b774b88`)
- **web/desktop**: sync throttled DesktopHealthDock with rAF gaze and timer cleanup (`0e5095a`)

### Documentation
- **agents**: require non-Tailscale control path alongside Tailscale runs (`45b6757`)
- **rules**: require full-segment end-to-end speedtest and perf patrol coverage (`cc9d121`)

### Maintenance
- **deps**: bump pebble-kit to 31e5821 for pebble-guest/1 protocol and ALPN hard-demux (`25447e5`)
- **windows**: add verify-windows job and HideWindow AST archcheck guard (`13df9b0`)
- **update**: sync native i18n keys and fix Apple prominent button contrast (`13dc780`)
- **license**: adopt MIT-NC + No Claude license and block Claude crawlers (`5ecb453`)
- **deps**: bump pebble-kit to 21207f8 for desktop telemetry V2 (`b538df0`)
- **apple**: build PebbleTunnel.xcframework before iOS xcodebuild (`d3e5705`)
- use remote pebble-kit SPM reference for Xcode Cloud and remove duplicate GHA TestFlight upload (`66bd0c2`)
- **appstore**: update copyright metadata to 2026 Pebble (`0bc50cf`)
- **web**: replace flaky wall-clock assertion in R16 offscreen probe cache test with deterministic probe count (`41cff47`)
- **deps**: bump pebble-kit to v0.6.1-0.20261222055443-9bffab8f0cb0 (`e98f955`)
- **release**: trigger Auto Release immediately on version.json push to main (`941a6e9`)
- **release**: run Auto Release check every 6h (20 */6 * * * UTC) (`7f5ddc3`)
- **release**: switch Auto Release from per-push to daily schedule (20 20 * * * UTC) (`145aa99`)
- **web/desktop**: sync desktopVideoWorkerCore.ts from pebble-kit 312f5d2 (`03750f1`)
- **apple**: import AppKit on macOS in DesktopWindowSizingSlice test harness (`b3334e6`)
- **deps**: bump pebble-kit to 9e7ee1d for telemetry v1 fixes (`0b207b2`)
- **deps**: sync pebble-kit 6e99961 (wan_p2p circuit breaker) (`9f79e71`)
- **ci**: close cross-platform test blind spots across CI, Android, and --link-pebble (`01f38df`)
- **release**: sync MAC_OS APP_DESKTOP screenshots in upload_asc (`1ec205d`)
- **release**: add MAC_OS APP_DESKTOP screenshot sync and version audit to upload_asc (`c151bd9`)
- **release**: add pricing, availability, content rights, and build binding to upload_asc (`9319098`)
- **pairing**: add L3 cross-platform QR tests and fast adaptive polling (`5db438e`)
- **ci**: disable cancel-in-progress on push to main (`ba8ee24`)
- **deps**: bump pebble-kit to 43264d5 (`7dd8412`)
- **ci**: slim local pre-push to diff-aware fast gate and add apple ci (`307b636`)

## [v1.2.0] - 2026-12-21

### Features
- **vault**: open HTTP create/update fields for payment_card, bank_account, and billing_address (`337e113`)
- **settings**: add authenticated LWW mesh settings sync and shared Vault lock fields (`a1e119c`)
- **vault**: expose masked payment card, bank account, and billing address DTOs (`ee097d8`)
- **ui**: adopt unified pebble-kit design tokens and cross-platform primitives (`53cf770`)
- **stage**: wire native Apple and Android PebbleDesktopHealthDock (`dd19090`)
- **remote-ui**: adopt Pebble connection health dock with 30s diagnostics popover (`6a57082`)
- **apple**: open remote desktop in standalone 1:1 window with per-host size memory (`7c00e93`)
- **remote-ui**: refactor remote desktop controls to Scheme B1 edge sliver + drawer (`2b07011`)
- **desktop**: compute real proxy transport class, propagate traceId, and emit proxy summary (`73ae0c1`)

### Bug Fixes
- **ci**: guard empty go_count_flag array for bash 3.2 set -u (`31f5b0d`)
- **site**: sync nav, Scheme B1 health dock drawer, tokens, version, and site-sync rule (`1f924ca`)
- **ime**: add web IME proxy textarea and Android Enter/Tab composition guard (`0c4b6a1`)
- **desktop**: prevent titlebar from overlapping remote frame in fullscreen (`4a0c16b`)
- **ci**: grant pull-requests:read for paths-filter (`bc1c506`)
- **apple**: refresh mesh peers on preview poll and sync on daemon ready (`8f9ea6d`)
- **remote-ui**: sync pebble-health-dock.css amber token parity (`1d095ab`)
- **remote-ui**: sync aligned pebble-health-dock.css tokens (`058c3af`)
- **remote-ui**: sync token-pure pebble-health-dock.css from pebble-kit (`6e0e89f`)
- **remote-ui**: sync i18n-clean DesktopHealthDock from pebble-kit (`be66845`)
- **apple**: expose DesktopWindowSizing outside #if os(macOS) for iOS build (`9edc595`)
- **apple**: show E2E frame latency in top pill and fix decodeMs publish deadzone (`a386ddc`)
- **mesh**: harden local session token rotation, auth state UI, peer sync errors, and unknown TCC status (`a884706`)
- **macos**: localize Pebble Desktop display name and ensure main window opens on launch (`de7e7ba`)
- **apple**: preserve drag button mask on release and gate pinch zoomPan deadzone (`b79150e`)
- **desktop**: harden mouse/wheel/blur input parity and add headless Chrome E2E suite (`824eb5c`)
- **desktop**: prevent pointer offset after window switch (`a274ca0`)
- **desktop**: bump pebble-kit to dee69a1 and send -1 for unknown RTT in qos_feedback (`c4e6ab4`)

### Performance
- **ci**: respect wrapper PATH/jobs, scope go vet, avoid duplicate ui race test (`62694ed`)
- **build**: parallelize internal/bridge tests, Makefile check-ui, pre-push guards, and cache CI tools (`83e00bf`)
- **test**: parallelize and tighten E2E, mesh fallback, and SSE tests (`7bc876c`)

### Refactoring
- **macos-vault**: use native unified toolbar, master-detail split, and grouped form cards (`84b9cb2`)
- **ui**: unify web primitives styling and migrate components to PebblePrimitives (`1eb2677`)
- **server**: harden isolation, lock ordering, shutdown, and split pairing/bench files (`1610b2d`)
- **desktop**: bump pebble-kit to 5cc2a5a and sync Web/Android desktop cores (`6ef70a8`)
- **diag**: bump pebble-kit to c86be5d and redact warn/error stderr fields (`d844abe`)

### Maintenance
- **vault**: add 5-variant canary leak scan for vault item HTTP endpoints (`6cc1581`)
- **deps**: bump pebble-kit to a982d5d (`c81884a`)
- **deps**: bump pebble-kit to ae82a22865cc (`d2c92fc`)
- **server**: make R20/R21 E2E SWR/coalescing checks resilient to -race jitter (`0c97dd6`)
- **license**: update license from MIT to MIT-NC (non-commercial) (`98f9d68`)
- **server**: assert median P50 latency in R20 grid poller test to avoid CI -race tail flake (`d5f2e95`)
- **deps**: bump pebble-kit to v0.4.1-0.20261220031715-178d75b7f9d7 (`e029178`)
- **layout-audit**: update /desktop selectors for Scheme B1 edge sliver + drawer (`5d1648d`)

## [v1.1.26] - 2026-12-19

### Features
- **desktop**: add 3-group flat telemetry detail popover using PebbleDesktopKit (`56f35ae`)
- **desktop**: land latency/takeover/120Hz fixes, enforce HTTP input lease & bump pebble-kit (`b34d0c0`)
- **vault**: use shared lock default-ON helper and gate Vault entry with identity verification (`7fd9659`)
- **desktop**: full Pebble interaction parity, zoom-invariant trackpad, direct mobile keyboard, and web autofill fix (`376b72f`)
- **mesh**: support canonical pebble://mesh/ URL scheme with auto-upgrade on connect (`c43ab98`)
- **terminal**: add direct interactive terminal across server, Web, Apple, and Android (`b30969e`)
- **desktop**: add 120Hz FPS option across settings API, Web, Apple, and Android (`5aab479`)
- **site**: rename to Pebble Desktop, route iOS to TestFlight, and rebuild stage demo (`4a1d046`)
- **site**: replicate Pebble Remote Desktop interactive UI and add browser language auto-detection (`1229cc6`)
- **vault**: add passkey/HOTP/Steam/recovery/CXF UI parity and sync WinWindowControls (`7999cbd`)

### Bug Fixes
- **ci**: set working-directory for actionlint step (`26ffc48`)
- **ci**: drop .git suffix from pebble-kit ssh insteadOf rule (`d82e11c`)
- **ci**: use shell: bash for pebble-kit SSH setup on Windows runners (`851236c`)
- **desktop**: delta droppedFrames, HUD health, prefer Chrome, forward move buttons, pin pebble-kit 684183089636 (`abed2d7`)
- **web**: guard missing /api/vault/otp code and log browser errors in layout audit (`d153ee2`)
- **apple**: surface clear host-upgrade error when terminal endpoints return HTML or 404 (`21262c7`)
- **apple**: fall back remoteAspect to active display metrics before decoded dimensions arrive (`83f1e22`)
- **apple**: add join-request expiry countdown and clear stale 404/409 requests (`73c7c5b`)
- **desktop**: fix trackpad sensitivity, sticky modifiers, IME, wheel remainder, anchored zoom, and stuck-key recovery across Apple/Android/Web (`fe5b0bf`)
- **mesh**: bind persisted host identity and dispatch T3/T4 fallback streams into server handlers (`8366895`)
- **desktop**: prevent UIKit autoresizingMask shrink on 6x zoom reset and align 6x pan clamp (`12725c0`)
- **mesh**: bump pebble-kit for direct LAN priority over Tailcat underlay (`949bc75`)
- **site**: restore mobile horizontal gutters and polish narrow-viewport hero and stage layout (`9fb404a`)
- **web**: add global crash capture and update speedtest bench URL (`5d92276`)
- **bridge**: retain sticky cluster meshID across SSE peersCache invalidations (`79f6c4c`)

### Performance
- **server**: single-pass normalizeOriginHostPort reusing splitHostPortFast (`386b7db`)
- **server**: upgrade /api/bootstrap to stale-while-revalidate with singleflight background refresh and prewarm (`20a2d1a`)
- **desktop**: coalesce frame singleflight/SWR, protect active-stream cache, and add zero-copy raw JPEG + stale fallback (`77f0a39`)
- **desktop**: bump pebble-kit to 37cb418 and sync zero-alloc 120Hz Android decoder (`a78f9b4`)
- **ci**: scope pre-push Go tests, reuse Xcode DerivedData/SPM cache, and unset worktree GIT_* env (`ce849a2`)

### Maintenance
- **gomod**: bump pebble-kit to v0.4.0 and empty legacy replace allowlist (`bedbca1`)
- **ci**: trigger verify-go when .github/actions changes (`0574bdf`)
- **ci**: harden pebble-kit ssh action and disable competing renovate bumps (`b99ea23`)
- **gomod**: remove sibling replace and enforce PEBBLE_STRICT_GOMOD=1 (`33c39b3`)
- **ci**: configure GOPRIVATE and SSH insteadOf for private pebble-kit (`278c2c6`)
- **gomod**: add go.work.example, relative-replace guard, and renovate.json (`a4eba85`)
- **ci**: add generated mirror anti-drift gates and pebble-kit go.mod lag check (`886feb0`)
- **server**: annotate intentional time.Sleep calls in r21 SWR test for archcheck (`71ee091`)
- **deps**: sync pebble-kit to 2a747a9 (`5f7527f`)
- **deps**: pin pebble-kit v0.3.1-0.20261218234527-f7129beca153 (`f1d9f67`)
- **web**: sync terminalWriteBatcher.ts from pebble-kit (`da982bd`)
- **server**: annotate intentional time.Sleep calls for archcheck TestNoTimeSleepInTests (`98052cf`)
- **deps**: sync pebble-kit to c73c724 (`ab2473e`)
- **seo**: optimize Pebble Desktop website metadata, OG preview, JSON-LD, and bilingual READMEs (`4fe4bac`)

## [v1.1.25] - 2026-12-18

### Features
- **clients**: delegate fatal WS classification, 401/loopback checks, and connect phase to pebble-kit SSOT (`596e7e3`)
- **bridge**: integrate pebble-kit mediaqueue and multi-protocol mesh transport diagnostics (`81a10ad`)
- **android**: migrate HardwareVideoSurface to async PebbleAsyncVideoDecoder, DesktopV2WireCore, and trailing mouse-move flush (`d4afd7c`)
- adopt pebble-kit ms-sync primitives, fix WS proxy PLI & daemon token expansion (`858b243`)
- **mesh**: wire canonical Pebble dir resolution, schema migration, signed PeerCard store, and upgrade-status API (`fb0bcfd`)
- **apple**: wire PebbleDesktopKit adaptive input, safe cursor, zoom, and clipboard sync (`d038faf`)
- **web**: wire off-main-thread desktop video worker and 1Hz qos_feedback (`ee86318`)
- **apple**: wire PebbleDesktopKit prewarm, QoS feedback, lag guard, and thumbnail pause (`a437164`)

### Bug Fixes
- **autofill**: remediate all P0-P3 autofill and vault security audit findings (`a7f1b3a`)
- **mesh**: read exact cluster meshId from /api/cluster/status in CachedMeshID (`98668d0`)
- **mesh**: mount T3/T4 fallback listeners, wire transport diagnostics, and align linked mDNS mesh ID (`1c0b3c1`)
- **security**: require host owner auth when toggling requireBiometricAutofill (`fbb3631`)
- **vault**: require biometric/passcode confirmation when toggling Vault lock (`4f96293`)
- **apple**: decode mesh join-request approve/reject responses with Codable struct (`f99a4e2`)
- **auth**: harden local session token refresh and daemon permission fallback diagnostics (`db4f98e`)
- **native**: fail fast on fatal WS errors and stop misleading Decoding 78% loop (`c08b59e`)
- **hooks**: unset GIT_DIR when checking sibling pebble-kit in worktrees (`212548e`)
- **apple**: use SmoothDesktopControlClient.parseVideoErrorFast in SmoothDesktopSession (`b38aa7a`)
- **permissions**: prioritize local TCC over Pebble fallback and clean up monitor (`7bfc343`)
- **apple,server**: fix LAN peer join probing, external daemon recovery, and IPv4-mapped loopback check (`042f484`)
- **computers**: derive sidebar badge count from visible remote computers (`8aa11d4`)

### Performance
- **desktop**: add fast ProxyDesktopInput path, skip doomed local capture, and fix non-darwin permission fallback (`8747b71`)
- **sse-bridge**: forward all bot-hub events with zero-alloc hot path and 403 token refresh (`90edb0c`)
- **r18**: zero-reflection vault/autofill/mesh codecs and Web/Apple/Android dispatch fast paths (`95683af`)
- **r17**: zero-reflection server/bridge codecs, zero-copy JPEG JSON decode, and Web/Apple/Android fast paths (`0cfb365`)
- **r16**: cache mesh identity/upgrade-status, zero-reflection codecs, and Web/Apple/Android fast paths (`e9891ee`)
- **mesh**: cache upgrade-status JSON and local PeerCard for 133x speedup (`c323e4a`)
- **r15**: zero-reflection input/diagnostics/vault codecs, O(1) audit ring, and Web/Apple/Android fast paths (`0de694c`)
- **server,bridge**: hot-path caching and cleanup (daily audit 2026-12-18) (`0ad9f5d`)
- **r14**: zero-reflection server/bridge JSON & URL paths, fast web/apple/android V2 wire codecs (`523d6e4`)

### Refactoring
- **apple**: deduplicate SmoothDesktopControlClient and BoundedPingTracker onto PebbleDesktopKit.DesktopControlClient (`64dd367`)
- **web**: delegate desktopV2 to synced pebble-kit desktopVideoClientCore (`c5a819b`)
- **android-audio**: switch RemoteAudioPlayer to canonical PebbleDesktopAudioClient (`1dd40b3`)
- **desktop**: unify Apple PebbleVideoDecoderWorker and Android low-latency MediaCodec tuning from pebble-kit (`671e3a8`)
- **dedup-wave7**: sync pebble-kit theme/tooling and deduplicate web & android tokens (`c3b5bf3`)

### Documentation
- **site**: sync multi-protocol mesh copy across EN/zh-CN README and promo site (`483f4f1`)

### Maintenance
- **deps**: sync go.mod/go.sum with latest pebble-kit (`5ace352`)
- **deps**: bump pebble-kit for Apple normalized nx/ny pointer fix (v1.1.25) (`a00fe3a`)
- **hooks**: align pre-push-check with CI, worktrees, and Linux hosts (`642f100`)
- **deps**: bump pebble-kit to 4b6b8b3 (2s FFmpeg GOP) (`dbf37b8`)
- **ci**: add path-aware local pre-push verification script (`190749d`)
- **deps**: bump pebble-kit NVENC VBV IDR cap (`3047719`)
- **pebble-kit**: sync PebbleThemeCore colorFromHex token format (`b9ef279`)
- **pebble-kit**: sync R18 shared Apple/Android/Web SDK optimizations (`e45e1f0`)
- **deps**: bump pebble-kit to fix Predator Linux NVENC & 664KB IDR EOF loop (`29aa05d`)
- **deps**: pin pebble-kit v0.0.0-20261218114035-8c9e4618087e (`bf74d8a`)
- **pebble-kit**: sync R17 crash-safe diaglog & Apple audio/wire SDK updates (`aa9f6ac`)
- **pebble-kit**: sync R17 shared Android/Web/diaglog SDK optimizations (`912c9e6`)
- **deps**: bump pebble-kit for APFS canonical path deduplication (`b53118b`)
- **sync**: re-sync site/pebble-core.js via sync-avatar.sh and bump pebble-kit pin (`e9ec05c`)
- **release**: sync pebble-kit f617298 and bump version (`2775768`)

## [v1.1.17] - 2026-12-18

### Bug Fixes
- **android**: use pollLast on java.util.ArrayDeque and local vals for smart-cast in HardwareVideoSurface (`6bce212`)

### Performance
- **r13**: deep hot-path optimizations across server, bridge, web, Apple, and Android (`b951b72`)
- **rd**: R12 deep zero-alloc WS/HTTP/diagnostics fast paths and Web/Apple/Android V2 optimizations (`37e3430`)
- **rd**: R11 zero-alloc auth/SSE/bridge fast paths and Web/Apple/Android V2 optimizations (`70d9ae8`)

### Refactoring
- **web**: adopt synced desktopV2WireCore from pebble-kit (Wave 5 dedup) (`ee283ae`)

### Maintenance
- **dedup-wave6-b2**: bump pebble-kit pin to 4feeb20965df (`b0b441b`)
- **dedup-wave6**: bump pebble-kit pin and sync engineering/release tooling (`3a66629`)
- bump version to 1.1.16 (22) (`cbefe49`)
- bump version to 1.1.15 (21) (`2bae977`)

## [v1.1.14] - 2026-12-18

### Features
- **site**: add bilingual Pebble Remote Desktop promo site and Pages workflow (`3f93fbc`)
- **mesh**: unified QR auto-direction, pull-enroll, per-Mesh profile backup/switch, and Dark Mode contrast fixes (`f3921b9`)
- **settings**: remove top-level Hosts & Connection section and fold mobile host controls under Network & Membership (`5d110c7`)
- **apple**: compact custom remote desktop HUD and fullscreen auto-hide (`6f425fa`)
- **icons**: enlarge Pebble silhouette in macOS menu bar icon (`a25f961`)
- **desktop**: add Launch at Login toggle and windowless menu-bar startup (`9fc2ddd`)
- **apple**: reuse Pebble desktop permissions coordinator and drag guide panel (`1e35006`)

### Bug Fixes
- **discovery**: discover LAN Pebble mesh across iOS/macOS/Android, bind LAN hosts, and accelerate discovery (`85c9a61`)
- **apple**: preserve startWithoutWindow UserDefaults key via app-scoped PebbleMacLaunchAtLoginManager (`0e179c8`)
- **apple**: satisfy nativecheck guards in SmoothHardwareDesktopView (`acc9f50`)
- **apple**: protect lagGuard telemetry counters under statsLock (`1c914eb`)
- **security**: enforce same-origin WS proxy validation before upstream dial (`9e6be35`)
- **macos**: clear contentAspectRatio and guard chrome mutations across native fullscreen transitions (`8e508aa`)
- **apple**: hide split-view toolbar in remote session and fit macOS window to remote aspect ratio (`724ad57`)
- **computers**: exclude local host self from Computers list (`89b8a03`)
- **apple**: use MacDaemonManager stopAndWait/startIfNeeded in platformReloadLocalHostDaemon (`8e51f2b`)
- **apple**: remove undefined lastSyncedLoopbackTokens reference in RemoteClient (`ce54132`)
- **auth,macos**: persist loopback local-session token and fix local mesh 401 (`f537d92`)
- **apple**: use borderless row buttons in grouped settings and forms (`fb8e424`)

### Performance
- **rd**: R10 zero-alloc server/bridge hot paths, tiered WS pools, and Web/Apple/Android V2 optimizations (`d175913`)
- **rd**: R9 lock-free SSE/frame caches, pooled JSON/proxy hot paths, and Web/Apple/Android optimizations (`27f93e4`)
- **rd**: R8 deep server/bridge hot-path allocations, batch WS queue, and web/Apple/Android decode & HID optimizations (`28bf624`)
- **rd**: R7 deep WS proxy, HTTP/auth hot paths, and web/Apple/Android decode & HID optimizations (`5481cdc`)
- **rd**: optimize vault/audit storage, HTTP hot paths, SSE/bootstrap coalescing, and native/web HID input (`7055130`)
- **rd**: optimize unified QR pairing, mesh profile caching/switch, WS proxy ring queue, and native/web decode hot paths (`49d8d4f`)
- **apple**: eliminate stutter, idle downgrade cascade, and 10-min drift in PebbleRemoteDesktop (`de53c5f`)
- **apple**: connect remote mesh streams directly to local Pebble host-daemon (:3789) and replace stale sidecar daemons (`21064c4`)
- **daemon**: 100x V2-aware WS proxy, active-stream frame throttling, and pebble-kit 6b7c1e1 (`32b695f`)
- **clients**: optimize V2 frame parsing, zero-copy decoding, cached formatters, and hidden-tab polling (`c74ffe6`)
- **server,bridge**: add SWR singleflight caches, parallel fanout, and zero-alloc hot paths (`10db47c`)

### Refactoring
- **dedup**: Wave 4 adopt pebble-kit Android DesktopV2WireCore & Apple PebbleMeshPairing (`43a593d`)
- **dedup**: Wave 3 collapse mesh profiles onto pebble-kit/mesh.ProfileStore and FastLANDiscovery onto PebbleDesktopKit.LANDiscoveryBrowser (`e98bec5`)
- **rd**: Wave 2 deduplication onto pebble-kit (mDNS, owner auth, speedtest, Android multicast lock) (`8ae381e`)
- wave 1 deduplication adopting pebble-kit checkkit, paths, diaglog, and MacMenuBarRuntime (`2e5465c`)
- bump pebble-kit to 4071fb7 and adopt checkkit.FindRepoRoot in guard tests (`4ccb193`)
- **web**: adopt canonical pebble-motion.css SSOT from pebble-kit (`362f77a`)
- **kit**: adopt pebble-kit pairing/wailskit, fix autofill/plist/android/CI drift (`d805a9b`)

### Maintenance
- bump version to 1.1.14 (20) (`14aa2e3`)
- **bridge**: saturate loopback buffer until PLI in WS proxy backpressure test (`b63d4d6`)
- **arch**: enforce pebble-kit desktop SSOT deduplication guard and rules (`e1079b5`)
- **motion**: sync canonical pebble-motion.css from pebble-kit (`8bd6705`)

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
