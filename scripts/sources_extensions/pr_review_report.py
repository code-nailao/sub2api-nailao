#!/usr/bin/env python3
"""An advisory report for the current PR description and changed paths."""

import json
import os
import re
import time
from dataclasses import dataclass
from datetime import datetime
from http.client import HTTPException
from pathlib import Path
from urllib.error import HTTPError
from urllib.request import HTTPRedirectHandler, Request, build_opener

from check_pr_issue import CLOSING_KEYWORDS, read_description

GITHUB_API = "https://api.github.com"
REPOSITORY = re.compile(r"[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+")
SHA = re.compile(r"[0-9a-f]{40}")
PAGE_SIZE = 100
MAX_FILES = 3000  # GitHub truncates the PR files API at this limit.
MAX_REFERENCE_LOOKUPS = 10
MAX_RESPONSE_BYTES = 8 * 1024 * 1024

EVIDENCE = {
    "计费": (
        "同一请求并发、重复回执、事务中断和上游结果未知",
        "用隔离的真实数据库核对事务、余额和账单留存，确认未知的付费请求未重放。另列模拟故障的结果。",
    ),
    "鉴权": (
        "凭据缺失、过期或撤销，权限变更和跨用户访问",
        "用合成身份从实际 HTTP 或任务入口核对拒绝结果，确认越权读写未发生。",
    ),
    "持久化": (
        "重复执行、并发冲突、中断续跑和已有数据升级",
        "在隔离的真实数据库或缓存上用合成数据核对提交、回滚、重启前后记录和版本兼容。",
    ),
    "发布": (
        "制品不符、迁移超时、部分切流、旧实例未排空和异常续跑",
        "记录合成演练中拒绝切流、唯一后台、排空及恢复的结果。单列命令模拟和隔离服务演练。",
    ),
}

BILLING_WORDS = set("balance bill billing cost invoice ledger payment pricing quota rebate rebates recharge "
                    "refund settlement usage wallet".split())
AUTH_WORDS = set("auth authentication authorization jwt login oauth oidc passkey refresh session token webauthn".split())
PERSISTENCE_WORDS = set("backup checkpoint idempotency journal outbox persistence queue recover recovery task worker".split())


class MetadataError(Exception):
    def __init__(self, status=None):
        self.status = status


class NoRedirects(HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


def github_reader(repository, token):
    opener = build_opener(NoRedirects)
    deadline = time.monotonic() + 60

    def get(path):
        remaining = deadline - time.monotonic()
        if remaining <= 0:
            raise MetadataError()
        request = Request(
            f"{GITHUB_API}/repos/{repository}/{path}",
            headers={
                "Accept": "application/vnd.github+json",
                "Authorization": f"Bearer {token}",
                "User-Agent": "sources-pr-review-report",
            },
            method="GET",
        )
        try:
            with opener.open(request, timeout=min(8, remaining)) as response:
                data = response.read(MAX_RESPONSE_BYTES + 1)
            if len(data) > MAX_RESPONSE_BYTES:
                raise MetadataError()
            return json.loads(data)
        except HTTPError as error:
            error.close()
            raise MetadataError(error.code) from None
        except (HTTPException, OSError, ValueError):
            raise MetadataError() from None

    return get


def timestamp(value):
    if not isinstance(value, str):
        raise ValueError("missing timestamp")
    result = datetime.fromisoformat(value.replace("Z", "+00:00"))
    if result.tzinfo is None:
        raise ValueError("missing timezone")
    return result


@dataclass(frozen=True)
class Pull:
    body: str
    created_at: datetime
    head_ref: str
    base_ref: str
    default_branch: str
    head_sha: str
    base_sha: str
    changed_files: int


def read_pull(get, repository, number):
    try:
        data = get(f"pulls/{number}")
        head, base = data["head"], data["base"]
        pr_number = data["number"]
        if type(pr_number) is not int or pr_number != number:
            raise ValueError("different pull request")
        if base["repo"]["full_name"].lower() != repository.lower():
            raise ValueError("different pull request")
        body = "" if data["body"] is None else data["body"]
        count = data["changed_files"]
        refs = head["ref"], base["ref"], base["repo"]["default_branch"]
        if not isinstance(body, str) or type(count) is not int or count < 0:
            raise ValueError("invalid description or file count")
        if not all(isinstance(ref, str) and ref for ref in refs):
            raise ValueError("invalid branch metadata")
        if not SHA.fullmatch(head["sha"]) or not SHA.fullmatch(base["sha"]):
            raise ValueError("invalid revision")
        return Pull(body, timestamp(data["created_at"]), *refs, head["sha"], base["sha"], count)
    except (KeyError, AttributeError, TypeError, ValueError):
        raise MetadataError() from None


def verify_one(get, repository, number, created_at):
    if len(number) > 20:
        return "需修正", "Issue 编号无效。"
    try:
        issue = get(f"issues/{number}")
        issue_number = issue["number"]
        if type(issue_number) is not int or issue_number != int(number):
            return "待核验", "接口返回的编号与引用不符。"
        if issue["repository_url"].lower() != f"{GITHUB_API}/repos/{repository.lower()}":
            return "需修正", "关联对象不属于本仓库。"
        if "pull_request" in issue:
            return "需修正", "关联编号属于 PR。请填写 Issue 编号。"
        if timestamp(issue["created_at"]) >= created_at:
            return "需修正", "Issue 创建时间须严格早于 PR。"
    except MetadataError as error:
        if error.status in (404, 410):
            return "需修正", "在本仓库找不到关联 Issue，或当前凭据无法查看。"
        return "待核验", "Issue API 暂不可用。"
    except (KeyError, AttributeError, TypeError, ValueError):
        return "待核验", "Issue API 响应不完整。"
    return "已核验", f"本仓库 Issue #{number} 早于 PR 创建。"


def review_issue(get, repository, pull):
    try:
        links, has_reason = read_description(pull.body, repository)
    except ValueError:
        return "需修正", "正文包含无法解析的 Issue 引用。"

    closes = {link.target for link in links if link.keyword in CLOSING_KEYWORDS}
    if len(closes) > 1:
        return "需修正", "正文关闭了多个不同的编号。最终 PR 只关闭一个 Issue。"
    if closes:
        owner, number = next(iter(closes))
        if owner != repository.lower():
            return "需修正", "关闭型引用须指向本仓库 Issue。"
        state, detail = verify_one(get, repository, number, pull.created_at)
        if state == "已核验" and pull.base_ref != pull.default_branch:
            detail += "当前目标为非默认分支，合并不会自动关闭该 Issue。"
        return state, detail

    refs = dict.fromkeys(link.target for link in links if link.keyword in ("ref", "refs"))
    local = [number for owner, number in refs if owner == repository.lower()]
    results = []
    for number in local[:MAX_REFERENCE_LOOKUPS]:
        state, detail = verify_one(get, repository, number, pull.created_at)
        if state == "已核验":
            return state, detail + "当前为阶段关联，最终 PR 须关闭一个 Issue。"
        results.append((state, detail))
    if len(local) > MAX_REFERENCE_LOOKUPS:
        return "待核验", "达到本次关联检查的读取上限。请核对正文中的主要 Issue。"
    if results:
        return next((result for result in results if result[0] == "待核验"), results[0])
    if refs:
        return "需修正", "阶段关联须包含本仓库 Issue。"
    if pull.head_ref.startswith("feature/"):
        return "需修正", "功能分支须填写本仓库 Issue。请使用 Closes 或 Refs。"
    if has_reason:
        return "人工核对", "正文给出了 No issue 理由。请按工作区规范核对是否属于允许的例外。"
    if any(link.keyword in ("revert", "reverts") for link in links):
        return "人工核对", "请核对 GitHub 的回滚引用。"
    return "需修正", "正文缺少 Issue 引用或有效的 No issue 理由。"


def changed_paths(get, number, count):
    if count > MAX_FILES:
        raise MetadataError()
    seen = set()
    previous = set()
    for page, start in enumerate(range(0, count, PAGE_SIZE), 1):
        rows = get(f"pulls/{number}/files?per_page={PAGE_SIZE}&page={page}")
        if not isinstance(rows, list) or len(rows) != min(PAGE_SIZE, count - start):
            raise MetadataError()
        for row in rows:
            if not isinstance(row, dict):
                raise MetadataError()
            name, status, old = row.get("filename"), row.get("status"), row.get("previous_filename")
            if not isinstance(name, str) or not name or name in seen:
                raise MetadataError()
            if status not in ("added", "removed", "modified", "renamed", "copied", "changed", "unchanged"):
                raise MetadataError()
            seen.add(name)
            if status == "renamed" or old is not None:
                if not isinstance(old, str) or not old:
                    raise MetadataError()
                previous.add(old)
    return seen | previous


def risk_sections(paths):
    risks = set()
    for path in paths:
        if (path.startswith((".github/workflows/", ".github/actions/", ".github/release-tools/", "deploy/",
                             "scripts/sources_release/", "backend/internal/processrole/", ".goreleaser",
                             "backend/cmd/server/sources_deploy_"))
                or path in ("Dockerfile", "Dockerfile.goreleaser", "backend/cmd/server/VERSION", ".sources-identity.json")):
            risks.add("发布")
        if not path.startswith(("backend/", "frontend/src/", "extensions/sources-media-engine/")):
            continue
        words = set(re.findall(r"[a-z0-9]+", re.sub(r"([a-z0-9])([A-Z])", r"\1_\2", path).lower()))
        if words & BILLING_WORDS or path.startswith("backend/internal/sourcesbilling/"):
            risks.add("计费")
        if (words & AUTH_WORDS or "apikey" in words or {"api", "key"} <= words
                or path.startswith(("backend/internal/server/middleware/", "backend/internal/server/routes/"))):
            risks.add("鉴权")
        if path.startswith(("backend/migrations/", "backend/ent/schema/", "backend/internal/repository/")):
            risks.add("持久化")
        elif not path.startswith("frontend/") and words & PERSISTENCE_WORDS:
            risks.add("持久化")
    return risks


def report(get, repository, number):
    header = [f"# PR #{number} 只读复核报告", "", "本报告处于观察阶段，由评审人确认判定和测试证据。", ""]
    title = ["", "## 变更风险与证据", ""]
    description_missing = "**Issue 待核验。** 无法确认当前 PR 元数据。"
    scope_missing = "变更文件清单待核验。请按下面四类检查影响范围。"
    try:
        pull = read_pull(get, repository, number)
    except MetadataError:
        return render(header + [description_missing] + title + [scope_missing], set(EVIDENCE))

    state, detail = review_issue(get, repository, pull)
    try:
        risks = risk_sections(changed_paths(get, number, pull.changed_files))
    except MetadataError:
        risks = None
    try:
        stable = read_pull(get, repository, number) == pull
    except MetadataError:
        stable = False
    if not stable:
        changed = "**Issue 待核验。** PR 元数据在读取中发生变化或无法复读，请以对应最新提交和正文的报告为准。"
        return render(header + [changed] + title + [scope_missing], set(EVIDENCE))

    header += [f"提交 `{pull.head_sha}`", "", f"**Issue {state}。** {detail}"] + title
    if risks is None:
        return render(header + [scope_missing], set(EVIDENCE))
    return render(header, risks)


def render(lines, risks):
    if risks:
        lines += ["", "| 范围 | 失败场景 | 应核对的证据 |", "| --- | --- | --- |"]
        for key, (failure, evidence) in EVIDENCE.items():
            if key in risks:
                lines.append(f"| {key} | {failure} | {evidence} |")
        lines += ["", "按提交记录实际运行的命令、结果和限制。分别标明模拟、隔离真实服务和未运行的检查。"
                  "公开报告只写合成证据与结果，运维资料留在私有记录。"]
    else:
        lines.append("文件路径未命中风险规则。还需人工核对依赖、调用链和运行时配置影响。")
    return "\n".join(lines) + "\n"


def main():
    repository = os.environ["GITHUB_REPOSITORY"]
    token = os.environ["GH_TOKEN"]
    event = json.loads(Path(os.environ["GITHUB_EVENT_PATH"]).read_text(encoding="utf-8"))
    number = event["number"]
    if not REPOSITORY.fullmatch(repository) or type(number) is not int or number < 1:
        raise SystemExit("Invalid GitHub runner metadata.")
    summary = Path(os.environ["GITHUB_STEP_SUMMARY"])
    with summary.open("a", encoding="utf-8") as output:
        output.write(report(github_reader(repository, token), repository, number))


if __name__ == "__main__":
    main()
