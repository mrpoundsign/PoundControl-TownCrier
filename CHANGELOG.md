# Changelog

## [Unreleased]

## [0.6.0] - 2026-12-24

### Added
- **Single "Run Bot Action" Tile (`com.github.mrpoundsign.towncrier.wasm.bot_action`)**: Added a unified **Run Bot Action** action backed by `pc_set_dynamic_options` (`towncrier.botActions`, grouped `Group / Name` labels mapped to action IDs), optional JSON args, and live TownCrier `DeckVisual` tile updates.
- **Unified Per-Plugin Actions**: Collapsed each running TownCrier plugin (e.g., CrowdDJ, GoXLR, SVGTuber) into a single visible action in PoundControl's `TownCrier` category with a searchable `Action` dropdown (`pc_set_dynamic_options` + static fallback options), unioned `Keypad` / `Encoder` controllers, and namespaced conditional `param.<actionId>.<key>` parameter fields (`visibleWhen`).

### Changed
- **Eliminated Action Palette Flood**: Stopped surfacing individual `Bot: <Name>` and per-action plugin entries in PoundControl's action palette in favor of **Run Bot Action** and unified per-plugin actions.
- **Adaptive Polling & Offline Backoff**: Replaced the fixed 500ms polling loop with adaptive polling (1s while online with mounted slots, 5s while online with no mounted slots, and exponential offline backoff `2s → 5s → 10s → 15s`) and throttled `/api/actions` polling to every 10th online tick when no dynamic slots are mounted.

### Fixed
- **Legacy Bot & Plugin Deck Tiles**: Re-registered exported `...wasm.bot.<id>` bot actions and individual `...wasm.plugin.<plugin_uuid>.<action_id>` plugin actions with `hidden: true` so existing PoundControl deck buttons render live visuals and dispatch without showing `MISSING PLUGIN` or flooding the Action Catalog.
- **Hidden Redundant & Internal Entries**: Marked the legacy manual `Run Bot / Plugin Action` (`...wasm.action`) and internal `Streamer.bot C# Sidecar` (`com.mrpoundsign.towncrier.sbcompat`) entries as `hidden: true` so only `Run Bot Action` and user-facing plugin actions appear in the palette.
- **Empty Args JSON Serialization**: Always serialize empty action `args` as `{}` rather than `null` so legacy plugin buttons without settings work cleanly against TownCrier's `/api/plugins/run` endpoint.
- **Offline Double-Poll Avoidance**: Skipped calling `/api/actions` when `/api/status` has already failed so offline TownCrier instances no longer double-poll every cycle.

## [0.5.0] - 2026-12-10

### Changed
- Extracted the PoundControl WebAssembly plugin (`com.github.mrpoundsign.towncrier.wasm`) from `mrpoundsign/TownCrier` (`integrations/poundcontrol-wasm`) into its own standalone repository (`mrpoundsign/PoundControl-TownCrier`) with SLSA OIDC build provenance and curated distribution via `mrpoundsign/PoundControl-Plugins`.
