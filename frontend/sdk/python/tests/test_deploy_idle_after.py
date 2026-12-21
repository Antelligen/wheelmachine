"""Deploy: how long a deployment that sleeps when idle waits with no visit before it sleeps, sent as it is made, as a service is
added to a project and as it is changed, and read back."""

from __future__ import annotations

import unittest

from support import APITest

from wheelmachine import BadRequestError


class IdleAfter(APITest):
    def test_a_deployment_sleeps_after_the_time_its_person_chose(self) -> None:
        d = self.client.deployments.create(url="https://github.com/acme/blog", start="npm start", port=3000, name="blog", keep_awake=False,
                                           idle_after_s=600)
        sent = self.api.requests("POST", "/v1/deployments$")[-1].json()
        self.assertEqual((sent["keep_awake"], sent["idle_after_s"]), (False, 600))
        self.assertEqual((d.keep_awake, d.idle_after_s), (False, 600))
        self.assertEqual(self.client.deployments.get(d.id).idle_after_s, 600)
        # changed at once: only what is given is sent
        changed = self.client.deployments.update(d.id, idle_after_s=1800)
        self.assertEqual(self.api.requests("PATCH", "/v1/deployments/")[-1].json(), {"idle_after_s": 1800})
        self.assertEqual(changed.idle_after_s, 1800)
        # a service added to a project
        assert d.deploy_project
        api = self.client.deployments.add_service(d.deploy_project, url="https://github.com/acme/api", start="npm start", port=3000,
                                                  name="api", keep_awake=False, idle_after_s=900)
        sent = self.api.requests("POST", "/v1/deploy/projects/{}/services$".format(d.deploy_project))[-1].json()
        self.assertEqual((sent["keep_awake"], sent["idle_after_s"]), (False, 900))
        self.assertEqual(api.idle_after_s, 900)
        # left out: nothing is sent, and one that sleeps waits half an hour; one kept awake says none
        docs = self.client.deployments.create(url="https://github.com/acme/docs", start="npm start", port=3000, name="docs", keep_awake=False)
        self.assertNotIn("idle_after_s", self.api.requests("POST", "/v1/deployments$")[-1].json())
        self.assertEqual(docs.idle_after_s, 1800)
        shop = self.client.deployments.create(url="https://github.com/acme/shop", start="npm start", port=3000, name="shop")
        self.assertIsNone(shop.idle_after_s)
        # out of its range, or not a whole number: refused before anything is asked, in the API's words
        asked = len(self.api.requests("PATCH", "/v1/deployments/"))
        for wrong in (299, 86401, 0, True, 600.5, "600"):
            with self.assertRaisesRegex(ValueError, r"idle_after_s is from 300 \(5 minutes\) to 86400 \(a day\)", msg=str(wrong)):
                self.client.deployments.update(d.id, idle_after_s=wrong)  # type: ignore[arg-type]
        self.assertEqual(len(self.api.requests("PATCH", "/v1/deployments/")), asked)
        # what the API refuses, in its words: a time for one kept awake
        with self.assertRaisesRegex(BadRequestError, "send keep_awake false with it"):
            self.client.deployments.update(shop.id, idle_after_s=600)
        with self.assertRaisesRegex(BadRequestError, "with keep_awake true it never sleeps"):
            self.client.deployments.update(d.id, keep_awake=True, idle_after_s=600)


if __name__ == "__main__":
    unittest.main()
