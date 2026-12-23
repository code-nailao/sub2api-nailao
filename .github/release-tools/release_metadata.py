"""Conservative fast path for release-only PRs. Read Git blobs, not a sparse checkout."""
import datetime
import hashlib
import json
import re
import subprocess

VERSION = "backend/cmd/server/VERSION"
REGISTER = "docs/sources/CORE-PATCHES.json"
SCOPE = ".github/release-tools/component-scopes.json"
NOTES = "deploy/clean/RELEASE-NOTES.md"
CHANGES = "CHANGELOG.md"
REQUIRED = {VERSION, REGISTER, NOTES, CHANGES}
PORTAL_INPUTS = (
    "extensions/sources-portal", "extensions/sources-ui", "extensions/sources-brand",
    "deploy/clean/Dockerfile.portal",
)


def git(*args):
    return subprocess.check_output(["git", *args])


def require(condition, message):
    if not condition:
        raise ValueError(message)


def unique(pairs):
    result = dict(pairs)
    require(len(result) == len(pairs), "duplicate JSON key")
    return result


def equal_json(left, right):
    # JSON types matter: true must not compare equal to 1.
    return json.dumps(left, sort_keys=True, allow_nan=False) == json.dumps(right, sort_keys=True, allow_nan=False)


def version(raw):
    require(re.fullmatch(rb"(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)\n?", raw),
            "invalid release version")
    return raw.decode().strip()


def validate(old, new):
    previous, current = version(old[VERSION]), version(new[VERSION])
    prefix, patch = previous.rsplit(".", 1)
    require(current == f"{prefix}.{int(patch) + 1}", "expected next patch version")
    before, after = [json.loads(tree[REGISTER], object_pairs_hook=unique) for tree in (old, new)]
    for document, tree in ((before, old), (after, new)):
        entries = [item for item in document["files"] if item["path"] == VERSION]
        require(len(entries) == 1, "expected exactly one VERSION entry")
        entry = entries[0]
        require(entry.pop("sha256") == hashlib.sha256(tree[VERSION]).hexdigest(), "VERSION digest mismatch")
        reason = entry.pop("reason")
        require(isinstance(reason, str) and reason.strip(), "missing VERSION reason")
    require(equal_json(before, after), "unrelated core registration changed")

    scopes, updated = [json.loads(tree[SCOPE], object_pairs_hook=unique) for tree in (old, new)]
    require(scopes["default"] == ["main", "portal"] and current not in scopes["releases"],
            "unexpected default or pre-existing release scope")
    main_only = old[SCOPE] != new[SCOPE]
    if main_only:
        scopes["releases"][current] = ["main"]
    require(equal_json(scopes, updated), "only a new Main-only pin is allowed")

    separator = b"\n---\n"
    section, marker, footer = new[NOTES].partition(separator)
    require(marker and footer and old[NOTES].partition(separator)[2] == footer,
            "release footer changed")
    header, _, body = section.decode().partition("\n")
    title = re.fullmatch(r"## Main( 与 Portal)? " + re.escape(current) + r" — (\d{4}-\d\d-\d\d)", header)
    require(title and body.strip() and not (main_only and title[1]), "release heading or content mismatch")
    datetime.date.fromisoformat(title[2])
    prior_intro, heading, prior_entries = old[CHANGES].partition(b"\n## ")
    require(heading and b"\n## " not in section and
            not re.search(rb"(?m)^## [^\n]*\b" + re.escape(current.encode()) + rb"\b", old[CHANGES]),
            "unexpected changelog headings")
    require(new[CHANGES] == prior_intro + b"\n" + section.rstrip() + b"\n\n## " + prior_entries,
            "changelog must prepend only the matching release notes")
    return previous, current, main_only


def candidate(env, paths):
    if paths not in (REQUIRED, REQUIRED | {SCOPE}):
        return False
    base, head = env["PR_BASE"], env["PR_HEAD"]
    if git("merge-base", base, head).decode().strip() != base:
        return False
    trees = []
    for rev in (base, head):
        items = {}
        for key in sorted(REQUIRED | {SCOPE}):
            if not git("ls-tree", rev, "--", key).startswith(b"100644 blob "):
                return False
            items[key] = git("show", rev + ":" + key)
        trees.append(items)

    previous, current, main_only = validate(*trees)
    if git("tag", "--list", "v" + current).strip():
        raise ValueError("version already tagged")
    # A missing/unrelated previous tag is not evidence that Portal is unchanged.
    prior = "refs/tags/v" + previous
    if not git("tag", "--list", "v" + previous).strip():
        return False
    if git("merge-base", prior, base) != git("rev-parse", prior + "^{commit}"):
        return False
    if git("diff", "--name-only", prior, head, "--", ".upstream-sub2api", ".sources-identity.json"):
        return False
    if main_only and git("diff", "--no-renames", "--name-only", "-z", prior, head, "--", *PORTAL_INPUTS):
        raise ValueError("Portal inputs changed since last version; cannot publish Main only")
    return True
