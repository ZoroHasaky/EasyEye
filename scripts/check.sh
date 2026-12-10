#!/usr/bin/env bash
# 本地运行与 CI 相同的检查。用法：bash scripts/check.sh [server|web|android]...
# Windows 上需要 Git Bash；Android 检查需要 JAVA_HOME 指向 JDK 17 及以上。
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
targets=("$@")
[[ ${#targets[@]} -eq 0 ]] && targets=(server web android)

for t in "${targets[@]}"; do
  echo "==> $t"
  case "$t" in
    server)
      cd "$root/server"
      go generate ./...
      unformatted="$(gofmt -l .)"
      [[ -z "$unformatted" ]] || { echo "gofmt: $unformatted"; exit 1; }
      go vet ./...
      # -race 需要 cgo，Windows 上通常没有 C 编译器
      if [[ "$(go env CGO_ENABLED)" == "1" ]]; then go test -race ./...; else go test ./...; fi
      ;;
    web)
      cd "$root/web"
      pnpm install --frozen-lockfile
      pnpm gen:api
      pnpm lint
      pnpm typecheck
      pnpm test
      pnpm build
      ;;
    android)
      cd "$root/android"
      ./gradlew --no-daemon testDebugUnitTest lintDebug assembleDebug
      ;;
    *)
      echo "unknown target: $t" >&2
      exit 2
      ;;
  esac
done
echo "all checks passed"
