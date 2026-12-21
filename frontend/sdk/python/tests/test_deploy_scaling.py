"""Deploy: how a deployment scales by itself, read from it and set at once; an agent's call under its rules; and the alert
for when its budget holds it."""

from __future__ import annotations

import unittest

from support import APITest

from wheelmachine import BadRequestError, Deployment, DeployScaling, PermissionDeniedError, WaitingForApproval


class Scaling(APITest):
    def test_a_deployments_scaling_is_read_and_set_at_once(self) -> None:
        d = self.client.deployments.create(url="https://github.com/acme/shop", start="npm start", port=3000, name="shop", keep_awake=True)
        self.assertIsInstance(d.scaling, DeployScaling)
        assert d.scaling is not None and d.deploy_project
        self.assertEqual((d.scaling.min, d.scaling.max, d.scaling.most, d.scaling.budget, d.scaling.spent, d.scaling.currency, d.scaling.state,
                          d.scaling.words), (1, 1, 4, 10.0, 0.0, "USD", "fixed", "Runs 1 instance, as Fewest and Most are the same."))
        path = "/v1/deploy/projects/{}/services/{}/scaling$".format(d.deploy_project, d.id)
        got = self.client.deployments.set_scaling(d.deploy_project, d.id, min=1, max=4, budget=20.004)
        self.assertIsInstance(got, Deployment)
        self.assertEqual(self.api.requests("PUT", path)[-1].json(), {"min": 1, "max": 4, "budget": 20})
        assert got.scaling is not None
        self.assertEqual((got.scaling.min, got.scaling.max, got.scaling.budget, got.scaling.state, got.scaling.words),
                         (1, 4, 20.0, "on", "Scales by itself from 1 to 4 instances."))
        self.assertEqual(got.last_response.status if got.last_response else None, 200)
        # only what is given is sent; the rest stays
        got = self.client.deployments.set_scaling(d.deploy_project, d.id, budget=35.5)
        self.assertEqual(self.api.requests("PUT", path)[-1].json(), {"budget": 35.5})
        assert got.scaling is not None
        self.assertEqual((got.scaling.max, got.scaling.budget), (4, 35.5))
        read = self.client.deployments.get(d.id).scaling
        self.assertEqual((read.max, read.budget) if read else None, (4, 35.5))
        # what it does not take, before anything is asked
        for wrong in ({}, {"min": 0}, {"max": True}, {"min": 1.5}, {"budget": 4.99}, {"budget": 201}, {"budget": "20"}):
            with self.assertRaises(ValueError, msg=str(wrong)):
                self.client.deployments.set_scaling(d.deploy_project, d.id, **wrong)  # type: ignore[arg-type]
        self.assertEqual(len(self.api.requests("PUT", path)), 2)
        # what the API refuses, in its words: Most at most 3 more than Fewest - up to 3 extra instances - and 10 at most
        with self.assertRaises(BadRequestError) as refused:
            self.client.deployments.set_scaling(d.deploy_project, d.id, min=5)
        self.assertEqual(refused.exception.detail, "min is at most max (4)")
        with self.assertRaises(BadRequestError) as refused:
            self.client.deployments.set_scaling(d.deploy_project, d.id, max=5)
        self.assertEqual(refused.exception.detail, "max is at most 3 more than min (4)")
        with self.assertRaises(BadRequestError) as refused:
            self.client.deployments.set_scaling(d.deploy_project, d.id, max=11)
        self.assertEqual(refused.exception.detail, "a service runs at most 10 instances: max is 10 at most")
        self.assertEqual(self.client.deployments.get(d.id).scaling.most, 4)  # type: ignore[union-attr]

    def test_one_that_pauses_when_idle_scales_as_any_other_and_a_worker_runs_one_instance(self) -> None:
        blog = self.client.deployments.create(url="https://github.com/acme/blog", start="npm start", port=3000, name="blog", keep_awake=False)
        assert blog.scaling is not None and blog.deploy_project
        self.assertFalse(blog.keep_awake)
        self.assertEqual((blog.scaling.state, blog.scaling.words), ("fixed", "Runs 1 instance, as Fewest and Most are the same."))
        # set to scale: not refused, and it says when it pauses
        scaled = self.client.deployments.set_scaling(blog.deploy_project, blog.id, max=3, budget=15).scaling
        assert scaled is not None
        self.assertEqual((scaled.min, scaled.max, scaled.budget, scaled.state), (1, 3, 15, "on"))
        self.assertEqual(scaled.words, "Scales by itself from 1 to 3 instances. It pauses when idle only while it runs one instance.")
        worker = self.client.deployments.create(url="https://github.com/acme/queue", name="queue", start="python3 worker.py", runs_as="worker")
        self.assertIsNone(worker.scaling)
        assert worker.deploy_project
        with self.assertRaises(BadRequestError) as refused:
            self.client.deployments.set_scaling(worker.deploy_project, worker.id, max=2)
        self.assertEqual(refused.exception.detail, "It is a worker, which runs as one instance.")

    def test_an_agents_call_meets_the_scale_rule_and_raising_the_budget_the_limit_rule_too(self) -> None:
        d = self.client.deployments.create(url="https://github.com/acme/shop", start="npm start", port=3000, name="shop", keep_awake=True)
        assert d.deploy_project
        self.api.as_agent = True
        # Alone at first: done
        got = self.client.deployments.set_scaling(d.deploy_project, d.id, max=3)
        self.assertEqual(got.scaling.max if got.scaling else None, 3)
        # a budget raised meets limit too, Ask me at first: held, nothing done
        with self.assertRaises(WaitingForApproval) as told:
            self.client.deployments.set_scaling(d.deploy_project, d.id, budget=50)
        q = told.exception.request
        self.assertEqual((q.rule, q.what, q.call.body if q.call else None), ("limit", "Change how shop scales", {"budget": 50}))
        # lowered, it does not
        got = self.client.deployments.set_scaling(d.deploy_project, d.id, budget=8)
        self.assertEqual(got.scaling.budget if got.scaling else None, 8)
        # Never refuses it
        self.api.deploy_rules["scale"] = "never"
        with self.assertRaises(PermissionDeniedError) as refused:
            self.client.deployments.set_scaling(d.deploy_project, d.id, min=2)
        self.assertEqual(refused.exception.detail, "Your rules don't let agents scale a service.")
        self.api.as_agent = False
        read = self.client.deployments.get(d.id).scaling
        self.assertEqual((read.min, read.max, read.budget) if read else None, (1, 3, 8))

    def test_the_scaling_held_alert_is_read_and_set_like_the_others(self) -> None:
        d = self.client.deployments.create(url="https://github.com/acme/shop", start="npm start", port=3000, name="shop")
        assert d.deploy_project
        alerts = self.client.deployments.alerts(d.deploy_project)
        self.assertEqual((alerts.alerts.scaling_held, alerts.alerts.job_fails, alerts.alerts.busy), (False, False, True))
        changed = self.client.deployments.set_alerts(d.deploy_project, scaling_held=True)
        self.assertEqual(self.api.requests("PUT", "/v1/deploy/projects/{}/alerts$".format(d.deploy_project))[-1].json(),
                         {"alerts": {"scaling_held": True}})
        self.assertTrue(changed.alerts.scaling_held)
        with self.assertRaises(ValueError):
            self.client.deployments.set_alerts(d.deploy_project, scaling_held="yes")  # type: ignore[arg-type]


if __name__ == "__main__":
    unittest.main()
