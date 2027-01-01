"""Run the opt-in usage performance matrix from the current checkout."""

import argparse
from collections import Counter
from dataclasses import dataclass
import json
import os
from pathlib import Path
import re
import subprocess
import sys

ROOT = Path(__file__).resolve().parents[2]
BACKEND = ROOT / "backend"


@dataclass(frozen=True)
class Stage:
    package: str
    tests: tuple[str, ...] = ()
    tags: str = ""
    benchmarks: tuple[str, ...] = ()
    count: int = 1


STAGES = {
    "combined": Stage("repository", (
        "TestSourcesUsageCombinedLoad",
        *(f"TestSourcesUsageCombinedLoad/{name}" for name in ("idle", "mixed", "burst", "stream-edges", "redis-recovery")),
        *(f"TestSourcesUsageCombinedLoad/stream-edges/{kind}"
          for kind in ("failure", "disconnect", "tool", "conflict")),
    ), "dashboardpg,usageperf", count=3),
    "stream-contract": Stage("service", (
        "TestSourcesUsageEvidenceResponsesStream",
        "TestSourcesUsageEvidenceStreamConflictResponses",
        "TestSourcesDiagnosticAliasGatewayBoundaries",
        "TestSourcesResponsesStreamFrameDelivery",
        "TestSourcesResponsesStreamFrameExtensions",
        "TestOpenAIResponsesStreamReadOnlyPayloadPreservesWire",
    ), "unit"),
    "cache-contract": Stage("sourcesinflight", (
        "TestInflightBatchOnlyWritesChangedPayload",
        "TestInflightWriteHeartbeatMaintainsIndependentDeadlines",
        "TestInflightWriteQuietStreamRecoversOnLease",
        "TestInflightWriteFaultReportsPartialAndBoundsRetirement",
        "TestInflightFailedEndRecoversWithoutRetainedPayload",
        "TestInflightWriterFailureIsNotAnEmptyList",
        "TestInflightListOneReadAndNoCompletedReuse",
        "TestInflightModelBatchAuthorization",
    )),
    "redis-handoff": Stage("server/routes", ("TestInflightServingProcesses",), "integration"),
    "lookup-plan": Stage("repository", (
        "TestUsageExactProbesPostgres",
        "TestSourcesUsageMessagePostgres",
        "TestSourcesUsageEvidenceStreamPostgres",
    ), "dashboardpg"),
    "diagnostic-data": Stage("sourcesdiagnostics", (
        "TestGlobalAdmissionPostgres",
        "TestTimingCoveragePostgres",
        "TestResponseAliasesGatewayToUsage",
        "TestUsageAliasProbeBounds",
        "TestUsageAliasPoolIndependentLookupAndFreshness",
    ), "integration"),
    "write-cost": Stage("sourcesdiagnostics", (
        "TestSourcesUsageLookupWriteCostPostgres",
        *(f"TestSourcesUsageLookupWriteCostPostgres/{name}"
          for name in ("no-digest", "digest-no-index", "digest-indexed", "sample-batch")),
    ), "integration,usageperf"),
    "stream-bench": Stage("service", tags="unit", count=3, benchmarks=(
        *(f"BenchmarkSourcesResponsesStreamFrame/{mode}/{fixture}"
          for mode in ("sync", "async", "pass") for fixture in ("short", "long", "tool")),
        *(f"BenchmarkOpenAIResponsesStreamReadOnlyPayload/{mode}"
          for mode in ("normal", "passthrough", "passthrough-model-rewrite")),
    )),
    "sampling-bench": Stage("sourcesdiagnostics", count=3, benchmarks=tuple(
        f"BenchmarkSaturatedSampling/{lane}" for lane in ("ordinary", "slow", "critical")
    )),
}


def selector(cases):
    names = sorted({case.split("/")[0] for case in cases})
    return "^(" + "|".join(names) + ")$" if names else "^$"


def benchmark_results(output_parts):
    # Go test2json may deliver a row's name and its metrics as separate
    # output events. Join its output stream before counting complete rows.
    results = Counter()
    for line in "".join(output_parts).splitlines():
        result = re.match(r"^(Benchmark\S+?)(?:-\d+)?\s+\d+\s+.*\bns/op\b", line)
        if result and " B/op" in line and " allocs/op" in line:
            results[result[1]] += 1
    return results


def run_stage(name, stage):
    test_counts = Counter()
    benchmark_output = []
    skipped = set()
    command = ["go", "test", "-mod=readonly", "-p", "1", "-timeout=5m", "-json",
               f"-count={stage.count}", "-run", selector(stage.tests)]
    if stage.tags:
        command += [f"-tags={stage.tags}"]
    if stage.benchmarks:
        command += ["-bench", selector(stage.benchmarks),
                    "-cpu=2", "-benchmem", "-benchtime=500ms"]
    command += ["./internal/" + stage.package]

    print(f"\n== {name} ==", flush=True)
    with subprocess.Popen(command, cwd=BACKEND, text=True, stdout=subprocess.PIPE,
                          stderr=subprocess.STDOUT, env=dict(os.environ, GOMAXPROCS="2", GIN_MODE="test")) as proc:
        for line in proc.stdout:
            try:
                event = json.loads(line)
            except json.JSONDecodeError:
                print(line, end="", flush=True)
                continue
            action, test = event.get("Action"), event.get("Test", "")
            if action == "pass" and test in stage.tests:
                test_counts[test] += 1
            if action == "skip":
                skipped.add(test or stage.package)
            output = event.get("Output", "")
            if output:
                print(output, end="", flush=True)
                if stage.benchmarks:
                    benchmark_output.append(output)
        code = proc.wait()

    benchmark_counts = benchmark_results(benchmark_output)
    expected_tests = Counter({case: stage.count for case in stage.tests})
    expected_benches = Counter({case: stage.count for case in stage.benchmarks})
    if code or skipped or test_counts != expected_tests or benchmark_counts != expected_benches:
        print(f"{name} failed: exit={code}, skips={sorted(skipped)}, "
              f"missing tests={dict(expected_tests - test_counts)}, "
              f"extra tests={dict(test_counts - expected_tests)}, "
              f"missing benchmarks={dict(expected_benches - benchmark_counts)}, "
              f"extra benchmarks={dict(benchmark_counts - expected_benches)}", file=sys.stderr)
        return False
    print(f"{name} passed", flush=True)
    return True


def git(*args):
    return subprocess.check_output(["git", *args], cwd=ROOT, text=True).strip()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--stage", choices=STAGES, action="append",
                        help="run only this stage (repeat to select several)")
    args = parser.parse_args()
    selected = dict.fromkeys(args.stage or STAGES)
    commit = git("rev-parse", "HEAD")
    dirty = git("status", "--porcelain")
    print(f"source={commit} worktree={'modified' if dirty else 'clean'}", flush=True)
    print(subprocess.check_output(["go", "version"], cwd=BACKEND, text=True).strip(), flush=True)

    # Run serially to avoid making one stage's load part of another result.
    # Keep later outputs when a correctness test fails.
    failed = [name for name in selected if not run_stage(name, STAGES[name])]
    if git("rev-parse", "HEAD") != commit or git("status", "--porcelain") != dirty:
        failed.append("checkout changed during the matrix")
    if failed:
        print(f"Usage regression incomplete: {', '.join(failed)}", file=sys.stderr)
        return 1
    print("Usage regression passed: " + ", ".join(selected), flush=True)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
