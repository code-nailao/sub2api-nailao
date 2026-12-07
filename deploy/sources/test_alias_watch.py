"""Docker network monitoring cases; all discovered endpoints are synthetic."""
import json
import subprocess
import unittest
from pathlib import Path
from unittest import mock

import deploy
import test_deploy


class AliasWatchTest(unittest.TestCase):
    def setUp(self):
        fixture = test_deploy.DeployTest()
        fixture.setUp()
        self.addCleanup(fixture.tearDown)
        self.cfg, self.ops = fixture.cfg, fixture.ops
        self.state, self.deploy = fixture.state, fixture.deploy
        self.network = self.cfg.networks[0]
        self.identifier = 0

    def advertise(self, name, *, hostname=False):
        info = self.ops.containers[name]
        self.identifier += 1
        info["Id"] = f"{self.identifier:064x}"
        info["NetworkSettings"]["Networks"][self.network].update(
            EndpointID="endpoint-" + name, NetworkID=self.network + "-id",
            Aliases=[] if hostname else [self.cfg.serving_alias],
        )
        if hostname:
            info["Config"]["Hostname"] = self.cfg.serving_alias.upper() + "."
        return info

    def warnings(self):
        return [{k: v for k, v in a.items() if k != "at"} for a in deploy.watch_once(self.cfg, self.ops, {})
                if a["alert"] == ["shared_alias_conflict"]]

    def test_warns_about_alias_provider_not_recorded_in_any_slot(self):
        current = self.state()["current"]["containers"]["serving"]
        self.advertise(current)
        self.ops.add("former-serving", 0)
        self.advertise("former-serving", hostname=True)
        previous = Path(self.cfg.state_file).read_bytes()
        report = deploy.status(self.cfg, self.ops)["shared_alias"]
        self.assertEqual(["former-serving"], [a["name"] for a in self.warnings()])
        self.assertEqual(self.warnings(), report["alerts"])
        self.assertEqual(previous, Path(self.cfg.state_file).read_bytes())

    def test_exempts_only_recorded_retiring_process_generation(self):
        old = self.state()["current"]["containers"]["serving"]
        retiring = self.advertise(old)
        old_started_at = retiring["State"]["StartedAt"]
        self.ops.drain_seconds[old] = 500
        self.deploy()
        new = self.state()["current"]["containers"]["serving"]
        self.advertise(new)
        self.assertEqual([], self.warnings())
        self.assertEqual("active", deploy.status(self.cfg, self.ops)["shared_alias"]["retiring"]["state"])

        self.ops.add("third-provider", 0)
        self.advertise("third-provider")
        self.assertEqual(["third-provider"], [a["name"] for a in self.warnings()])
        del self.ops.containers["third-provider"]
        retiring["State"]["StartedAt"] = "fixture-new-process"
        report = deploy.status(self.cfg, self.ops)["shared_alias"]
        self.assertEqual("ended", report["retiring"]["state"])
        self.assertEqual(old_started_at, report["retiring"]["started_at"])
        self.assertEqual([old], [a["name"] for a in self.warnings()])

    def test_failed_member_inspection_not_reported_as_no_conflict(self):
        self.advertise(self.state()["current"]["containers"]["serving"])
        self.ops.add("unreadable-provider", 0)
        inactive = self.advertise("unreadable-provider")
        docker = self.ops.run

        def partial(args, **kwargs):
            result = docker(args, **kwargs)
            if args[:4] == ["docker", "container", "inspect", "--"]:
                kept = [row for row in json.loads(result.stdout) if row["Id"] != inactive["Id"]]
                return subprocess.CompletedProcess(args, 1, json.dumps(kept), "fixture read failed")
            return result

        with mock.patch.object(self.ops, "run", side_effect=partial):
            report = deploy.status(self.cfg, self.ops)["shared_alias"]
            self.assertFalse(report["verified"])
            self.assertTrue(any(a["alert"] == ["shared_alias_unverified"] for a in report["alerts"]))
