#!/bin/bash
# E4, Figures 8 and 9: good-case latency and communication
set -e
cd "$(dirname "$0")/.."

# set running time
SLEEP_TIME=${1:-120}
if [ "$#" -gt 1 ] || [[ ! $SLEEP_TIME =~ ^[1-9][0-9]*$ ]]; then
    echo "Usage: $0 [waiting time in seconds]"
    exit 1
fi

RESULTS=()
for PROTOCOL in HumBird2 DispersedSimplex; do
    echo
    echo "===== Evaluate $PROTOCOL ====="

    # prepare work directory
    EXPERIMENT_DIR="./experiments/failure_free/$PROTOCOL"
    WORK_DIR=$(mktemp -d)
    echo "[Configuration] $EXPERIMENT_DIR, logs: $WORK_DIR/var/log"
    mkdir -p "$WORK_DIR/bin/etc"
    cp ./server ./client "$WORK_DIR/bin/"
    ln -s "$PWD/etc/key" "$WORK_DIR/bin/etc/key"
    cp "$EXPERIMENT_DIR/conf.json" "$WORK_DIR/bin/etc/conf.json"

    # start 16 servers
    echo "[Start Server] start 16 replicas"
    PIDS=()
    trap 'kill "${PIDS[@]}" 2>/dev/null || true' EXIT
    for ((i=0; i < 16; i++)); do
        "$WORK_DIR/bin/server" "$i" >> "$WORK_DIR/server-$i.log" 2>&1 &
        PIDS+=($!)
    done
    sleep 5
    for pid in "${PIDS[@]}"; do kill -0 "$pid"; done

    echo "[Start Client] send the workload"
    "$WORK_DIR/bin/client" 100 1 500 a 5 >> "$WORK_DIR/client.log" 2>&1

    echo "[Run] Evaluation in progress..."
    sleep "$SLEEP_TIME"

    echo "[Stop] stop the replicas"
    kill "${PIDS[@]}"
    wait
    trap - EXIT
    unlink "$WORK_DIR/bin/server"
    unlink "$WORK_DIR/bin/client"

    # collect results
    RESULT=$(python3 ./scripts/common/getPerformanceData.py "$EXPERIMENT_DIR/conf.json" "$WORK_DIR/var/log" \
        --start-height 9 --stop-height 71)
    RESULTS+=("$RESULT")
done

echo
echo "===== Result ====="
echo "[E4] ${RESULTS[0]} | ${RESULTS[1]}"
