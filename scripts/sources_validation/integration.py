"""Run from any directory. Keep the service package in one build, two isolated test processes."""
from concurrent.futures import ThreadPoolExecutor
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import time

BACKEND = Path(__file__).resolve().parents[2] / "backend"
SERVICE_PACKAGE = "./internal/service"
SERVICE = BACKEND / SERVICE_PACKAGE
BUILD_FLAGS = ["-mod=readonly", "-tags=integration"]
GO = ["go", "test", *BUILD_FLAGS]
PREFIX = "TestO"
# These opt-in tests already require external services or a local plugin package.
OPTIONAL = {"TestContentModerationTypeSafeLive", "TestEstimateOpenAIInputTokens_CompareWithOpenAIAPI",
            "TestPluginRuntimeIntegration"}


def other_packages(packages, service):
    if packages.count(service) != 1 or len(packages) != len(set(packages)) or len(packages) < 2:
        raise ValueError("inconsistent integration package list")
    return [p for p in packages if p != service]


def groups(names):
    cases = [name for name in names if name.startswith(("Test", "Example", "Fuzz"))]
    prefix = {name for name in cases if name.startswith(PREFIX)}
    rest = set(cases) - prefix
    if not prefix or not rest or len(prefix) + len(rest) != len(cases):
        raise ValueError("empty or overlapping service partitions")
    return prefix, rest


def verify(events, expected):
    seen, skipped, failed = set(), set(), set()
    for event in events:
        name, action = event.get("Test"), event.get("Action")
        if action == "fail":
            failed.add(name or "package")
        if not name or "/" in name:
            continue
        if action in ("skip", "pass"):
            if name in seen:
                raise ValueError("duplicate test result: " + name)
            seen.add(name)
            if action == "skip":
                skipped.add(name)
    if failed or seen != expected or not seen or skipped - OPTIONAL:
        raise ValueError(f"service partition mismatch: failures={sorted(failed)[:10]} "
                         f"unexpected skips={sorted(skipped - OPTIONAL)[:10]} "
                         f"missing or extra={sorted(seen ^ expected)[:10]}")
    return len(seen - skipped), len(skipped)


def execute(binary, selector, expected):
    started = time.monotonic()
    # Go's test binary must run from the package directory. Each child has
    # private temporary files and a separate process-wide test state.
    with tempfile.TemporaryDirectory() as tmp:
        cmd = ["go", "tool", "test2json", "-t", str(binary), "-test.v=test2json",
               "-test.timeout=10m", "-test." + selector, "^" + PREFIX]
        with subprocess.Popen(cmd, cwd=SERVICE, stdout=subprocess.PIPE,
                              env=dict(os.environ, TMPDIR=tmp)) as proc:
            passed, skipped = verify(map(json.loads, proc.stdout), expected)
            if proc.wait() != 0:
                raise RuntimeError("service test process failed")
    print(f"service {selector}: {passed} passed, {skipped} opt-in skipped, "
          f"{time.monotonic() - started:.1f}s", flush=True)


def compile_service(binary, *, env=None):
    subprocess.run(GO + ["-c", "-o", str(binary), SERVICE_PACKAGE], cwd=BACKEND, env=env, check=True)


def service_tests():
    with tempfile.TemporaryDirectory() as tmp:
        binary = Path(tmp).resolve() / "service.test"
        started = time.monotonic()
        compile_service(binary)
        print(f"service compile: {time.monotonic() - started:.1f}s", flush=True)
        started = time.monotonic()
        names = subprocess.check_output([str(binary), "-test.list", "."], cwd=SERVICE, text=True)
        sets = groups(names.splitlines())
        print(f"service discovery: {time.monotonic() - started:.1f}s", flush=True)
        started = time.monotonic()
        with ThreadPoolExecutor(max_workers=2) as pool:
            futures = [pool.submit(execute, binary, flag, expected)
                       for flag, expected in zip(("run", "skip"), sets)]
            for future in futures:
                future.result()
        print(f"service execution wall time: {time.monotonic() - started:.1f}s", flush=True)


def main(mode):
    if mode == "service":
        service_tests()
    elif mode == "other":
        def packages(pattern):
            return subprocess.check_output(["go", "list", *BUILD_FLAGS, pattern],
                                           cwd=BACKEND, text=True).splitlines()
        service, = packages(SERVICE_PACKAGE)
        subprocess.run(GO + other_packages(packages("./..."), service), cwd=BACKEND, check=True)
    elif mode == "all":
        subprocess.run(["make", "test-integration"], cwd=BACKEND, check=True)
    else:
        raise ValueError("expected service, other or all")


if __name__ == "__main__":
    main(*sys.argv[1:])
