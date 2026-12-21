"""Your notices: what is coming to your deployments, read page after page - the unread alone when asked - and one marked
read, by its id."""

from __future__ import annotations

from typing import Any, Dict

from support import APITest

from wheelmachine import Notice, NotFoundError


def notice(n: int, read_at: Any = None) -> Dict[str, Any]:
    """The n-th notice of a deployment's, told a day after the one before."""
    return {"object": "notice", "id": "ntc_%d" % n, "kind": "deploy_renews", "about": {"object": "deployment", "id": "dep_1"},
            "title": "shop renews in %d days" % (8 - n), "text": "Nothing to do.",
            "link": {"label": "See it", "url": "https://app.wheelmachine.ai/deploy"}, "at": "2026-10-30T09:00:00Z",
            "told_at": "2026-10-2%dT09:00:00Z" % n, "read_at": read_at}


class Notices(APITest):
    def test_they_come_newest_first_page_after_page_and_the_unread_alone(self) -> None:
        self.api.notices = [notice(3), notice(2, "2026-10-22T10:00:00Z"), notice(1)]
        got = list(self.client.notices.list(limit=2))
        self.assertEqual([n.id for n in got], ["ntc_3", "ntc_2", "ntc_1"])
        self.assertIsInstance(got[0], Notice)
        n = got[0]
        self.assertEqual((n.kind, n.about.object, n.about.id, n.title, n.link.label, n.link.url, n.at, n.told_at, n.read_at),
                         ("deploy_renews", "deployment", "dep_1", "shop renews in 5 days", "See it", "https://app.wheelmachine.ai/deploy",
                          "2026-10-30T09:00:00Z", "2026-10-23T09:00:00Z", None))
        self.assertEqual(got[1].read_at, "2026-10-22T10:00:00Z")
        # (a page of two, then the rest asked for after the first's `next`)
        self.assertEqual([r.query for r in self.api.requests("GET", "/v1/notices$")],
                         [{"limit": ["2"]}, {"limit": ["2"], "after": ["ntc_2"]}])
        self.assertEqual([n.id for n in self.client.notices.list(unread=True)], ["ntc_3", "ntc_1"])
        self.assertEqual(self.api.requests("GET", "/v1/notices$")[-1].query, {"unread": ["true"]})

    def test_one_is_marked_read_by_its_id_and_one_not_yours_is_not_found(self) -> None:
        self.api.notices = [notice(2), notice(1)]
        n = self.client.notices.read("ntc_2")
        self.assertIsInstance(n, Notice)
        self.assertEqual((n.id, n.read_at), ("ntc_2", "2026-10-23T12:00:00Z"))
        self.assertIsNotNone(n.last_response)
        self.assertEqual([x.id for x in self.client.notices.list(unread=True)], ["ntc_1"])
        with self.assertRaises(NotFoundError):
            self.client.notices.read("ntc_9")
        with self.assertRaises(ValueError):
            self.client.notices.read("")
