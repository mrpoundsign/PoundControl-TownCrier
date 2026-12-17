#!/usr/bin/env bash
set -euo pipefail

TARGET="${1:-all}"
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
VERSION="${VERSION:-0.6.0}"

for dir in "$HOME/.local/bin" "$HOME/go/bin" "/usr/local/go/bin" "$HOME/.asdf/shims" "$HOME/.asdf/bin" "/home/linuxbrew/.linuxbrew/bin" "/home/linuxbrew/.linuxbrew/sbin"; do
    if [ -d "$dir" ] && [[ ":$PATH:" != *":$dir:"* ]]; then
        export PATH="$dir:$PATH"
    fi
done

run_lint() {
    echo "==> go fix -diff ./..."
    diff_out="$(GOOS=wasip1 GOARCH=wasm CGO_ENABLED=0 go fix -diff ./...)"
    if [[ -n "$diff_out" ]]; then
        echo "$diff_out"
        exit 1
    fi
    echo "==> go vet ./..."
    GOOS=wasip1 GOARCH=wasm CGO_ENABLED=0 go vet ./...
    if command -v golangci-lint-v2 >/dev/null 2>&1; then
        echo "==> golangci-lint-v2 run ./..."
        GOOS=wasip1 GOARCH=wasm CGO_ENABLED=0 golangci-lint-v2 run ./...
    fi
}

run_wasm() {
    mkdir -p "$ROOT_DIR/build/bin"
    local norm_ver="${VERSION#v}"
    local ldflags="-s -w -X main.PluginVersion=${norm_ver}"
    echo "==> Building build/bin/poundcontrol-towncrier.wasm v${norm_ver} (wasip1/wasm reactor)..."
    GOOS=wasip1 GOARCH=wasm CGO_ENABLED=0 go build -buildmode=c-shared -trimpath -ldflags="$ldflags" -o "$ROOT_DIR/build/bin/poundcontrol-towncrier.wasm" .
    ls -lh "$ROOT_DIR/build/bin/poundcontrol-towncrier.wasm"
}

case "$TARGET" in
    lint) run_lint ;;
    wasm) run_wasm ;;
    all)
        run_lint
        run_wasm
        ;;
    *)
        echo "Usage: $0 [all|lint|wasm]" >&2
        exit 1
        ;;
esac
