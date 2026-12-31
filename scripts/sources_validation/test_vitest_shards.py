import json
import tempfile
import unittest
from collections import Counter
from pathlib import Path
from unittest.mock import patch

import vitest_shards as trial
from vitest_shards import ProcessResult, TestReport, compare, discovered, read_report

FILES = [f"src/example{index}.test.ts" for index in range(1, 4)]


def expected_report(files, status="passed"):
    return TestReport(
        files={name: Counter({("check", status): 1}) for name in files},
        failed_files=set(files) if status == "failed" else set(),
        empty_files=set(),
        counts=Counter({status: len(files)}),
        pending_suites=0,
        success=status != "failed",
    )


class CoverageTests(unittest.TestCase):
    def setUp(self):
        self.expected = set(FILES)
        self.serial = expected_report(FILES)
        self.shards = [expected_report([name]) for name in FILES]

    def test_equal_partition(self):
        self.assertEqual([], compare(self.expected, self.serial, self.shards))

    def test_lost_or_repeated_files(self):
        extra = "src/extra.test.ts"
        for reports, message in (
            (self.shards[:2], "missing shard report"),
            (self.shards[:2] + [self.shards[0]], "duplicate 1"),
            (self.shards[:2] + [expected_report([extra])], "unexpected 1"),
            (self.shards[:2] + [expected_report([])], "no test files"),
        ):
            with self.subTest(message=message):
                self.assertTrue(any(message in error for error in compare(self.expected, self.serial, reports)))
        self.assertIn("full coverage", compare(self.expected, self.shards[0], self.shards)[0])

    def test_file_coverage_does_not_hide_a_missing_case_or_status_change(self):
        for cases in (Counter(), Counter({("check", "failed"): 1}), Counter({("check", "passed"): 2})):
            with self.subTest(cases=cases):
                self.shards[0].files[FILES[0]] = cases
                self.assertIn("assertions differ", compare(self.expected, self.serial, self.shards)[0])


class VitestReceiptTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        self.report = self.root / "receipt.json"

    def write(self, data):
        self.report.write_text(json.dumps(data), encoding="utf-8")

    def test_empty_duplicate_or_outside_discovery_is_invalid(self):
        name = str(trial.FRONTEND / FILES[0])
        for records in ([], [{"file": name}] * 2, [{"file": str(self.root / "outside.test.ts")}]):
            with self.subTest(records=records):
                self.write(records)
                with self.assertRaises(ValueError):
                    discovered(self.report)

    def test_report_tracks_unexecuted_cases_instead_of_accepting_success_flag(self):
        receipt = {
            "testResults": [{
                "name": str(trial.FRONTEND / FILES[0]),
                "status": "passed",
                "assertionResults": [
                    {"fullName": "skipped check", "status": "skipped"},
                    {"fullName": "planned check", "status": "todo"},
                ],
            }],
            "success": True,
            "numTotalTests": 2,
            "numPassedTests": 0,
            "numFailedTests": 0,
            "numPendingTests": 1,
            "numTodoTests": 1,
            "numPendingTestSuites": 0,
        }
        self.write(receipt)
        result = read_report(self.report)
        self.assertEqual(result.counts, Counter({"skipped": 1, "todo": 1}))
        receipt["numTotalTests"] = 1
        self.write(receipt)
        with self.assertRaises(ValueError):
            read_report(self.report)

    def test_cancel_or_timeout_cannot_pass_with_a_valid_json_report(self):
        for code in (-15, 1, None):
            with self.subTest(code=code):
                results = [
                    ({"discovery": ProcessResult(0, 1)}, 1),
                    ({"full": ProcessResult(0, 1)}, 1),
                    ({f"shard-{index}": ProcessResult(code if index == 1 else 0, 1)
                      for index in range(1, 4)}, 1),
                ]
                reports = [expected_report(FILES), *(expected_report([name]) for name in FILES)]
                with patch.object(trial, "completed", side_effect=results), \
                        patch.object(trial, "discovered", return_value=set(FILES)), \
                        patch.object(trial, "read_report", side_effect=reports):
                    _, problems = trial.observe(self.root)
                self.assertEqual(1, len(problems))
                self.assertIn("shard-1", problems[0])

    def test_skipped_cases_cannot_pass_when_both_trials_match(self):
        counts = [{"discovery": ProcessResult(0, 1)}, {"full": ProcessResult(0, 1)},
                  {f"shard-{index}": ProcessResult(0, 1) for index in range(1, 4)}]
        reports = [expected_report(FILES, "skipped"), *(expected_report([name], "skipped") for name in FILES)]
        with patch.object(trial, "completed", side_effect=[(count, 1) for count in counts]), \
                patch.object(trial, "discovered", return_value=set(FILES)), \
                patch.object(trial, "read_report", side_effect=reports):
            _, problems = trial.observe(self.root)
        self.assertEqual(4, len(problems))
        self.assertTrue(all("unexecuted" in error for error in problems))


if __name__ == "__main__":
    unittest.main()
