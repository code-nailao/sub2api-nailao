import unittest
from ci_gate import evaluate, select_run

REPO = 'example-owner/example-repo'
SHA = 'a'*40


def run(id_, **changes):
    value = {'id':id_, 'run_attempt':1, 'event':'push', 'head_sha':SHA,
             'head_repository':{'full_name':REPO}, 'status':'completed', 'conclusion':'success'}
    value.update(changes)
    return value


class CIGateTests(unittest.TestCase):
    def test_pr_merge_validation_is_not_push_validation(self):
        self.assertIsNone(select_run([run(1, event='pull_request')], REPO, SHA))
    def test_wrong_source_or_repo_rejected(self):
        self.assertIsNone(select_run([run(1, head_sha='b'*40), run(2, head_repository={'full_name':'other/fork'})], REPO, SHA))
    def test_latest_failed_run_overrides_old_success(self):
        selected = select_run([run(1), run(2, conclusion='failure')], REPO, SHA)
        with self.assertRaisesRegex(ValueError,'latest push CI failed'):evaluate(selected)
    def test_latest_pending_run_is_not_old_success(self):
        self.assertEqual(evaluate(select_run([run(1), run(2, status='queued', conclusion=None)], REPO, SHA)), 'wait')
    def test_latest_attempt_required(self):
        selected = select_run([run(1), run(1, run_attempt=2, conclusion='cancelled')], REPO, SHA)
        with self.assertRaises(ValueError):evaluate(selected)
    def test_success(self):
        self.assertEqual(evaluate(select_run([run(1)], REPO, SHA)), 'pass')
    def test_absent_waits(self):
        self.assertEqual(evaluate(None),'wait')


class DualReceiptTests(unittest.TestCase):
    def setUp(self):
        from unittest.mock import patch
        import ci_gate
        self.gate = ci_gate
        self.runs = [run(i, head_branch='main', repository={'full_name':REPO},
                         path='.github/workflows/'+name, html_url='fixture', updated_at='fixture')
                     for i, name in enumerate(ci_gate.WORKFLOWS, 1)]
        mock = patch.object(ci_gate, 'api', side_effect=self.fetch)
        mock.start()
        self.addCleanup(mock.stop)

    def fetch(self, endpoint):
        if '/workflows/' in endpoint:
            which = 0 if 'backend-ci.yml' in endpoint else 1
            rows = [self.runs[which]] if self.runs[which] else []
            return {'total_count':len(rows), 'workflow_runs':rows}
        return self.runs[int(endpoint.split('/')[-1])-1]

    def test_both_success_required(self):
        self.assertEqual(self.gate.receipts(REPO, SHA)['security_scan']['id'], 2)
        self.runs[1] = None
        self.assertIsNone(self.gate.receipts(REPO, SHA))

    def test_security_source_and_status(self):
        clean = self.runs[1]
        for field, bad in [('path', 'other.yml'), ('head_branch','feature'),
                           ('event','schedule'), ('head_sha','b'*40), ('status','in_progress')]:
            self.runs[1] = dict(clean, **{field:bad})
            self.assertIsNone(self.gate.receipts(REPO, SHA))
        self.runs[1] = dict(clean, conclusion='failure')
        with self.assertRaises(ValueError):
            self.gate.receipts(REPO, SHA)

    def test_new_attempt_during_readback(self):
        from unittest.mock import patch
        with patch.object(self.gate, 'latest', side_effect=self.runs + [dict(self.runs[0], run_attempt=2)]):
            self.assertIsNone(self.gate.receipts(REPO, SHA))


if __name__ == '__main__': unittest.main()
