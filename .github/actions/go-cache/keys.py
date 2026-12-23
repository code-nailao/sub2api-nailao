"""Content keys shared by read-only PRs and the designated main cache writers."""
import hashlib
import os
from pathlib import Path
import re
import subprocess


def key_parts(family, system, arch, go, dependency, tree):
    if family not in ("unit-service", "unit-other", "lint", "integration"):
        raise ValueError("unknown backend build family")
    if not re.fullmatch(r"go\d+\.\d+\.\d+", go):
        raise ValueError("unexpected Go version")
    if not all(re.fullmatch("[a-f0-9]{64}", value) for value in (dependency, tree)):
        raise ValueError("invalid cache fingerprint")
    namespace = f"go-v2-{system}-{arch}-{go}"
    build = f"{namespace}-build-{family}-{dependency}-"
    return {"module": f"{namespace}-modules-{dependency}", "build": build + tree, "prefix": build}


def fingerprints():
    # Never skip a test based on a cache key: Go validates individual build
    # inputs. An embedded version bump alone doesn't merit another multi-GB save.
    deps = hashlib.sha256()
    for name in ("backend/go.mod", "backend/go.sum"):
        deps.update(hashlib.sha256(Path(name).read_bytes()).digest())
    rows = subprocess.check_output(["git", "ls-tree", "-rz", "HEAD", "--", "backend"])
    tree = b"\0".join(row for row in rows.split(b"\0") if row and
                       row.partition(b"\t")[2] != b"backend/cmd/server/VERSION")
    if not tree:
        raise ValueError("empty backend source tree")
    return deps.hexdigest(), hashlib.sha256(tree).hexdigest()


if __name__ == "__main__":
    go = subprocess.check_output(["go", "env", "GOVERSION"], cwd="backend", text=True).strip()
    parts = key_parts(os.environ["CACHE_FAMILY"], os.environ["RUNNER_OS"],
                      os.environ["RUNNER_ARCH"], go, *fingerprints())
    for name, value in parts.items():
        print(f"{name}={value}")
