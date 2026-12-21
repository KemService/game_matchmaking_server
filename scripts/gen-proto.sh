#!/usr/bin/env bash
# Sinh code Go từ proto/user_auth.proto vào internal/userauthpb.
# Dùng protoc trên máy nếu có; nếu không, chạy protoc trong container Docker.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

GO_BIN=""
if command -v go >/dev/null 2>&1; then
  GO_BIN="go"
elif command -v go.exe >/dev/null 2>&1; then
  GO_BIN="go.exe"
fi

if [ -n "$GO_BIN" ]; then
  GOPATH_BIN="$("$GO_BIN" env GOPATH)/bin"
  # Trong WSL, GOPATH của Go trên Windows có dạng C:\Users\...
  if command -v wslpath >/dev/null 2>&1 && [[ "$GOPATH_BIN" == [A-Za-z]:* ]]; then
    GOPATH_BIN="$(wslpath -u "$GOPATH_BIN")"
  fi
  export PATH="$PATH:$GOPATH_BIN"
fi
if [ -d "$HOME/go/bin" ]; then
  export PATH="$PATH:$HOME/go/bin"
fi

OUT_DIR="internal/userauthpb"
PROTO_FILE="proto/user_auth.proto"
mkdir -p "$OUT_DIR"

have() {
  command -v "$1" >/dev/null 2>&1 || command -v "$1.exe" >/dev/null 2>&1
}

PROTOC=""
if command -v protoc >/dev/null 2>&1; then
  PROTOC="protoc"
elif command -v protoc.exe >/dev/null 2>&1; then
  PROTOC="protoc.exe"
fi

generate_local() {
  "$PROTOC" \
    --go_out=. --go_opt=module=github.com/KemNetServices/game_matchmaking_server \
    --go-grpc_out=. --go-grpc_opt=module=github.com/KemNetServices/game_matchmaking_server \
    "$PROTO_FILE"
}

generate_docker() {
  local image="golang:1.24"
  local mount="$ROOT"
  if command -v wslpath >/dev/null 2>&1 && [[ "$ROOT" == /mnt/* ]]; then
    mount="$(wslpath -w "$ROOT")"
  elif command -v cygpath >/dev/null 2>&1; then
    mount="$(cygpath -w "$ROOT")"
  fi
  docker run --rm \
    -v "$mount:/workspace" \
    -w /workspace \
    "$image" \
    bash -c '
      set -euo pipefail
      apt-get update >/dev/null
      apt-get install -y --no-install-recommends protobuf-compiler >/dev/null
      go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.12
      go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.6.2
      protoc \
        --go_out=. --go_opt=module=github.com/KemNetServices/game_matchmaking_server \
        --go-grpc_out=. --go-grpc_opt=module=github.com/KemNetServices/game_matchmaking_server \
        proto/user_auth.proto
    '
}

if [ -n "$PROTOC" ] && have protoc-gen-go && have protoc-gen-go-grpc; then
  generate_local
elif command -v docker >/dev/null 2>&1; then
  echo "protoc hoac plugin Go khong co tren may; sinh code trong container Docker."
  generate_docker
else
  echo "Can protoc, protoc-gen-go va protoc-gen-go-grpc, hoac Docker." >&2
  exit 1
fi

echo "Da sinh code protobuf vao $OUT_DIR"
