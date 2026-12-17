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

    To verify the installation, type:
    ```bash
    go version
    # It should output: go version go1.19.4 linux/amd64
    ```

### Step 2: Clone and Build the Project

Now that Go is installed, you can clone the repository and compile the source code.

1.  **Clone the repository into a directory named `Humbird-NDSS-AE`.**

2.  **Navigate into the project directory.**
    ```bash
    cd Humbird-NDSS-AE
    ```

3.  **Run the build script.**
    This repository provides two build scripts. Choose one based on your needs.

    *   **Option A: Online Build**
        This script will automatically download all required dependencies from the internet before compiling.
        ```bash
        ./scripts/build.sh
        ```

    *   **Option B: Offline Build**
        This script uses the dependencies already included in the `vendor/` directory within the repository. If you are transferring the project to an offline machine, include the entire `vendor/` directory. No internet connection is required for compilation.
        ```bash
        ./scripts/build_offline.sh
        ```

We **recommend** using the offline build to ensure a smooth and reliable compilation process.

After a successful build, you will find the executables (`server`, `client`, `ecdsagen`) in the root directory of the project. Both scripts run `./ecdsagen 0 100`, overwriting any existing experiment keys for IDs 0 through 100 under `etc/key/`.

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

This section details the steps to reproduce the experiments presented in our paper. We provide scripts to automate the evaluation process. All commands should be executed from the project's root directory. We provide scaled-down experiments and implement evaluation on a single machine.

The evaluation consists of four main experiments, each designed to validate one or multiple key claims from our paper.

### Experiment 1: Good-Case Latency of Synchronous Protocols

This experiment aims to reproduce the results shown in **Figure 3** of the paper, which evaluates the good-case latency of HumBird-1 and SyncRR under the failure-free scenario.

This experiment runs 5 server replicas and 1 client process on the local machine. Detailed logs for each replica are stored in a `var` directory inside the temporary working directory created by the script (printed as `logs: <WORK_DIR>/var/log`). Specifically, the output log for replica N can be found in `<WORK_DIR>/var/log/N/date_Eva.log`.

**Instructions**

Run the following script from the project's root directory:

```bash
./scripts/run_experiment_1.sh 100
```

*   The optional argument sets the timeout per attempt (default `100` seconds). The script checks once per second until all five replicas have recorded heights 10–59 and reached height 60 or higher. Only the 50 heights from 10 through 59 count toward the result.

This script will:
1.  Configure and start 5 local replicas for `HB1-Asym` (`experiments/failure_free/HB1-Asym/conf.json`), run the client workload, wait for all samples, and stop all processes.
2.  Repeat the same procedure for `SRR-ST` (`experiments/failure_free/SRR-ST/conf.json`).
3.  Extract and print the average good-case latency of both protocols using `scripts/common/getPerformanceData.py`.

**Expected Outcome**

The script will first display messages indicating it is setting up the configuration, starting the 5 server processes, and launching the client for each protocol. You will see output similar to this as the system runs:

```
===== Evaluate HB1-Asym =====
[Configuration] ./experiments/failure_free/HB1-Asym, logs: /tmp/tmp.XXXXXX/var/log
[Start Server] start 5 replicas
[Start Client] send the workload
[Run] Evaluation in progress...
[Stop] stop the replicas

===== Evaluate SRR-ST =====
[Configuration] ./experiments/failure_free/SRR-ST, logs: /tmp/tmp.YYYYYY/var/log
[Start Server] start 5 replicas
[Start Client] send the workload
[Run] Evaluation in progress...
[Stop] stop the replicas
```

Once all samples are ready, the script will terminate all processes and calculate the average performance metrics. The key output to look for is the **final line**, which reports the good-case latency comparison:

```
===== Result =====
[E1] HB1-Asym: latency=<X> ms | SRR-ST: latency=<Y> ms
```

You should observe that `HB1-Asym` achieves a lower good-case latency than `SRR-ST`, which is consistent with **Figure 3** and **Table I** of the paper.

> **Note:** Exact values may vary with hardware and system load. If all three attempts time out, try `./scripts/run_experiment_1.sh 120`.


### Experiment 2: Throughput of Synchronous Protocols under Failures

This experiment aims to reproduce the results shown in **Figure 6** of the paper, which evaluates the throughput of HumBird-1 and SyncRR under the high-failure scenario where the number of faulty replicas is ⌊(n-1)/2⌋ and only replicas with odd-numbered IDs become faulty.

Following the same execution and logging setup as Experiment 1, this experiment runs 5 server replicas (with 2 simulated crash failures on odd-numbered replicas `1` and `3`) and 1 client process on the local machine, evaluating `HB1-Asym` (`experiments/failure-tps/HB1-Asym/conf.json`) and `SRR-ST` (`experiments/failure-tps/SRR-ST/conf.json`) over honest replicas `0`, `2`, and `4`.

**Instructions**

Run the following script from the project's root directory:

```bash
./scripts/run_experiment_2.sh 270
```

*   The optional argument sets the timeout per attempt (default `270` seconds). The script uses the same height 10–59 completion check as Experiment 1 on active replicas `0`, `2`, and `4`.

This script will:
1.  Configure and run `HB1-Asym` (`experiments/failure-tps/HB1-Asym/conf.json`) with 5 local replicas under two simulated failures.
2.  Configure and run `SRR-ST` (`experiments/failure-tps/SRR-ST/conf.json`) under the same failure setting.
3.  Extract and compare the average replica throughput of both protocols.

**Expected Outcome**

The script will first display messages indicating it is setting up the configuration, starting the 5 server processes, and launching the client for each protocol. You will see output similar to this as the system runs:

```
===== Evaluate HB1-Asym =====
[Configuration] ./experiments/failure-tps/HB1-Asym, logs: /tmp/tmp.XXXXXX/var/log
[Start Server] start 5 replicas
[Start Client] send the workload
[Run] Evaluation in progress...
[Stop] stop the replicas

===== Evaluate SRR-ST =====
[Configuration] ./experiments/failure-tps/SRR-ST, logs: /tmp/tmp.YYYYYY/var/log
[Start Server] start 5 replicas
[Start Client] send the workload
[Run] Evaluation in progress...
[Stop] stop the replicas
```

Once all samples are ready, the script will terminate all processes and calculate the average performance metrics. The key output to look for is the **final line**, which reports the throughput comparison:

```
===== Result =====
[E2] HB1-Asym: throughput=<X> tx/s | SRR-ST: throughput=<Y> tx/s
```

You should observe that `HB1-Asym` achieves higher throughput than `SRR-ST` under failures, which is consistent with **Figure 6** of the paper.

> **Note:** If all three attempts time out, try `./scripts/run_experiment_2.sh 300`.


### Experiment 3: Average Latency of Synchronous Protocols under Failures

This experiment aims to reproduce the results shown in **Figure 7** of the paper, which evaluates the average latency of HumBird-1 and SyncRR under ⌊(n-1)/2⌋ failures with random leader election.

Following the same failure and logging setup as Experiment 2, this experiment runs `HB1-Asym` (`experiments/failure-exp-lat/HB1-Asym/conf.json`) and `SRR-ST` (`experiments/failure-exp-lat/SRR-ST/conf.json`) across multiple repeated runs using consecutive leader seeds starting at `0`.

**Instructions**

Run the following script from the project's root directory:

```bash
./scripts/run_experiment_3.sh 150 60 1
```

*   The first argument sets the timeout per attempt (default `150` seconds).
*   The second argument sets the number of repeated runs per protocol (default: `60`).
*   The third argument sets the target round to sample starting from height 7 (default: `1`).

This script will:
1.  Configure and start 5 local replicas for `HB1-Asym` (`experiments/failure-exp-lat/HB1-Asym/conf.json`) for each consecutive leader seed, run the client workload, wait until active replicas `0`, `2`, and `4` record the target round, and stop all processes.
2.  Repeat the same procedure for `SRR-ST` (`experiments/failure-exp-lat/SRR-ST/conf.json`).
3.  Extract and compare the average latency of both protocols.

**Expected Outcome**

The script will first display messages indicating it is setting up the configuration, starting the 5 server processes, and launching the client for each run of both protocols. You will see output similar to this as the system runs:

```
===== Evaluate HB1-Asym =====
[Configuration] ./experiments/failure-exp-lat/HB1-Asym, logs: /tmp/tmp.XXXXXX/results
[Run] 1/60
[Start Server] start 5 replicas
[Start Client] send the workload
[Run] Evaluation in progress...
[Stop] stop the replicas
...

===== Evaluate SRR-ST =====
[Configuration] ./experiments/failure-exp-lat/SRR-ST, logs: /tmp/tmp.YYYYYY/results
[Run] 1/60
...
```

Once all runs are ready, the script will terminate all processes and calculate the average performance metrics. The key output to look for is the **final line**, which reports the average latency comparison:

```
===== Result =====
[E3] HB1-Asym: average latency=<X> ms | SRR-ST: average latency=<Y> ms
```

You should observe that `HB1-Asym` achieves a lower average latency than `SRR-ST`, which is consistent with **Figure 7** and **Table I** of the paper.

> **Note:** Due to random leader election and limited run time, the average latency may not converge quickly, so a single execution may occasionally fail to reproduce the expected trend. If this happens, retry multiple times with fewer runs (e.g., `./scripts/run_experiment_3.sh 150 30 1`) or increase the run count (e.g., `./scripts/run_experiment_3.sh 150 120 1`).


### Experiment 4: Good-Case Latency and Bandwidth Usage of Partially Synchronous Protocols

This experiment aims to reproduce the results shown in **Figure 8** and **Figure 9** of the paper, which evaluate the good-case latency and bandwidth usage of HumBird-2 and DispersedSimplex under the failure-free scenario.

Following the same execution and logging setup as Experiment 1, this experiment runs 16 server replicas and 1 client process on the local machine for `HumBird2` (`experiments/failure_free/HumBird2/conf.json`) and `DispersedSimplex` (`experiments/failure_free/DispersedSimplex/conf.json`).

**Instructions**

Run the following script from the project's root directory:

```bash
./scripts/run_experiment_4.sh 120
```

*   The optional argument sets the timeout per attempt (default `120` seconds).

This script will:
1.  Configure and run `HumBird2` (`experiments/failure_free/HumBird2/conf.json`) with 16 local replicas.
2.  Configure and run `DispersedSimplex` (`experiments/failure_free/DispersedSimplex/conf.json`) with 16 local replicas.
3.  Extract and compare both the good-case latency and total consensus bytes sent for both protocols.

**Expected Outcome**

The script will first display messages indicating it is setting up the configuration, starting the 16 server processes, and launching the client for each protocol. You will see output similar to this as the system runs:

```
===== Evaluate HumBird2 =====
[Configuration] ./experiments/failure_free/HumBird2, logs: /tmp/tmp.XXXXXX/var/log
[Start Server] start 16 replicas
[Start Client] send the workload
[Run] Evaluation in progress...
[Stop] stop the replicas

===== Evaluate DispersedSimplex =====
[Configuration] ./experiments/failure_free/DispersedSimplex, logs: /tmp/tmp.YYYYYY/var/log
[Start Server] start 16 replicas
[Start Client] send the workload
[Run] Evaluation in progress...
[Stop] stop the replicas
```

Once all samples are ready, the script will terminate all processes and calculate the average performance metrics. The key output to look for is the **final line**, which reports the good-case latency and bandwidth usage comparison:

```
===== Result =====
[E4] HumBird2: latency=<X> ms, sent=<B1> bytes | DispersedSimplex: latency=<Y> ms, sent=<B2> bytes
```

You should observe that `HumBird2` achieves lower consensus bandwidth usage (`sent` bytes) and lower good-case latency than `DispersedSimplex`, which is consistent with **Figure 8** and **Figure 9** of the paper.

> **Note:** If all three attempts time out, try `./scripts/run_experiment_4.sh 150`. We use 16 replicas by default for a clearer comparison. If hardware is limited, you may reduce the replica count (keeping `n = 3f + 1`) in `conf.json` and `scripts/run_experiment_4.sh`.
