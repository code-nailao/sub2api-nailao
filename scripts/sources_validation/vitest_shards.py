#!/usr/bin/env python3
"""Compare full Main Vitest with three native shards on one runner."""

import argparse
import json
import os
from collections import Counter
from dataclasses import dataclass
from pathlib import Path
import signal
import subprocess
import tempfile
import time

FRONTEND = Path(__file__).resolve().parents[2] / "frontend"
SHARDS = ("1/3", "2/3", "3/3")
COMMAND = ["pnpm", "exec", "vitest"]
SAFE_FLAGS = ["--no-cache", "--no-color", "--pool=forks", "--minWorkers=1"]
TIME_LIMIT = 900
STATUSES = {"passed", "failed", "pending", "skipped", "todo"}


@dataclass(frozen=True)
class ProcessResult:
    returncode: int | None
    elapsed: float


@dataclass(frozen=True)
class TestReport:
    files: dict[str, Counter]
    failed_files: set[str]
    empty_files: set[str]
    counts: Counter
    pending_suites: int
    success: bool


def completed(commands, directory):
    """Bound the trial and retain JSON and stdout separately for local diagnosis."""
    processes, results = {}, {}
    started = time.monotonic()
    env = {**os.environ, "CI": "true"}
    try:
        for label, args in commands.items():
            with (directory / f"{label}.log").open("wb") as log:
                proc = subprocess.Popen(
                    COMMAND + args, cwd=FRONTEND, env=env, stdout=log,
                    stderr=subprocess.STDOUT, start_new_session=True,
                )
                processes[label] = (proc, time.monotonic())
        while processes:
            now = time.monotonic()
            for label, (proc, launched) in list(processes.items()):
                if proc.poll() is not None:
                    results[label] = ProcessResult(proc.returncode, now - launched)
                    del processes[label]
            if now - started >= TIME_LIMIT or not processes:
                break
            time.sleep(0.05)
    finally:
        for label, (proc, launched) in processes.items():
            # These groups belong to this invocation, including Vitest workers.
            # Stop them together so a timed-out shard cannot keep using the runner.
            try:
                os.killpg(proc.pid, signal.SIGKILL)
            except ProcessLookupError:
                pass
            proc.wait()
            results[label] = ProcessResult(None, time.monotonic() - launched)
    return results, time.monotonic() - started


def file_key(value):
    if not isinstance(value, str):
        raise ValueError("invalid test path")
    key = Path(value).relative_to(FRONTEND)
    if not key.parts or key.parts[0] != "src" or ".." in key.parts:
        raise ValueError("test path outside Main src")
    return key.as_posix()


def discovered(path):
    records = json.loads(path.read_text(encoding="utf-8"))
    if not isinstance(records, list) or not records:
        raise ValueError("empty or invalid Vitest discovery")
    keys = [file_key(entry["file"]) for entry in records]
    if len(keys) != len(set(keys)):
        raise ValueError("duplicate Vitest discoveries")
    return set(keys)


def read_report(path):
    report = json.loads(path.read_text(encoding="utf-8"))
    files, failed_files, empty_files, counts = {}, set(), set(), Counter()
    if not isinstance(report["testResults"], list) or type(report["success"]) is not bool:
        raise ValueError("invalid Vitest result")
    for file in report["testResults"]:
        key = file_key(file["name"])
        status = file["status"]
        if key in files or status not in ("passed", "failed"):
            raise ValueError("duplicate file or invalid file status")
        if status == "failed":
            failed_files.add(key)
        cases = file["assertionResults"]
        if not isinstance(cases, list):
            raise ValueError("invalid assertion list")
        files[key] = Counter()
        if not cases:
            empty_files.add(key)
        for case in cases:
            name, status = case["fullName"], case["status"]
            if not isinstance(name, str) or not name or status not in STATUSES:
                raise ValueError("invalid test case")
            files[key][name, status] += 1
            counts[status] += 1

    for field, value in (
        ("numTotalTests", counts.total()), ("numPassedTests", counts["passed"]),
        ("numFailedTests", counts["failed"]), ("numTodoTests", counts["todo"]),
    ):
        if type(report[field]) is not int or report[field] != value:
            raise ValueError("inconsistent Vitest assertion counts")
    pending = report["numPendingTests"]
    if type(pending) is not int or pending < 0:
        raise ValueError("invalid pending count")
    # Vitest maps both not-yet-executed and skipped cases to this counter.
    if pending != counts["pending"] + counts["skipped"]:
        raise ValueError("inconsistent Vitest pending count")
    pending_suites = report["numPendingTestSuites"]
    if type(pending_suites) is not int or pending_suites < 0:
        raise ValueError("invalid pending suite count")
    return TestReport(files, failed_files, empty_files, counts, pending_suites, report["success"])


def sample(items):
    items = sorted(items)
    shown = ", ".join(json.dumps(item, ensure_ascii=True) for item in items[:8])
    return f"{len(items)}" + (f" ({shown})" if shown else "")


def compare(expected, serial, shards):
    problems = []
    if expected - serial.files.keys() or serial.files.keys() - expected:
        problems.append(f"full coverage: missing {sample(expected - serial.files.keys())}, "
                        f"unexpected {sample(serial.files.keys() - expected)}")
    if len(shards) != len(SHARDS):
        return problems + ["sharded coverage: missing shard report"]
    counts = Counter(file for shard in shards for file in shard.files)
    for index, shard in enumerate(shards, 1):
        if not shard.files:
            problems.append(f"shard {index}/3: no test files")
    missing = expected - counts.keys()
    extra = counts.keys() - expected
    duplicates = {file for file, count in counts.items() if count > 1}
    if missing or extra or duplicates:
        problems.append(f"sharded coverage: missing {sample(missing)}, unexpected {sample(extra)}, "
                        f"duplicate {sample(duplicates)}")

    # Compare both identity and outcome. Counter preserves legitimate duplicate
    # titles while still revealing a case run a different number of times.
    sharded = {file: cases for shard in shards for file, cases in shard.files.items() if file not in duplicates}
    changed = {
        (file, name, status)
        for file in serial.files.keys() & sharded.keys()
        for name, status in ((serial.files[file] - sharded[file]) | (sharded[file] - serial.files[file]))
    }
    if changed:
        problems.append(f"assertions differ between runs: {sample(changed)}")
    if serial.failed_files != {file for shard in shards for file in shard.failed_files}:
        problems.append("file failures differ between runs")
    return problems


def run_args(output, label, workers, shard=None):
    args = [
        "run", *SAFE_FLAGS, f"--maxWorkers={workers}", "--reporter=json",
        f"--outputFile={output / (label + '.json')}",
    ]
    if shard:
        args.append(f"--shard={shard}")
    return args


def observe(output):
    started = time.monotonic()
    discovery_file = output / "discovery.json"
    discovery, discovery_time = completed({
        "discovery": ["list", "--filesOnly", f"--json={discovery_file}", *SAFE_FLAGS, "--maxWorkers=1"],
    }, output)
    lines = [f"Discovery time: {discovery_time:.1f}s"]
    try:
        if discovery["discovery"].returncode != 0:
            raise ValueError("discovery process did not exit successfully")
        expected = discovered(discovery_file)
    except (OSError, KeyError, TypeError, ValueError):
        return lines, ["Vitest did not produce a complete discovery list"]
    lines.append(f"Files discovered by Vitest: {len(expected)}")

    # Both trials can use up to three workers on this runner. Fresh CLI
    # processes and disabled Vitest cache give both the same starting point.
    serial, serial_time = completed({"full": run_args(output, "full", 3)}, output)
    shards = {f"shard-{index}": run_args(output, f"shard-{index}", 1, shard)
              for index, shard in enumerate(SHARDS, 1)}
    parallel, parallel_time = completed(shards, output)
    lines.extend([
        f"One runner, up to 3 workers. Full: {serial_time:.1f}s; parallel shards: {parallel_time:.1f}s; "
        f"total comparison: {time.monotonic() - started:.1f}s",
        f"Shards combined process time: {sum(result.elapsed for result in parallel.values()):.1f}s",
    ])

    reports, problems = {}, []
    for label, proc in (serial | parallel).items():
        exit_status = "timeout" if proc.returncode is None else f"exit {proc.returncode}"
        lines.append(f"{label}: {proc.elapsed:.1f}s, {exit_status}")
        if proc.returncode != 0:
            problems.append(f"{label}: {exit_status}")
        try:
            report = read_report(output / f"{label}.json")
        except (OSError, KeyError, TypeError, ValueError):
            problems.append(f"{label}: missing or invalid Vitest JSON")
            continue
        reports[label] = report
        unrun = {status: report.counts[status] for status in ("pending", "skipped", "todo") if report.counts[status]}
        lines.append(f"{label}: {len(report.files)} files, {report.counts['passed']} passed, "
                     f"{report.counts['failed']} failed, {sum(unrun.values())} unexecuted")
        if not report.success or report.failed_files or report.counts["failed"]:
            problems.append(f"{label}: Vitest test failures {sample(report.failed_files)}")
        if report.empty_files or unrun or report.pending_suites:
            problems.append(f"{label}: empty test files {sample(report.empty_files)}, "
                            f"unexecuted cases {unrun}, unexecuted suites {report.pending_suites}")

    if "full" in reports:
        problems.extend(compare(expected, reports["full"], [reports[label] for label in shards if label in reports]))
    return lines, problems


def print_report(lines, problems):
    status = "FAILED" if problems else "PASSED"
    text = "\n".join([f"Vitest comparison: {status}", *lines, *(f"Problem: {error}" for error in problems)])
    print(text)
    summary = os.environ.get("GITHUB_STEP_SUMMARY")
    if summary:
        # Indent every line to keep report data as literal text in Markdown.
        with Path(summary).open("a", encoding="utf-8") as stream:
            stream.write("## Main frontend Vitest comparison\n\n")
            stream.write("\n".join(f"    {line}" for line in text.splitlines()) + "\n")
    return bool(problems)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", type=Path, help="A new local directory for raw JSON and test logs")
    args = parser.parse_args()
    try:
        if args.output:
            directory = args.output.resolve()
            directory.mkdir()
            lines, problems = observe(directory)
        else:
            with tempfile.TemporaryDirectory(prefix="sources-vitest-") as temporary:
                lines, problems = observe(Path(temporary).resolve())
    except OSError:
        lines, problems = [], ["Could not start or record the trial. Check pnpm and the report directory."]
    return print_report(lines, problems)


if __name__ == "__main__":
    raise SystemExit(main())
