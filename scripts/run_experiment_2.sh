#!/bin/bash
# E2, Figure 6: throughput with two failures
set -e
cd "$(dirname "$0")/.."

# Timeout per attempt (seconds)
TIMEOUT=${1:-180}

if [ "$#" -gt 1 ] || [[ ! $TIMEOUT =~ ^[1-9][0-9]*$ ]]; then
    echo "Usage: $0 [timeout in seconds]"
    exit 1
fi

# Sample heights 10 through 40
extract() {
    python3 ./scripts/common/getPerformanceData.py "$EXPERIMENT_DIR/conf.json" \
        "$WORK_DIR/var/log" --start-height 10 --stop-height 41 "$@"
}

run_once() {
    echo "[Start Server] start 5 replicas"
    PIDS=()
    trap 'kill "${PIDS[@]}" 2>/dev/null || true; wait' EXIT
    for ((i = 0; i < 5; i++)); do
        "$WORK_DIR/bin/server" "$i" >> "$WORK_DIR/server-$i.log" 2>&1 &
        PIDS+=($!)
    done

    # Check that all replica processes are running
    sleep 5
    for pid in "${PIDS[@]}"; do kill -0 "$pid"; done

    # Send five batches of 5000 requests
    echo "[Start Client] send the workload"
    "$WORK_DIR/bin/client" 100 1 5000 a 5 >> "$WORK_DIR/client.log" 2>&1

    # Wait for samples from active replicas 0, 2, and 4
    echo "[Run] Evaluation in progress..."
    until extract --check; do
        STATUS=$?
        # Poll again only for incomplete samples
        if [ "$STATUS" -ne 1 ]; then exit "$STATUS"; fi
        sleep 1
    done
    echo "[Stop] stop the replicas"
}

# Export functions and settings for the child shell
export -f run_once extract
export WORK_DIR EXPERIMENT_DIR
trap 'exit 130' INT

RESULTS=()
for PROTOCOL in HB1-Asym SRR-ST; do
    echo
    echo "===== Evaluate $PROTOCOL ====="

    # Prepare work directory
    EXPERIMENT_DIR="./experiments/failure-tps/$PROTOCOL"
    WORK_DIR=$(mktemp -d)
    echo "[Configuration] $EXPERIMENT_DIR, logs: $WORK_DIR/var/log"
    mkdir -p "$WORK_DIR/bin/etc"
    cp ./server ./client "$WORK_DIR/bin/"
    ln -s "$PWD/etc/key" "$WORK_DIR/bin/etc/key"
    cp "$EXPERIMENT_DIR/conf.json" "$WORK_DIR/bin/etc/conf.json"

    # Allow up to three timed attempts per protocol
    for attempt in 1 2 3; do
        mkdir -p "$WORK_DIR/var/log"
        timeout -k 5s "$TIMEOUT" bash -ec run_once && break
        STATUS=$?
        REASON="exit $STATUS"
        if [ "$STATUS" -eq 124 ]; then REASON="timeout after ${TIMEOUT}s"; fi
        echo "[Error] $PROTOCOL, attempt $attempt/3 failed ($REASON)" >&2

        # Keep failed samples out of the results
        mv "$WORK_DIR/var/log" "$WORK_DIR/failed-$attempt"
        if [ "$attempt" -eq 3 ]; then exit "$STATUS"; fi
    done

    unlink "$WORK_DIR/bin/server"
    unlink "$WORK_DIR/bin/client"

    # Collect results
    RESULT=$(extract)
    RESULTS+=("$RESULT")
done

echo
echo "===== Result ====="
echo "[E2] ${RESULTS[0]} | ${RESULTS[1]}"
