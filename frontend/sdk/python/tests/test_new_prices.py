"""The price list of 2026-11-20, as the library reads it: the kinds Standard and Ultra (``standard``, ``ultra``), each size by its
ID (``ultra-2x-4gb``, ``standard-2x-512mb``), a machine's sizes and a deployment's each with whether it can be made now and why not -
each with its CPU as a multiple, and a memory that may be under a GB - and a deployment's plan by the same names."""

from __future__ import annotations

import dataclasses
import re
from pathlib import Path

import wheelmachine
from support import APITest
from wheelmachine import DeployPrice, Deployment, MachineSize, SizeList

LIBRARY = Path(wheelmachine.__file__).parent

# GET /v1/sizes, as the API answers it: a machine's sizes (data) and a deployment's (deploy), one sold and one that
# opens later of each.
SAID = {
    "object": "list", "currency": "USD",
    "data": [
        {"cpus": 2, "memory_gb": 4, "size": "ultra-2x-4gb", "kind": "ultra", "currency": "USD", "price_per_hour": 0.05, "price_per_hour_usd": 0.05,
         "price_per_month": 36.5, "price_per_month_usd": 36.5, "available": True, "opens_later": None},
        {"cpus": 8, "memory_gb": 2, "size": "standard-8x-2gb", "kind": "standard", "currency": "USD", "price_per_hour": 0.023, "price_per_hour_usd": 0.023,
         "price_per_month": 16.8, "price_per_month_usd": 16.8, "available": False, "opens_later": "Standard opens later."}],
    "deploy": [
        {"size": "standard-1x-256mb", "vcpus": 1, "memory_gb": 0.25, "kind": "standard", "hour": 0.0029, "month": 2.1, "available": False,
         "opens_later": "Opens later"},
        {"size": "ultra-2x-4gb", "vcpus": 2, "memory_gb": 4, "kind": "ultra", "hour": 0.05, "month": 36.5, "available": True, "opens_later": None}],
    "deploy_images": {"open": False, "opens_later": "Opens later"},
}


class NewPrices(APITest):
    def test_the_sizes_are_read_as_the_api_says_them(self) -> None:
        sizes = SizeList.from_dict(SAID)
        ultra, standard = sizes.data
        self.assertEqual((ultra.size, ultra.kind, ultra.cpus, ultra.memory_gb, ultra.price_per_hour, ultra.price_per_month, ultra.available, ultra.opens_later),
                         ("ultra-2x-4gb", "ultra", 2, 4, 0.05, 36.5, True, None))
        # Standard has its CPU multiple too: 8 for CPU 8X
        self.assertEqual((standard.size, standard.kind, standard.cpus, standard.memory_gb, standard.price_per_hour, standard.available, standard.opens_later),
                         ("standard-8x-2gb", "standard", 8, 2, 0.023, False, "Standard opens later."))
        small, service = sizes.deploy
        # (a memory under a GB is read as it is said: 256 MB is 0.25, never 0)
        self.assertEqual((small.size, small.kind, small.vcpus, small.memory_gb, small.hour, small.month, small.available, small.opens_later),
                         ("standard-1x-256mb", "standard", 1, 0.25, 0.0029, 2.1, False, "Opens later"))
        self.assertEqual((service.size, service.kind, service.vcpus, service.memory_gb, service.hour, service.month, service.available),
                         ("ultra-2x-4gb", "ultra", 2, 4, 0.05, 36.5, True))
        self.assertEqual([f.name for f in dataclasses.fields(MachineSize)],
                         ["cpus", "memory_gb", "size", "kind", "currency", "price_per_hour", "price_per_hour_usd", "price_per_month",
                          "price_per_month_usd", "available", "opens_later"])
        self.assertEqual([f.name for f in dataclasses.fields(DeployPrice)],
                         ["size", "vcpus", "memory_gb", "kind", "hour", "month", "available", "opens_later"])

    def test_a_size_said_without_whether_it_can_be_made_can_be(self) -> None:
        # an API of before the list listed only the sizes a machine can be made at, and said nothing more of them
        size = MachineSize.from_dict({"cpus": 2, "memory_gb": 4, "size": "2c4g", "kind": "full", "currency": "USD", "price_per_hour": 0.03019,
                                      "price_per_hour_usd": 0.03019, "price_per_month": 22.04, "price_per_month_usd": 22.04})
        self.assertEqual((size.cpus, size.memory_gb, size.available, size.opens_later), (2, 4, True, None))

    def test_a_deployments_plan_is_said_by_the_new_names(self) -> None:
        plan = Deployment.from_dict({"id": "dep_1", "plan": {"kind": "ultra", "size": "ultra-4x-8gb"}}).plan
        self.assertEqual((plan.kind, plan.size) if plan else None, ("ultra", "ultra-4x-8gb"))
        # and the stand-in answers as the API does now: a deployment made by its CPUs says its plan by its new names
        made = self.client.deployments.create(url="https://github.com/acme/shop", start="x", port=3000, cpus=4)
        self.assertEqual((made.plan.kind, made.plan.size) if made.plan else None, ("ultra", "ultra-4x-8gb"))
        sizes = self.client.sizes()
        self.assertEqual([s.size for s in sizes.data if s.available], ["ultra-2x-4gb", "ultra-4x-8gb", "ultra-8x-16gb"])
        self.assertEqual([(s.size, s.opens_later) for s in sizes.data if not s.available],
                         [("ultra-1x-2gb", "Ultra CPU 1X · 2 GB opens later."), ("standard-8x-2gb", "Standard opens later."),
                          ("standard-8x-4gb", "Standard opens later.")])
        self.assertEqual([p.size for p in sizes.deploy if p.available], ["standard-2x-512mb", "standard-4x-1gb", "standard-6x-1.5gb", "standard-8x-2gb",
                          "ultra-1x-2gb", "ultra-2x-4gb", "ultra-4x-8gb", "ultra-6x-12gb", "ultra-8x-16gb"])
        self.assertEqual([(p.size, p.opens_later) for p in sizes.deploy if not p.available], [("standard-1x-256mb", "Opens later")])
        # CI's own sizes, apart from a machine's: 2 CPUs and 8 GB open, the two made ready opening later
        self.assertEqual([(s.size, s.cpus, s.memory_gb, s.price_per_hour_usd, s.available) for s in sizes.ci],
                         [("ultra-2x-8gb", 2, 8, 0.1, True), ("ultra-4x-16gb", 4, 16, 0.2, False), ("ultra-8x-32gb", 8, 32, 0.4, False)])
        self.assertFalse(any(s.size in ("ultra-2x-8gb", "ultra-4x-16gb", "ultra-8x-32gb") for s in sizes.data))

    def test_a_deployment_says_what_it_comes_to(self) -> None:
        # as the API says it: its size, the instances it is priced for, its currency, an hour of them and a month left on all
        # month, and a line saying both
        said = {"size": "standard-2x-512mb", "instances": 2, "currency": "GBP", "hour": 0.00928, "month": 6.72,
                "words": "About £6.72 for its 2 instances if left on all month: £0.0093 an hour, charged by the second while they run."}
        e = Deployment.from_dict({"id": "dep_1", "estimate": said}).estimate
        self.assertIsInstance(e, wheelmachine.DeployEstimate)
        self.assertEqual((e.size, e.instances, e.currency, e.hour, e.month, e.words) if e else None, tuple(said.values()))
        # none known just now, or said by an API of before that says none: None
        self.assertIsNone(Deployment.from_dict({"id": "dep_1", "estimate": None}).estimate)
        self.assertIsNone(Deployment.from_dict({"id": "dep_1"}).estimate)
        # and the stand-in answers as the API does: a deployment made at a size, and a service added at one, each saying its own
        made = self.client.deployments.create(url="https://github.com/acme/shop", start="x", port=3000, size="ultra-2x-4gb")
        e = made.estimate
        self.assertEqual((e.size, e.instances, e.currency, e.hour, e.month, e.words) if e else None,
                         ("ultra-2x-4gb", 1, "USD", 0.05, 36.5, "About $36.50 if left on all month: $0.05 an hour, charged by the second while it runs."))
        added = self.client.deployments.add_service(made.deploy_project or "", url="https://github.com/acme/api", name="api", start="./api", port=8080,
                                                    size="standard-2x-512mb")
        e = added.estimate
        self.assertEqual((e.size, e.instances, e.currency, e.hour, e.month, e.words) if e else None,
                         ("standard-2x-512mb", 1, "USD", 0.0058, 4.2,
                          "About $4.20 if left on all month: $0.0058 an hour, charged by the second while it runs."))

    def test_a_deployment_and_a_service_are_made_at_a_size_by_its_id(self) -> None:
        # by its ID, sent as the API takes it - its plan's size, and no cpus - and made at it
        made = self.client.deployments.create(url="https://github.com/acme/shop", start="x", port=3000, size="standard-2x-512mb")
        sent = self.api.requests("POST", "/v1/deployments$")[-1].json()
        self.assertEqual((sent.get("plan"), "cpus" in sent, "type" in sent), ({"size": "standard-2x-512mb"}, False, False))
        self.assertEqual((made.plan.kind, made.plan.size) if made.plan else None, ("standard", "standard-2x-512mb"))
        # Ultra CPU 1X and 6X by cpus, as the API takes them now, with no plan sent
        for cpus, size in ((1, "ultra-1x-2gb"), (6, "ultra-6x-12gb")):
            made = self.client.deployments.create(url="https://github.com/acme/shop", start="x", port=3000, cpus=cpus)
            self.assertNotIn("plan", self.api.requests("POST", "/v1/deployments$")[-1].json())
            self.assertEqual(made.plan.size if made.plan else None, size)
        # a service, as create() takes its size
        p = made.deploy_project or ""
        added = self.client.deployments.add_service(p, url="https://github.com/acme/api", name="api", start="./api", port=8080, size="standard-4x-1gb")
        sent = self.api.requests("POST", "/v1/deploy/projects/[^/]+/services$")[-1].json()
        self.assertEqual((sent.get("plan"), "cpus" in sent), ({"size": "standard-4x-1gb"}, False))
        self.assertEqual((added.plan.kind, added.plan.size) if added.plan else None, ("standard", "standard-4x-1gb"))
        # a size said twice - with cpus or type - or not as an ID is refused before anything is sent
        before = len(self.api.seen)
        for twice in ({"cpus": 2}, {"type": "big"}):
            with self.assertRaisesRegex(ValueError, "^say its size once: size, cpus or type$"):
                self.client.deployments.create(url="https://github.com/acme/shop", start="x", port=3000, size="ultra-2x-4gb", **twice)  # type: ignore[arg-type]
            with self.assertRaisesRegex(ValueError, "^say its size once: size, cpus or type$"):
                self.client.deployments.add_service(p, url="https://github.com/acme/x", start="x", port=1, size="ultra-2x-4gb", **twice)  # type: ignore[arg-type]
        for bad in ("", 2):
            with self.assertRaises(TypeError):
                self.client.deployments.create(url="https://github.com/acme/shop", start="x", port=3000, size=bad)  # type: ignore[arg-type]
        self.assertEqual(len(self.api.seen), before)
        # one that opens later, refused in the API's words, which name the sizes open now
        with self.assertRaises(wheelmachine.BadRequestError) as told:
            self.client.deployments.create(url="https://github.com/acme/shop", start="x", port=3000, size="standard-1x-256mb")
        self.assertEqual(told.exception.detail, "Standard CPU 1X · 256 MB opens later. Choose standard-2x-512mb, standard-4x-1gb, standard-6x-1.5gb, "
                                                "standard-8x-2gb, ultra-1x-2gb, ultra-2x-4gb, ultra-4x-8gb, ultra-6x-12gb or ultra-8x-16gb.")

    def test_a_deployment_that_names_no_size_is_made_at_the_size_that_fits_it(self) -> None:
        # detect says it, as the API does - of a Next.js app, Standard CPU 4X · 1 GB, which its build needs - and so does each
        # template, each service of one of several its own
        self.api.deploy_guess = dict(self.api.deploy_guess, framework="next", build="npm ci && npm run build")
        guess = self.client.deployments.detect(url="https://github.com/acme/web")
        self.assertEqual((guess.framework, guess.size), ("next", "standard-4x-1gb"))
        templates = {t.id: t for t in self.client.deployments.templates()}
        self.assertEqual((templates["nextjs"].size, templates["next-go-api"].size, [s.size for s in templates["next-go-api"].services],
                          templates["mysql"].size), ("standard-4x-1gb", None, ["standard-4x-1gb", "standard-4x-1gb"], None))
        # given to create() as its size, it is made at it
        made = self.client.deployments.create(url="https://github.com/acme/web", build=guess.build, start=guess.start, port=guess.port, size=guess.size)
        sent = self.api.requests("POST", "/v1/deployments$")[-1].json()
        self.assertEqual((sent.get("plan"), made.plan.size if made.plan else None), ({"size": "standard-4x-1gb"}, "standard-4x-1gb"))
        # and with none of size, cpus and type, nothing of its size is sent: the API makes it at the one that fits what it is
        for asked, size in (({"template": "nextjs"}, "standard-4x-1gb"),
                            ({"url": "https://github.com/acme/api", "build": "go build -o app .", "start": "./app", "port": 8080}, "standard-4x-1gb"),
                            ({"url": "https://github.com/acme/site", "build": "npm ci", "start": "npm start", "port": 3000}, "standard-2x-512mb"),
                            ({"image": "mysql:8.4"}, "ultra-2x-4gb"),
                            ({"image": "valkey/valkey:8.1"}, "standard-2x-512mb")):
            made = self.client.deployments.create(**asked)  # type: ignore[arg-type]
            sent = self.api.requests("POST", "/v1/deployments$")[-1].json()
            self.assertEqual(("plan" in sent, "cpus" in sent, made.plan.size if made.plan else None), (False, False, size), asked)

    def test_detect_says_the_size_an_image_starts_at(self) -> None:
        # of an image by its name alone, the size create() makes it at where it names none, as the API says it - MySQL's at
        # Ultra CPU 2X · 4 GB, which its first start needs, another at Standard CPU 2X · 512 MB - with nothing read of it
        for image, size in (("mysql:8.4", "ultra-2x-4gb"), ("valkey/valkey:8.1", "standard-2x-512mb")):
            guess = self.client.deployments.detect(image=image)
            self.assertEqual(self.api.requests("POST", "/detect$")[-1].json(), {"image": image})
            self.assertEqual((guess.size, guess.runtime, guess.framework, guess.build, guess.start, guess.port, guess.dockerfile),
                             (size, "docker", None, "", "", 0, None))
            made = self.client.deployments.create(image=image)
            self.assertEqual(made.plan.size if made.plan else None, size)
        # asked alone: beside anything else it is refused before anything is asked
        before = len(self.api.seen)
        for beside in ({"url": "https://github.com/acme/shop"}, {"connection": "code_1", "repo": "acme/shop"}, {"branch": "main"},
                       {"reach": "nothing"}, {"as_code": True}, {"folder": "shop"}):
            with self.assertRaises(ValueError, msg=str(beside)):
                self.client.deployments.detect(image="mysql:8.4", **beside)  # type: ignore[arg-type]
        self.assertEqual(len(self.api.seen), before)

    def test_the_library_names_no_kind_or_size_of_before(self) -> None:
        said = []
        for path in sorted(LIBRARY.glob("*.py")):
            for n, line in enumerate(path.read_text(encoding="utf-8").splitlines(), 1):
                if re.search(r"``full`` or ``shared``|(?<![-\w])[0-9]+c[0-9]+g\b|\bFull\b.*\bShared\b", line):
                    said.append("{}:{}: {}".format(path.name, n, line.strip()))
        self.assertEqual(said, [])
