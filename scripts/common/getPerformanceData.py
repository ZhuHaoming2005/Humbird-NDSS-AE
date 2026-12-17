"""Local E1-E4 log extraction. Statistics copied from experiment_manager.py."""
import argparse
import json
import re
import sys
from pathlib import Path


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
        if date:
            path = directory / f"{date}_Eva.log"
            logs[node] = [path] if path.is_file() else []
        else:
            logs[node] = sorted(directory.glob("????????_Eva.log"))
    return logs


def _print_performance(protocol, metric, throughput, latency, sent, invalid_nodes):
    """Format and print the E1/E2/E4 summary line for the requested metric."""
    if metric == "traffic":
        if invalid_nodes:
            raise ValueError(f"Missing communication data for replicas {invalid_nodes}")
        print(f"{protocol}: latency={latency:.2f} ms, sent={sent:,} bytes")
    elif metric == "throughput":
        print(f"{protocol}: throughput={throughput:.2f} tx/s")
    else:
        print(f"{protocol}: latency={latency:.2f} ms")


def _print_latency(protocol, latency, samples, expected):
    """Validate sample count and print the E3 average latency summary line."""
    if expected and samples != expected:
        raise ValueError(f"{protocol}: found {samples} of {expected} samples")
    print(f"{protocol}: average latency={latency:.2f} ms")


def _parse_codebase_performance_line(line):
    """Parse one performance log line into a normalized dict with optional traffic counters."""
    match = _CODEBASE_PERFORMANCE_PATTERN.search(line)
    if not match:
        return None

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

    communication_match = _COMMUNICATION_PATTERN.search(line)
    if communication_match:
        result["communication"] = dict(
            zip(_COMMUNICATION_KEYS, map(int, communication_match.groups()))
        )

    return result


def _records(paths):
    """Yield parsed performance records from complete newline-terminated lines across log files."""
    for path in paths:
        with path.open(encoding="utf8") as file:
            for number, line in enumerate(file, 1):
                if not line.endswith("\n"):
                    break  # The replica may still be writing this record.
                record = _parse_codebase_performance_line(line)
                if record:
                    yield record
                elif "[Performance]" in line:
                    raise ValueError(f"Invalid performance record in {path} at line {number}")


def processCodebaseData(startHeight, stopHeight, option="", *, logs, protocol, metric):
    """Aggregate E1/E2/E4 throughput, latency, proposal intervals, and traffic deltas over [startHeight, stopHeight)."""
    latencys = []
    throughputs = []
    proposed_intervals = []

    # Sum cumulative counter differences across replicas with valid snapshots.
    system_communication = {key: 0 for key in _COMMUNICATION_KEYS}
    valid_communication_nodes = []

    for ID, paths in logs.items():
        try:
            # Collect sampled blocks in [startHeight, stopHeight) and the baseline snapshot at startHeight - 1.
            blocks = []
            baseline_communication = None
            for parsed_block in _records(paths):
                height = parsed_block["height"]
                if height == startHeight - 1:
                    baseline_communication = parsed_block["communication"]
                if height < startHeight:
                    continue
                if (option != "dz" and parsed_block["tx_count"] == 0) or height >= stopHeight:
                    break
                blocks.append(parsed_block)

            blocks.sort(key=lambda block: block["height"])

            if len(blocks) == 0:
                print(f"Replica {ID}: no sampled blocks", file=sys.stderr)
                continue
            if option == "IgnoreFewDataFile" and blocks[-1]["height"] < stopHeight - 1:
                print(f"Replica {ID}: incomplete height range", file=sys.stderr)
                continue

            # Validate monotonic traffic snapshots and accumulate this replica's communication delta.
            # Incomplete snapshots only exclude this replica from traffic totals.
            communication_error = None
            if startHeight == 1:
                baseline_communication = {key: 0 for key in _COMMUNICATION_KEYS}
            elif baseline_communication is None:
                communication_error = f"missing baseline snapshot at height {startHeight - 1}"

            if blocks[-1]["height"] != stopHeight - 1:
                communication_error = f"missing final snapshot at height {stopHeight - 1}"
            elif blocks[-1]["communication"] is None:
                communication_error = f"missing traffic counters at height {stopHeight - 1}"

            snapshots = [baseline_communication] + [
                block["communication"] for block in blocks
            ]
            if communication_error is None and any(snapshot is None for snapshot in snapshots):
                communication_error = "missing traffic counters in sample"

            if communication_error is None:
                for previous, current in zip(snapshots, snapshots[1:]):
                    if any(current[key] < previous[key] for key in _COMMUNICATION_KEYS):
                        communication_error = "traffic counter decreased during sample"
                        break

            if communication_error is not None:
                if metric == "traffic":
                    print(f"Replica {ID}: {communication_error}", file=sys.stderr)
            else:
                end_communication = blocks[-1]["communication"]
                communication_delta = {
                    key: end_communication[key] - baseline_communication[key]
                    for key in _COMMUNICATION_KEYS
                }
                for key in _COMMUNICATION_KEYS:
                    system_communication[key] += communication_delta[key]
                valid_communication_nodes.append(ID)

            # Accumulate transaction counts, latencies, and consecutive-slot proposal intervals.
            total_tx = 0
            lostBlockNum = 0
            for i in range(0, len(blocks)):
                if blocks[i]["height"] >= stopHeight or (blocks[i]["tx_count"] == 0 and option != "dz"):
                    print(f"Replica {ID}: invalid block", file=sys.stderr)
                    return

                if i > 0 and blocks[i - 1]["height"] > blocks[i]["height"]:
                    print("Invalid height order", file=sys.stderr)
                    return

                total_tx += blocks[i]["tx_count"]
                latencys.append(blocks[i]["latency"])

                if i > 0:
                    if blocks[i - 1]["height"] + 1 < blocks[i]["height"]:
                        print(f"Replica {ID}: missing height before {blocks[i]['height']}", file=sys.stderr)

                    if blocks[i - 1]["height"] == blocks[i]["height"]:
                        print(f"Replica {ID}: repeated height {blocks[i]['height']}", file=sys.stderr)

                    if blocks[i - 1]["slot"] + 1 < blocks[i]["slot"]:
                        lostBlockNum += blocks[i]["slot"] - blocks[i - 1]["slot"] - 1

                    if blocks[i]["slot"] == blocks[i - 1]["slot"] + 1:
                        proposed_intervals.append(blocks[i]["generate_time"] - blocks[i - 1]["generate_time"])

            # Compute per-replica throughput (tx/s) over the sampled time window.
            max_finalize_time = max(block["finalize_time"] for block in blocks)
            min_generate_time = min(block["generate_time"] for block in blocks)
            time_span = max_finalize_time - min_generate_time
            if time_span <= 0:
                print(f"Replica {ID}: invalid time span {time_span}", file=sys.stderr)
                continue

            tps = (total_tx * 1000.0) / time_span

            throughputs.append(tps)

            m_throughput = sum(throughputs) / len(throughputs) if throughputs else 0.0
            m_latency = sum(latencys) / len(latencys) if latencys else 0.0
            m_interval = sum(proposed_intervals) / len(proposed_intervals) if proposed_intervals else 0.0

        except (OSError, ValueError, KeyError, TypeError) as exc:
            raise ValueError(f"Replica {ID}: {exc}") from exc

    m_throughput = sum(throughputs) / len(throughputs) if throughputs else 0.0
    m_latency = sum(latencys) / len(latencys) if latencys else 0.0
    m_interval = sum(proposed_intervals) / len(proposed_intervals) if proposed_intervals else 0.0

    invalid_nodes = sorted(set(logs) - set(valid_communication_nodes))
    _print_performance(
        protocol, metric, m_throughput, m_latency, system_communication["sent_bytes"], invalid_nodes
    )

    return m_throughput, m_latency, m_interval


def _heights_ready(logs, start, stop, traffic):
    """Return True when every active replica has complete blocks for [start, stop) and, for E4, valid traffic counters."""
    first = start - 1 if traffic and start > 1 else start
    for node, paths in logs.items():
        heights = set()
        previous = None
        for record in _records(paths):
            height = record["height"]
            if height >= stop:
                break
            if height < first:
                continue
            if height >= start and not record["tx_count"]:
                raise ValueError(f"Replica {node}: empty block at height {height}")
            if traffic:
                counters = record["communication"]
                if not counters or (previous and any(counters[k] < previous[k] for k in counters)):
                    raise ValueError(f"Replica {node}: invalid traffic counters at height {height}")
                previous = counters
            heights.add(height)
        else:
            # Another slot can still finalize at the last sampled height.
            return False
        if len(heights) != stop - first:
            return False
    return True


def _samples_ready(logs, consensus, runs, target_round):
    """Return True when every active replica has logged target_round rounds (from height 7) for all runs (E3)."""
    for paths in logs:
        rounds = []
        for record in _records(paths):
            if record["height"] == 1:
                rounds.append(set())
            if not rounds:
                raise ValueError(f"Missing initial height 1 in {paths[0]}")
            if record["height"] < 7:
                continue
            slot = record["slot"]
            if consensus != 2 or slot % 2 == 1:
                rounds[-1].add(slot)
        if runs is None:
            runs = len(rounds)
        if not rounds or len(rounds) != runs or any(len(slots) < target_round for slots in rounds):
            return False
    return True


def getExpectedLatency(targetR, consensus, *, logs, protocol, expected_samples=None):
    """Compute E3 average latency using the first record of targetR-th round (from height 7) in each run."""

    all_latencys = []
    slot_latencies = {}

    for ID, paths in logs.items():
        if not paths:
            print(f"Replica {ID}: missing log", file=sys.stderr)
            continue

        try:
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
            if current_run:
                runs.append(current_run)

            # Height 6 is the timing baseline. Count rounds starting at height 7.
            for run_idx, run in enumerate(runs):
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
                        if slot not in seen_slots:
                            seen_slots.add(slot)
                            round_count += 1
                            if round_count == targetR:
                                target_record = record
                                break
                else:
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

                if target_record:
                    latency = target_record["latency"]
                    slot = target_record["slot"]
                    all_latencys.append(latency)
                    slot_latencies.setdefault(slot, []).append(latency)
                else:
                    print(f"Replica {ID}: missing round {targetR} in run {run_idx}", file=sys.stderr)

            m_latency = sum(all_latencys) / len(all_latencys) if all_latencys else 0.0

        except (OSError, ValueError, KeyError, TypeError) as exc:
            raise ValueError(f"Replica {ID}: {exc}") from exc

    m_latency = sum(all_latencys) / len(all_latencys) if all_latencys else 0.0

    _print_latency(protocol, m_latency, len(all_latencys), expected_samples)

    return m_latency


def main():
    """Parse CLI arguments, check log readiness (--check), and dispatch E1-E4 metric extraction."""
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("config", type=Path)
    parser.add_argument("log_dir", type=Path)
    parser.add_argument("--start-height", type=int, default=10)
    parser.add_argument("--stop-height", type=int, help="exclusive upper bound")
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
    protocol = args.config.parent.name
    failures = config[PROTOCOL_KEYS[consensus]]["test"] == "leader-1h1m"
    replicas = [int(r["id"]) for r in config["replicas"]]
    # In the supplied 2f+1 configurations, odd replicas simulate crashes.
    active = [node for node in replicas if node % 2 == 0] if failures else replicas
    logs = _resolve_logs(args.log_dir, active, args.date)
    if not active:
        parser.error("No active replicas")

    # Validate mode-specific arguments and check whether required log samples are complete.
    if config["recordVirtualTxInfo"]:
        if args.check and args.runs is None:
            parser.error("--check requires --runs for E3")
        if args.target_round < 1 or (args.runs is not None and args.runs < 1):
            parser.error("round and run counts must be positive")
        ready = _samples_ready(logs.values(), consensus, args.runs, args.target_round)
    else:
        if args.stop_height is None or not 1 <= args.start_height < args.stop_height:
            parser.error("specify --stop-height greater than --start-height")
        metric = "throughput" if failures else "latency"
        if consensus in (4, 5):
            metric = "traffic"
        ready = _heights_ready(logs, args.start_height, args.stop_height, metric == "traffic")

    # In --check mode, report readiness via exit code (0 = ready, 1 = still incomplete).
    if args.check:
        sys.exit(0 if ready else 1)
    if not ready:
        raise ValueError(f"Incomplete sample in {args.log_dir} for the requested range or runs")

    # Dispatch to E3 round-based latency extraction or E1/E2/E4 height-range extraction.
    if config["recordVirtualTxInfo"]:
        expected = args.runs * len(active) if args.runs else None
        getExpectedLatency(
            args.target_round, consensus,
            logs=logs, protocol=protocol, expected_samples=expected,
        )
        return

    processCodebaseData(
        args.start_height, args.stop_height,
        logs=logs, protocol=protocol, metric=metric,
    )


if __name__ == "__main__":
    # Exit with code 2 on extraction/validation errors so polling callers stop retrying.
    try:
        main()
    except (OSError, ValueError, KeyError, TypeError) as exc:
        print(f"Extraction error: {exc}", file=sys.stderr)
        sys.exit(2)
