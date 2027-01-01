import copy
import json
import os
import tempfile
import unittest
from pathlib import Path
from unittest.mock import MagicMock, Mock, patch

import pr_review_report
from pr_review_report import GITHUB_API, MAX_FILES, MetadataError, changed_paths, read_pull, report, review_issue

REPO = "example-owner/example-repo"
NUMBER = 20
PULL_PATH = f"pulls/{NUMBER}"


def pr(body="Closes #12", head="feature/example", base="main", count=0):
    return {
        "number": NUMBER,
        "created_at": "2026-01-01T12:00:00Z",
        "body": body,
        "head": {"sha": "1" * 40, "ref": head},
        "base": {
            "sha": "2" * 40,
            "ref": base,
            "repo": {"full_name": REPO, "default_branch": "main"},
        },
        "changed_files": count,
    }


def issue(number=12, **fields):
    return {
        "number": number,
        "repository_url": f"{GITHUB_API}/repos/{REPO}",
        "created_at": "2026-01-01T11:59:59Z",
        **fields,
    }


def api(responses):
    def read(path):
        response = responses[path]
        if isinstance(response, Exception):
            raise response
        return copy.deepcopy(response)

    return Mock(side_effect=read)


def check(body, get=None, **fields):
    data = pr(body=body, **fields)
    return review_issue(get or api({}), REPO, read_pull(api({PULL_PATH: data}), REPO, NUMBER))


class IssueReportTests(unittest.TestCase):
    def test_same_issue_in_multiple_forms_is_one_closure(self):
        get = api({"issues/12": issue()})
        state, detail = check("Issue: Closes #12\nFixed EXAMPLE-OWNER/EXAMPLE-REPO#12", get)
        self.assertEqual(state, "已核验")
        self.assertIn("#12", detail)
        get.assert_called_once_with("issues/12")

    def test_closing_another_repository_cannot_be_replaced_by_local_refs(self):
        get = api({})
        state, detail = check("Closes other-owner/example-repo#12\nRefs #12", get)
        self.assertEqual(state, "需修正")
        self.assertIn("关闭型引用须指向本仓库", detail)
        get.assert_not_called()

    def test_several_closures_are_not_deduplicated_across_repositories(self):
        get = api({})
        state, detail = check("Closes #12\nFixes other-owner/example-repo#12", get)
        self.assertEqual(state, "需修正")
        self.assertIn("多个不同", detail)
        get.assert_not_called()

    def test_exceptions_are_manual_and_unavailable_to_feature_branches(self):
        for body in ("No issue: typo", "Reverts example-owner/example-repo#15"):
            with self.subTest(body=body):
                self.assertEqual(check(body, head="fix/example")[0], "人工核对")
                self.assertEqual(check(body, head="feature/example", base="fix/example")[0], "需修正")

    def test_placeholders_are_not_associations(self):
        for body in ("Closes #N", "No issue: <原因>", "<!-- Closes #12 -->", "`Refs #12`"):
            with self.subTest(body=body):
                self.assertEqual(check(body, head="docs/example")[0], "需修正")

    def test_stage_refs_allow_a_prior_local_issue_alongside_external_references(self):
        get = api({"issues/12": issue()})
        state, detail = check("Refs external/project#15\nRefs #12", get, base="fix/example")
        self.assertEqual(state, "已核验")
        self.assertIn("阶段关联", detail)
        get.assert_called_once_with("issues/12")
        self.assertEqual(check("Refs external/project#15", api({}))[0], "需修正")

    def test_cross_branch_closure_is_a_link_without_auto_closing(self):
        get = api({"issues/12": issue()})
        state, detail = check("Closes #12", get, base="fix/example")
        self.assertEqual(state, "已核验")
        self.assertIn("合并不会自动关闭", detail)
        self.assertNotIn("自动关闭", check("Closes #12", get)[1])

    def test_pull_request_number_cannot_count_as_issue(self):
        get = api({"issues/12": issue(pull_request={})})
        state, detail = check("Closes #12", get)
        self.assertEqual(state, "需修正")
        self.assertIn("属于 PR", detail)

    def test_issue_metadata_must_match_repository_and_be_strictly_earlier(self):
        for fields in (
            {"repository_url": f"{GITHUB_API}/repos/example-owner/different-repo"},
            {"created_at": "2026-01-01T12:00:00Z"},
            {"created_at": "2026-01-01T12:00:01Z"},
        ):
            with self.subTest(fields=fields):
                get = api({"issues/12": issue(**fields)})
                self.assertEqual(check("Closes #12", get)[0], "需修正")

    def test_not_found_and_unavailable_are_different(self):
        with self.subTest(status=404):
            self.assertIn("找不到", check("Closes #12", api({"issues/12": MetadataError(404)}))[1])
        for response in (MetadataError(403), MetadataError(429), MetadataError(), issue(created_at="unknown")):
            with self.subTest(response=response):
                self.assertEqual(check("Closes #12", api({"issues/12": response}))[0], "待核验")

    def test_many_unresolved_refs_do_not_turn_into_unbounded_requests(self):
        get = Mock(side_effect=MetadataError(404))
        body = "\n".join(f"Refs #{index}" for index in range(1, 101))
        state, detail = check(body, get)
        self.assertEqual(state, "待核验")
        self.assertIn("读取上限", detail)
        self.assertLess(get.call_count, 100)


class ScopeReportTests(unittest.TestCase):
    def test_each_risk_cites_evidence_without_echoing_input(self):
        unsafe = "synthetic body marker"
        rows = [
            {"status": "renamed", "filename": f"docs/{unsafe}", "previous_filename": "backend/internal/payment/x.go"},
            {"status": "modified", "filename": "frontend/src/api/apiKey.ts"},
            {"status": "modified", "filename": "backend/migrations/example.sql"},
            {"status": "modified", "filename": ".github/workflows/release.yml"},
        ]
        get = api({
            PULL_PATH: pr(body=f"{unsafe}\nCloses #12", count=len(rows)),
            "issues/12": issue(issue_note=unsafe),
            f"{PULL_PATH}/files?per_page=100&page=1": rows,
        })
        shown = report(get, REPO, NUMBER)
        self.assertIn("Issue 已核验", shown)
        for category in ("计费", "鉴权", "持久化", "发布"):
            self.assertIn(f"| {category} |", shown)
        self.assertNotIn(unsafe, shown)

    def test_pagination_checks_the_next_page(self):
        first = [{"filename": f"docs/sources/example-{index}.md", "status": "modified"} for index in range(100)]
        second = [{"filename": "backend/internal/repository/sample.go", "status": "added"}]
        get = api({
            PULL_PATH: pr(count=101),
            "issues/12": issue(),
            f"{PULL_PATH}/files?per_page=100&page=1": first,
            f"{PULL_PATH}/files?per_page=100&page=2": second,
        })
        shown = report(get, REPO, NUMBER)
        self.assertIn("| 持久化 |", shown)
        self.assertNotIn("| 发布 |", shown)

    def test_unavailable_or_truncated_diff_cannot_clear_risks(self):
        row = {"filename": "docs/example.md", "status": "modified"}
        for count, reply in ((2, MetadataError(500)), (2, [row]), (2, [row, row]),
                             (1, [{"filename": "docs/example.md", "status": "renamed"}]),
                             (MAX_FILES + 1, [])):
            with self.subTest(count=count, reply=reply):
                get = api({
                    PULL_PATH: pr(count=count),
                    "issues/12": issue(),
                    f"{PULL_PATH}/files?per_page=100&page=1": reply,
                })
                shown = report(get, REPO, NUMBER)
                self.assertIn("Issue 已核验", shown)
                self.assertIn("变更文件清单待核验", shown)
                self.assertIn("| 发布 |", shown)
        unused = api({})
        with self.assertRaises(MetadataError):
            changed_paths(unused, NUMBER, MAX_FILES + 1)
        unused.assert_not_called()

    def test_missing_current_pr_is_unverified(self):
        get = api({PULL_PATH: MetadataError(500)})
        shown = report(get, REPO, NUMBER)
        self.assertIn("Issue 待核验", shown)
        self.assertIn("变更文件清单待核验", shown)

    def test_edits_recheck_current_description_even_at_same_commit(self):
        before = pr(body="No issue: sample non-exception")
        edited = pr(body="Refs #13")
        self.assertIn("Issue 需修正", report(api({PULL_PATH: before}), REPO, NUMBER))
        self.assertIn("Issue #13", report(api({PULL_PATH: edited, "issues/13": issue(13)}), REPO, NUMBER))

    def test_metadata_changes_during_file_read_are_reported_as_indeterminate(self):
        first = pr()
        for revised in (pr(body="Closes #13"), pr(base="fix/example"), MetadataError(500)):
            with self.subTest(revised=revised):
                get = Mock(side_effect=[first, issue(), revised])
                shown = report(get, REPO, NUMBER)
                self.assertIn("Issue 待核验", shown)
                self.assertNotIn("Issue #12", shown)
                self.assertIn("变更文件清单待核验", shown)

    def test_ordinary_docs_do_not_get_a_high_risk_table(self):
        get = api({
            PULL_PATH: pr(count=1),
            "issues/12": issue(),
            f"{PULL_PATH}/files?per_page=100&page=1": [{"filename": "docs/sources/example.md", "status": "modified"}],
        })
        shown = report(get, REPO, NUMBER)
        self.assertIn("文件路径未命中", shown)
        self.assertNotIn("| 发布 |", shown)


class WorkflowStepTests(unittest.TestCase):
    def test_report_uses_current_same_repo_metadata_and_only_writes_summary(self):
        current = pr(body="Closes #12")
        opener = MagicMock()
        read = opener.open.return_value.__enter__.return_value.read
        read.side_effect = [json.dumps(data).encode() for data in (current, issue(), current)]
        with tempfile.TemporaryDirectory() as directory:
            event = Path(directory) / "event.json"
            event.write_text(json.dumps({"number": NUMBER, "pull_request": pr(body="Refs #99")}), encoding="utf-8")
            summary = Path(directory) / "summary.md"
            env = {"GITHUB_REPOSITORY": REPO, "GH_TOKEN": "synthetic",
                   "GITHUB_EVENT_PATH": str(event), "GITHUB_STEP_SUMMARY": str(summary)}
            with patch.dict(os.environ, env), patch.object(pr_review_report, "build_opener", return_value=opener) as build:
                pr_review_report.main()
            build.assert_called_once_with(pr_review_report.NoRedirects)
            paths = (PULL_PATH, "issues/12", PULL_PATH)
            self.assertEqual(opener.open.call_count, len(paths))
            for call, path in zip(opener.open.call_args_list, paths):
                request = call.args[0]
                self.assertEqual(request.get_method(), "GET")
                self.assertEqual(request.full_url, f"{GITHUB_API}/repos/{REPO}/{path}")
            self.assertIn("Issue #12", summary.read_text(encoding="utf-8"))


if __name__ == "__main__":
    unittest.main()
