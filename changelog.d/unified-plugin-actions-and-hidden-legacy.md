### Added
- **Unified Per-Plugin Actions (`v0.6.0`)**: Collapsed each running TownCrier plugin (e.g., CrowdDJ, GoXLR, SVGTuber) into a single visible action in PoundControl's `TownCrier` category with a searchable `Action` dropdown (`pc_set_dynamic_options` + static fallback options), unioned `Keypad` / `Encoder` controllers, and namespaced conditional `param.<actionId>.<key>` parameter fields (`visibleWhen`).

### Fixed
- **Legacy Bot & Plugin Deck Tiles**: Re-registered exported `...wasm.bot.<id>` bot actions and individual `...wasm.plugin.<plugin_uuid>.<action_id>` plugin actions with `hidden: true` so existing PoundControl deck buttons render live visuals and dispatch without showing `MISSING PLUGIN` or flooding the Action Catalog.
- **Hidden Redundant & Internal Entries**: Marked the legacy manual `Run Bot / Plugin Action` (`...wasm.action`) and internal `Streamer.bot C# Sidecar` (`com.mrpoundsign.towncrier.sbcompat`) entries as `hidden: true` so only `Run Bot Action` and user-facing plugin actions appear in the palette.
- **Empty Args JSON Serialization**: Always serialize empty action `args` as `{}` rather than `null` so legacy plugin buttons without settings work cleanly against TownCrier's `/api/plugins/run` endpoint.

