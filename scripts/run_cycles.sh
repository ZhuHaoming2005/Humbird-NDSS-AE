#!/bin/bash

# Paths for the target script and program.
# Ensure these paths are correct. Use absolute paths if they are not under the current directory.
SERVER_SCRIPT="./scripts/start_servers.sh"
CLIENT_CMD="./client 100 1 1"
CONF_FILE="./etc/conf.json"

# Check whether jq is installed.
if ! command -v jq &> /dev/null; then
    echo "Error: jq is required to modify the configuration file. Please run: brew install jq"
    exit 1
fi

# --- Main loop ---
echo "Starting the automated test loop..."
echo "Press Ctrl+C to stop."

# Initialize a counter to track the number of completed runs.
cycle_count=0

# Check whether the user provided the required arguments.
if [ "$#" -ne 3 ]; then
    echo "Usage: $0 <first replica id> <last replica id> <cycle_length>"
    exit 1
fi

# Get the replica id range and cycle length.
FIRST_PROCESS=$1
LAST_PROCESS=$2
CYCLE_LENGTH=$3

while true
do
  cycle_count=$((cycle_count + 1))
  echo "=================================================="
  echo "Starting cycle $cycle_count - time: $(date)"
  echo "=================================================="

  # 0. Update leaderRandSeed so randomized leader election differs in each cycle.
  LEADER_SEED=$(date +%s%3N)
  echo "[0/4] Updating leaderRandSeed to $LEADER_SEED"
  jq ".leaderRandSeed = $LEADER_SEED" "$CONF_FILE" > "${CONF_FILE}.tmp" && mv "${CONF_FILE}.tmp" "$CONF_FILE"

  # 1. Start the server script.
  echo "[1/4] Starting servers: $SERVER_SCRIPT"
  # Run the server script in the background.
  $SERVER_SCRIPT $FIRST_PROCESS $LAST_PROCESS &

  # 2. Wait for 10 seconds.
  echo "[2/4] Waiting for 10 seconds..."
  sleep 10

  # 3. Run the client program.
  echo "[3/4] Running client: $CLIENT_CMD"
  # The client usually runs in the foreground until it exits.
  $CLIENT_CMD
  echo "Client program finished."

  # 4. Wait for the configured cycle length.
  echo "[4/4] Waiting for $CYCLE_LENGTH seconds before stopping servers..."
  sleep $CYCLE_LENGTH

  # 5. Stop all processes named 'server'.
  echo "Stopping all 'server' processes..."
  # The -q option prevents killall from reporting an error when no process is found.
  # The -v option shows which processes were stopped.
  killall server

  sleep 5

done
