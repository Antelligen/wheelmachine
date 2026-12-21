"""A deploy project's alerts: each of the six on or off, and the e-mail addresses they go to - read, and set with only what is
asked for sent."""

from __future__ import annotations

import json
import unittest

from support import APITest

from wheelmachine import BadRequestError, ConflictError, DeployAlerts, DeployAlertSwitches, DeployAlertTo, NotFoundError


class DeployAlertsTest(APITest):
    def test_a_projects_alerts_are_read_and_set(self) -> None:
        d = self.client.deployments.create(url="https://github.com/acme/shop", start="npm start", port=3000, name="shop")
        assert d.deploy_project
        got = self.client.deployments.alerts(d.deploy_project)
        self.assertIsInstance(got, DeployAlerts)
        self.assertIsInstance(got.alerts, DeployAlertSwitches)
        self.assertEqual((got.alerts.crash, got.alerts.deploy_fails, got.alerts.busy, got.alerts.errors, got.alerts.agent_asks, got.alerts.job_fails),
                         (True, True, True, True, True, False))
        self.assertEqual(len(got.send_to), 1)
        self.assertIsInstance(got.send_to[0], DeployAlertTo)
        self.assertEqual((got.send_to[0].kind, got.send_to[0].to, got.send_to[0].name, got.send_to[0].person, got.send_to[0].on),
                         ("email", "you@example.com", "You · @you", "acc_you", True))

        got = self.client.deployments.set_alerts(d.deploy_project, busy=False, errors=False, send_to=[{"to": "you@example.com", "on": False}])
        self.assertEqual((got.alerts.busy, got.alerts.errors, got.alerts.crash), (False, False, True))
        self.assertEqual([(x.to, x.on) for x in got.send_to], [("you@example.com", False)])
        self.assertEqual(got.last_response.status if got.last_response else None, 200)
        path = "/v1/deploy/projects/" + d.deploy_project + "/alerts"
        sent = self.api.requests("PUT", path)
        self.assertEqual(json.loads(sent[-1].body), {"alerts": {"busy": False, "errors": False},
                                                     "send_to": [{"kind": "email", "to": "you@example.com", "on": False}]})
        # (a scheduled job's failed run: off until it is turned on)
        self.assertTrue(self.client.deployments.set_alerts(d.deploy_project, job_fails=True).alerts.job_fails)
        self.assertEqual(json.loads(self.api.requests("PUT", path)[-1].body), {"alerts": {"job_fails": True}})
        self.client.deployments.set_alerts(d.deploy_project, send_to=["you@example.com"])
        self.assertEqual(json.loads(self.api.requests("PUT", path)[-1].body), {"send_to": [{"kind": "email", "to": "you@example.com", "on": True}]})
        # an entry given back as it was read - its address None where it is not shown - goes by its person
        read = self.client.deployments.alerts(d.deploy_project).send_to[0]
        read.to = None
        self.client.deployments.set_alerts(d.deploy_project, send_to=[read])
        self.assertEqual(json.loads(self.api.requests("PUT", path)[-1].body), {"send_to": [{"kind": "email", "person": "acc_you", "on": True}]})
        got = self.client.deployments.set_alerts(d.deploy_project, send_to=[])
        self.assertEqual(got.send_to, [])
        self.assertEqual(self.client.deployments.alerts(d.deploy_project).send_to, [])

        # what the API refuses, as it says it
        with self.assertRaises(BadRequestError) as told:
            self.client.deployments.set_alerts(d.deploy_project, send_to=["someone@example.com"])
        self.assertIn("sees this project", str(told.exception))
        with self.assertRaises(NotFoundError):
            self.client.deployments.alerts("dpj_01jb2xk3n4p5q6r7s8t9v0w1x2")
        empty = self.client.deployments.create_project("lab")
        self.assertTrue(self.client.deployments.alerts(empty.id).alerts.busy)
        with self.assertRaises(ConflictError):
            self.client.deployments.set_alerts(empty.id, busy=False)
        # what cannot be an alert, refused before anything is asked
        asked = len(self.api.requests("PUT", "/v1/deploy/projects/"))
        for bad in ({}, {"busy": "no"}, {"crash": 1}, {"send_to": "you@example.com"}, {"send_to": [{"on": False}]}, {"send_to": [3]},
                    {"send_to": [""]}, {"send_to": ["p%d@example.com" % i for i in range(21)]}):
            with self.assertRaises(ValueError):
                self.client.deployments.set_alerts(d.deploy_project, **bad)  # type: ignore[arg-type]
        with self.assertRaises(ValueError):
            self.client.deployments.set_alerts("", busy=True)
        self.assertEqual(len(self.api.requests("PUT", "/v1/deploy/projects/")), asked)


if __name__ == "__main__":
    unittest.main()
