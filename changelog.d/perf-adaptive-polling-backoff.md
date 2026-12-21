### Changed
- Replaced the fixed 500ms polling loop with adaptive polling: 1s while online with mounted slots, 5s while online with no mounted slots, and exponential offline backoff (`2s → 5s → 10s → 15s`).
- Throttled `/api/actions` polling to every 10th online tick when no dynamic plugin or bot action slots are mounted (while still refreshing immediately on start, settings changes, manual refresh, and initial sync).

### Fixed
- Skipped calling `/api/actions` when `/api/status` has already failed so offline TownCrier instances no longer double-poll every cycle.
