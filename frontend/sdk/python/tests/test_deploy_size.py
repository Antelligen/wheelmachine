"""A deployment's size changed after it is made: at once with ``update(size=...)`` - a run of its live version moves it there - or
kept for Deploy with ``stage(size=...)``; sent as the API takes it, its plan's size; refused before anything is sent where it is not
a size's ID, and in the API's words where it cannot change now."""

from __future__ import annotations

from support import APITest
from wheelmachine import BadRequestError, ConflictError


class DeploySize(APITest):
    def test_a_deployments_size_is_changed_at_once_and_kept_for_deploy(self) -> None:
        d = self.client.deployments.create(url="https://github.com/acme/shop", start="npm start", port=3000, name="shop")
        self.assertEqual(d.plan.size if d.plan else None, "standard-2x-512mb")
        # while its first deploy goes, refused in the API's words
        with self.assertRaises(ConflictError) as told:
            self.client.deployments.update(d.id, size="standard-4x-1gb")
        self.assertIn("a deploy of it is under way", str(told.exception))
        self.client.deployments.wait(d.id)
        changed = self.client.deployments.update(d.id, size="standard-4x-1gb")
        self.assertEqual(self.api.requests("PATCH", "/v1/deployments/" + d.id)[-1].json(), {"plan": {"size": "standard-4x-1gb"}})
        assert changed.plan is not None and changed.run is not None and changed.estimate is not None
        self.assertEqual((changed.plan.kind, changed.plan.size, changed.run.why), ("standard", "standard-4x-1gb", "restart"))
        self.assertEqual((changed.estimate.size, changed.estimate.month), ("standard-4x-1gb", 8.4))
        self.client.deployments.wait(d.id)
        # kept for Deploy: said in words, and made as Deploy is pressed
        p = d.deploy_project or ""
        waiting = self.client.deployments.stage(p, d.id, size="ultra-2x-4gb")
        self.assertEqual(self.api.requests("PATCH", "/v1/deploy/projects/[^/]+/services/")[-1].json(), {"plan": {"size": "ultra-2x-4gb"}})
        self.assertEqual([(c.field, c.before, c.after, c.words) for c in waiting],
                         [("size", "standard-4x-1gb", "ultra-2x-4gb", "Size: Standard · CPU 4X · 1 GB → Ultra · CPU 2X · 4 GB")])
        kept = self.client.deployments.get(d.id)
        self.assertEqual(kept.plan.size if kept.plan else None, "standard-4x-1gb")
        self.client.deployments.apply(p)
        moved = self.client.deployments.wait(d.id)
        self.assertEqual(moved.plan.size if moved.plan else None, "ultra-2x-4gb")
        # not a size's ID: refused before anything is sent; one that opens later, in the API's words
        asked = len(self.api.seen)
        for bad in ("", 2):
            with self.assertRaises(TypeError):
                self.client.deployments.update(d.id, size=bad)  # type: ignore[arg-type]
            with self.assertRaises(TypeError):
                self.client.deployments.stage(p, d.id, size=bad)  # type: ignore[arg-type]
        self.assertEqual(len(self.api.seen), asked)
        with self.assertRaises(BadRequestError) as said:
            self.client.deployments.update(d.id, size="standard-1x-256mb")
        self.assertIn("opens later", str(said.exception))
