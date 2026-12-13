#!/bin/bash
# E3, Figure 7: average latency with two failures
set -e
cd "$(dirname "$0")/.."

# Timeout per attempt (seconds)
TIMEOUT=${1:-150}
# Runs per protocol
RUNS=${2:-60}
# Round to sample from height 7
TARGET_ROUND=${3:-1}

if [ "$#" -gt 3 ] || [[ ! $TIMEOUT =~ ^[1-9][0-9]*$ ]] ||
   [[ ! $RUNS =~ ^[1-9][0-9]*$ || ! $TARGET_ROUND =~ ^[1-9][0-9]*$ ]]; then
    echo "Usage: $0 [timeout in seconds] [runs] [target round]"
    exit 1
fi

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

    # Wait for the target round on each active replica
    echo "[Run] Evaluation in progress..."
    until python3 ./scripts/common/getPerformanceData.py "$EXPERIMENT_DIR/conf.json" \
        "$WORK_DIR/var/log" --target-round "$TARGET_ROUND" --check --runs 1; do
        STATUS=$?
        # Poll again only for incomplete samples
        if [ "$STATUS" -ne 1 ]; then exit "$STATUS"; fi
        sleep 1
    done
    echo "[Stop] stop the replicas"
}

# Export functions and settings for the child shell
export -f run_once
export WORK_DIR EXPERIMENT_DIR TARGET_ROUND
trap 'exit 130' INT

RESULTS=()
for PROTOCOL in HB1-Asym SRR-ST; do
    echo
    echo "===== Evaluate $PROTOCOL ====="

    # Prepare work directory
    EXPERIMENT_DIR="./experiments/failure-exp-lat/$PROTOCOL"
    WORK_DIR=$(mktemp -d)
    echo "[Configuration] $EXPERIMENT_DIR, logs: $WORK_DIR/results"
    mkdir -p "$WORK_DIR/bin/etc" "$WORK_DIR/results"
    cp ./server ./client "$WORK_DIR/bin/"
    ln -s "$PWD/etc/key" "$WORK_DIR/bin/etc/key"

    # Use a different leader seed for each run
    for ((run = 1; run <= RUNS; run++)); do
        echo "[Run] $run/$RUNS"
        sed -E "s/(\"leaderRandSeed\" *: *)[0-9]+/\1$((run - 1))/" \
            "$EXPERIMENT_DIR/conf.json" > "$WORK_DIR/bin/etc/conf.json"

        # Allow up to three timed attempts with the same leader seed
        for attempt in 1 2 3; do
            mkdir -p "$WORK_DIR/var/log"
            timeout -k 5s "$TIMEOUT" bash -ec run_once && break
            STATUS=$?
            REASON="exit $STATUS"
            if [ "$STATUS" -eq 124 ]; then REASON="timeout after ${TIMEOUT}s"; fi
            echo "[Error] $PROTOCOL run $run, attempt $attempt/3 failed ($REASON)" >&2

            # Keep failed samples out of the results
            mv "$WORK_DIR/var/log" "$WORK_DIR/failed-$run-$attempt"
            if [ "$attempt" -eq 3 ]; then exit "$STATUS"; fi
        done

        # Merge complete lines from successful runs in seed order
        mv "$WORK_DIR/var/log" "$WORK_DIR/run-$run"
        for log in "$WORK_DIR/run-$run"/*/*_Eva.log; do
            file=${log#"$WORK_DIR/run-$run/"}
            mkdir -p "$WORK_DIR/results/${file%/*}"
            while IFS= read -r line; do
                printf '%s\n' "$line"
            done < "$log" >> "$WORK_DIR/results/$file"
        done
    done
    unlink "$WORK_DIR/bin/server"
    unlink "$WORK_DIR/bin/client"

    # Collect results
    RESULT=$(python3 ./scripts/common/getPerformanceData.py "$EXPERIMENT_DIR/conf.json" \
        "$WORK_DIR/results" --target-round "$TARGET_ROUND" --runs "$RUNS")
    RESULTS+=("$RESULT")
done

echo
echo "===== Result ====="
echo "[E3] ${RESULTS[0]} | ${RESULTS[1]}"
