#!/bin/bash
# E3, Figure 7: average latency with two failures
set -e
cd "$(dirname "$0")/.."

# Timeout per run (seconds)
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

RESULTS=()
for PROTOCOL in HB1-Asym SRR-ST; do
    echo
    echo "===== Evaluate $PROTOCOL ====="

    # prepare work directory
    EXPERIMENT_DIR="./experiments/failure-exp-lat/$PROTOCOL"
    WORK_DIR=$(mktemp -d)
    echo "[Configuration] $EXPERIMENT_DIR, logs: $WORK_DIR/var/log"
    mkdir -p "$WORK_DIR/bin/etc"
    cp ./server ./client "$WORK_DIR/bin/"
    ln -s "$PWD/etc/key" "$WORK_DIR/bin/etc/key"

    # use a different leader seed for each run
    for ((run=1; run <= RUNS; run++)); do
        echo "[Run] $run/$RUNS"
        sed -E "s/(\"leaderRandSeed\" *: *)[0-9]+/\1$((run - 1))/" \
            "$EXPERIMENT_DIR/conf.json" > "$WORK_DIR/bin/etc/conf.json"

        # start 5 servers
        echo "[Start Server] start 5 replicas"
        PIDS=()
        trap 'kill "${PIDS[@]}" 2>/dev/null || true' EXIT
        for ((i=0; i < 5; i++)); do
            "$WORK_DIR/bin/server" "$i" >> "$WORK_DIR/server-$i.log" 2>&1 &
            PIDS+=($!)
        done
        sleep 5
        for pid in "${PIDS[@]}"; do kill -0 "$pid"; done

        echo "[Start Client] send the workload"
        "$WORK_DIR/bin/client" 100 1 5000 a 5 >> "$WORK_DIR/client.log" 2>&1

        # wait for the target round on all active replicas
        echo "[Run] Evaluation in progress..."
        START=$SECONDS
        until python3 ./scripts/common/getPerformanceData.py "$EXPERIMENT_DIR/conf.json" "$WORK_DIR/var/log" \
            --check --runs "$run" --target-round "$TARGET_ROUND"; do
            STATUS=$?
            if [ "$STATUS" -ne 1 ]; then exit "$STATUS"; fi
            if ((SECONDS - START >= TIMEOUT)); then
                echo "[Error] $PROTOCOL run $run: incomplete round $TARGET_ROUND after ${TIMEOUT}s" >&2
                exit 1
            fi
            sleep 1
        done

        echo "[Stop] stop the replicas"
        kill "${PIDS[@]}"
        wait
        trap - EXIT
    done
    unlink "$WORK_DIR/bin/server"
    unlink "$WORK_DIR/bin/client"

    # collect results
    RESULT=$(python3 ./scripts/common/getPerformanceData.py "$EXPERIMENT_DIR/conf.json" "$WORK_DIR/var/log" \
        --runs "$RUNS" --target-round "$TARGET_ROUND")
    RESULTS+=("$RESULT")
done

echo
echo "===== Result ====="
echo "[E3] ${RESULTS[0]} | ${RESULTS[1]}"
