if [ -n "${BASH_SOURCE[0]:-}" ]; then
  _CLIPBRIDGE_SRC="${BASH_SOURCE[0]}"
else
  eval '_CLIPBRIDGE_SRC="${(%):-%x}"'
fi
ROOT="$(cd "$(dirname "$_CLIPBRIDGE_SRC")/.." && pwd)"
unset _CLIPBRIDGE_SRC
cd "$ROOT"
export PATH="$ROOT/.tooling/go/bin:$ROOT/.tooling/kotlinc/bin:$PATH"
export GOCACHE="$ROOT/.tooling/go-cache" GOPATH="$ROOT/.tooling/gopath" GOTELEMETRY=off
mkdir -p dist .tooling
