# PoundControl-TownCrier

Sandboxed WebAssembly (`wasip1/wasm`) plugin for [PoundControl](https://github.com/mrpoundsign/PoundControl) that turns [TownCrier](https://github.com/mrpoundsign/TownCrier) neural TTS, Panic Mute, Bot Actions, and installed TownCrier plugins (such as CrowdDJ) into first-class buttons and dials.

## Installation

Install directly from **PoundControl → Settings → Plugins → Curated Plugins** (1-click install & SHA-256 verified updates via [`PoundControl-Plugins`](https://github.com/mrpoundsign/PoundControl-Plugins)).

## Building from Source

```bash
./build.sh lint
./build.sh wasm
```

This outputs `build/bin/poundcontrol-towncrier.wasm`.
