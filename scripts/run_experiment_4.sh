#!/bin/bash
# E4, Figures 8 and 9: good-case latency and communication
# Exit immediately if any command returns a non-zero status
set -e
# Switch to the repository root directory (parent of this script's directory)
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

# extract: parse replica logs in WORK_DIR/var/log for heights 10..59 (stop-height is exclusive)
#          using EXPERIMENT_DIR/conf.json; forwards any extra flags via "$@"
extract() {
    # Invoke the Python performance data extractor with the configured height range and extra args
    python3 ./scripts/common/getPerformanceData.py "$EXPERIMENT_DIR/conf.json" \
        "$WORK_DIR/var/log" --start-height 10 --stop-height 60 "$@"
}

# run_once: start 16 replicas, send the client workload, poll until samples and counters complete, then stop replicas
run_once() {
    # Log replica startup phase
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

    # Wait 5 seconds for all replica processes to initialize
    sleep 5
    # pid: each replica PID; kill -0 checks that the process is still alive without signaling it
    for pid in "${PIDS[@]}"; do kill -0 "$pid"; done

    # Log client workload submission phase
    echo "[Start Client] send the workload"
    # Run client (id=100, type=1 write-batch, batchSize=500, payload="a", batches=5) and log output
    "$WORK_DIR/bin/client" 100 1 500 a 5 >> "$WORK_DIR/client.log" 2>&1

    # Log evaluation polling phase
    echo "[Run] Evaluation in progress..."
    # Poll extract --check until block samples (heights 10..59) and communication counters are complete
    until extract --check; do
        # STATUS: exit code of extract --check (1 = incomplete samples, other = error)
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

# RESULTS: array storing the final metric summary string for each protocol
RESULTS=()
# Run two protocols in same order
# PROTOCOL: name of the protocol currently being evaluated
for PROTOCOL in HumBird2 DispersedSimplex; do
    echo
    echo "===== Evaluate $PROTOCOL ====="

    # EXPERIMENT_DIR: path to the failure-free config directory for PROTOCOL
    EXPERIMENT_DIR="./experiments/failure_free/$PROTOCOL"
    # WORK_DIR: isolated temporary directory for this protocol's binaries, config, and logs
    WORK_DIR=$(mktemp -d)
    # Log the active experiment directory and log output location
    echo "[Configuration] $EXPERIMENT_DIR, logs: $WORK_DIR/var/log"
    # Create directories for staged binaries and their etc configuration
    mkdir -p "$WORK_DIR/bin/etc"
    # Copy prebuilt server and client binaries into WORK_DIR/bin
    cp ./server ./client "$WORK_DIR/bin/"
    # Symlink cryptographic keys from the repository into WORK_DIR/bin/etc/key
    ln -s "$PWD/etc/key" "$WORK_DIR/bin/etc/key"
    # Copy the protocol's conf.json where the staged binaries expect it
    cp "$EXPERIMENT_DIR/conf.json" "$WORK_DIR/bin/etc/conf.json"

    # attempt: retry counter allowing up to 3 timed attempts per protocol
    for attempt in 1 2 3; do
        # Create a fresh log directory for this attempt
        mkdir -p "$WORK_DIR/var/log"
        # Run run_once in a child shell with TIMEOUT (SIGKILL 5s after SIGTERM); stop retrying on success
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

    # RESULT: extracted performance metrics string for PROTOCOL
    RESULT=$(extract)
    # Append RESULT to the RESULTS array
    RESULTS+=("$RESULT")
done

# Print results side by side
echo
echo "===== Result ====="
echo "[E4] ${RESULTS[0]} | ${RESULTS[1]}"
