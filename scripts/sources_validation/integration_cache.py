"""Compare the existing service build cache to clean and locally primed builds."""

import os
from pathlib import Path
import subprocess
import tempfile
import time

from integration import BACKEND, BUILD_FLAGS, SERVICE_PACKAGE, compile_service


def restore_result(primary, matched):
    if not primary:
        return "unknown"
    if not matched:
        return "no cache restored"
    return "exact" if primary == matched else "fallback"


def cache_kib(path):
    if not path.exists():
        return 0
    return int(subprocess.check_output(["du", "-sk", str(path)], text=True).split()[0])


def compare():
    version, default_cache = subprocess.check_output(
        ["go", "env", "GOVERSION", "GOCACHE"], cwd=BACKEND, text=True
    ).splitlines()
    current = Path(default_cache)
    if not current.is_absolute():
        raise ValueError("an absolute GOCACHE path is required")
    restore = restore_result(os.getenv("BUILD_CACHE_PRIMARY"), os.getenv("BUILD_CACHE_MATCHED"))
    lines = [
        "### Service integration cache observation",
        "",
        f"Build: `{version}`, `{' '.join(BUILD_FLAGS)} {SERVICE_PACKAGE}`.",
        f"Current cache restore: **{restore}**.",
        "",
        "| Compile | Seconds | Build cache before (KiB) | Build cache after (KiB) |",
        "| --- | ---: | ---: | ---: |",
    ]
    with tempfile.TemporaryDirectory(prefix="integration-cache-") as directory:
        tmp = Path(directory).resolve()
        prep = tmp / "prepare"
        fresh = tmp / "fresh"
        prep.mkdir()
        fresh.mkdir()
        # All three compiles use the same module cache and block any new module
        # downloads. Resolve dependencies separately from the build timings.
        started = time.monotonic()
        subprocess.run(["go", "list", *BUILD_FLAGS, "-deps", "-test", SERVICE_PACKAGE],
                       cwd=BACKEND, env=dict(os.environ, GOCACHE=str(prep)),
                       stdout=subprocess.DEVNULL, check=True)
        preparation = time.monotonic() - started
        for label, cache in (("current", current), ("empty", fresh), ("primed on this runner", fresh)):
            before = cache_kib(cache)
            binary = tmp / "service.test"
            print(f"Compiling service integration: {label}", flush=True)
            started = time.monotonic()
            compile_service(binary, env=dict(os.environ, GOCACHE=str(cache), GOPROXY="off"))
            elapsed = time.monotonic() - started
            binary.unlink()
            lines.append(f"| {label} | {elapsed:.1f} | {before} | {cache_kib(cache)} |")
    lines.extend(["", f"Module preparation: {preparation:.1f}s. "
                  "Cache restore, scheduling and total job time are recorded by Actions."])
    report = "\n".join(lines) + "\n"
    print(report, end="")
    if summary := os.getenv("GITHUB_STEP_SUMMARY"):
        with open(summary, "a", encoding="utf-8") as file:
            file.write(report)


if __name__ == "__main__":
    compare()
