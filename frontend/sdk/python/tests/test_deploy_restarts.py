"""A crash and its restart, shown: a deployment's runs say, of the live run, how many times its app was started again once it
ended by itself, when it last was and how it had ended (``restarts``); None for every other run, and where none was."""

from __future__ import annotations

from support import APITest
from wheelmachine import DeployRestarts


class DeployRestartsShown(APITest):
    def test_the_live_run_says_how_often_its_app_was_started_again(self) -> None:
        d = self.client.deployments.create(url="https://github.com/acme/shop", start="x", port=3000, name="shop")
        self.client.deployments.wait(d.id)
        self.client.deployments.redeploy(d.id)
        self.client.deployments.wait(d.id)
        # never started again: none
        self.assertEqual([(r.live, r.restarts) for r in self.client.deployments.runs(d.id)], [(True, None), (False, None)])
        self.api.deploy_restarts = {"count": 2, "last_at": "2026-12-05T08:00:00Z", "last_exit_code": 1}
        runs = self.client.deployments.runs(d.id)
        self.assertEqual([r.live for r in runs], [True, False])
        live = runs[0].restarts
        assert isinstance(live, DeployRestarts)
        self.assertEqual((live.count, live.last_at, live.last_exit_code), (2, "2026-12-05T08:00:00Z", 1))
        self.assertIsNone(runs[1].restarts)
