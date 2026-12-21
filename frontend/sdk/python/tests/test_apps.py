"""A machine's apps: listed, turned on and off, and fresh one-time links into the web ones."""

from __future__ import annotations

import unittest

from fake_api import APP_TOKEN
from support import APITest

from wheelmachine import (App, AppChange, BadRequestError, ConflictError, MachinePermission, NotFoundError, UnavailableError,
                          WheelmachineError)


class OnAMachine(APITest):
    """A machine made in the stand-in itself, so that no call is seen before a test's own."""

    def setUp(self) -> None:
        super().setUp()
        self.machine = self.api.add_machine()["id"]


class Apps(OnAMachine):
    def test_the_apps_are_listed_as_the_machine_says_them(self) -> None:
        apps = self.client.apps.list(self.machine)
        seen = self.api.seen[-1]
        self.assertEqual((seen.method, seen.path), ("GET", "/v1/machines/{}/apps".format(self.machine)))
        self.assertTrue(all(isinstance(a, App) for a in apps))
        by = {a.name: a for a in apps}
        desktop = by["desktop"]
        self.assertEqual((desktop.machine, desktop.title, desktop.kind, desktop.port, desktop.on, desktop.running),
                         (self.machine, "Desktop", "web", 6901, False, False))
        self.assertEqual(desktop.url, "https://6901-{}.run.wheelmachine.ai".format(self.machine[2:]))
        self.assertEqual(desktop.path, "/vnc.html?autoconnect=1&resize=remote&reconnect=1")
        self.assertIsNone(desktop.link)
        self.assertEqual(desktop.logo, "https://app.wheelmachine.ai/assets/apps/desktop.png")
        self.assertEqual((by["ollama"].kind, by["ollama"].port, by["ollama"].url), ("service", None, None))
        # an AI app is in the machine once it is wanted, and says its size meanwhile
        self.assertEqual((desktop.added, desktop.bytes, by["ollama"].added, by["ollama"].bytes), (True, None, False, 412000000))
        self.assertEqual((by["codex"].kind, by["codex"].command, by["codex"].on, by["codex"].running), ("agent", "codex", True, False))
        self.assertEqual((by["gemini"].kind, by["gemini"].command, by["gemini"].on), ("terminal", "gemini", None))
        self.assertEqual(desktop.raw["object"], "app")

    def test_the_apps_for_new_machines_are_listed_and_the_ai_apps_turned_on_and_off_for_them(self) -> None:
        apps = self.client.apps.list_for_new_machines()
        self.assertEqual(self.api.seen[-1].path, "/v1/apps")
        by = {a.name: a for a in apps}
        self.assertEqual((by["cloud"].on, by["cloud"].default, by["codex"].on, by["codex"].default), (True, True, False, False))
        self.assertTrue(by["codex"].logo and by["codex"].logo.endswith("/assets/apps/codex.png"))
        self.assertTrue(self.client.apps.turn_on_for_new_machines("codex").on)
        self.assertEqual(self.api.seen[-1].path, "/v1/apps/codex/on")
        self.assertTrue({a.name: a for a in self.client.apps.list_for_new_machines()}["codex"].on)
        self.assertFalse(self.client.apps.turn_off_for_new_machines("codex").on)
        with self.assertRaises(ConflictError):
            self.client.apps.turn_on_for_new_machines("editor")
        with self.assertRaises(NotFoundError):
            self.client.apps.turn_on_for_new_machines("nosuch")

    def test_an_agent_started_before_the_machines_keys_changed_says_so(self) -> None:
        by = {a.name: a for a in self.client.apps.list(self.machine)}
        self.assertIsNone(by["codex"].keys_changed)  # (a machine that does not say it)
        self.api.apps[self.machine]["codex"].update(running=True, keys_changed=True)
        by = {a.name: a for a in self.client.apps.list(self.machine)}
        self.assertIs(by["codex"].keys_changed, True)
        self.assertIsNone(by["desktop"].keys_changed)

    def test_a_web_app_turned_on_answers_a_link_into_its_private_address(self) -> None:
        on = self.client.apps.turn_on(self.machine, "desktop", access_s=600)
        seen = self.api.seen[-1]
        self.assertEqual((seen.method, seen.path, seen.json()), ("POST", "/v1/machines/{}/apps/desktop/on".format(self.machine), {"access_s": 600}))
        self.assertNotIn("idempotency-key", seen.headers)
        self.assertEqual((on.on, on.running, on.access_s, on.expires_at), (True, True, 600, "2026-10-23T07:05:00Z"))
        self.assertTrue(on.link and on.link.startswith(on.url + "/.wheelmachine/link/"))
        self.assertIsNone(on.token)
        self.assertEqual(on.last_response.status if on.last_response else None, 200)
        # the link is never in what the object prints
        self.assertNotIn(on.link, repr(on))
        self.assertEqual([p.port for p in self.client.ports.list(self.machine)], [6901])
        self.client.apps.turn_on(self.machine, "ollama")
        self.assertIsNone(self.api.seen[-1].json())
        self.assertEqual([p.port for p in self.client.ports.list(self.machine)], [6901])

    def test_an_app_is_shown_on_the_machines_screen(self) -> None:
        with self.assertRaises(ConflictError) as off:
            self.client.apps.show(self.machine, "openclaw")
        self.assertIn("is off", str(off.exception))
        self.client.apps.turn_on(self.machine, "openclaw")
        shown = self.client.apps.show(self.machine, "openclaw")
        seen = self.api.seen[-1]
        self.assertEqual((seen.method, seen.path, seen.json()), ("POST", "/v1/machines/{}/apps/openclaw/show".format(self.machine), None))
        self.assertEqual((shown.name, shown.on, shown.link, shown.token), ("openclaw", True, None, None))
        with self.assertRaises(ValueError):
            self.client.apps.show(self.machine, "Not An App")

    def test_an_apps_own_token_comes_once_and_is_never_printed(self) -> None:
        on = self.client.apps.turn_on(self.machine, "openclaw")
        self.assertEqual(on.token, APP_TOKEN)
        self.assertNotIn(APP_TOKEN, repr(on))
        self.assertIsNone(self.client.apps.link(self.machine, "openclaw").token)

    def test_a_web_app_turned_off_takes_the_port_turning_it_on_opened(self) -> None:
        self.client.apps.turn_on(self.machine, "desktop")
        off = self.client.apps.turn_off(self.machine, "desktop")
        seen = self.api.seen[-1]
        self.assertEqual((seen.method, seen.path, seen.body), ("POST", "/v1/machines/{}/apps/desktop/off".format(self.machine), b""))
        self.assertEqual((off.on, off.link), (False, None))
        self.assertEqual(self.client.ports.list(self.machine), [])

    def test_a_turning_off_whose_answer_was_lost_is_sent_again(self) -> None:
        self.api.fault("POST", "/off$", drop="after")
        self.assertFalse(self.client.apps.turn_off(self.machine, "desktop").on)
        self.assertEqual(len(self.api.requests("POST", "/off$")), 2)

    def test_a_turning_on_or_a_link_that_may_have_reached_the_api_is_never_sent_again(self) -> None:
        for call, path in ((lambda: self.client.apps.turn_on(self.machine, "desktop"), "/on$"),
                           (lambda: self.client.apps.link(self.machine, "desktop"), "/link$")):
            self.api.fault("POST", path, status=503, code="unavailable", retry_after=1)
            with self.assertRaises(UnavailableError):
                call()
            self.assertEqual(len(self.api.requests("POST", path)), 1)
        self.assertEqual(self.sleeps, [])

    def test_a_link_is_made_for_a_web_app_that_is_on(self) -> None:
        with self.assertRaises(ConflictError) as caught:
            self.client.apps.link(self.machine, "editor")
        self.assertEqual(caught.exception.code, "conflict")
        self.client.apps.turn_on(self.machine, "editor")
        made = self.client.apps.link(self.machine, "editor")
        self.assertEqual(made.last_response.status if made.last_response else None, 201)
        self.assertTrue(made.link and made.link.startswith("https://13337-"))
        self.assertIsNone(self.api.seen[-1].json())
        self.assertEqual(len(self.api.links), 2)
        with self.assertRaises(BadRequestError):
            self.client.apps.link(self.machine, "ollama")

    def test_a_machine_made_before_apps_came_is_told_so(self) -> None:
        self.api.old_machines.add(self.machine)
        for call in (lambda: self.client.apps.list(self.machine), lambda: self.client.apps.turn_on(self.machine, "desktop"),
                     lambda: self.client.apps.turn_off(self.machine, "desktop"), lambda: self.client.apps.link(self.machine, "desktop")):
            with self.assertRaises(ConflictError) as caught:
                call()
            e = caught.exception
            self.assertEqual((e.status, e.code), (409, "no_apps"))
            self.assertIn("has no apps", e.detail or "")
        self.assertEqual(self.sleeps, [])

    def test_an_ai_app_turned_on_is_added_first_and_turned_off_it_is_taken_out(self) -> None:
        on = self.client.apps.turn_on(self.machine, "ollama")
        self.assertEqual((on.added, on.on, on.bytes), (True, True, 412000000))
        off = self.client.apps.turn_off(self.machine, "ollama")
        self.assertEqual((off.added, off.on), (False, False))
        self.assertEqual(self.sleeps, [])

    def test_a_key_or_a_connected_agent_is_let_add_and_remove_a_machines_ai_apps(self) -> None:
        self.assertEqual(self.client.apps.list_permissions(self.machine), [])
        key = self.client.keys.create(name="builder", scopes=["cloud:machines:exec"])
        given = self.client.apps.give_permission(self.machine, key.id)
        seen = self.api.seen[-1]
        self.assertEqual((seen.method, seen.path, seen.json()),
                         ("PUT", "/v1/machines/{}/permissions/{}".format(self.machine, key.id), {"permission": "apps"}))
        self.assertIsInstance(given, MachinePermission)
        self.assertEqual((given.holder_id, given.holder_kind, given.holder_name, given.permission), (key.id, "key", "builder", "apps"))
        # given again: as it is
        self.assertEqual(self.client.apps.give_permission(self.machine, key.id).given_at, given.given_at)
        agent = self.client.apps.give_permission(self.machine, "ags_01jb2xk3n4p5q6r7s8t9v0w1x2")
        self.assertEqual((agent.holder_kind, agent.holder_name), ("connected_agent", "Codex"))
        self.assertEqual([p.holder_id for p in self.client.apps.list_permissions(self.machine)], [key.id, agent.holder_id])
        self.client.apps.take_permission(self.machine, key.id)
        self.assertEqual(self.api.seen[-1].method, "DELETE")
        self.assertEqual([p.holder_id for p in self.client.apps.list_permissions(self.machine)], [agent.holder_id])
        with self.assertRaises(NotFoundError):
            self.client.apps.take_permission(self.machine, key.id)
        with self.assertRaises(NotFoundError):
            self.client.apps.give_permission(self.machine, "key_nosuch")
        with self.assertRaises(ValueError):
            self.client.apps.give_permission(self.machine, "")

    def test_an_agents_change_of_a_machines_apps_is_listed_and_undone_once(self) -> None:
        self.assertEqual(self.client.apps.list_changes(self.machine), [])
        self.client.apps.turn_on(self.machine, "ollama")
        change = {"object": "app_change", "id": "apc_01jb2xk3n4p5q6r7s8t9v0w1x2", "machine": self.machine, "app": "ollama",
                  "title": "Ollama", "change": "added", "agent": {"name": "Codex", "logo": None}, "summary": "Codex added Ollama",
                  "can_undo": True, "undo_until": "2026-10-24T09:30:00Z", "undone_at": None, "created_at": "2026-10-23T09:30:00Z"}
        self.api.app_changes[self.machine] = [change]
        listed = self.client.apps.list_changes(self.machine)
        self.assertEqual(self.api.seen[-1].path, "/v1/machines/{}/app-changes".format(self.machine))
        self.assertTrue(all(isinstance(c, AppChange) for c in listed))
        self.assertEqual([(c.summary, c.agent_name, c.can_undo) for c in listed], [("Codex added Ollama", "Codex", True)])
        undone = self.client.apps.undo_change(self.machine, change["id"])
        seen = self.api.seen[-1]
        self.assertEqual((seen.method, seen.path, seen.json()),
                         ("POST", "/v1/machines/{}/app-changes/{}/undo".format(self.machine, change["id"]), {}))
        self.assertEqual(undone.can_undo, False)
        self.assertIsNotNone(undone.undone_at)
        self.assertFalse(next(a for a in self.client.apps.list(self.machine) if a.name == "ollama").added)
        with self.assertRaises(ConflictError):
            self.client.apps.undo_change(self.machine, change["id"])
        with self.assertRaises(NotFoundError):
            self.client.apps.undo_change(self.machine, "apc_nosuch")
        self.assertEqual(self.sleeps, [])

    def test_an_app_the_machine_does_not_have_is_not_found(self) -> None:
        with self.assertRaises(NotFoundError) as caught:
            self.client.apps.turn_on(self.machine, "nope")
        self.assertEqual(caught.exception.detail, "no such app in this machine")

    def test_what_is_not_an_apps_name_is_refused_before_any_call(self) -> None:
        before = len(self.api.seen)
        for bad in ("Desktop", "desk top", "../keys", "", "a" * 33, 7):
            with self.assertRaises(ValueError):
                self.client.apps.turn_on(self.machine, bad)  # type: ignore[arg-type]
        with self.assertRaises(ValueError):
            self.client.apps.list("")
        self.assertEqual(len(self.api.seen), before)


class Screen(OnAMachine):
    """A machine's desktop: a picture of it, and its pointer and keys."""

    def test_a_picture_is_asked_for_as_it_is_said_and_read_back(self) -> None:
        picture = self.client.machines.screenshot(self.machine, scale=0.25, format="jpeg", region={"x": 1, "y": 2, "w": 30, "h": 40})
        seen = self.api.seen[-1]
        self.assertEqual((seen.method, seen.path), ("GET", "/v1/machines/{}/screen/picture".format(self.machine)))
        self.assertEqual(seen.query, {"scale": ["0.25"], "format": ["jpeg"], "x": ["1"], "y": ["2"], "w": ["30"], "h": ["40"]})
        self.assertEqual((picture.width, picture.height, picture.scale, picture.format), (720, 450, 0.25, "jpeg"))
        self.assertEqual(picture.to_bytes(), b"the picture's file")
        self.assertEqual(self.client.machines.screenshot(self.machine).width, 1440)
        self.assertEqual(self.api.seen[-1].query, {})

    def test_each_way_to_work_a_desktop_says_what_it_should(self) -> None:
        done = self.client.machines.use_screen(
            self.machine, [{"type": "click", "x": 10, "y": 20}, {"type": "wait", "ms": 5}], scale=1, picture=True, settle_ms=100
        )
        self.assertEqual(done.done, 2)
        assert done.picture is not None
        self.assertEqual((done.picture.width, done.picture.height), (2880, 1800))
        self.assertEqual(
            self.api.screen_actions[-1],
            {"actions": [{"type": "click", "x": 10, "y": 20}, {"type": "wait", "ms": 5}], "scale": 1, "picture": True, "settle_ms": 100},
        )
        self.assertEqual(self.client.machines.click(self.machine, 1, 2, button="right", count=2, scale=0.5).done, 1)
        self.assertEqual(
            self.api.screen_actions[-1],
            {"actions": [{"type": "click", "x": 1, "y": 2, "button": "right", "count": 2}], "scale": 0.5},
        )
        self.assertIsNone(self.client.machines.type(self.machine, "héllo").picture)
        self.assertEqual(self.api.screen_actions[-1], {"actions": [{"type": "type", "text": "héllo"}]})
        self.client.machines.keys(self.machine, "ctrl", "s")
        self.assertEqual(self.api.screen_actions[-1], {"actions": [{"type": "keys", "keys": ["ctrl", "s"]}]})
        self.client.machines.scroll(self.machine, 5, 6, dy=-3)
        self.assertEqual(self.api.screen_actions[-1], {"actions": [{"type": "scroll", "x": 5, "y": 6, "dy": -3}]})

    def test_actions_are_never_sent_again_once_they_may_have_reached_the_api(self) -> None:
        # a click or a word must not happen twice: not even for a refusal that says to try again
        sent = 0
        for status, code in ((429, "rate_limited"), (503, "unavailable"), (504, "timeout")):
            self.api.fault("POST", "/screen/actions$", status=status, code=code, retry_after=1)
            with self.assertRaises(WheelmachineError):
                self.client.machines.type(self.machine, "pay")
            sent += 1
            self.assertEqual(len(self.api.requests("POST", "/screen/actions$")), sent)
            self.assertEqual(self.sleeps, [])
        # a picture is only asked for, and is
        self.api.fault("GET", "/screen/picture$", status=429, code="rate_limited", retry_after=1)
        self.assertEqual(self.client.machines.screenshot(self.machine).width, 1440)
        self.assertEqual(self.sleeps, [1.0])

    def test_a_picture_is_never_in_a_repr(self) -> None:
        picture = self.client.machines.screenshot(self.machine)
        self.assertNotIn(picture.data_base64, repr(picture))
        self.assertNotIn("data_base64", repr(picture))
        self.assertIn("1440", repr(picture))

    def test_a_list_of_actions_is_a_list(self) -> None:
        with self.assertRaises(TypeError):
            self.client.machines.use_screen(self.machine, {"type": "wait", "ms": 1})
        with self.assertRaises(BadRequestError):
            self.client.machines.use_screen(self.machine, [])

    def test_a_machine_can_be_made_with_its_desktop(self) -> None:
        self.client.machines.create(desktop=True)
        self.assertEqual(self.api.seen[-1].json(), {"desktop": True})
        self.client.machines.create()
        self.assertIsNone(self.api.seen[-1].json())


if __name__ == "__main__":
    unittest.main()
