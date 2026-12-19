#!/bin/bash
# E4.2: compare failure-free throughput of HumBird-2 and DispersedSimplex.
#
# Workflow
# ├── Create results/experiment_4_2/YYYYMMDD_HHMMSS/ for HumBird-2 and DispersedSimplex.
# ├── HumBird2
# │   ├── Prepare a protocol directory with local binaries, conf_2.json, and a key symlink.
# │   ├── Start 16 replicas and wait 5 seconds.
# │   ├── Run the client to submit the workload.
# │   ├── Check once per second whether all 16 replicas have finalized
# │   │   a block at height 60 or higher.
# │   ├── Stop the replicas and remove the binary copies.
# │   └── Compute mean throughput across all 16 replicas for blocks at heights 10–59.
# ├── DispersedSimplex
# │   └── Repeat the same steps in a separate protocol directory.
# └── Print both protocols' results side by side.
#


# Exit immediately if any command returns a non-zero status
set -e
# Switch to parent of this script's directory (i.e., the repository root directory)
cd "$(dirname "$0")/.."

# TIMEOUT: max seconds allowed per attempt (1st CLI arg, defaults to 120)
TIMEOUT=${1:-120}

# Validate CLI args: allow at most 1 argument, and require TIMEOUT to be a positive integer
if [ "$#" -gt 1 ] || [[ ! $TIMEOUT =~ ^[1-9][0-9]*$ ]]; then
    # Print usage message with the script name ($0) and optional timeout parameter
    echo "Usage: $0 [timeout in seconds]"
    # Exit with error status 1 on invalid arguments
    exit 1
fi

# extract:
# read logs for blocks at heights 10–59, excluding the block at height 60
# using EXPERIMENT_DIR/conf_2.json; forwards any extra flags via "$@"
extract() {
    # Invoke the Python performance data extractor with the configured height range and extra args
    # --throughput selects tx/s instead of the latency and bytes reported by E4.
    # During polling, "$@" supplies --check to test log completeness only.
    # After shutdown, extract runs without --check and prints the mean rate.
    python3 ./scripts/common/getPerformanceData.py "$EXPERIMENT_DIR/conf_2.json" \
        "$WORK_DIR/var/log" --start-height 10 --stop-height 60 --throughput "$@"
}

# run_once:
# start 16 replicas, send the client workload,
# wait for the required block records, then stop replicas
run_once() {
    echo "[Start Server] start 16 replicas"

    # PIDS: array storing background process IDs of all launched replica servers
    PIDS=()
    # Ensure all replica processes are killed and reaped whenever run_once exits
    trap 'kill "${PIDS[@]}" 2>/dev/null || true; wait' EXIT

    # i: loop index representing replica ID (0 through 15)
    for ((i = 0; i < 16; i++)); do
        # Launch replica i in the background, appending stdout and stderr to its log file
        "$WORK_DIR/bin/server" "$i" >> "$WORK_DIR/server-$i.log" 2>&1 &
        # Append the PID ($!) of the newly started replica to PIDS
        PIDS+=($!)
    done

    echo "[Wait] 5 seconds for replicas to initialize"
    sleep 5
    # pid: each replica PID; kill -0 checks that the process is still alive without signaling it
    for pid in "${PIDS[@]}"; do kill -0 "$pid"; done

    echo "[Start Client] send the workload"
    # Run client (id=100, type=1 write-batch, batchSize=5000, payload="a", batches=5) and log output
    "$WORK_DIR/bin/client" 100 1 5000 a 5 >> "$WORK_DIR/client.log" 2>&1

    echo "[Run] Evaluation in progress..."
    # Wait until all 16 replicas have logged every block at heights 10–59
    # and finalized a block at height 60 or higher.
    until extract --check; do
        # STATUS: exit code of extract --check (1 = more log records needed, other = error)
        STATUS=$?
        # Exit immediately on unexpected errors; continue polling only when STATUS is 1
        if [ "$STATUS" -ne 1 ]; then exit "$STATUS"; fi
        # Wait 1 second before the next poll
        sleep 1
    done

    # Log shutdown phase (EXIT trap terminates the replica processes)
    echo "[Stop] stop the replicas"
}

# Export run_once and extract so child bash shells spawned by timeout can call them
export -f run_once extract
# Export WORK_DIR and EXPERIMENT_DIR for access inside the child shell
export WORK_DIR EXPERIMENT_DIR
# Exit with standard SIGINT code (130) if interrupted via Ctrl+C
trap 'exit 130' INT

# Create one run directory shared by both protocols and print its path.
create_run_dir() {
    # Keep all runs of this experiment under the same parent directory.
    # Keep throughput logs separate from the original E4 latency and bandwidth logs.
    local base="./results/experiment_4_2" timestamp dir index=1
    mkdir -p "$base" || return 1

    # Use the local start time as the directory name, e.g. 20261217_153000.
    timestamp=$(date +%Y%m%d_%H%M%S) || return 1
    dir="$base/$timestamp"

    # Reserve a new directory with owner-only access. Without -p, mkdir
    # fails if another invocation has already claimed the same name.
    while ! mkdir -m 700 "$dir" 2>/dev/null; do
        # Stop on errors other than an existing run directory.
        if [ ! -d "$dir" ]; then
            echo "Cannot create run directory: $dir" >&2
            return 1
        fi

        # For runs started in the same second, try suffixes _2, _3, etc.
        index=$((index + 1))
        dir="${base}/${timestamp}_$index"
    done

    # The caller captures stdout in RUN_DIR before starting either protocol.
    echo "$dir"
}

RUN_DIR=$(create_run_dir)

# RESULTS: array storing the final metric summary string for each protocol
RESULTS=()

# Run two protocols in same order
# PROTOCOL: name of the protocol currently being evaluated
for PROTOCOL in HumBird2 DispersedSimplex; do
    echo
    echo "===== Evaluate $PROTOCOL ====="

    # EXPERIMENT_DIR: path to the failure-free config directory for PROTOCOL
    EXPERIMENT_DIR="./experiments/failure_free/$PROTOCOL"
    # WORK_DIR: isolated directory for this protocol's binaries, config, and logs
    WORK_DIR="$RUN_DIR/$PROTOCOL"

    echo "[Configuration] $EXPERIMENT_DIR/conf_2.json, logs: $WORK_DIR/var/log"
    # Create directories for staged binaries and their etc configuration
    mkdir -p "$WORK_DIR/bin/etc"
    # Copy prebuilt server and client binaries into WORK_DIR/bin
    cp ./server ./client "$WORK_DIR/bin/"
    # Symlink cryptographic keys from the repository into WORK_DIR/bin/etc/key
    ln -s "$PWD/etc/key" "$WORK_DIR/bin/etc/key"
    # Stage the throughput configuration under the filename expected by the binaries.
    # The Go binaries always open bin/etc/conf.json. Rename only this copy
    # so the original E4 configuration remains available for run_experiment_4.sh.
    cp "$EXPERIMENT_DIR/conf_2.json" "$WORK_DIR/bin/etc/conf.json"

    # attempt: retry counter allowing up to 3 timed attempts per protocol
    for attempt in 1 2 3; do
        # Create a fresh log directory for this attempt
        mkdir -p "$WORK_DIR/var/log"
        # Run run_once in a child shell with TIMEOUT (SIGKILL 5s after SIGTERM); break the for loop if success
        timeout -k 5s "$TIMEOUT" bash -ec run_once && break
        # STATUS: non-zero exit code from timeout/run_once
        STATUS=$?
        # REASON: human-readable failure description defaulting to the exit code
        REASON="exit $STATUS"
        # Exit code 124 from timeout indicates the attempt exceeded TIMEOUT
        if [ "$STATUS" -eq 124 ]; then REASON="timeout after ${TIMEOUT}s"; fi
        # Print failure details to stderr
        echo "[Error] $PROTOCOL, attempt $attempt/3 failed ($REASON)" >&2

        # Move failed attempt logs aside so they do not mix with future attempts or results
        mv "$WORK_DIR/var/log" "$WORK_DIR/failed-$attempt"
        # Exit the script if the 3rd and final attempt failed
        if [ "$attempt" -eq 3 ]; then exit "$STATUS"; fi
    done

    # Remove temporary binary copies after a successful run
    unlink "$WORK_DIR/bin/server"
    unlink "$WORK_DIR/bin/client"

    # RESULT: extracted performance metrics string for the current PROTOCOL
    # Python computes one rate per replica and returns their mean in tx/s.
    RESULT=$(extract)

    # Append RESULT to the RESULTS array
    RESULTS+=("$RESULT")
done

# Print mean throughput (tx/s) for both protocols
echo
echo "===== Result ====="
echo "[E4.2] ${RESULTS[0]} | ${RESULTS[1]}"
