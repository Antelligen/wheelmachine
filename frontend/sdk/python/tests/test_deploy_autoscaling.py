"""A deploy project's autoscaling switch: read - what it does to each service, and what that costs - turned on with the code
we e-mail its person, and off with none; an agent's call to turn it on meets its person's rules on scaling and limits, the
stricter."""

from __future__ import annotations

import unittest

from support import APITest

from wheelmachine import DeployAutoscaleService, DeployAutoscaling, PermissionDeniedError, WaitingForApproval


class DeployAutoscalingTest(APITest):
    def test_a_projects_switch_is_read_and_turned_on_with_the_code_we_email(self) -> None:
        d = self.client.deployments.create(url="https://github.com/acme/shop", start="npm start", port=3000, name="shop", keep_awake=True)
        assert d.deploy_project
        sw = self.client.deployments.autoscaling(d.deploy_project)
        self.assertIsInstance(sw, DeployAutoscaling)
        self.assertEqual((sw.deploy_project, sw.on, sw.most, sw.currency, sw.changed_at), (d.deploy_project, False, 100, "USD", None))
        self.assertEqual(len(sw.services), 1)
        shop = sw.services[0]
        self.assertIsInstance(shop, DeployAutoscaleService)
        self.assertEqual((shop.id, shop.name, shop.scales, shop.size, shop.hour, shop.most, shop.stays),
                         (d.id, "shop", True, "Standard · CPU 2X · 512 MB", 0.0058, 100, ""))
        self.assertEqual((sw.hour_most, sw.words), (0.58, "shop gets more instances when busy, and fewer when quiet."))
        self.assertEqual(sw.last_response.status if sw.last_response else None, 200)

        # on, without its code: refused, and the refusal says what to ask for
        self.api.confirm_code = "482913"
        with self.assertRaises(PermissionDeniedError) as refused:
            self.client.deployments.set_autoscaling(d.deploy_project, True)
        self.assertEqual(refused.exception.code, "confirm_required")
        ask = refused.exception.confirm
        self.assertEqual(ask, {"step": "autoscale_on", "account": "acc_01jb2xk3n4p5q6r7s8t9v0w1x2", "to": d.deploy_project})
        sent = self.client.confirm_codes.send(**ask)
        self.assertEqual(sent.step, "autoscale_on")
        with self.assertRaises(PermissionDeniedError) as wrong:
            self.client.deployments.set_autoscaling(d.deploy_project, True, confirm_code="111111")
        self.assertEqual(wrong.exception.code, "confirm_wrong")
        self.assertFalse(self.client.deployments.autoscaling(d.deploy_project).on)
        # with it: on, and its service says so
        on = self.client.deployments.set_autoscaling(d.deploy_project, True, confirm_code="482913")
        self.assertEqual((self.api.seen[-1].json(), self.api.seen[-1].headers.get("x-confirm-code")), ({"on": True}, "482913"))
        self.assertTrue(on.on)
        self.assertIsNotNone(on.changed_at)
        scaling = self.client.deployments.get(d.id).scaling
        assert scaling is not None
        self.assertEqual((scaling.autoscaling, scaling.state, scaling.words), (True, "auto", "Autoscaling is on: from 1 to 100 instances, as busy as it is."))
        # on again: nothing asked
        self.assertTrue(self.client.deployments.set_autoscaling(d.deploy_project, True).on)
        # off: no code, and its service scales as its own scaling says again
        off = self.client.deployments.set_autoscaling(d.deploy_project, False)
        self.assertFalse(off.on)
        self.assertIsNone(self.api.seen[-1].headers.get("x-confirm-code"))
        scaling = self.client.deployments.get(d.id).scaling
        assert scaling is not None
        self.assertEqual((scaling.autoscaling, scaling.state), (False, "fixed"))
        # what it does not take, before anything is asked
        asked = len(self.api.seen)
        for not_said in (1, "on", None):
            with self.assertRaises(ValueError):
                self.client.deployments.set_autoscaling(d.deploy_project, not_said)  # type: ignore[arg-type]
        self.assertEqual(len(self.api.seen), asked)

    def test_a_most_its_person_set_is_its_ceiling(self) -> None:
        d = self.client.deployments.create(url="https://github.com/acme/shop", start="npm start", port=3000, name="shop", keep_awake=True)
        assert d.deploy_project
        # set to 4 at most: it runs up to 4 with the switch on, its hour counted at 4
        self.client.deployments.set_scaling(d.deploy_project, d.id, max=4)
        sw = self.client.deployments.autoscaling(d.deploy_project)
        self.assertEqual((sw.most, sw.hour_most, [(s.scales, s.most) for s in sw.services]), (4, 0.02, [(True, 4)]))
        self.client.deployments.set_autoscaling(d.deploy_project, True)
        scaling = self.client.deployments.get(d.id).scaling
        assert scaling is not None
        self.assertEqual((scaling.state, scaling.words), ("auto", "Autoscaling is on: from 1 to 4 instances, as busy as it is."))
        # set to 1 and 1: it stays at one, as its Most is 1
        self.client.deployments.set_scaling(d.deploy_project, d.id, max=1)
        sw = self.client.deployments.autoscaling(d.deploy_project)
        self.assertEqual((sw.most, sw.hour_most, [(s.scales, s.most, s.stays) for s in sw.services]), (100, 0.0, [(False, 0, "its Most is 1")]))

    def test_a_worker_stays_at_one(self) -> None:
        worker = self.client.deployments.create(url="https://github.com/acme/queue", name="queue", start="python3 worker.py", runs_as="worker")
        assert worker.deploy_project
        sw = self.client.deployments.autoscaling(worker.deploy_project)
        self.assertEqual([(s.name, s.scales, s.stays, s.hour) for s in sw.services], [("queue", False, "a worker", 0.0)])
        self.assertEqual((sw.hour_most, sw.words), (0.0, "None of its services scales now. queue stays at one."))

    def test_an_agents_call_to_turn_it_on_meets_the_stricter_of_scale_and_limit(self) -> None:
        d = self.client.deployments.create(url="https://github.com/acme/shop", start="npm start", port=3000, name="shop", keep_awake=True)
        assert d.deploy_project
        self.api.as_agent = True
        # Ask me - limit's, as nobody set it, the stricter: held, in words, nothing turned
        with self.assertRaises(WaitingForApproval) as told:
            self.client.deployments.set_autoscaling(d.deploy_project, True)
        q = told.exception.request
        self.assertEqual((q.rule, q.what, q.call.body if q.call else None), ("limit", "Turn on autoscaling for shop", {"on": True}))
        self.assertFalse(self.client.deployments.autoscaling(d.deploy_project).on)
        # Never refuses it in the rule's words
        self.api.deploy_rules["limit"] = "never"
        with self.assertRaises(PermissionDeniedError) as refused:
            self.client.deployments.set_autoscaling(d.deploy_project, True)
        self.assertEqual(refused.exception.detail, "Your rules don't let agents raise a service's limits.")
        # Alone: on, where no code is asked
        self.api.deploy_rules.update(scale="alone", limit="alone")
        self.assertTrue(self.client.deployments.set_autoscaling(d.deploy_project, True).on)
        # off meets no rule
        self.api.deploy_rules.update(scale="never", limit="never")
        self.assertFalse(self.client.deployments.set_autoscaling(d.deploy_project, False).on)


if __name__ == "__main__":
    unittest.main()
