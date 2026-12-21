"""A deploy project's settings: its protection from floods, what it slowed today, and whether pushes deploy it and pull
requests get previews - read with the project, and changed with only what is asked for sent."""

from __future__ import annotations

import json
import unittest

from support import APITest

from wheelmachine import BadRequestError, DeployProtection, DeployPushes, NotFoundError


class DeploySettings(APITest):
    def test_a_projects_settings_are_read_and_changed(self) -> None:
        d = self.client.deployments.create(url="https://github.com/acme/shop", start="npm start", port=3000, name="shop")
        assert d.deploy_project
        one = self.client.deployments.project(d.deploy_project)
        self.assertIsInstance(one.protection, DeployProtection)
        self.assertIsInstance(one.pushes, DeployPushes)
        assert one.protection and one.pushes
        self.assertEqual((one.protection.on, one.protection.per_minute, one.protection.slowed_today, one.protection.addresses_today,
                          one.protection.under_attack), (True, 600, 0, 0, False))
        self.assertEqual((one.pushes.deploy_on_push, one.pushes.previews), (False, False))
        # (the list gives none of it)
        self.assertEqual((self.client.deployments.projects()[0].protection, self.client.deployments.projects()[0].pushes), (None, None))

        got = self.client.deployments.update_project(d.deploy_project, protection=False, per_minute=1200)
        assert got.protection
        self.assertEqual((got.protection.on, got.protection.per_minute), (False, 1200))
        self.assertEqual(got.last_response.status if got.last_response else None, 200)
        sent = self.api.requests("PATCH", "/v1/deploy/projects/" + d.deploy_project + "$")
        self.assertEqual(json.loads(sent[-1].body), {"protection": {"on": False, "per_minute": 1200}})
        self.client.deployments.update_project(d.deploy_project, deploy_on_push=False)
        self.assertEqual(json.loads(self.api.requests("PATCH", "/v1/deploy/projects/")[-1].body), {"pushes": {"deploy_on_push": False}})
        # under attack, sent alone, and taken out
        got = self.client.deployments.update_project(d.deploy_project, under_attack=True)
        assert got.protection
        self.assertEqual((got.protection.on, got.protection.per_minute, got.protection.under_attack), (False, 1200, True))
        self.assertEqual(json.loads(self.api.requests("PATCH", "/v1/deploy/projects/")[-1].body), {"protection": {"under_attack": True}})
        got = self.client.deployments.update_project(d.deploy_project, under_attack=False)
        assert got.protection and not got.protection.under_attack

        # what the API refuses, as it says it
        with self.assertRaises(BadRequestError) as told:
            self.client.deployments.update_project(d.deploy_project, deploy_on_push=True)
        self.assertIn("repository", str(told.exception))
        with self.assertRaises(NotFoundError):
            self.client.deployments.update_project("dpj_01jb2xk3n4p5q6r7s8t9v0w1x2", protection=True)
        # what cannot be a setting, refused before anything is asked
        asked = len(self.api.requests("PATCH", "/v1/deploy/projects/"))
        for bad in ({}, {"per_minute": 150}, {"per_minute": 20000}, {"per_minute": 0}, {"per_minute": True}, {"per_minute": 600.0},
                    {"under_attack": "on"}, {"under_attack": 1}):
            with self.assertRaises(ValueError):
                self.client.deployments.update_project(d.deploy_project, **bad)  # type: ignore[arg-type]
        with self.assertRaises(ValueError):
            self.client.deployments.update_project("", protection=True)
        self.assertEqual(len(self.api.requests("PATCH", "/v1/deploy/projects/")), asked)


if __name__ == "__main__":
    unittest.main()
