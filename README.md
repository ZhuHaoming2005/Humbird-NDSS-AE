# Humbird: Rotating Leader BFT made Simple and Fast

This repository contains artifacts for the paper "Humbird: Rotating Leader BFT made Simple and Fast". The code is primarily intended for academic research and includes the following implementations:
- Humbird-1, the proposed synchronous BFT protocol in the paper.
- Humbird-2, the proposed partially synchronous BFT protocol in the paper.
- SyncRR, a synchronous rotating-leader BFT protocol proposed by Ittai Abraham et al. (OPODIS'21 Best Paper)
- DispersedSimplex, a partially synchronous rotating-leader BFT protocol proposed by Victor Shoup. (DISC'24)

An implementation of the rotating-leader version of Sync HotStuff is also available at [RL-SHS anonymous repository](https://anonymous.4open.science/r/RotLeader-Sync-HotStuff-C021).

## System Requirements

A machine with the following minimum specifications is required:

- Operating System: Ubuntu Server 22.04 LTS (amd64)
- CPU: 4 cores
- Memory: 16 GB
- Disk: 40 GB of free space (SSD recommended)


## Prerequisites

Before you begin, you need to update your system's package list and install some essential tools like `git`, `wget`, and `python3-pip`.

Open your terminal and run the following commands:

```bash
# Update package list
sudo apt update -y

# Install essential build and utility tools
sudo apt install -y python3-pip git wget zip unzip vim curl psmisc
```

## Installation

The installation process is divided into two main steps: installing the Go programming language and then building the project itself.

### Step 1: Install Go (GoLang)

This project requires Go version `1.19.4` or a higher version.

1.  **Download the Go binary archive.**
    You can download it from the official Go website.

    *   **Official Link:**
        ```bash
        wget https://go.dev/dl/go1.19.4.linux-amd64.tar.gz
        ```

2.  **Extract the archive.**
    This command will install Go into a directory of your choice.
     ```bash
    # Replace [your directory] with your chosen location.
    tar -C [your directory] -xzf go1.19.4.linux-amd64.tar.gz

    ```
    Two examples:

    ```bash
    # Example 1: System-wide installation (requires sudo)
    sudo tar -C /usr/local -xzf go1.19.4.linux-amd64.tar.gz

    
    # Example 2: User-level installation in your home directory (~)
    tar -C ~ -xzf go1.19.4.linux-amd64.tar.gz
    ```

4.  **Add Go to your PATH.**
    This is a **critical step** so that your terminal can find the `go` command.

    ```bash
    # Replace [your directory] with the directory where you installed Go. 
    echo 'export PATH=[your directory]/go/bin:$PATH' >> ~/.bashrc
    ```
    Two examples:
    ```bash
    # If you installed Go in /usr/local:
    echo 'export PATH=/usr/local/go/bin:$PATH' >> ~/.bashrc

    # If you installed Go in the home directory (~):
    echo 'export PATH=~/go/bin:$PATH' >> ~/.bashrc
    ```
    Load the updated .bashrc configuration:
    ```bash
    source ~/.bashrc
    ```

    To verify the installation, type:
    ```bash
    go version
    # It should output: go version go1.19.4 linux/amd64
    ```

### Step 2: Clone and Build the Project

Now that Go is installed, you can download the repository and compile the source code.

1.  **Download the repository.**

2.  **Navigate into the project directory.**
    ```bash
    cd Humbird
    ```

2.  **Run the build script.**
    
    This script will automatically download all required dependencies from the internet before compiling.
    ```bash
    ./scripts/build.sh
    ```

After a successful build, you will find the executables (`server`, `client`, `ecdsagen`) in the root directory of the project.

## Usage


After a successful build, you can run the compiled binaries from the project's root directory.

### Running the Server

The server instances are configured in the `etc/conf.json` file. Before starting a server, you must define its ID, host, and port in this file.

1.  **Configure Server Replicas**

    Open `etc/conf.json` and edit the `replicas` array. Each object in the array represents a server instance that can be launched.

    ```json
    "replicas": [
        {
          "id": "0",            The unique ID for this server instance
          "host": "127.0.0.1",  The IP address the server will listen on
          "port": "11000"       The port number
        },
        ...
    ]
    ```

2.  **Launch a Server Instance**

    To start a server, use the following command, where `[id]` must match one of the IDs you configured in `etc/conf.json`.

    ```bash
    ./server [id]
    ```

    **Example:**
    This command starts the server instance with `id` 0.
    ```bash
    ./server 0
    ```

### Running the Client

The client can be used to send requests to the running servers.

1.  **Command Syntax**

    Use the following format to run the client:

    ```bash
    ./client [client-id] [operation-type] [batch-size]
    ```

2.  **Parameters**

    | Parameter          | Type/Value             | Description                                                                                               |
     | ------------------ | ---------------------- | --------------------------------------------------------------------------------------------------------- |
    | `[client-id]`      | Integer                | A unique positive integer to identify this client. It must not conflict with any of the server replica IDs. |
    | `[operation-type]` | `0` or `1`             | Specifies the type of operation to perform: <br> • `0`: Single write operation. <br> • `1`: Batched write operation. |
    | `[batch-size]`     | Integer                | The number of operations to execute. For a single write, this is typically `1`. For a batch, it's the batch size. |

3.  **Examples**

    *   **To perform a single write operation:**
        This command starts a client with ID `100` and sends one write request.
        ```bash
        ./client 100 0 1
        ```

    *   **To perform a batched write operation:**
        This command starts a client with ID `200` and sends a batch of 500 write requests.
        ```bash
        ./client 200 1 500
        ```
### A working example: Running five servers and one client
You can either use the provided `etc/conf.json` directly (it is pre-configured for five servers), or modify it with your own settings, ensuring the `replicas` array still defines five replicas.
For example:
```json
    "replicas": [
        {
          "id": "0",          
          "host": "127.0.0.1",
          "port": "11000"
        },
        {
          "id": "1",
          "host": "127.0.0.1",
          "port": "11001"
        },
        {
         "id": "2",
         "host": "127.0.0.1",
         "port": "11002"
        },
        {
         "id": "3",
         "host": "127.0.0.1",
         "port": "11003"
        },
        {
         "id": "4",
         "host": "127.0.0.1",
         "port": "11004"
        }
    ]
```
Then, launch five servers in five terminals:
```bash
    # In the first terminal:
    ./server 0

    # In the second terminal:
    ./server 1

    # In the third terminal:
    ./server 2

    # In the fourth terminal:
    ./server 3

    # In the fifth terminal:
    ./server 4
```


Once all servers are listening on their respective ports, launch a client:
```bash
    ./client 100 0 1
```

Finally, kill all servers and the client with the following commands:
```bash
    killall server
    killall client
```

## Evaluation

This section gives local experiment examples for measuring the good-case latency of the synchronous protocols in the failure-free scenario. The provided script automates the full workflow: it copies the selected protocol configuration into `etc/conf.json`, starts the replicas, launches a client workload, waits for the specified duration, stops the processes, and then calls the Python parser to report the measured performance.

All commands below should be executed from the project's root directory after building the project with `./scripts/build.sh`.

The experiment script is:

```bash
./scripts/exp_sync/run_exp_1.sh <protocol-option> <waiting-time-seconds>
```

The first argument selects the protocol:

| Option | Protocol |
| ------ | -------- |
| `1` | HB1-Sym |
| `2` | HB1-Asym |
| `3` | SRR-original |
| `4` | SRR-ST |

The second argument controls how long the script waits before collecting the results. If the output reports missing logs or insufficient block heights, increase this value and rerun the experiment.

The script runs 5 replicas and 1 client on the local machine. The evaluation logs are written under `../var/log/<replica-id>/<date>_Eva.log`, and `scripts/exp_sync/getPerformanceData.py` parses these logs to report throughput and latency.

### Experiment 1: HB1-Sym

Run:

```bash
./scripts/exp_sync/run_exp_1.sh 1 60
```

This selects `experiments/failure_free/HB1-Sym/conf.json`, starts the 5 replicas, runs the client workload, and reports the measured throughput and latency after 60 seconds.

### Experiment 2: HB1-Asym

Run:

```bash
./scripts/exp_sync/run_exp_1.sh 2 60
```

This selects `experiments/failure_free/HB1-Asym/conf.json`, starts the 5 replicas, runs the client workload, and reports the measured throughput and latency after 60 seconds.

### Experiment 3: SRR-original

Run:

```bash
./scripts/exp_sync/run_exp_1.sh 3 60
```

This selects `experiments/failure_free/SRR-original/conf.json`, starts the 5 replicas, runs the client workload, and reports the measured throughput and latency after 60 seconds.

### Experiment 4: SRR-ST

Run:

```bash
./scripts/exp_sync/run_exp_1.sh 4 60
```

This selects `experiments/failure_free/SRR-ST/conf.json`, starts the 5 replicas, runs the client workload, and reports the measured throughput and latency after 60 seconds.

#### Expected output

For each experiment, the script prints the selected protocol, the configuration file copied into `etc/conf.json`, the replica startup messages, the client invocation, and the final parsed performance data. The following output uses HB1-Sym as an example:

```text
Evaluating performance for HB1-Sym in the failure-free scenario

[Configuration] modify the configuration file
'./experiments/failure_free/HB1-Sym/conf.json' -> './etc/conf.json'

[Start Server] start 5 servers
start replica: ./server 0
start replica: ./server 1
...
start replica: ./server 4
...
[Start Client] start the client.
...
Evaluation in progress... waiting 60 seconds.
...
[Kill Processes] kill all server and client
...
[Output] Print the performance data of the protocol
n: 5
...

Final data: (throughput tx/s, latency ms): (999.99, 1003.51)
throughput(tps):999.9863641528715, latency(ms):1003.5090909090909
```

The final line is the main result to record. In particular, `latency(ms)` is the reported good-case latency for the selected protocol in this local failure-free experiment. Exact numbers may vary depending on the machine and runtime load.
