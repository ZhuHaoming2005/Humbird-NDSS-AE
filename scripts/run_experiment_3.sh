#!/bin/bash
# E3, Figure 7: average latency with two failures
# Exit immediately if any command returns a non-zero status
set -e
# Switch to the repository root directory (parent of this script's directory)
cd "$(dirname "$0")/.."

# TIMEOUT: max seconds allowed per attempt (1st CLI arg, defaults to 150)
TIMEOUT=${1:-150}
# RUNS: number of seeded runs per protocol (2nd CLI arg, defaults to 60)
RUNS=${2:-60}
# TARGET_ROUND: consensus round to sample starting from height 7 (3rd CLI arg, defaults to 1)
TARGET_ROUND=${3:-1}

# Validate CLI args: allow at most 3 arguments, all must be positive integers
if [ "$#" -gt 3 ] || [[ ! $TIMEOUT =~ ^[1-9][0-9]*$ ]] ||
   [[ ! $RUNS =~ ^[1-9][0-9]*$ || ! $TARGET_ROUND =~ ^[1-9][0-9]*$ ]]; then
    # Print usage message with the script name ($0) and optional parameters
    echo "Usage: $0 [timeout in seconds] [runs] [target round]"
    # Exit with error status 1 on invalid arguments
    exit 1
fi

# run_once: start 5 replicas, send the client workload, poll until TARGET_ROUND is logged, then stop replicas
run_once() {
    # Log replica startup phase
    echo "[Start Server] start 5 replicas"
    # PIDS: array storing background process IDs of all launched replica servers
    PIDS=()
    # Ensure all replica processes are killed and reaped whenever run_once exits
    trap 'kill "${PIDS[@]}" 2>/dev/null || true; wait' EXIT
    # i: loop index representing replica ID (0 through 4)
    for ((i = 0; i < 5; i++)); do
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
    # Run client (id=100, type=1 write-batch, batchSize=5000, payload="a", batches=5) and log output
    "$WORK_DIR/bin/client" 100 1 5000 a 5 >> "$WORK_DIR/client.log" 2>&1

    # Log evaluation polling phase
    echo "[Run] Evaluation in progress..."
    # Poll the Python extractor until each active replica logs TARGET_ROUND for this single run
    until python3 ./scripts/common/getPerformanceData.py "$EXPERIMENT_DIR/conf.json" \
        "$WORK_DIR/var/log" --target-round "$TARGET_ROUND" --check --runs 1; do
        # STATUS: exit code of the extractor check (1 = incomplete samples, other = error)
        STATUS=$?
        # Exit immediately on unexpected errors; continue polling only when STATUS is 1
        if [ "$STATUS" -ne 1 ]; then exit "$STATUS"; fi
        # Wait 1 second before the next poll
        sleep 1
    done
    # Log shutdown phase (EXIT trap terminates the replica processes)
    echo "[Stop] stop the replicas"
}

# Export run_once so child bash shells spawned by timeout can call it
export -f run_once
# Export WORK_DIR, EXPERIMENT_DIR, and TARGET_ROUND for access inside the child shell
export WORK_DIR EXPERIMENT_DIR TARGET_ROUND
# Exit with standard SIGINT code (130) if interrupted via Ctrl+C
trap 'exit 130' INT

# RESULTS: array storing the final metric summary string for each protocol
RESULTS=()
# Run two protocols in same order
# PROTOCOL: name of the protocol currently being evaluated
for PROTOCOL in HB1-Asym SRR-ST; do
    echo
    echo "===== Evaluate $PROTOCOL ====="

    # EXPERIMENT_DIR: path to the failure-expected-latency config directory for PROTOCOL
    EXPERIMENT_DIR="./experiments/failure-exp-lat/$PROTOCOL"
    # WORK_DIR: isolated temporary directory for this protocol's binaries, runs, and merged logs
    WORK_DIR=$(mktemp -d)
    # Log the active experiment directory and merged results directory
    echo "[Configuration] $EXPERIMENT_DIR, logs: $WORK_DIR/results"
    # Create directories for staged binaries, config, and aggregated per-run evaluation logs
    mkdir -p "$WORK_DIR/bin/etc" "$WORK_DIR/results"
    # Copy prebuilt server and client binaries into WORK_DIR/bin
    cp ./server ./client "$WORK_DIR/bin/"
    # Symlink cryptographic keys from the repository into WORK_DIR/bin/etc/key
    ln -s "$PWD/etc/key" "$WORK_DIR/bin/etc/key"

    # run: 1-based run index; each run uses leaderRandSeed = run - 1
    for ((run = 1; run <= RUNS; run++)); do
        # Log current run progress
        echo "[Run] $run/$RUNS"
        # Replace leaderRandSeed in conf.json with (run - 1) and write the runtime config
        sed -E "s/(\"leaderRandSeed\" *: *)[0-9]+/\1$((run - 1))/" \
            "$EXPERIMENT_DIR/conf.json" > "$WORK_DIR/bin/etc/conf.json"

        # attempt: retry counter allowing up to 3 timed attempts for the same leader seed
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
            echo "[Error] $PROTOCOL run $run, attempt $attempt/3 failed ($REASON)" >&2

            # Move failed attempt logs aside so they do not mix with future attempts or results
            mv "$WORK_DIR/var/log" "$WORK_DIR/failed-$run-$attempt"
            # Exit the script if the 3rd and final attempt failed
            if [ "$attempt" -eq 3 ]; then exit "$STATUS"; fi
        done

        # Preserve this successful run's logs under run-<run>
        mv "$WORK_DIR/var/log" "$WORK_DIR/run-$run"
        # log: full path to each evaluation log file (*_Eva.log) produced by this run
        for log in "$WORK_DIR/run-$run"/*/*_Eva.log; do
            # file: relative log path under run-<run> (e.g., <replica>/<name>_Eva.log)
            file=${log#"$WORK_DIR/run-$run/"}
            # Ensure the matching subdirectory exists under WORK_DIR/results
            mkdir -p "$WORK_DIR/results/${file%/*}"
            # line: each complete newline-terminated line read verbatim from log
            while IFS= read -r line; do
                # Append the complete line to the aggregated log file in seed order
                printf '%s\n' "$line"
            done < "$log" >> "$WORK_DIR/results/$file"
        done
    done
    # Remove temporary binary copies after all runs complete
    unlink "$WORK_DIR/bin/server"
    unlink "$WORK_DIR/bin/client"

    # RESULT: aggregated latency metrics across all RUNS for PROTOCOL
    RESULT=$(python3 ./scripts/common/getPerformanceData.py "$EXPERIMENT_DIR/conf.json" \
        "$WORK_DIR/results" --target-round "$TARGET_ROUND" --runs "$RUNS")
    # Append RESULT to the RESULTS array
    RESULTS+=("$RESULT")
done

# Print results side by side
echo
echo "===== Result ====="
echo "[E3] ${RESULTS[0]} | ${RESULTS[1]}"
