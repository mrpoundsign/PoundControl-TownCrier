### Added
- **Single "Run Bot Action" Tile (`com.github.mrpoundsign.towncrier.wasm.bot_action`)**: Added a unified **Run Bot Action** action backed by `pc_set_dynamic_options` (`towncrier.botActions`, grouped `Group / Name` labels mapped to action IDs), optional JSON args, and live TownCrier `DeckVisual` tile updates.

### Changed
- **Eliminated Per-Bot Action Palette Flood (`v0.6.0`)**: Stopped registering individual `Bot: <Name>` entries into PoundControl's action palette via `pc_register_actions` (installed TownCrier plugin actions such as CrowdDJ continue registering directly), while preserving visual rendering and press dispatch for legacy `...wasm.bot.<id>` deck tiles.
