"""Nothing of a deployment is reserved: a service is paid by the hour as it runs (the owner, 2026-11-21). The library offers
no way to reserve one, to read or change a plan, or to list renewals; a deployment's plan says its kind and its size; and what
a deployment of each kind and size comes to is an hour and a month alone."""

from __future__ import annotations

import dataclasses
import inspect
import re
from pathlib import Path

import wheelmachine
from support import APITest
from wheelmachine import DeployPlan, DeployPrice, Deployment, SizeList
from wheelmachine._resources import Deployments

LIBRARY = Path(wheelmachine.__file__).parent
SAID = re.compile(r"reserv|quarter|renew|discount|% off", re.IGNORECASE)


class NoReserving(APITest):
    def test_deployments_offer_no_way_to_reserve_a_plan_or_renew_one(self) -> None:
        for name in ("reserve", "plan", "change_plan", "renewals"):
            self.assertFalse(hasattr(self.client.deployments, name), name)
        for method in (Deployments.create, Deployments.add_service):
            taken = inspect.signature(method).parameters
            for name in ("plan", "renews"):
                self.assertNotIn(name, taken, "{}() takes {}".format(method.__name__, name))
        # and a deployment made sends no plan, as 0.1.4 sent none
        self.client.deployments.create(url="https://github.com/acme/shop", start="x", port=3000, cpus=4)
        self.assertNotIn("plan", self.api.requests("POST", "/v1/deployments$")[-1].json())

    def test_no_model_says_a_period_a_renewal_or_a_share_off(self) -> None:
        for name in ("DeploymentPlan", "DeployRenewal", "DeployRenewalList", "DeployPlansState"):
            self.assertFalse(hasattr(wheelmachine, name), name)
            self.assertNotIn(name, wheelmachine.__all__)
        self.assertEqual([f.name for f in dataclasses.fields(DeployPlan)], ["kind", "size"])
        self.assertEqual([f.name for f in dataclasses.fields(DeployPrice)],
                         ["size", "vcpus", "memory_gb", "kind", "hour", "month", "available", "opens_later"])
        self.assertNotIn("deploy_plans", [f.name for f in dataclasses.fields(SizeList)])
        # a deployment's plan, as the API says it: its kind and its size
        plan = Deployment.from_dict({"id": "dep_1", "plan": {"kind": "ultra", "size": "ultra-4x-8gb"}}).plan
        self.assertIsInstance(plan, DeployPlan)
        self.assertEqual((plan.kind, plan.size) if plan else None, ("ultra", "ultra-4x-8gb"))
        self.assertIsNone(Deployment.from_dict({"id": "dep_1", "plan": None}).plan)

    def test_a_deployments_price_is_an_hour_and_a_month(self) -> None:
        sizes = self.client.sizes()
        small, std = sizes.deploy[0], next(p for p in sizes.deploy if p.available)
        self.assertEqual((std.kind, std.size, std.hour, std.month, std.available, std.opens_later),
                         ("standard", "standard-2x-512mb", 0.0058, 4.2, True, None))
        self.assertEqual((small.kind, small.size, small.hour, small.month, small.available, small.opens_later),
                         ("standard", "standard-1x-256mb", 0.0029, 2.1, False, "Opens later"))
        ultra = next(p for p in sizes.deploy if p.size == "ultra-2x-4gb")
        self.assertEqual((ultra.kind, ultra.hour, ultra.month, ultra.available), ("ultra", 0.05, 36.5, True))
        for price in sizes.deploy:
            for gone in ("quarter", "year", "quarter_off_percent", "year_off_percent"):
                self.assertFalse(hasattr(price, gone), gone)
        self.assertFalse(hasattr(sizes, "deploy_plans"))
        # (and the stand-in answers as the API does now)
        self.assertNotIn("deploy_plans", sizes.raw)
        for price in sizes.raw["deploy"]:
            self.assertEqual(sorted(price), ["available", "hour", "kind", "memory_gb", "month", "opens_later", "size", "vcpus"])

    def test_the_library_says_nothing_of_reserving(self) -> None:
        for path in sorted(LIBRARY.glob("*.py")) + [LIBRARY.parent.parent / "README.md"]:
            for n, line in enumerate(path.read_text(encoding="utf-8").splitlines(), 1):
                self.assertIsNone(SAID.search(line), "{}:{}: {}".format(path.name, n, line.strip()))
        # nor what this release will say it brings: the first part of the changelog, the next release's or, once the version
        # is raised to tag it, this one's - never a part of a release made before it
        changelog = (LIBRARY.parent.parent / "CHANGELOG.md").read_text(encoding="utf-8")
        coming = changelog.split("\n## ")[1]
        head = coming.split("\n", 1)[0]
        if re.fullmatch(r"\d+(?:\.\d+)*", head):
            def version(v: str) -> tuple[int, ...]:
                return tuple(int(p) for p in v.split("."))

            self.assertGreaterEqual(version(head), version(wheelmachine.__version__), "the first part is a release made")
        for line in coming.splitlines():
            self.assertIsNone(SAID.search(line), line.strip())
