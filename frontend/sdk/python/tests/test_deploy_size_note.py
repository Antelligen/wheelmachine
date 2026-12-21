"""A note naming a cheaper size: a deployment read alone - ``deployments.get()``, and its wait - says, once it has run a day at its
size, a cheaper size its last day shows would do and what it would come to (``size_note``); its size is never changed by it."""

from __future__ import annotations

from support import APITest
from wheelmachine import DeploySizeNote

SAID = "It used at most 90 MB and 1% CPU in the last day: standard-2x-512mb would come to $4.20 if left on all month, not $36.50."


class DeploySizeNoteShown(APITest):
    def test_a_deployment_read_alone_says_the_note(self) -> None:
        d = self.client.deployments.create(url="https://github.com/acme/shop", start="x", port=3000, name="shop", size="ultra-2x-4gb")
        self.assertIsNone(self.client.deployments.wait(d.id).size_note)
        self.api.deploy_size_note = {"size": "standard-2x-512mb", "currency": "USD", "month": 4.2, "month_now": 36.5, "memory_mb": 90,
                                     "cpu_percent": 1, "words": SAID}
        got = self.client.deployments.get(d.id)
        note = got.size_note
        assert isinstance(note, DeploySizeNote)
        self.assertEqual((note.size, note.currency, note.month, note.month_now, note.memory_mb, note.cpu_percent, note.words),
                         ("standard-2x-512mb", "USD", 4.2, 36.5, 90.0, 1.0, SAID))
        # (its size never changed by it)
        self.assertEqual(got.plan.size if got.plan else None, "ultra-2x-4gb")
