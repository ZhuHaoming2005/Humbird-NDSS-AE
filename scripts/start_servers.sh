#!/bin/bash

# Check whether the user provided the required arguments.
if [ "$#" -ne 2 ]; then
    echo "Usage: $0 <first replica id> <last replica id>"
    exit 1
fi

# Get the replica id range.
FIRST_PROCESS=$1
LAST_PROCESS=$2

# Start the specified replicas.
for ((i=FIRST_PROCESS; i <= LAST_PROCESS; i++)); do
    echo "start replica: ./server $i"
    ./server $i &
done

# Wait for all background processes to complete.
wait
