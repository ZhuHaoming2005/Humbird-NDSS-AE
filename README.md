<p align="center">
  <img src="assets/humbird.png" width="160" alt="HumBird">
</p>

<h1 align="center">HumBird: Rotating Leader BFT made Simple and Fast</h1>

<p align="center">
  <img src="https://img.shields.io/badge/Ubuntu-22.04%20LTS-E95420?logo=ubuntu&amp;logoColor=white" alt="Ubuntu 22.04 LTS">
  <img src="https://img.shields.io/badge/Go-1.19.4-00ADD8?logo=go&amp;logoColor=white" alt="Go 1.19.4">
  <img src="https://img.shields.io/badge/Python-3-3776AB?logo=python&amp;logoColor=white" alt="Python 3">
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-GPLv3-blue" alt="GNU GPL v3.0"></a>
</p>

This repository contains artifacts for the paper "HumBird: Rotating Leader BFT made Simple and Fast". The code is primarily intended for academic research and includes the following implementations:
- HumBird-1, the proposed synchronous BFT protocol in the paper.
- HumBird-2, the proposed partially synchronous BFT protocol in the paper.
- SyncRR, a synchronous rotating-leader BFT protocol proposed by Ittai Abraham et al. (OPODIS'21 Best Paper)
- DispersedSimplex, a partially synchronous rotating-leader BFT protocol proposed by Victor Shoup. (DISC'24)

This document serves as the Artifact Evaluation guide for our paper. It contains detailed instructions to set up the environment, compile the source code, and, most importantly, reproduce the experimental results presented in the paper. All steps have been tested on Ubuntu Server 22.04 LTS (amd64) with Go 1.19.4.

Copyright © 2025–2026 The HumBird Authors. HumBird is licensed under the [GNU General Public License v3.0](LICENSE). Third-party code in [vendor/](vendor/) retains its original licenses.

## System Requirements

We recommend the following hardware and software configuration.

- Operating System: Ubuntu Server 22.04 LTS (amd64)
- CPU: 4 vCPUs or more (x86-64)
- Memory: 16 GB or more
- Disk: 20 GiB of free space (SSD recommended)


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

We recommend Go `1.19.4` to reproduce our experiments. Later versions may also work.

1.  **Download the Go binary archive.**
    You can download it from the official Go website. If you are in a region with slow access (like mainland China), a mirror is provided.

    *   **Official Link:**
        ```bash
        wget https://go.dev/dl/go1.19.4.linux-amd64.tar.gz
        ```
    *   **Aliyun Mirror (for users in Mainland China):**
        ```bash
        wget https://mirrors.aliyun.com/golang/go1.19.4.linux-amd64.tar.gz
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

3.  **Add Go to your PATH.**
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

4.  **Verify the Go installation.**

    ```bash
    command -v go
    go version
    # Expected output: go version go1.19.4 linux/amd64
    ```

### Step 2: Clone and Build the Project

Now that Go is installed, you can clone the repository and compile the source code.
1. **Clone the artifact repository into a directory named `Humbird-NDSS-AE`.**
   ```bash
   git clone https://github.com/ZhuHaoming2005/Humbird-NDSS-AE.git Humbird-NDSS-AE
   ```

2. **Navigate into the project directory.**
   ```bash
   cd Humbird-NDSS-AE
   ```

3. **Check out the version used for artifact evaluation.**
   ```bash
   git checkout ndss-ae
   ```

4.  **Run the build script.**

    This repository provides two build scripts. Choose one based on your needs.

    *   **Option A: Online Build.**
        This script will automatically download all required dependencies from the internet before compiling.
        ```bash
        ./scripts/build.sh
        ```

    *   **Option B: Offline Build.**
        This script uses the dependencies already included in the `vendor/` directory within the repository. It's faster and does not require an internet connection for dependencies, making it ideal for reproducible builds or environments with network restrictions.
        ```bash
        ./scripts/build_offline.sh
        ```

We **recommend** using the offline build to ensure a smooth and reliable compilation process.

After a successful build, you will find the executables (`server`, `client`, `ecdsagen`) in the root directory of the project. Both build scripts run `./ecdsagen 0 100` to generate experiment keys for replicas (IDs from 0 to 100) under `etc/key/`.

> **Important:** Both build scripts use the first `go` executable on your `PATH`. If you have multiple Go versions installed, make sure the scripts use Go 1.19.4 or later. An older version may cause runtime errors even if the project compiles successfully.
>
> Check the active Go installation with `command -v go` and `go version`. If an older version is active, update your `PATH` as described in Step 1, repeat both checks, and rebuild the project using one of the provided build scripts.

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

The expected output of each server should be:
```
    21:51:30 **Starting replica 0
    homepath /home/ubuntu/Humbird-NDSS-AE
    homepath /home/ubuntu/Humbird-NDSS-AE
    21:51:30 ready to listen to port :11000
    21:51:30 Use ECDSA for authentication
    21:51:30 sleeptimer value 50
    21:51:30 Starting sender 0
    homepath /home/ubuntu/Humbird-NDSS-AE
    21:51:30 starting connection manager
    21:51:30 running Humbird1
    21:51:30 Humbird1 Configuration: {600 400 2000 2000 1 true 10000 2 leader-allh 321 false}
```


Once all servers are listening on their respective ports, launch a client:
```bash
    ./client 100 0 1
```

The expected output of the client should be:
```
    2026/12/17 21:56:24 Rtype 0
    2026/12/17 21:56:24 Starting client test
    2026/12/17 21:56:24 ** Client 100
    homepath /home/ubuntu/Humbird-NDSS-AE
    2026/12/17 21:56:24 Client 100 started.
    homepath /home/ubuntu/Humbird-NDSS-AE
    2026/12/17 21:56:24 Use ECDSA for authentication
    2026/12/17 21:56:24 starting connection manager
    2026/12/17 21:56:24 len of request:  54
    2026/12/17 21:56:24 Got a reply rep
    2026/12/17 21:56:24 Got a reply rep
    2026/12/17 21:56:24 Got a reply rep
    2026/12/17 21:56:24 Got a reply rep
    2026/12/17 21:56:24 Got a reply rep
    2026/12/17 21:56:24 Done with all client requests.
```


If you use the provided `etc/conf.json` directly, the expected output of each server should be:
```
21:56:24 Large slot duration is 4000 ms, normal slot duration is 1000 ms, transition_slot: 449378948
21:56:24 Remaining to the start time: 9988, Sleep.
21:56:34 After sleep, now: 1797515794938, GenesisTime + syncTime: 1797515794937
21:56:35 [New Slot] Entering Slot: 449378951, Proposer: 0
21:56:35 batchSize: 1
21:56:35 Packing a block of slot 449378951
21:56:35 [Propose] proposing a block of slot 449378951
21:56:35 [Vote] Broadcasting the vote for the block of slot 449378951.
21:56:35 [Fork Choice Rule] The cer_c is set as a certificate of slot 449378951
21:56:35 Propose the new block of slot 449378952 in slot 449378951. Proposer: 0
21:56:35 batchSize: 0
21:56:35 Packing a block of slot 449378952
21:56:35 [Propose] proposing a block of slot 449378952
21:56:35 Receiving a HBMessage_PROPOSAL message. content.Slot:449378952 > slot.Load():449378951.
21:56:36 [New Slot] Entering Slot: 449378952, Proposer: 0
21:56:36 [Vote] Broadcasting the vote for the block of slot 449378952.
21:56:36 [Fork Choice Rule] The cer_c is set as a certificate of slot 449378952
21:56:36 Receiving a HBMessage_PROPOSAL message. content.Slot:449378953 > slot.Load():449378952.
21:56:37 [New Slot] Entering Slot: 449378953, Proposer: 1
21:56:37 [Finalize] Finalizing Block of slot 449378951
open  /home/ubuntu/var/log/0/20261217_Eva.log
21:56:37 [Performance] the block with (proposer 0, slot 449378951, height 1) is finalized and contains 1 transactions. Latency:2000 ms, Throughput: 1*1000/12052 = 0 tx/s.
21:56:37 Have finalized Parent Block of slot 449378951. Current block from slot 449378952.
21:56:37 [Finalize] Finalizing Block of slot 449378952
21:56:37 [Performance] the block with (proposer 0, slot 449378952, height 2) is finalized and contains 0 transactions. Latency:1003 ms, Throughput: 1*1000/12054 = 0 tx/s.
21:56:37 [Forward] Broadcasting the certificate for the block of slot 449378952.
21:56:37 [Fork Choice Rule] The head is set as a block of slot 449378952
21:56:37 [Vote] Broadcasting the vote for the block of slot 449378953.
21:56:37 [Fork Choice Rule] The cer_c is set as a certificate of slot 449378953
21:56:37 Receiving a HBMessage_PROPOSAL message. content.Slot:449378954 > slot.Load():449378953.
21:56:38 [New Slot] Entering Slot: 449378954, Proposer: 1
21:56:38 [Finalize] Finalizing Block of slot 449378953
21:56:38 [Performance] the block with (proposer 1, slot 449378953, height 3) is finalized and contains 1 transactions. Latency:1006 ms, Throughput: 2*1000/13057 = 0 tx/s.
...
```

Finally, kill all servers and the client with the following commands:
```bash
    killall server
    killall client
```

## Evaluation

We provide four automated experiments (E1–E4) to reproduce the main experimental results of our paper. Each experiment corresponds to the claim with the same number (C1–C4) in the Artifact Appendix. Run all commands from the project's root directory.

### Notes on Scaled-Down Experiments

The performance results reported in our paper were obtained on Amazon EC2 using up to 151 `m5.xlarge` instances. To reduce resource requirements and facilitate artifact evaluation, we run the scaled-down experiments on a single machine with five replicas in E1–E3 and 16 replicas in E4.

These experiments retain the key protocol mechanisms and failure scenarios underlying the four claims. The smaller system size, local communication, and resource sharing among replicas may affect both absolute performance and relative improvements over the baselines. The percentages reported in the paper serve as reference results from the original experiments. We expect the same performance trends in the scaled-down experiments, although the magnitude of the improvements may differ.

We conducted all four experiments on a single Amazon EC2 `m5.xlarge` instance with 4 vCPUs, 16 GiB of RAM, and an 8 GiB SSD.

### Experiment 1: Good-Case Latency of Synchronous Protocols


This experiment aims to reproduce the results shown in **Figure 3** of the paper, which evaluates the good-case latency of HumBird-1 and SRR-ST under the failure-free scenario. SRR-ST is a communication-efficient variant of SyncRR where each replica forwards only the signature on the block instead of the entire block when receiving a proposal.

This experiment runs 5 server replicas and 1 client process on the local machine. The script creates a timestamped directory under `results/experiment_1/` with a separate subdirectory for each protocol.

For each protocol, the following logs are stored under `results/experiment_1/YYYYMMDD_HHMMSS/<protocol>/`:

- `server-N.log`: Standard output and error messages of replica `N`.
- `client.log`: Standard output and error messages of the client.
- `var/log/N/YYYYMMDD_Eva.log`: Detailed evaluation logs of replica `N`, including block heights, timestamps, transaction counts, and latency.

Here, `N` denotes the replica ID (0–4).

**Instructions**

Run the following script from the project's root directory:

```bash
./scripts/run_experiment_1.sh 100
```

The optional argument sets the timeout per attempt (default `100` seconds). If an attempt fails or times out, the script retries automatically, allowing up to 3 attempts per protocol.

This script will:

1. Create a timestamped directory under `results/experiment_1/`.
2. Evaluate the following two protocols sequentially:
   - HumBird-1 (`experiments/failure_free/HumBird1/conf.json`)
   - SRR-ST (`experiments/failure_free/SRR-ST/conf.json`)

   For each protocol, the script will:
   - Create a separate working directory and copy the server and client executables and the corresponding configuration file into it.
   - Start 5 replicas and wait 5 seconds for initialization.
   - Start the client to submit the workload.
   - Check once per second whether all 5 replicas have finalized a block at height 60 or higher and recorded all blocks at heights 10–59.
   - Stop all replicas and remove the temporary copies of the executables.
   - Compute the average latency of blocks at heights 10–59 across all 5 replicas using `scripts/common/getPerformanceData.py`.
3. Print the average good-case latency of both protocols side by side.


**Expected Outcome**

For each protocol, the script displays the configuration directory, the log directory, and the progress of the experiment. You should see output similar to the following:

```text
===== Evaluate HumBird1 =====
[Configuration] ./experiments/failure_free/HumBird1, logs: ./results/experiment_1/20261217_153000/HumBird1/var/log
[Start Server] start 5 replicas
[Wait] 5 seconds for replicas to initialize
[Start Client] send the workload
[Run] Evaluation in progress...
[Stop] stop the replicas
bash: line 1: 23305 Terminated: 15          "$WORK_DIR/bin/server" "$i" >> "$WORK_DIR/server-$i.log" 2>&1
bash: line 1: 23308 Terminated: 15          "$WORK_DIR/bin/server" "$i" >> "$WORK_DIR/server-$i.log" 2>&1
bash: line 1: 23309 Terminated: 15          "$WORK_DIR/bin/server" "$i" >> "$WORK_DIR/server-$i.log" 2>&1
bash: line 1: 23306 Terminated: 15          "$WORK_DIR/bin/server" "$i" >> "$WORK_DIR/server-$i.log" 2>&1
bash: line 1: 23307 Terminated: 15          "$WORK_DIR/bin/server" "$i" >> "$WORK_DIR/server-$i.log" 2>&1

===== Evaluate SRR-ST =====
[Configuration] ./experiments/failure_free/SRR-ST, logs: ./results/experiment_1/20261217_153000/SRR-ST/var/log
[Start Server] start 5 replicas
[Wait] 5 seconds for replicas to initialize
[Start Client] send the workload
[Run] Evaluation in progress...
[Stop] stop the replicas
bash: line 1: 23565 Terminated: 15          "$WORK_DIR/bin/server" "$i" >> "$WORK_DIR/server-$i.log" 2>&1
bash: line 1: 23566 Terminated: 15          "$WORK_DIR/bin/server" "$i" >> "$WORK_DIR/server-$i.log" 2>&1
bash: line 1: 23567 Terminated: 15          "$WORK_DIR/bin/server" "$i" >> "$WORK_DIR/server-$i.log" 2>&1
bash: line 1: 23568 Terminated: 15          "$WORK_DIR/bin/server" "$i" >> "$WORK_DIR/server-$i.log" 2>&1
bash: line 1: 23569 Terminated: 15          "$WORK_DIR/bin/server" "$i" >> "$WORK_DIR/server-$i.log" 2>&1
```

Here, `20261217_153000` is an example timestamp that varies with the start time of the experiment.

After evaluating both protocols, the script prints their average good-case latencies side by side:

```text
===== Result =====
[E1] HumBird1: latency=203.04 ms | SRR-ST: latency=227.15 ms
```

You should observe that HumBird-1 achieves a lower good-case latency than SRR-ST, which is consistent with **Figure 3** and **Table I** of the paper.

> **Note:** Exact values may vary with hardware and system load. If all three attempts time out, try increasing the timeout beyond the default of 100 seconds, e.g., by running `./scripts/run_experiment_1.sh 120`.



### Experiment 2: Throughput of Synchronous Protocols under Failures

This experiment aims to reproduce the results shown in **Figure 6** of the paper, which evaluates the throughput of HumBird-1 and SRR-ST in the high-failure scenario, where the number of faulty replicas is $\lfloor \frac{n-1}{2} \rfloor$.

This experiment runs 5 server replicas and 1 client process on the local machine. Replicas `1` and `3` simulate crash failures, while replicas `0`, `2`, and `4` remain honest and active. The script creates a timestamped directory under `results/experiment_2/` for each run, with a separate subdirectory for each protocol.

For each protocol, the following logs are stored under `results/experiment_2/YYYYMMDD_HHMMSS/<protocol>/`:

- `server-N.log`: Standard output and error messages of replica `N`.
- `client.log`: Standard output and error messages of the client.
- `var/log/N/YYYYMMDD_Eva.log`: Detailed evaluation logs of active replica `N`, including block heights, timestamps, transaction counts, and latency.

Here, `N` denotes the replica ID (0–4).

**Instructions**

Run the following script from the project's root directory:

```bash
./scripts/run_experiment_2.sh 270
```

The optional argument sets the timeout per attempt (default `270` seconds). If an attempt fails or times out, the script retries automatically, allowing up to 3 attempts per protocol.

This script will:

1. Create a timestamped directory under `results/experiment_2/`.
2. Evaluate the following two protocols sequentially:
   - HumBird-1 (`experiments/failure-tps/HumBird1/conf.json`)
   - SRR-ST (`experiments/failure-tps/SRR-ST/conf.json`)

   For each protocol, the script will:
   - Create a separate working directory, copy the server and client executables and the corresponding configuration file into it, and create a symbolic link to the cryptographic keys.
   - Start 5 replicas with simulated crash failures on replicas `1` and `3`.
   - Wait 5 seconds for initialization and then start the client to submit the workload.
   - Check once per second whether each active replica (`0`, `2`, and `4`) has finalized a block at height 60 or higher and recorded a block at every height from 10 through 59.
   - Stop all replicas and remove the temporary copies of the executables.
   - Compute the throughput of each active replica for blocks at heights 10–59 and average the throughput across all 3 active replicas using `scripts/common/getPerformanceData.py`.
3. Print the average throughput of both protocols side by side.

**Expected Outcome**

For each protocol, the script displays the configuration directory, the log directory, and the progress of the experiment. You should see output similar to the following:

```text
===== Evaluate HumBird1 =====
[Configuration] ./experiments/failure-tps/HumBird1, logs: ./results/experiment_2/20261218_122143/HumBird1/var/log
[Start Server] start 5 replicas
[Wait] 5 seconds for replicas to initialize
[Start Client] send the workload
[Run] Evaluation in progress...
[Stop] stop the replicas
bash: line 1: 52345 Terminated: 15          "$WORK_DIR/bin/server" "$i" >> "$WORK_DIR/server-$i.log" 2>&1
bash: line 1: 52346 Terminated: 15          "$WORK_DIR/bin/server" "$i" >> "$WORK_DIR/server-$i.log" 2>&1
bash: line 1: 52348 Terminated: 15          "$WORK_DIR/bin/server" "$i" >> "$WORK_DIR/server-$i.log" 2>&1
bash: line 1: 52347 Terminated: 15          "$WORK_DIR/bin/server" "$i" >> "$WORK_DIR/server-$i.log" 2>&1
bash: line 1: 52349 Terminated: 15          "$WORK_DIR/bin/server" "$i" >> "$WORK_DIR/server-$i.log" 2>&1

===== Evaluate SRR-ST =====
[Configuration] ./experiments/failure-tps/SRR-ST, logs: ./results/experiment_2/20261218_122143/SRR-ST/var/log
[Start Server] start 5 replicas
[Wait] 5 seconds for replicas to initialize
[Start Client] send the workload
[Run] Evaluation in progress...
[Stop] stop the replicas
bash: line 1: 52688 Terminated: 15          "$WORK_DIR/bin/server" "$i" >> "$WORK_DIR/server-$i.log" 2>&1
bash: line 1: 52689 Terminated: 15          "$WORK_DIR/bin/server" "$i" >> "$WORK_DIR/server-$i.log" 2>&1
bash: line 1: 52690 Terminated: 15          "$WORK_DIR/bin/server" "$i" >> "$WORK_DIR/server-$i.log" 2>&1
bash: line 1: 52691 Terminated: 15          "$WORK_DIR/bin/server" "$i" >> "$WORK_DIR/server-$i.log" 2>&1
bash: line 1: 52692 Terminated: 15          "$WORK_DIR/bin/server" "$i" >> "$WORK_DIR/server-$i.log" 2>&1
```

After evaluating both protocols, the script prints their average throughput side by side:

```text
===== Result =====
[E2] HumBird1: throughput=588.23 tx/s | SRR-ST: throughput=332.09 tx/s
```

You should observe that HumBird-1 achieves higher throughput than SRR-ST under failures, which is consistent with **Figure 6** of the paper.

> **Note:** Exact values may vary with hardware and system load. If all three attempts time out, try increasing the timeout beyond the default of 270 seconds, e.g., by running `./scripts/run_experiment_2.sh 300`.


### Experiment 3: Average Latency of Synchronous Protocols under Failures

This experiment aims to reproduce the results shown in **Figure 7** of the paper, which evaluates the average transaction latency of HumBird-1 and SRR-ST under random leader election in the high-failure scenario, where the number of faulty replicas is $\lfloor \frac{n-1}{2} \rfloor$.

This experiment runs 5 server replicas and 1 client process on the local machine. Replicas `1` and `3` simulate crash failures, while replicas `0`, `2`, and `4` remain honest and active. To evaluate the average transaction latency under random leader election, the script runs each protocol 60 times by default, using a new leader election seed for each run.

The script creates a timestamped directory under `results/experiment_3/`, with a separate subdirectory for each protocol.

For each protocol, the following logs are stored under `results/experiment_3/YYYYMMDD_HHMMSS/<protocol>/`:

- `server-N.log`: Standard output and error messages of replica `N` across all runs.
- `client.log`: Standard output and error messages of the client across all runs.
- `run-K/N/YYYYMMDD_Eva.log`: Detailed evaluation logs of replica `N` in run `K`
- `results/N/YYYYMMDD_Eva.log`: Aggregated evaluation logs of replica `N` across all successful runs, used to calculate the average transaction latency.
- `failed-K-A/`: Evaluation logs from failed attempt `A` of run `K`, if any.

Here, `N` denotes the replica ID (0–4), and `K` denotes the run number (1–60 by default).

**Instructions**


Run the following script from the project's root directory:

```bash
./scripts/run_experiment_3.sh 150 60 1
```

All three arguments are optional:

- The first argument sets the timeout per attempt (default `150` seconds).
- The second argument sets the number of independent runs per protocol (default `60`).
- The third argument specifies which consensus round to use for transaction latency measurement (default `1`).

If an attempt fails or times out, the script retries automatically, allowing up to 3 attempts per run.

This script will:

1. Create a timestamped directory under `results/experiment_3/`.
2. Evaluate the following two protocols sequentially:
   - HumBird-1 (`experiments/failure-exp-lat/HumBird1/conf.json`)
   - SRR-ST (`experiments/failure-exp-lat/SRR-ST/conf.json`)

   For each protocol, the script will:
   - Create a separate working directory and copy the server and client executables into it.
   - Repeat the following steps 60 times by default:
     - Generate a new leader election seed using the current Unix timestamp in milliseconds and update `leaderRandSeed` in the runtime configuration file.
     - Start 5 replicas and wait 5 seconds for initialization.
     - Start the client to submit the workload.
     - Check every 2 seconds whether all three active replicas have recorded the transaction latency for the specified consensus round.
     - Stop all replicas and save the evaluation logs of the current run.
     - Append the evaluation logs of each active replica to its corresponding aggregated log file.
   - Remove the temporary copies of the executables.
   - Compute the average transaction latency across all runs and active replicas using `scripts/common/getPerformanceData.py`.
3. Print the average transaction latencies of both protocols side by side.


For each run, the script extracts the transaction latency for the specified consensus round from each active replica’s log. With the default settings, it averages 180 records per protocol (60 runs × 3 active replicas).

> **Note:** With the default settings, this experiment is expected to take approximately 2–3 hours to complete, depending on hardware, system load, and random leader election. Please keep your computer awake throughout the experiment. System sleep may suspend the replica processes, resulting in inaccurate latency measurements. We recommend disabling automatic sleep before starting the experiment.

**Expected Outcome**

For each protocol, the script displays the configuration directory, the log directory, the current run number, the leader election seed, and the progress of the experiment. You should see output similar to the following:

```text
===== Evaluate HumBird1 =====
[Configuration] ./experiments/failure-exp-lat/HumBird1, logs: ./results/experiment_3/20261218_123035/HumBird1/results
[Run] 1/60, leaderRandSeed=1797568235000
[Start Server] start 5 replicas
[Wait] 5 seconds for replicas to initialize
[Start Client] send the workload
[Run] Evaluation in progress...
[Stop] stop the replicas
...
[Run] 2/60, leaderRandSeed=1797568265000
...
[Run] 60/60, leaderRandSeed=1797570005000
...

===== Evaluate SRR-ST =====
[Configuration] ./experiments/failure-exp-lat/SRR-ST, logs: ./results/experiment_3/20261218_123035/SRR-ST/results
[Run] 1/60, leaderRandSeed=1797570035000
[Start Server] start 5 replicas
[Wait] 5 seconds for replicas to initialize
[Start Client] send the workload
[Run] Evaluation in progress...
[Stop] stop the replicas
...
[Run] 60/60, leaderRandSeed=1797572705000
...
```

After evaluating both protocols, the script prints their average transaction latencies side by side:

```text
===== Result =====
[E3] HumBird1: average latency=1432.64 ms | SRR-ST: average latency=2461.66 ms
```

You should observe that HumBird-1 achieves a lower average transaction latency than SRR-ST under failures, which is consistent with **Figure 7** and **Table I** of the paper.

> **Note:** Due to random leader election, the measured average transaction latency may vary across executions. Exact values may also vary with hardware and system load. If all three attempts for a run time out, try increasing the timeout beyond the default of 150 seconds.


### Experiment 4: Good-Case Latency and Bandwidth Usage of Partially Synchronous Protocols

This experiment aims to reproduce the results shown in **Figure 8** and **Figure 9** of the paper, which evaluate the good-case latency and bandwidth usage of HumBird-2 and DispersedSimplex in the failure-free setting.

This experiment runs 16 server replicas and 1 client process on the local machine. The script creates a timestamped directory under `results/experiment_4/` for each run, with a separate subdirectory for each protocol.

For each protocol, the following logs are stored under `results/experiment_4/YYYYMMDD_HHMMSS/<protocol>/`:

- `server-N.log`: Standard output and error messages of replica `N`.
- `client.log`: Standard output and error messages of the client.
- `var/log/N/YYYYMMDD_Eva.log`: Detailed evaluation logs of replica `N`, including block heights, timestamps, transaction counts, latency, and cumulative communication counters.

Here, `N` denotes the replica ID (0–15).

**Instructions**

Run the following script from the project's root directory:

```bash
./scripts/run_experiment_4.sh 120
```

The optional argument sets the timeout per attempt (default `120` seconds). If an attempt fails or times out, the script retries automatically, allowing up to 3 attempts per protocol.

This script will:

1. Create a timestamped directory under `results/experiment_4/`.
2. Evaluate the following two protocols sequentially:
   - HumBird-2 (`experiments/failure_free/HumBird2/conf.json`)
   - DispersedSimplex (`experiments/failure_free/DispersedSimplex/conf.json`)

   For each protocol, the script will:
   - Create a separate working directory and copy the server and client executables and the corresponding configuration file into it.
   - Start 16 replicas and wait 5 seconds for initialization.
   - Start the client to submit the workload.
   - Check once per second whether all 16 replicas have finalized a block at height 60 or higher and recorded all blocks at heights 10–59.
   - Verify that the cumulative communication counters are complete and non-decreasing from height 9 through height 59.
   - Stop all replicas and remove the temporary copies of the executables.
   - Compute the average latency and bandwidth usage for blocks at heights 10–59 using `scripts/common/getPerformanceData.py`.
3. Print the average good-case latency and bandwidth usage of both protocols side by side.

We measure bandwidth usage as the total number of bytes sent by all replicas for consensus communication. For each replica, the script subtracts the cumulative number of bytes sent at height 9 from that at height 59 and then sums the differences across all 16 replicas.

**Expected Outcome**

For each protocol, the script displays the configuration directory, the log directory, and the progress of the experiment. You should see output similar to the following:

```text
===== Evaluate HumBird2 =====
[Configuration] ./experiments/failure_free/HumBird2, logs: ./results/experiment_4/20261217_153000/HumBird2/var/log
[Start Server] start 16 replicas
[Wait] 5 seconds for replicas to initialize
[Start Client] send the workload
[Run] Evaluation in progress...
[Stop] stop the replicas
bash: line 1: 87513 Terminated: 15          "$WORK_DIR/bin/server" "$i" >> "$WORK_DIR/server-$i.log" 2>&1
bash: line 1: 87522 Terminated: 15          "$WORK_DIR/bin/server" "$i" >> "$WORK_DIR/server-$i.log" 2>&1
...

===== Evaluate DispersedSimplex =====
[Configuration] ./experiments/failure_free/DispersedSimplex, logs: ./results/experiment_4/20261217_153000/DispersedSimplex/var/log
[Start Server] start 16 replicas
[Wait] 5 seconds for replicas to initialize
[Start Client] send the workload
[Run] Evaluation in progress...
[Stop] stop the replicas
bash: line 1: 87710 Terminated: 15          "$WORK_DIR/bin/server" "$i" >> "$WORK_DIR/server-$i.log" 2>&1
bash: line 1: 87719 Terminated: 15          "$WORK_DIR/bin/server" "$i" >> "$WORK_DIR/server-$i.log" 2>&1
...
```


After evaluating both protocols, the script prints their average good-case latency and bandwidth usage side by side:

```text
===== Result =====
[E4] HumBird2: latency=194.23 ms, bandwidth usage=25,566,000 Bytes | DispersedSimplex: latency=317.48 ms, bandwidth usage=38,828,879 Bytes
```

You should observe that HumBird-2 achieves lower good-case latency and lower bandwidth usage than DispersedSimplex, which is consistent with **Figure 8** and **Figure 9** of the paper.

> **Note:** Exact values may vary with hardware and system load. If all three attempts time out, try increasing the timeout beyond the default of 120 seconds, e.g., by running `./scripts/run_experiment_4.sh 150`.