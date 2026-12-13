#!/bin/bash
set -euo pipefail

cd "$(dirname "$0")/.."
export GO111MODULE=on GOWORK=off

case "${1:-}" in
    --offline)
        export GOPROXY=off GOTOOLCHAIN=local
        mode=vendor
        echo "Building offline from vendor/"
        ;;
    "")
        mode=readonly
        echo "Downloading Go module dependencies..."
        go mod download
        ;;
    *)
        echo "Usage: $0 [--offline]" >&2
        exit 2
        ;;
esac

for name in ecdsagen server client; do
    echo "Building $name..."
    go build -mod="$mode" -o "./$name" "./src/main/$name.go"
done

echo "Generating experiment keys for IDs 0 through 100..."
./ecdsagen 0 100
echo "Build complete: ecdsagen, server, client"
