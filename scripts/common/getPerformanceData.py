"""Local E1-E4 log extraction. Statistics copied from experiment_manager.py."""
import argparse
import json
import re
import sys
from functools import partial
from pathlib import Path


# Workflow
# 1. Read conf.json and locate each active replica's daily evaluation logs.
# 2. Check block heights for E1/E2/E4 or count rounds in each E3 run.
# 3. With --check, return a status to the polling script without printing metrics.
# 4. Otherwise, reread the completed logs and print one protocol's results.
#    E1 measures good-case latency, E2 throughput, E3 expected latency,
#    E4 good-case latency and bandwidth usage, and E4.2 throughput.

# Map numeric consensus IDs in conf.json to their protocol config keys.
PROTOCOL_KEYS = {
    2: "humbird1",
    3: "syncRR",
    4: "humbird2",
    5: "simplex",
}

# Match per-block performance log entries (slot/view/epoch, height, timestamps, tx count, latency).
_CODEBASE_PERFORMANCE_PATTERN = re.compile(
    r"(?:epoch/slot|view/slot|epoch|view|slot)\s+(\d+)\s*,\s*height\s+(\d+)"
    r".*?at time\s+(-?\d+)"
    r".*?finalized at time\s+(-?\d+)"
    r".*?contains\s+(\d+)\s+transactions?"
    r".*?Latency:\s*(\d+)",
    re.IGNORECASE,
)

# Match cumulative network traffic snapshots recorded at block finalization (used by E4).
_COMMUNICATION_PATTERN = re.compile(
    r"sent_bytes=(\d+)\s+"
    r"received_bytes=(\d+)\s+"
    r"sent_messages=(\d+)\s+"
    r"received_messages=(\d+)"
)

# Field names corresponding to the capture groups in _COMMUNICATION_PATTERN.
_COMMUNICATION_KEYS = (
    "sent_bytes",
    "received_bytes",
    "sent_messages",
    "received_messages",
)


def _resolve_logs(log_dir, node_ids, date=None):
    """Locate each active replica's daily *_Eva.log files in chronological order."""
    logs = {}
    for node in node_ids:
        directory = log_dir / str(node)
        # Keep a missing file as an empty list so polling still waits for this ID.
        if date:
            path = directory / f"{date}_Eva.log"
            logs[node] = [path] if path.is_file() else []
        else:
            # Sort YYYYMMDD filenames to read runs spanning midnight in order.
            logs[node] = sorted(directory.glob("????????_Eva.log"))
    return logs


def _print_performance(protocol, metric, throughput, latency, sent, invalid_nodes):
    """Format and print the E1/E2/E4 summary line for the requested metric."""
    # Reject partial E4 totals because missing replicas would understate traffic.
    if metric == "traffic":
        if invalid_nodes:
            raise ValueError(f"Missing communication data for replicas {invalid_nodes}")
        print(f"{protocol}: latency={latency:.2f} ms, bandwidth usage={sent:,} Bytes")
    # E2 and E4.2 report the mean of the per-replica transaction rates.
    elif metric == "throughput":
        print(f"{protocol}: throughput={throughput:.2f} tx/s")
    # E1 reports the mean latency across all selected block records.
    else:
        print(f"{protocol}: latency={latency:.2f} ms")


def _print_latency(protocol, latency, samples, expected):
    """Validate sample count and print the E3 average latency summary line."""
    # E3 expects one latency per active replica per seed when --runs is set.
    if expected and samples != expected:
        raise ValueError(f"{protocol}: found {samples} of {expected} samples")
    print(f"{protocol}: average latency={latency:.2f} ms")


def _parse_codebase_performance_line(line):
    """Parse one performance log line into a normalized dict with optional traffic counters."""
    # Leave the caller to distinguish unrelated messages from malformed block records.
    match = _CODEBASE_PERFORMANCE_PATTERN.search(line)
    if not match:
        return None

    # Normalize the different epoch, view, and slot labels to a single slot field.
    # Keep the logged latency and both timestamps for separate calculations.
    slot, height, proposed, finalized, txnum, latency = map(int, match.groups())
    result = {
        "slot": slot,
        "height": height,
        "generate_time": proposed,
        "finalize_time": finalized,
        "tx_count": txnum,
        "latency": latency,
        "communication": None,
    }

    # Attach cumulative counters when present. E1–E3 can use records without them.
    communication_match = _COMMUNICATION_PATTERN.search(line)
    if communication_match:
        result["communication"] = dict(
            zip(_COMMUNICATION_KEYS, map(int, communication_match.groups()))
        )

    return result


def _records(paths):
    """Yield parsed performance records from complete newline-terminated lines across log files."""
    # Read one daily file at a time and retain line numbers for error reports.
    for path in paths:
        with path.open(encoding="utf8") as file:
            for number, line in enumerate(file, 1):
                # A later poll rereads the file and picks up the completed line.
                if not line.endswith("\n"):
                    break  # The replica may still be writing this record.
                # Yield one finalized block at a time. Ignore ordinary messages but flag
                # malformed performance lines so a corrupt record cannot silently disappear.
                record = _parse_codebase_performance_line(line)
                if record:
                    yield record
                elif "[Performance]" in line:
                    raise ValueError(f"Invalid performance record in {path} at line {number}")


def _throughput_records(paths, *, start, stop):
    """Read one block per measured height and emit the closing block last for E4.2."""
    # A replica can log height 59 after height 60. Defer the closing record
    # until all measured heights are present so polling and extraction agree.
    # seen tracks distinct heights in [start, stop) for this replica.
    # closing stores a block at or above stop as evidence of progress.
    seen = set()
    closing = None
    for record in _records(paths):
        height = record["height"]
        if height >= stop:
            # Keep reading. For example, the log may contain 58, 60, 61, 59.
            # Neither 60 nor 61 contributes transactions to the measurement.
            closing = record
        elif height >= start and height not in seen:
            # Count the transactions at each finalized height only once.
            seen.add(height)
            yield record
        # Both callers stop at the first record at or above stop. Pass it
        # to them only after yielding all 50 heights (10 through 59).
        # If the file ends earlier, --check returns 1 and the shell polls again.
        if closing is not None and len(seen) == stop - start:
            yield closing
            return


def processCodebaseData(startHeight, stopHeight, option="", *, logs, protocol, metric, read_records=_records):
    """Aggregate E1/E2/E4 throughput, latency, proposal intervals, and traffic deltas over [startHeight, stopHeight)."""
    # Pool latencies and proposal intervals across replicas. For throughput,
    # each replica contributes one rate for the whole measurement window.
    latencys = []
    throughputs = []
    proposed_intervals = []

    # Sum cumulative counter differences across replicas with valid snapshots.
    system_communication = {key: 0 for key in _COMMUNICATION_KEYS}
    valid_communication_nodes = []

    for ID, paths in logs.items():
        try:
            # For the default window, save the counters at height 9 and collect
            # blocks at heights 10–59 from this replica's log.
            blocks = []
            baseline_communication = None
            # Use the same reader as the readiness check so a late block
            # accepted during polling also contributes to the final rate.
            for parsed_block in read_records(paths):
                height = parsed_block["height"]
                if height == startHeight - 1:
                    baseline_communication = parsed_block["communication"]
                if height < startHeight:
                    continue
                # Stop before height 60. Empty blocks also end collection unless "dz" allows them.
                if (option != "dz" and parsed_block["tx_count"] == 0) or height >= stopHeight:
                    break
                blocks.append(parsed_block)

            # Order records by height before comparing adjacent blocks.
            blocks.sort(key=lambda block: block["height"])

            # Skip replicas with no usable blocks. In IgnoreFewDataFile mode, also
            # skip replicas that did not reach the last requested block.
            if len(blocks) == 0:
                print(f"Replica {ID}: no sampled blocks", file=sys.stderr)
                continue
            if option == "IgnoreFewDataFile" and blocks[-1]["height"] < stopHeight - 1:
                print(f"Replica {ID}: incomplete height range", file=sys.stderr)
                continue

            # Validate monotonic traffic snapshots and accumulate this replica's communication delta.
            # Incomplete snapshots only exclude this replica from traffic totals.
            communication_error = None
            # When measurement starts at height 1, use zero initial counters.
            if startHeight == 1:
                baseline_communication = {key: 0 for key in _COMMUNICATION_KEYS}
            elif baseline_communication is None:
                communication_error = f"missing baseline snapshot at height {startHeight - 1}"

            # Use the last included block's counters. Using height 60 instead of 59
            # would include one extra block's traffic in the default window.
            if blocks[-1]["height"] != stopHeight - 1:
                communication_error = f"missing final snapshot at height {stopHeight - 1}"
            elif blocks[-1]["communication"] is None:
                communication_error = f"missing traffic counters at height {stopHeight - 1}"

            # Check the baseline and every intermediate block for missing counters.
            snapshots = [baseline_communication] + [
                block["communication"] for block in blocks
            ]
            if communication_error is None and any(snapshot is None for snapshot in snapshots):
                communication_error = "missing traffic counters in sample"

            # Compare adjacent snapshots to detect a counter reset within the window.
            if communication_error is None:
                for previous, current in zip(snapshots, snapshots[1:]):
                    if any(current[key] < previous[key] for key in _COMMUNICATION_KEYS):
                        communication_error = "traffic counter decreased during sample"
                        break

            # Only E4 reports traffic errors. Other metrics can use the block timings.
            if communication_error is not None:
                if metric == "traffic":
                    print(f"Replica {ID}: {communication_error}", file=sys.stderr)
            else:
                # Subtract the baseline once per replica. Adding cumulative readings
                # directly would count the same earlier traffic many times.
                end_communication = blocks[-1]["communication"]
                communication_delta = {
                    key: end_communication[key] - baseline_communication[key]
                    for key in _COMMUNICATION_KEYS
                }
                # Track contributors so the output step can reject a partial system total.
                for key in _COMMUNICATION_KEYS:
                    system_communication[key] += communication_delta[key]
                valid_communication_nodes.append(ID)

            # Accumulate transaction counts, latencies, and consecutive-slot proposal intervals.
            total_tx = 0
            lostBlockNum = 0
            for i in range(0, len(blocks)):
                # Check the upper bound, transaction count, and height order before aggregation.
                if blocks[i]["height"] >= stopHeight or (blocks[i]["tx_count"] == 0 and option != "dz"):
                    print(f"Replica {ID}: invalid block", file=sys.stderr)
                    return

                if i > 0 and blocks[i - 1]["height"] > blocks[i]["height"]:
                    print("Invalid height order", file=sys.stderr)
                    return

                # Count transactions locally for this replica's rate. Each block record
                # also contributes one latency to the mean across all replicas.
                total_tx += blocks[i]["tx_count"]
                latencys.append(blocks[i]["latency"])

                if i > 0:
                    # Warn about gaps and repeated heights without dropping either record.
                    if blocks[i - 1]["height"] + 1 < blocks[i]["height"]:
                        print(f"Replica {ID}: missing height before {blocks[i]['height']}", file=sys.stderr)

                    if blocks[i - 1]["height"] == blocks[i]["height"]:
                        print(f"Replica {ID}: repeated height {blocks[i]['height']}", file=sys.stderr)

                    # Track skipped slots separately from gaps in block height.
                    if blocks[i - 1]["slot"] + 1 < blocks[i]["slot"]:
                        lostBlockNum += blocks[i]["slot"] - blocks[i - 1]["slot"] - 1

                    # Only adjacent slots contribute intervals. A gap would include skipped slots.
                    if blocks[i]["slot"] == blocks[i - 1]["slot"] + 1:
                        proposed_intervals.append(blocks[i]["generate_time"] - blocks[i - 1]["generate_time"])

            # Compute per-replica throughput (tx/s) over the sampled time window.
            # Measure milliseconds from the earliest proposal to the latest
            # finalization, including any gaps between blocks.
            max_finalize_time = max(block["finalize_time"] for block in blocks)
            min_generate_time = min(block["generate_time"] for block in blocks)
            time_span = max_finalize_time - min_generate_time
            if time_span <= 0:
                print(f"Replica {ID}: invalid time span {time_span}", file=sys.stderr)
                continue

            # Convert transactions per millisecond to transactions per second.
            # E4.2 uses the same formula as E2. The final result averages
            # these rates because all replicas finalize the same transactions.
            tps = (total_tx * 1000.0) / time_span

            throughputs.append(tps)

            # Update the running means with all records processed so far.
            m_throughput = sum(throughputs) / len(throughputs) if throughputs else 0.0
            m_latency = sum(latencys) / len(latencys) if latencys else 0.0
            m_interval = sum(proposed_intervals) / len(proposed_intervals) if proposed_intervals else 0.0

        # Include the replica ID in errors passed to the command-line handler.
        except (OSError, ValueError, KeyError, TypeError) as exc:
            raise ValueError(f"Replica {ID}: {exc}") from exc

    # Recompute the means after all replicas. An empty list contributes zero,
    # for example when no two blocks were proposed in consecutive slots.
    m_throughput = sum(throughputs) / len(throughputs) if throughputs else 0.0
    m_latency = sum(latencys) / len(latencys) if latencys else 0.0
    m_interval = sum(proposed_intervals) / len(proposed_intervals) if proposed_intervals else 0.0

    # Identify replicas missing from the traffic total before printing.
    invalid_nodes = sorted(set(logs) - set(valid_communication_nodes))
    _print_performance(
        protocol, metric, m_throughput, m_latency, system_communication["sent_bytes"], invalid_nodes
    )

    return m_throughput, m_latency, m_interval


def _heights_ready(logs, start, stop, traffic, *, read_records=_records):
    """Return True when every active replica has complete blocks for [start, stop) and, for E4, valid traffic counters."""
    # E4 needs the counters just before the first measured block. For heights
    # 10–59, also require the block at height 9 as the traffic baseline.
    first = start - 1 if traffic and start > 1 else start
    for node, paths in logs.items():
        # Check each replica independently. Count each height once even when
        # several log entries report the same block height.
        heights = set()
        previous = None
        # E4.2 delays the closing block until all measured heights are present.
        # The original experiments read records in file order.
        for record in read_records(paths):
            height = record["height"]
            # A finalized block at height 60 or higher closes the default window.
            # Break before adding that block to the measured heights.
            if height >= stop:
                break
            # Skip earlier blocks while retaining the extra baseline for E4.
            if height < first:
                continue
            # Reject empty measured blocks. The baseline may be empty.
            if height >= start and not record["tx_count"]:
                raise ValueError(f"Replica {node}: empty block at height {height}")
            # E4 requires all four cumulative counters at every required height.
            # A decrease from the previous record invalidates the measurement.
            if traffic:
                counters = record["communication"]
                if not counters or (previous and any(counters[k] < previous[k] for k in counters)):
                    raise ValueError(f"Replica {node}: invalid traffic counters at height {height}")
                previous = counters
            heights.add(height)
        else:
            # Another slot can still finalize at the last sampled height.
            # The loop ended without a break. Wait for a block at or above
            # the stop height even if every block at heights 10–59 is present.
            return False
        # Only heights in [first, stop) entered the set. The expected size
        # proves none are missing (50 distinct heights for E1/E2, 51 for E4
        # with the default bounds and the extra baseline).
        if len(heights) != stop - first:
            return False
    # Every active replica has logged the full range and a closing block.
    return True


def _samples_ready(logs, consensus, runs, target_round):
    """Return True when every active replica has logged target_round rounds (from height 7) for all runs (E3)."""
    # Read each replica's merged log independently in seed order.
    for paths in logs:
        rounds = []
        for record in _records(paths):
            # Each block at height 1 starts a new run. A separate set per run
            # keeps repeated slots from inflating the round count.
            if record["height"] == 1:
                rounds.append(set())
            # Without an initial block at height 1, records cannot be assigned to a run.
            if not rounds:
                raise ValueError(f"Missing initial height 1 in {paths[0]}")
            # Ignore blocks below height 7 when counting eligible rounds.
            if record["height"] < 7:
                continue
            # Count distinct odd slots for Humbird-1. For SyncRR the parser
            # stores each epoch number in the slot field.
            slot = record["slot"]
            if consensus != 2 or slot % 2 == 1:
                rounds[-1].add(slot)
        # If --runs was omitted, infer the count from the first replica.
        if runs is None:
            runs = len(rounds)
        # Require the same run count on every replica and enough eligible
        # rounds in every run, including the last one.
        if not rounds or len(rounds) != runs or any(len(slots) < target_round for slots in rounds):
            return False
    return True


def getExpectedLatency(targetR, consensus, *, logs, protocol, expected_samples=None):
    """Compute E3 average latency using the first record of targetR-th round (from height 7) in each run."""

    # Pool one latency per replica and seed. The separate slot grouping
    # does not affect the weight of each record in the reported mean.
    all_latencys = []
    slot_latencies = {}

    for ID, paths in logs.items():
        # Distinguish a missing file from a log with no complete block records.
        if not paths:
            print(f"Replica {ID}: missing log", file=sys.stderr)
            continue

        try:
            # Read the daily files in order before splitting the merged log by seed.
            all_records = list(_records(paths))

            if not all_records:
                print(f"Replica {ID}: empty log", file=sys.stderr)
                continue

            # Each height 1 starts a new run in the appended log.
            runs = []
            current_run = []
            for record in all_records:
                if record["height"] == 1:
                    if current_run:
                        runs.append(current_run)
                    current_run = [record]
                else:
                    current_run.append(record)
            # Save the last run explicitly because no subsequent height 1 closes it.
            if current_run:
                runs.append(current_run)

            for run_idx, run in enumerate(runs):
                # Restart round counting for each seed. Only blocks at height 7 or
                # above can supply the requested latency.
                eligible = [r for r in run if r["height"] >= 7]
                if not eligible:
                    continue

                target_record = None

                if consensus == 2:
                    # A Humbird-1 round starts on an odd slot.
                    round_count = 0
                    seen_odd_slots = set()
                    for record in eligible:
                        slot = record["slot"]
                        # Count each odd slot once and take the first record of the target round.
                        if slot % 2 == 1 and slot not in seen_odd_slots:
                            seen_odd_slots.add(slot)
                            round_count += 1
                            if round_count == targetR:
                                target_record = record
                                break
                elif consensus in (3, 37):
                    # Each distinct SyncRR epoch starts a new round.
                    round_count = 0
                    seen_slots = set()
                    for record in eligible:
                        slot = record["slot"]
                        # Multiple blocks can share an epoch. Select the first block
                        # from the requested distinct epoch in log order.
                        if slot not in seen_slots:
                            seen_slots.add(slot)
                            round_count += 1
                            if round_count == targetR:
                                target_record = record
                                break
                else:
                    # For other consensus IDs, count every distinct slot once.
                    round_count = 0
                    seen_slots = set()
                    for record in eligible:
                        slot = record["slot"]
                        if slot not in seen_slots:
                            seen_slots.add(slot)
                            round_count += 1
                            if round_count == targetR:
                                target_record = record
                                break

                # Use the selected block's logged latency directly. Each replica
                # contributes at most one value for this seed.
                if target_record:
                    latency = target_record["latency"]
                    slot = target_record["slot"]
                    all_latencys.append(latency)
                    slot_latencies.setdefault(slot, []).append(latency)
                else:
                    # Identify the missing replica and run before checking the final count.
                    print(f"Replica {ID}: missing round {targetR} in run {run_idx}", file=sys.stderr)

            m_latency = sum(all_latencys) / len(all_latencys) if all_latencys else 0.0

        except (OSError, ValueError, KeyError, TypeError) as exc:
            raise ValueError(f"Replica {ID}: {exc}") from exc

    # Average all selected records and check the number of replica/run
    # pairs before printing the E3 result.
    m_latency = sum(all_latencys) / len(all_latencys) if all_latencys else 0.0

    _print_latency(protocol, m_latency, len(all_latencys), expected_samples)

    return m_latency


def main():
    """Parse CLI arguments, check log readiness (--check), and dispatch E1-E4 metric extraction."""
    parser = argparse.ArgumentParser(description=__doc__)
    
    # The shell supplies the protocol config and the parent of the replica log directories.
    parser.add_argument("config", type=Path)
    parser.add_argument("log_dir", type=Path)

    # E1/E2/E4 use a half-open height range. E3 uses --runs and
    # --target-round. All modes support polling and daily log selection.
    parser.add_argument("--start-height", type=int, default=10)
    parser.add_argument("--stop-height", type=int, help="exclusive upper bound")
    # E4 and E4.2 share the same consensus IDs. The flag selects E4.2
    # independently of the configuration filename.
    parser.add_argument("--throughput", action="store_true",
                        help="report mean per-replica throughput (tx/s) for a block height range")
    parser.add_argument("--runs", type=int)
    parser.add_argument("--check", action="store_true", help="exit 0 when ready, 1 while waiting, 2 on error")
    parser.add_argument("--target-round", type=int, default=1)
    parser.add_argument("--date", help="YYYYMMDD for a directory containing multiple dates")
    args = parser.parse_args()

    # Load experiment config and determine protocol, failure mode, and active replicas.
    config = json.loads(args.config.read_text(encoding="utf8"))
    consensus = config["consensus"]
    if consensus not in PROTOCOL_KEYS:
        parser.error(f"Unsupported consensus ID: {consensus}")
    # Use the configuration's parent directory as the printed protocol name.
    protocol = args.config.parent.name
    # Read the selected protocol's test setting to identify simulated crashes.
    failures = config[PROTOCOL_KEYS[consensus]]["test"] == "leader-1h1m"
    replicas = [int(r["id"]) for r in config["replicas"]]
    # In the supplied 2f+1 configurations, odd replicas simulate crashes.
    active = [node for node in replicas if node % 2 == 0] if failures else replicas
    # Only active replicas must provide logs before the experiment can finish.
    logs = _resolve_logs(args.log_dir, active, args.date)
    if not active:
        parser.error("No active replicas")

    if config["recordVirtualTxInfo"]:
        if args.throughput:
            parser.error("--throughput requires block logs, not E3 round logs")
        # E3 checks one run during execution and the merged runs at the end.
        # An explicit count prevents polling from accepting too few runs.
        if args.check and args.runs is None:
            parser.error("--check requires --runs for E3")
        if args.target_round < 1 or (args.runs is not None and args.runs < 1):
            parser.error("round and run counts must be positive")
        ready = _samples_ready(logs.values(), consensus, args.runs, args.target_round)
    else:
        # E1/E2/E4 require a nonempty interval of positive block heights.
        if args.stop_height is None or not 1 <= args.start_height < args.stop_height:
            parser.error("specify --stop-height greater than --start-height")
        # E4.2 uses the E2 throughput calculation for the same protocols as E4.
        # Only the original E4 needs traffic counters and a baseline at start - 1.
        read_records = _records
        if args.throughput:
            metric = "throughput"
            # partial fixes the two height bounds without reading any files.
            # With the default E4.2 script arguments, calling read_records(paths)
            # later calls _throughput_records(paths, start=10, stop=60).
            read_records = partial(_throughput_records, start=args.start_height, stop=args.stop_height)
        elif consensus in (4, 5):
            metric = "traffic"
        else:
            metric = "throughput" if failures else "latency"
        # Only traffic mode checks cumulative counters starting at height 9.
        ready = _heights_ready(
            logs, args.start_height, args.stop_height, metric == "traffic", read_records=read_records,
        )

    # In --check mode, report readiness via exit code (0 = ready, 1 = still incomplete).
    if args.check:
        sys.exit(0 if ready else 1)
    # Outside polling mode, fail instead of printing a partial result.
    if not ready:
        raise ValueError(f"Incomplete sample in {args.log_dir} for the requested range or runs")

    # Dispatch to E3 round-based latency extraction or E1/E2/E4 height-range extraction.
    if config["recordVirtualTxInfo"]:
        # Expect one target-round latency per active replica for each seed.
        expected = args.runs * len(active) if args.runs else None
        getExpectedLatency(
            args.target_round, consensus,
            logs=logs, protocol=protocol, expected_samples=expected,
        )
        return

    # Aggregate the validated block window and print the selected E1/E2/E4 metric.
    processCodebaseData(
        args.start_height, args.stop_height,
        logs=logs, protocol=protocol, metric=metric, read_records=read_records,
    )


if __name__ == "__main__":
    # Exit with code 2 on extraction/validation errors so polling callers stop retrying.
    try:
        main()
    except (OSError, ValueError, KeyError, TypeError) as exc:
        print(f"Extraction error: {exc}", file=sys.stderr)
        sys.exit(2)
