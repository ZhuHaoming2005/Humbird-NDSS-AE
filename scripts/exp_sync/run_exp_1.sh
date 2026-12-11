#!/bin/bash

if [ "$#" -ne 2 ]; then
    echo -e "$0 <the specific protocol> <the waiting time (seconds) for the evaluation>\n"
    echo -e "    protocol options:\n"
    echo -e "        1: HB1-Sym\n"
    echo -e "        2: HB1-Asym\n"
    echo -e "        3: SRR-original\n"
    echo -e "        4: SRR-ST\n"
    exit 1
fi

PROTOCOL_OPTION=$1
SLEEP_TIME=$2

if [ "$1" -eq 1 ]; then
  echo "Evaluating performance for HB1-Sym in the failure-free scenario"
  EXPERIMENT_DIR="./experiments/failure_free/HB1-Sym"
fi

if [ "$1" -eq 2 ]; then
  echo "Evaluating performance for HB1-Asym in the failure-free scenario"
  EXPERIMENT_DIR="./experiments/failure_free/HB1-Asym"
fi

if [ "$1" -eq 3 ]; then
  echo "Evaluating performance for SRR-original in the failure-free scenario"
  EXPERIMENT_DIR="./experiments/failure_free/SRR-original"
fi

if [ "$1" -eq 4 ]; then
  echo "Evaluating performance for SRR-ST in the failure-free scenario"
  EXPERIMENT_DIR="./experiments/failure_free/SRR-ST"
fi

mkdir -p "$EXPERIMENT_DIR"

# Remove the old log file
rm -rf "../var/log"

# modify the configuration file
echo
echo "[Configuration] modify the configuration file"
cp -v -f "${EXPERIMENT_DIR}/conf.json" "./etc/conf.json"
if [ $? -ne 0 ]; then
  echo "copying configuration file fails"
  exit 1
fi
sleep 3

# start 5 servers
echo
echo "[Start Server] start 5 servers"
for ((i=0; i < 5; i++)); do
    echo "start replica: ./server $i"
    ./server $i &
done
sleep 10


# Start the client.
echo
echo "[Start Client] start the client."
./client 100 1 5000 a 5


# wait for the end of the evaluation
echo
echo "Evaluation in progress... waiting ${SLEEP_TIME} seconds."
sleep $SLEEP_TIME


# kill all servers and clients
echo
echo "[Kill Processes] kill all server and client"
killall server
killall client
sleep 1

echo
echo "[Output] Print the performance data of the protocol"
python3 "./scripts/exp_sync/getPerformanceData.py"

wait
