"""Select backend-ci.yml jobs from the exact revisions in the triggering event."""
import os
import re
import subprocess
import sys

import release_metadata

LINUX = {"backend", "frontend", "deploy", "tooling"}
ALL = LINUX | {"apple"}
APPLE_INPUTS = {
    "deploy/apple-container.sh",
    "deploy/.env.example",
    "deploy/tests/apple-container-test.sh",
    ".github/workflows/backend-ci.yml",
    ".github/release-tools/backend_ci.py",
    ".github/release-tools/release_metadata.py",
    ".github/release-tools/test_backend_ci.py",
}


def changed_files(event, env):
    # Use the PR's merge base, never the synthetic merge commit. Pushes compare
    # both endpoints directly, even for multiple commits or a history rewrite.
    args = ["git", "diff", "--name-only", "--no-renames", "-z"]
    if event == "pull_request":
        args.append("--merge-base")
        revisions = (env.get("PR_BASE"), env.get("PR_HEAD"))
    elif event == "push":
        revisions = (env.get("PUSH_BEFORE"), env.get("GITHUB_SHA"))
    else:
        return set()
    if not all(re.fullmatch("[0-9a-f]{40}", sha or "") and sha != "0" * 40 for sha in revisions):
        return set()
    try:
        # With rename detection off, both the old and new names are checked.
        diff = subprocess.check_output([*args, *revisions, "--"])
    except (OSError, subprocess.CalledProcessError):
        return set()
    if not diff.endswith(b"\0"):
        return set()
    return set(os.fsdecode(diff[:-1]).split("\0"))


def select(env):
    event = env.get("GITHUB_EVENT_NAME")
    if event == "workflow_dispatch":
        return ALL
    files = changed_files(event, env)
    if not files:
        print("No reliable changed paths, running every check", file=sys.stderr)
        return ALL

    if event == "pull_request" and release_metadata.VERSION in files:
        mode = env.get("RELEASE_METADATA_MODE") or "shadow"
        if mode not in ("off", "shadow", "enforce"):
            raise ValueError("unknown release metadata policy")
        if mode != "off" and release_metadata.candidate(env, files):
            print(f"Verified release-only changes ({mode})", file=sys.stderr)
            if mode == "enforce":
                return {"deploy", "tooling"}

    def touches(*prefixes):
        return any(path.startswith(prefixes) for path in files)

    if event == "push" or touches(".github/") or release_metadata.VERSION in files:
        jobs = LINUX.copy()
    else:
        jobs = set()
        if "Makefile" in files or touches("backend/", "scripts/sources_validation/"):
            jobs.add("backend")
        if "Makefile" in files or touches("frontend/", "docs/legal/"):
            jobs.add("frontend")
        if touches("deploy/"):
            jobs.add("deploy")
        if (jobs or touches("extensions/", "scripts/", "Dockerfile", ".goreleaser")
                or files & {"docs/sources/CORE-PATCHES.json", ".sources-identity.json", ".upstream-sub2api"}):
            jobs.add("tooling")

    if files & APPLE_INPUTS or touches("deploy/tests/fixtures/"):
        jobs.add("apple")
    return jobs


if __name__ == "__main__":
    selected = select(os.environ)
    for scope in sorted(ALL):
        print(f"{scope}={'true' if scope in selected else 'false'}")
