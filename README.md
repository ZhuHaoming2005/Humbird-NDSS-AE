# Humbird: Rotating Leader BFT made Simple and Fast

This repository contains artifacts for the paper "Humbird: Rotating Leader BFT made Simple and Fast". The code is primarily intended for academic research and includes the following implementations:
- Humbird-1, the proposed synchronous BFT protocol in the paper.
- Humbird-2, the proposed partially synchronous BFT protocol in the paper.
- SyncRR, a synchronous rotating-leader BFT protocol proposed by Ittai Abraham et al. (OPODIS'21 Best Paper)
- DispersedSimplex, a partially synchronous rotating-leader BFT protocol proposed by Victor Shoup. (DISC'24)

An implementation of the rotating-leader version of Sync HotStuff is also available at [RL-SHS anonymous repository](https://anonymous.4open.science/r/RotLeader-Sync-HotStuff-C021).

## System Requirements

A machine with the following minimum specifications is required:

- Operating System: Ubuntu Server 26.04 LTS (amd64)
- CPU: 8 cores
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

After building, run one demo at a time from the repository root on Linux.
Each script runs the two protocols in order on the same local ports and
prints a one-line comparison at the end.

| Command | Figure | Protocols in order | Metric | Default wait per run |
| --- | --- | --- | --- | --- |
| `bash scripts/run_experiment_1.sh` | 3 | HB1-Asym, SRR-ST | Good-case latency (ms) | 70 s |
| `bash scripts/run_experiment_2.sh` | 6 | HB1-Asym, SRR-ST | Throughput (tx/s) | 90 s |
| `bash scripts/run_experiment_3.sh` | 7 | HB1-Asym, SRR-ST | Average transaction latency (ms) | Up to 150 s |
| `bash scripts/run_experiment_4.sh` | 8, 9 | HumBird2, DispersedSimplex | Good-case latency (ms) and consensus traffic (bytes) | 120 s |

The optional first argument sets the wait in seconds after the client
finishes. Increase it if a replica fails to reach the required height.
For E3 the first argument is a timeout. The script checks once a second
and stops each run as soon as replicas 0, 2 and 4 have recorded the target
round. A timeout aborts the experiment without reporting a partial average.
E3 also accepts a run count and a target round (defaults 3 and 1).
For example, to run E3 ten times per protocol and sample the first round
after warm-up, use

```bash
bash scripts/run_experiment_3.sh 150 60 1
```

E1–E3 use `client 100 1 5000 a 5`. E4 uses `client 100 1 500 a 5` with
up to 100 transactions per block. The scripts print a separate temporary log
directory for each protocol and leave the repository configuration intact.
To repeat extraction, pass the matching configuration and printed log
directory to the Python script, using the same arguments as the demo.
For example, for HB1-Asym in E1, run

```bash
python3 scripts/common/getPerformanceData.py experiments/failure_free/HB1-Asym/conf.json /path/to/var/log --start-height 9 --stop-height 50
```

### Reading the results

E1–E3 start five replicas. In E2 and E3 the protocol simulates two failures
with `leader-1h1m`, so the extractor uses replicas 0, 2 and 4. E4 starts
16 replicas.

- **E1** reports mean block latency over heights 9–49.
- **E2** averages replica throughput over heights 9–20. Each replica's rate
  uses the total transactions divided by the time from the earliest proposal
  to the latest finalization, including time lost to failed leaders.
- **E3** uses consecutive leader seeds starting at 0. Starting at height 7
  in each run, the extractor samples the first record of the target round,
  including virtual transactions for skipped leaders. An odd slot starts a
  Humbird-1 round. Each SyncRR epoch starts a round. The reported mean covers
  all sampled replicas and runs.
- **E4** reports mean block latency over heights 9–70 and sums the increase
  in each replica's sent bytes from height 8 to height 70. These counters
  measure consensus payloads, excluding transport overhead. Distinct slots
  at the same height contribute separate latency samples.

These are single-machine demos with the supplied configurations. Results
depend on machine load, network timing and, for E3, the sampled leaders.
