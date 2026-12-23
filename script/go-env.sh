ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"
export PATH="$ROOT/.tooling/go/bin:$PATH"
export GOCACHE="$ROOT/.tooling/go-cache" GOPATH="$ROOT/.tooling/gopath" GOTELEMETRY=off
mkdir -p dist .tooling
