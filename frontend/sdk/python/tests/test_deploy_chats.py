"""A deploy project's chats: the Slack and Discord channels and Telegram chats its alerts go to - connected with a webhook's
address or a bot's token in the body of that one call alone, never shown again - listed, changed, taken away and tested."""

from __future__ import annotations

import re
import unittest

from support import APITest

from wheelmachine import (BadRequestError, ConflictError, DeployChat, DeployChatTest, MachineRequest, NotFoundError, PermissionDeniedError,
                          RateLimitError, WaitingForApproval)

#: Made-up addresses and a made-up token, nobody's, put together as the tests run so that no line holds one whole.
SLACK = "https://hooks." + "slack.com/services/" + "T0MADE" + "UP1/" + "B0MADE" + "UP2/" + "madeupSlack" + "Hook9x4Q"
DISCORD = "https://discord." + "com/api/webhooks/" + "1234" + "56789/" + "made-up_" + "Discord" + "Hook" * 3
TELEGRAM = "1234" + "5678:" + "AA" + "made_up-" + "Telegram" + "Token" * 4
SECRETS = (SLACK, DISCORD, TELEGRAM)
#: a Telegram group's id, which is no secret
GROUP = "-1001234567890"


class DeployChats(APITest):
    def setUp(self) -> None:
        super().setUp()
        d = self.client.deployments.create(url="https://github.com/acme/shop", start="npm start", port=3000, name="shop")
        assert d.deploy_project
        self.project = d.deploy_project
        self.path = "/v1/deploy/projects/" + d.deploy_project + "/chats"

    def carried_elsewhere(self) -> bool:
        """Whether a webhook's address or a bot's token went anywhere but the body of a call that connected a chat."""
        for seen in self.api.seen:
            for secret in SECRETS:
                if secret in seen.path or secret in repr(seen.query) or any(secret in v for v in seen.headers.values()):
                    return True
                connects = seen.method == "POST" and re.match(r"^/v1/deploy/projects/[^/]+/chats$", seen.path)
                if not connects and secret.encode() in seen.body:
                    return True
        return False

    def test_a_chat_is_connected_listed_changed_tested_and_taken_away(self) -> None:
        self.assertEqual(self.client.deployments.chats(self.project), [])
        ops = self.client.deployments.add_chat(self.project, "slack", webhook_url=SLACK, name="#ops", news=["deploy_live"])
        self.assertIsInstance(ops, DeployChat)
        self.assertTrue(ops.id.startswith("dch_"))
        self.assertEqual((ops.kind, ops.name, ops.ends, ops.chat_id, ops.alerts, ops.news, ops.on, ops.state, ops.paused_at, ops.why,
                          ops.last_sent_at, ops.added_by), ("slack", "#ops", SLACK[-4:], None, True, ["deploy_live"], True, "on", None, None, None, "acc_you"))
        self.assertEqual(ops.last_response.status if ops.last_response else None, 201)
        self.assertEqual(self.api.requests("POST", self.path + "$")[-1].json(), {"kind": "slack", "name": "#ops", "webhook_url": SLACK, "news": ["deploy_live"]})
        group = self.client.deployments.add_chat(self.project, "telegram", bot_token=TELEGRAM, chat_id=GROUP, alerts=False)
        self.assertEqual((group.kind, group.chat_id, group.alerts, group.news, group.ends), ("telegram", GROUP, False, [], TELEGRAM[-4:]))
        self.assertEqual(self.api.requests("POST", self.path + "$")[-1].json(), {"kind": "telegram", "bot_token": TELEGRAM, "chat_id": GROUP, "alerts": False})
        channel = self.client.deployments.add_chat(self.project, "discord", webhook_url=DISCORD)
        self.assertEqual(self.api.requests("POST", self.path + "$")[-1].json(), {"kind": "discord", "webhook_url": DISCORD})
        # (each reached the API whole)
        self.assertEqual([self.api.chat_secrets[c.id] for c in (ops, group, channel)], [SLACK, TELEGRAM, DISCORD])

        listed = self.client.deployments.chats(self.project)
        self.assertEqual([c.id for c in listed], [ops.id, group.id, channel.id])
        self.assertTrue(all(isinstance(c, DeployChat) for c in listed))
        self.assertEqual((listed[1].chat_id, listed[2].chat_id), (GROUP, None))
        self.assertEqual(self.api.requests("GET", self.path + "$")[-1].query, {})

        # changed at once, with only what is asked for sent
        off = self.client.deployments.change_chat(self.project, ops.id, on=False, news=["deploy_live", "deploy_fails"])
        self.assertEqual((off.on, off.state, off.news, off.name), (False, "off", ["deploy_live", "deploy_fails"], "#ops"))
        self.assertEqual(off.last_response.status if off.last_response else None, 200)
        self.assertEqual(self.api.requests("PATCH", self.path + "/" + ops.id + "$")[-1].json(), {"news": ["deploy_live", "deploy_fails"], "on": False})
        self.client.deployments.change_chat(self.project, ops.id, name="", news=[])
        self.assertEqual(self.api.requests("PATCH", self.path + "/")[-1].json(), {"name": "", "news": []})
        # a chat paused after its failed tries says why, and goes on once it is turned on again
        why = "Telegram answered 403 (Forbidden: bot was kicked from the group chat)"
        self.api.pause_chat(group.id, why)
        paused = self.client.deployments.chats(self.project)[1]
        self.assertEqual((paused.state, paused.on, paused.paused_at, paused.why), ("paused", True, "2026-11-21T10:10:00Z", why))
        again = self.client.deployments.change_chat(self.project, group.id, on=True)
        self.assertEqual((again.state, again.paused_at), ("on", None))

        # a test goes at once, on or off, and says whether it went and, if not, why
        sent = self.client.deployments.test_chat(self.project, ops.id)
        self.assertIsInstance(sent, DeployChatTest)
        self.assertEqual((sent.sent, sent.why, sent.last_response.status if sent.last_response else None), (True, None, 200))
        asked = self.api.requests("POST", self.path + "/" + ops.id + "/test$")[-1]
        self.assertEqual((asked.body, asked.query), (b"", {}))
        self.api.chats_refuse = "Discord answered 404 (Unknown Webhook)"
        failed = self.client.deployments.test_chat(self.project, channel.id)
        self.assertEqual((failed.sent, failed.why), (False, "Discord answered 404 (Unknown Webhook)"))

        # taken away, with its address
        self.assertIsNone(self.client.deployments.remove_chat(self.project, channel.id))
        self.assertEqual(len(self.api.requests("DELETE", self.path + "/" + channel.id + "$")), 1)
        self.assertEqual([c.id for c in self.client.deployments.chats(self.project)], [ops.id, group.id])
        self.assertNotIn(channel.id, self.api.chat_secrets)

        # what a chat is connected with is never shown again, nor sent anywhere else
        for shown in (repr(ops), str(listed), repr(ops.raw), repr(group), repr(group.raw), repr(sent)):
            for secret in SECRETS:
                self.assertNotIn(secret, shown)
        self.assertFalse(self.carried_elsewhere())

    def test_what_the_api_refuses_it_says_and_never_with_what_was_given(self) -> None:
        nobody = "dpj_01jb2xk3n4p5q6r7s8t9v0w1x2"
        for call in (lambda: self.client.deployments.chats(nobody), lambda: self.client.deployments.add_chat(nobody, "slack", webhook_url=SLACK)):
            with self.assertRaises(NotFoundError) as told:
                call()
            self.assertEqual(told.exception.detail, "no such deploy project")
        ops = self.client.deployments.add_chat(self.project, "slack", webhook_url=SLACK)
        missing = "dch_01jb2xk3n4p5q6r7s8t9v0w1x2"
        for call in (lambda: self.client.deployments.change_chat(self.project, missing, on=False),
                     lambda: self.client.deployments.remove_chat(self.project, missing), lambda: self.client.deployments.test_chat(self.project, missing)):
            with self.assertRaises(NotFoundError) as told:
                call()
            self.assertEqual((told.exception.status, told.exception.detail), (404, "no such chat"))

        # an address of another place, or one cut short, is refused in the API's words, which never repeat what was given
        for kind, given in (("slack", SLACK[:-12]), ("slack", DISCORD), ("discord", SLACK)):
            with self.assertRaises(BadRequestError) as told:
                self.client.deployments.add_chat(self.project, kind, webhook_url=given)  # type: ignore[arg-type]
            self.assertIn("webhook_url is a", str(told.exception))
            self.assertNotIn(given, str(told.exception) + repr(told.exception) + repr(vars(told.exception)))
        with self.assertRaises(BadRequestError) as told:
            self.client.deployments.add_chat(self.project, "telegram", bot_token=TELEGRAM, chat_id="the group")
        self.assertIn("chat_id is the Telegram chat's id", str(told.exception))
        self.assertNotIn(TELEGRAM, str(told.exception) + repr(told.exception) + repr(vars(told.exception)))
        with self.assertRaises(BadRequestError) as told:
            self.client.deployments.change_chat(self.project, ops.id, news=["deploy_live", "deploy_live"])
        self.assertIn("deploy_live is in news twice", str(told.exception))

        # an empty project has no chats until something is deployed in it, and a project has at most 10
        empty = self.client.deployments.create_project("lab")
        self.assertEqual(self.client.deployments.chats(empty.id), [])
        with self.assertRaises(ConflictError):
            self.client.deployments.add_chat(empty.id, "slack", webhook_url=SLACK)
        for _ in range(9):
            self.client.deployments.add_chat(self.project, "discord", webhook_url=DISCORD)
        with self.assertRaises(ConflictError) as told:
            self.client.deployments.add_chat(self.project, "discord", webhook_url=DISCORD)
        self.assertIn("at most 10 chats", str(told.exception))
        self.assertEqual(len(self.client.deployments.chats(self.project)), 10)

        # one test a chat in 10 seconds: one asked sooner is sent again after the wait the API asks for, and refused at the last
        self.client.deployments.test_chat(self.project, ops.id)
        slept = len(self.sleeps)
        with self.assertRaises(RateLimitError) as told:
            self.client.deployments.test_chat(self.project, ops.id)
        self.assertEqual((told.exception.status, told.exception.code, told.exception.retry_after), (429, "rate_limited", 10.0))
        self.assertEqual(self.sleeps[slept:], [10.0] * self.max_retries)
        self.assertEqual(len(self.api.requests("POST", "/" + ops.id + "/test$")), 2 + self.max_retries)
        # (with no retries, refused at once)
        with self.assertRaises(RateLimitError):
            self.make_client(max_retries=0).deployments.test_chat(self.project, ops.id)
        self.assertEqual((len(self.api.requests("POST", "/" + ops.id + "/test$")), self.sleeps), (3 + self.max_retries, []))
        self.assertFalse(self.carried_elsewhere())

    def test_an_agents_call_meets_the_prod_rule(self) -> None:
        ops = self.client.deployments.add_chat(self.project, "slack", webhook_url=SLACK, name="#ops")
        self.api.as_agent = True
        # Ask me, as its person set it: a chat is not connected, as a call that waits never keeps a secret...
        self.api.deploy_rules["prod"] = "ask"
        with self.assertRaises(PermissionDeniedError) as told:
            self.client.deployments.add_chat(self.project, "telegram", bot_token=TELEGRAM, chat_id=GROUP)
        self.assertIn("a call that waits never keeps a secret", str(told.exception))
        self.assertEqual([c.id for c in self.client.deployments.chats(self.project)], [ops.id])
        # ...and a chat's changes, its removal and its test wait for a person's OK, with nothing done
        with self.assertRaises(WaitingForApproval) as held:
            self.client.deployments.change_chat(self.project, ops.id, on=False)
        q = held.exception.request
        self.assertIsInstance(q, MachineRequest)
        assert q.call is not None
        self.assertEqual((q.kind, q.state, q.rule, q.what, q.deploy_project, q.call.method, q.call.path, q.call.body),
                         ("deploy", "waiting", "prod", "Change a chat the alerts of shop go to", self.project, "PATCH", self.path + "/" + ops.id,
                          {"on": False}))
        self.assertEqual((held.exception.status, q.last_response.status if q.last_response else None), (202, 202))
        for call, what in ((lambda: self.client.deployments.remove_chat(self.project, ops.id), "Take away a chat the alerts of shop go to"),
                           (lambda: self.client.deployments.test_chat(self.project, ops.id), "Send a test to a chat the alerts of shop go to")):
            with self.assertRaises(WaitingForApproval) as held:
                call()
            self.assertEqual(held.exception.request.what, what)
        self.assertEqual([(c.id, c.on, c.state) for c in self.client.deployments.chats(self.project)], [(ops.id, True, "on")])
        self.assertEqual(self.api.chat_tested, {})
        # Never refuses them; Alone goes on as any call does
        self.api.deploy_rules["prod"] = "never"
        with self.assertRaises(PermissionDeniedError) as told:
            self.client.deployments.change_chat(self.project, ops.id, on=False)
        self.assertEqual(told.exception.detail, "Your rules don't let agents deploy to Production.")
        self.api.deploy_rules["prod"] = "alone"
        self.assertEqual(self.client.deployments.add_chat(self.project, "discord", webhook_url=DISCORD).kind, "discord")
        self.assertFalse(self.client.deployments.change_chat(self.project, ops.id, on=False).on)
        self.assertFalse(self.carried_elsewhere())

    def test_what_cannot_be_a_chat_is_refused_before_anything_is_asked(self) -> None:
        ops = self.client.deployments.add_chat(self.project, "slack", webhook_url=SLACK)
        asked = len(self.api.seen)
        for kind, kw in (("email", {"webhook_url": SLACK}), ("slack", {}), ("slack", {"webhook_url": ""}), ("slack", {"webhook_url": SLACK, "chat_id": GROUP}),
                         ("discord", {"webhook_url": DISCORD, "bot_token": TELEGRAM}), ("telegram", {"bot_token": TELEGRAM}), ("telegram", {"chat_id": GROUP}),
                         ("telegram", {"bot_token": TELEGRAM, "chat_id": GROUP, "webhook_url": SLACK}), ("slack", {"webhook_url": SLACK, "alerts": "yes"}),
                         ("slack", {"webhook_url": SLACK, "news": "deploy_live"}), ("slack", {"webhook_url": SLACK, "news": [1]}),
                         ("slack", {"webhook_url": SLACK, "name": 3})):
            with self.assertRaises(ValueError) as told:
                self.client.deployments.add_chat(self.project, kind, **kw)  # type: ignore[arg-type]
            for secret in SECRETS:
                self.assertNotIn(secret, str(told.exception) + repr(told.exception))
        for kw in ({}, {"on": "no"}, {"alerts": 1}, {"news": "deploy_live"}, {"name": None, "on": None}):
            with self.assertRaises(ValueError):
                self.client.deployments.change_chat(self.project, ops.id, **kw)  # type: ignore[arg-type]
        for call in (lambda: self.client.deployments.chats(""), lambda: self.client.deployments.add_chat("", "slack", webhook_url=SLACK),
                     lambda: self.client.deployments.change_chat(self.project, "", on=True), lambda: self.client.deployments.remove_chat(self.project, ""),
                     lambda: self.client.deployments.test_chat("", ops.id)):
            with self.assertRaises(ValueError):
                call()
        self.assertEqual(len(self.api.seen), asked)
        self.assertFalse(self.carried_elsewhere())


if __name__ == "__main__":
    unittest.main()
