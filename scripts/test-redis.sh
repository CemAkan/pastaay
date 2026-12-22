#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
for tool in redis-server redis-cli go; do
    command -v "$tool" >/dev/null || { echo "Missing $tool" >&2; exit 1; }
done
work=$(mktemp -d /tmp/pastaay-redis.XXXXXXXX)
sock=$work/redis.sock
redis-server --port 0 --unixsocket "$sock" --unixsocketperm 700 \
    --dir "$work" --save '' --appendonly no --daemonize no >"$work/server.log" 2>&1 &
pid=$!
cleanup() {
    kill "$pid" 2>/dev/null || true
    wait "$pid" 2>/dev/null || true
    rm -f "$sock" "$work/server.log"
    rmdir "$work"
}
trap cleanup EXIT
trap 'exit 1' INT TERM HUP
for n in $(seq 1 50); do
    if [ -S "$sock" ] && [ "$(redis-cli -s "$sock" ping)" = PONG ]; then
        redis-server --version
        go version
        git rev-parse HEAD
        PASTAAY_TEST_REDIS_SOCKET="$sock" go test -race -count=1 -v -run '^TestLiveRedisDispatch$' ./pkg/redischaos
        exit 0
    fi
    kill -0 "$pid" 2>/dev/null || break
    sleep 0.1
done
cat "$work/server.log" >&2
exit 1
