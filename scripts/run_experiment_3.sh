#!/bin/bash
# E3, validate Claim C3 and reproduce the results described in Figure 7: average latency with two failures
#
# Workflow
# ├── Create results/experiment_3/YYYYMMDD_HHMMSS/ for HumBird1 and SRR-ST.
# ├── HumBird1
# │   ├── Prepare a protocol directory with local binaries, config, and a key symlink.
# │   ├── Repeat for each leader seed (60 runs by default).
# │   │   ├── Set leaderRandSeed to the current Unix timestamp in milliseconds.
# │   │   ├── Start 5 replicas with 2 simulated failures.
# │   │   ├── Wait 5 seconds, then run the client to submit the workload.
# │   │   ├── Check every 2 seconds whether all active replicas have logged the target round.
# │   │   └── Stop the replicas, save the run's logs, and merge them in run order.
# │   └── Remove the binary copies and compute average latency across runs.
# ├── SRR-ST
# │   └── Repeat the same steps in a separate protocol directory.
# └── Print both protocols' results side by side.
#


# Exit immediately if any command returns a non-zero status
set -e
# Switch to parent of this script's directory (i.e., the repository root directory)
cd "$(dirname "$0")/.."

# TIMEOUT: max seconds allowed per attempt (1st CLI arg, defaults to 150)
TIMEOUT=${1:-150}

# RUNS: number of seeded runs per protocol (2nd CLI arg, defaults to 60)
RUNS=${2:-60}

# TARGET_ROUND: round to measure, counting from block height 7 (3rd CLI arg, defaults to 1)
TARGET_ROUND=${3:-1}

# Validate CLI args: allow at most 3 arguments, all must be positive integers
if [ "$#" -gt 3 ] || [[ ! $TIMEOUT =~ ^[1-9][0-9]*$ ]] ||
   [[ ! $RUNS =~ ^[1-9][0-9]*$ || ! $TARGET_ROUND =~ ^[1-9][0-9]*$ ]]; then
    # Print usage message with the script name ($0) and optional parameters
    echo "Usage: $0 [timeout in seconds] [runs] [target round]"
    # Exit with error status 1 on invalid arguments
    exit 1
fi

# run_once:
# start 5 replicas, send the client workload,
# poll until TARGET_ROUND is logged, then stop replicas
run_once() {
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

    echo "[Wait] 5 seconds for replicas to initialize"
    sleep 5
    # pid: each replica PID; kill -0 checks that the process is still alive without signaling it
    for pid in "${PIDS[@]}"; do kill -0 "$pid"; done

    echo "[Start Client] send the workload"
    # Run client (id=100, type=1 write-batch, batchSize=5000, payload="a", batches=5) and log output
    "$WORK_DIR/bin/client" 100 1 5000 a 5 >> "$WORK_DIR/client.log" 2>&1

    echo "[Run] Evaluation in progress..."
    # Wait until replicas 0, 2, and 4 have each logged at least TARGET_ROUND distinct rounds in this run. 
    # Count records from block height 7 onward:
    # odd slots for HumBird1 and distinct epochs for SRR-ST.
    until python3 ./scripts/common/getPerformanceData.py "$EXPERIMENT_DIR/conf.json" \
        "$WORK_DIR/var/log" --target-round "$TARGET_ROUND" --check --runs 1; do
        # STATUS: exit code of the extractor check (1 = more log records needed, other = error)
        STATUS=$?
        # Exit immediately on unexpected errors; continue polling only when STATUS is 1
        if [ "$STATUS" -ne 1 ]; then exit "$STATUS"; fi
        # Wait 2 seconds before the next poll
        sleep 2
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


# Create one run directory shared by both protocols and print its path.
create_run_dir() {
    # Keep all runs of this experiment under the same parent directory.
    local base="./results/experiment_3" timestamp dir index=1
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
for PROTOCOL in HumBird1 SRR-ST; do
    echo
    echo "===== Evaluate $PROTOCOL ====="

    # EXPERIMENT_DIR: path to the failure-expected-latency config directory for PROTOCOL
    EXPERIMENT_DIR="./experiments/failure-exp-lat/$PROTOCOL"
    # WORK_DIR: isolated directory for this protocol's binaries, runs, and merged logs
    WORK_DIR="$RUN_DIR/$PROTOCOL"
    # Log the active experiment directory and merged results directory
    echo "[Configuration] $EXPERIMENT_DIR, logs: $WORK_DIR/results"
    # Create directories for staged binaries, config, and aggregated per-run evaluation logs
    mkdir -p "$WORK_DIR/bin/etc" "$WORK_DIR/results"
    # Copy prebuilt server and client binaries into WORK_DIR/bin
    cp ./server ./client "$WORK_DIR/bin/"
    # Symlink cryptographic keys from the repository into WORK_DIR/bin/etc/key
    ln -s "$PWD/etc/key" "$WORK_DIR/bin/etc/key"

    # run: 1-based run index within this protocol
    for ((run = 1; run <= RUNS; run++)); do
        # Generate one seed per run and reuse it for any retries.
        LEADER_SEED=$(python3 -c 'import time; print(time.time_ns() // 1000000)')

        # Print the seed so it can be recorded with the run number.
        echo "[Run] $run/$RUNS, leaderRandSeed=$LEADER_SEED"

        # Update only the runtime configuration with the new leader election seed.
        sed -E "s/(\"leaderRandSeed\" *: *)[0-9]+/\1$LEADER_SEED/" \
            "$EXPERIMENT_DIR/conf.json" > "$WORK_DIR/bin/etc/conf.json"

        # attempt: retry counter allowing up to 3 timed attempts for the same leader seed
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
                # Append the complete line to the aggregated log file in run order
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
