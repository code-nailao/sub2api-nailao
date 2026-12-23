import unittest
from unittest.mock import patch

from compare_rehearsal import manual, compare


class RehearsalTests(unittest.TestCase):
    def test_only_successful_manual_runs(self):
        repo = 'example/project'
        run = dict(event='workflow_dispatch', head_branch='main', conclusion='success', status='completed',
                   id=4, path='workflow', repository={'full_name':repo}, head_repository={'full_name':repo})
        with patch('compare_rehearsal.api', return_value=run):
            self.assertEqual(manual(repo,'4','workflow'), run)
            run['event'] = 'push'
            with self.assertRaises(ValueError):
                manual(repo,'4','workflow')

    def test_only_builder_identity_may_differ(self):
        left = dict(ci_run_id='4', ci_run_attempt='1', production_access=False,
                    source_commit='a'*40, source_date_epoch=1, version='1.2.3', upstream={},
                    platform='linux/amd64', component='sources-core', schema=1,
                    files={'core-source.tar.gz':'a'*64})
        right = dict(left, ci_run_id='5')
        left['candidate'] = {'event':'workflow_dispatch'}
        runs = (dict(id=4, run_attempt=1), dict(id=5, run_attempt=1))
        compare(left,right,*runs)
        for data in (dict(ci_run_attempt='2'), dict(files={}), dict(production_access=True),
                     dict(source_commit='b'*40), dict(version='1.2.4')):
            with self.assertRaises(ValueError):
                compare(left,dict(right,**data),*runs)
