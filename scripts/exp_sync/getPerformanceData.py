
import time
import re
import traceback
from pathlib import Path


FETCHED_LOGS_DIR = Path("../var/log")


def _resolve_eva_log_path(node_id, date=""):
    """Resolve the `Eva.log` path for one node."""
    node_dir = FETCHED_LOGS_DIR / str(node_id)
    if date:
        return node_dir / f"{date}_Eva.log"

    return node_dir / f"{time.strftime('%Y%m%d', time.localtime())}_Eva.log"


_CODEBASE_PERFORMANCE_PATTERN = re.compile(
    r"(?:epoch/slot|view/slot|epoch|view|slot)\s+(\d+)\s*,\s*height\s+(\d+)"
    r".*?at time\s+(-?\d+)"
    r".*?finalized at time\s+(-?\d+)"
    r".*?contains\s+(\d+)\s+transactions?"
    r".*?Latency:\s*(\d+)",
    re.IGNORECASE,
)


def _parse_codebase_performance_line(line):
    """Parse one Humbird or other protocol performance log line.

    The parser supports several sequence field names, including `view`, `slot`,
    `epoch`, `epoch/slot`, and `view/slot`.
    """
    match = _CODEBASE_PERFORMANCE_PATTERN.search(line)
    if not match:
        return None

    slot, height, proposed, finalized, txnum, latency = map(int, match.groups())
    return {
        "slot": slot,
        "height": height,
        "generate_time": proposed,
        "finalize_time": finalized,
        "tx_count": txnum,
        "latency": latency,
    }


def processCodebaseData(n, startHeight, stopHeight, option="", test="leader-allh", date=""):
    """Process Humbird and other protocol `Eva.log` files.

    This is the core statistic function for the current experiment results.

    Throughput is computed as total transactions divided by the sampled time span.
    Latency is the average latency of blocks in the sampled height range.
    """
    print("n:", n)

    if n <= 0:
        print("[Error] n must be greater than 0.")
        return 0.0, 0.0

    latencys = []
    throughputs = []

    for ID in range(0, n):
        filename = _resolve_eva_log_path(ID, date=date)

        if not filename.exists():
            print(f"[Error] ID:{ID} missing log file: {filename}")
            return 0.0, 0.0

        try:
            with open(filename, "r", encoding="utf8") as file:
                blocks = []
                lastHeight = 0
                while True:
                    line = file.readline()
                    if line == "":
                        if lastHeight == 0:
                            print(f"[Error] ID:{ID} no data in the eval.log")
                        else:
                            print(f"ID:{ID} Last line at height:{lastHeight}.\n")
                        break

                    # Support log variants using `view`, `slot`, `epoch`,
                    # `epoch/slot`, or `view/slot`.
                    parsed_block = _parse_codebase_performance_line(line)
                    if not parsed_block:
                        continue

                    height = parsed_block["height"]
                    txnum = parsed_block["tx_count"]
                    lastHeight = height

                    if height < startHeight:
                        continue
                    if (option != "dz" and txnum == 0) or height >= stopHeight:
                        print(f"ID:{ID} txnum:{txnum} == 0 or height = stopHeight:{stopHeight}.\n")
                        break

                    # Parse log lines into structured blocks first so sorting,
                    # missing heights, and duplicate heights are handled in one place.
                    blocks.append(parsed_block)

            blocks.sort(key=lambda block: block["height"])

            if len(blocks) == 0:
                print(f"[Error] ID:{ID} len(blocks) == 0")
                continue
            if option == "IgnoreFewDataFile" and blocks[-1]["height"] < stopHeight - 1:
                print(
                    f"[Error] Replica {ID}: highest block height {blocks[-1]['height']} < stopHeight-1:{stopHeight - 1}.\n"
                )
                continue

            total_tx = 0
            lostBlockNum = 0
            for i in range(0, len(blocks)):
                if blocks[i]["height"] >= stopHeight or (blocks[i]["tx_count"] == 0 and option != "dz"):
                    print(
                        f"[Error] ID:{ID} invalid block at height {blocks[i]['height']} or tx_count is 0"
                    )
                    return 0.0, 0.0

                if i > 0 and blocks[i - 1]["height"] > blocks[i]["height"]:
                    print("[Error] Sorting blocks failed: previous height > current height")
                    return 0.0, 0.0

                total_tx += blocks[i]["tx_count"]
                latencys.append(blocks[i]["latency"])

                if i > 0:
                    if blocks[i - 1]["height"] + 1 < blocks[i]["height"]:
                        print(
                            f"[Error] ID:{ID} missing heights: {blocks[i - 1]['height']} -> {blocks[i]['height']}"
                        )

                    if blocks[i - 1]["height"] == blocks[i]["height"]:
                        print(
                            f"[Error] ID:{ID} duplicated height: {blocks[i]['height']}. There might be uncle blocks."
                        )

                    if blocks[i - 1]["slot"] + 1 < blocks[i]["slot"]:
                        lostBlockNum += blocks[i]["slot"] - blocks[i - 1]["slot"] - 1
                        print(
                            f"[Warning] lost slots from {blocks[i - 1]['slot'] + 1} to {blocks[i]['slot'] - 1}; "
                            f"lostBlockNum:{lostBlockNum}"
                        )

            max_finalize_time = max(block["finalize_time"] for block in blocks)
            min_generate_time = min(block["generate_time"] for block in blocks)
            time_span = max_finalize_time - min_generate_time
            if time_span <= 0:
                print(f"[Error] ID:{ID} invalid time span: {time_span}")
                continue

            tps = (total_tx * 1000.0) / time_span
            idealtps = ((total_tx + blocks[0]["tx_count"] * lostBlockNum) * 1000.0) / time_span
            print("lostBlockNum:", lostBlockNum)
            print(f"ID:{ID} tps:{tps:.2f}.")
            print(f"ID:{ID} idealtps:{idealtps:.2f}.")
            throughputs.append(tps)

            m_throughput = sum(throughputs) / len(throughputs) if throughputs else 0.0
            m_latency = sum(latencys) / len(latencys) if latencys else 0.0
            print(
                f"(throughput tx/s, latency ms): "
                f"({m_throughput:.2f}, {m_latency:.2f})"
            )

        except Exception as e:
            print("exception:", e)
            traceback.print_exc()

    m_throughput = sum(throughputs) / len(throughputs) if throughputs else 0.0
    m_latency = sum(latencys) / len(latencys) if latencys else 0.0
    print(f"Final data: (throughput tx/s, latency ms): ({m_throughput:.2f}, {m_latency:.2f})")

    return m_throughput, m_latency




if __name__ == '__main__':
    
    tps, latency = processCodebaseData(n=5, startHeight=9, stopHeight=50)
    print(f"throughput(tps):{tps}, latency(ms):{latency}")
