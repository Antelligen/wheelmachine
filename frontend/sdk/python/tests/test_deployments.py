"""Deploy: a deployment made from each kind of source, a folder packed and sent without what stays here, a run followed,
and what else a deployment can be asked."""

from __future__ import annotations

import io
import json
import os
import tarfile
import tempfile
import unittest
from pathlib import Path
from typing import Any, Dict, Sequence
from unittest import mock

from support import APITest

from wheelmachine import (
    BadRequestError,
    ConflictError,
    DeployActivityPages,
    DeployApproval,
    Deployment,
    DeploymentUsageLine,
    DeployChange,
    DeployChangeBy,
    DeployChangeReplaced,
    DeployChangesDeploy,
    DeployChangesService,
    DeployDisk,
    DeployEnvironment,
    DeployEvent,
    DeployGuess,
    DeployImage,
    DeployMetrics,
    DeployMetricsPoint,
    DeployInstance,
    DeployJobRun,
    DeployLog,
    DeployLogLines,
    DeployRequestLines,
    DeployName,
    DeployProject,
    DeployProjectDeploy,
    DeployReach,
    DeployPushHook,
    DeployRepo,
    DeployRules,
    DeployRun,
    DeployStep,
    DeployTemplate,
    DeployTemplateService,
    DeployVar,
    DeployVarBy,
    DeployVarChange,
    Domain,
    DomainRecord,
    MachineRequest,
    TCPPort,
    TCPPortList,
    NotFoundError,
    PermissionDeniedError,
    RequestAgent,
    RequestCall,
    Usage,
    WaitingForApproval,
    WaitTimeoutError,
    WheelmachineError,
)
from wheelmachine._resources import _DEPLOY_DETECT_READ, _ignored_by, _parse_ignore


class Deployments(APITest):
    def folder(self) -> Path:
        made = tempfile.TemporaryDirectory()
        self.addCleanup(made.cleanup)
        root = Path(made.name) / "shop"
        for name, text in {"package.json": '{"name":"x"}', "run.sh": "#!/bin/sh\n", "lib/a.js": "a", ".env": "S=1", "lib/.env.local": "S=2",
                           ".git/config": "x", "node_modules/m/i.js": "x", "lib/__pycache__/a.pyc": "x", "environment.js": "kept"}.items():
            path = root / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text(text)
        os.chmod(root / "run.sh", 0o755)
        os.symlink("run.sh", root / "link")
        return root

    def test_a_repository_of_a_connection_is_deployed_and_followed(self) -> None:
        d = self.client.deployments.create(connection="code_1", repo="acme/shop", start="npm start", port=3000, build="npm ci", name="shop", branch="main",
                                           cpus=4, region="helsinki", secrets=["API_KEY"], keep_awake=True)
        seen = self.api.requests("POST", "/v1/deployments$")[-1]
        self.assertEqual(seen.json(), {"name": "shop", "source": {"connection": "code_1", "repo": "acme/shop"}, "branch": "main", "build": "npm ci",
                                       "start": "npm start", "port": 3000, "cpus": 4, "region": "helsinki", "secrets": ["API_KEY"], "keep_awake": True})
        self.assertIn("idempotency-key", seen.headers)
        self.assertIsInstance(d, Deployment)
        self.assertEqual((d.state, d.source.kind, d.source.repo, d.keep_awake), ("building", "repo", "acme/shop", True))
        self.assertIsInstance(d.run, DeployRun)
        self.assertEqual(d.last_response.status if d.last_response else None, 201)
        live = self.client.deployments.wait(d.id)
        self.assertEqual((live.state, live.run.state if live.run else None), ("live", "live"))
        # (its address its deploy project's name)
        self.assertEqual(live.url, "https://shop.run.wheelmachine.ai")

    def test_a_deployment_runs_all_the_time_unless_asked_to_sleep_when_idle_and_is_paused_and_resumed(self) -> None:
        d = self.client.deployments.create(url="https://github.com/acme/shop", start="npm start", port=3000, name="shop")
        self.assertNotIn("keep_awake", self.api.requests("POST", "/v1/deployments$")[-1].json())
        self.assertTrue(d.keep_awake)
        self.assertFalse(self.client.deployments.create(url="https://github.com/acme/blog", start="npm start", port=3000, name="blog",
                                                        keep_awake=False).keep_awake)
        self.client.deployments.wait(d.id)
        paused = self.client.deployments.pause(d.id)
        self.assertEqual((paused.state, paused.last_response.status if paused.last_response else None), ("paused", 200))
        self.assertEqual(len(self.api.requests("POST", "/v1/deployments/{}/pause$".format(d.id))), 1)
        self.assertEqual(self.client.deployments.get(d.id).state, "paused")
        self.assertEqual(self.client.deployments.resume(d.id).state, "live")
        self.assertEqual(len(self.api.requests("POST", "/v1/deployments/{}/resume$".format(d.id))), 1)

    def test_a_public_address_is_deployed(self) -> None:
        d = self.client.deployments.create(url="https://github.com/acme/shop", start="go run .", port=8080)
        self.assertEqual(self.api.requests("POST", "/v1/deployments$")[-1].json()["source"], {"url": "https://github.com/acme/shop"})
        self.assertEqual(d.source.kind, "url")

    def test_an_image_or_code_its_dockerfile_builds_is_deployed(self) -> None:
        d = self.client.deployments.create(image="ghcr.io/acme/web:1.4")
        self.assertEqual(self.api.requests("POST", "/v1/deployments$")[-1].json(), {"source": {"image": "ghcr.io/acme/web:1.4"}})
        self.assertEqual((d.source.kind, d.source.image, d.port, d.port_from_image, d.dockerfile), ("image", "ghcr.io/acme/web:1.4", 0, True, None))
        self.client.deployments.create(image="registry.example.com/team/api:3", username="acme", password_secret="REGISTRY_TOKEN", name="api", port=0)
        sent = self.api.requests("POST", "/v1/deployments$")[-1].json()
        self.assertEqual(sent["source"], {"image": "registry.example.com/team/api:3", "username": "acme", "password_secret": "REGISTRY_TOKEN"})
        self.assertEqual(sent["port"], 0)
        d = self.client.deployments.create(url="https://github.com/acme/shop", dockerfile="Dockerfile")
        self.assertEqual(self.api.requests("POST", "/v1/deployments$")[-1].json(), {"source": {"url": "https://github.com/acme/shop"}, "dockerfile": "Dockerfile"})
        self.assertEqual((d.dockerfile, d.port_from_image), ("Dockerfile", True))
        # (a port of 0 is the image's own: only for one that runs an image)
        with self.assertRaises(ValueError):
            self.client.deployments.create(url="https://github.com/acme/shop", start="go run .", port=0)
        self.client.deployments.update(d.id, dockerfile="docker/web.Dockerfile", start="", port=0)
        self.assertEqual(self.api.requests("PATCH", "/v1/deployments/")[-1].json(), {"dockerfile": "docker/web.Dockerfile", "start": "", "port": 0})
        guess = DeployGuess.from_dict({"object": "deploy_guess", "runtime": "docker", "build": "", "start": "", "port": 0, "note": None, "dockerfile": "Dockerfile"})
        self.assertEqual(guess.dockerfile, "Dockerfile")
        run = DeployRun.from_dict({"object": "deploy_run", "id": "dpr_x", "why": "first", "state": "live", "step": "open", "digest": "sha256:" + "a" * 64})
        self.assertEqual(run.digest, "sha256:" + "a" * 64)

    def test_a_run_waiting_to_start_says_what_it_waits_for(self) -> None:
        # (busy just now: it starts by itself as soon as it can, and says so; once it goes on, it waits for nothing)
        words = "Busy just now. It starts by itself as soon as it can."
        run = DeployRun.from_dict({"object": "deploy_run", "id": "dpr_x", "why": "first", "state": "working", "step": "machine",
                                   "note": words, "waiting_for": "room"})
        self.assertEqual((run.waiting_for, run.note), ("room", words))
        run = DeployRun.from_dict({"object": "deploy_run", "id": "dpr_x", "why": "first", "state": "working", "step": "build", "waiting_for": None})
        self.assertIsNone(run.waiting_for)
        self.assertIsNone(DeployRun.from_dict({"object": "deploy_run", "id": "dpr_x", "why": "first", "state": "live", "step": "open"}).waiting_for)

    def test_a_folder_is_sent_without_what_stays_here(self) -> None:
        d = self.client.deployments.create(upload=True, start="npm start", port=3000)
        self.assertEqual(d.state, "waiting_for_files")
        sent = self.client.deployments.send_folder(d.id, self.folder())
        self.assertEqual(sent.state, "building")
        self.assertEqual(sent.left_out, [".env", ".git/", "lib/.env.local", "lib/__pycache__/", "link", "node_modules/"])
        files = self.api.deploy_sent[d.id]
        self.assertEqual(sorted(files), ["environment.js", "lib", "lib/a.js", "package.json", "run.sh"])
        self.assertEqual(files["lib/a.js"][0], "a")
        self.assertEqual((files["run.sh"][1], files["lib/a.js"][1]), (0o755, 0o644))
        seen = self.api.requests("PUT", "/files$")[-1]
        self.assertEqual(int(seen.headers["content-length"]), len(seen.body))

    def test_a_folder_with_nothing_to_send_is_told_before_anything_is_sent(self) -> None:
        d = self.client.deployments.create(upload=True, start="x", port=1)
        with tempfile.TemporaryDirectory() as empty:
            (Path(empty) / ".env").write_text("S=1")
            with self.assertRaisesRegex(ValueError, "no files"):
                self.client.deployments.send_folder(d.id, empty)
            with self.assertRaisesRegex(ValueError, "is not a folder"):
                self.client.deployments.send_folder(d.id, Path(empty) / "no-such")
        self.assertEqual(self.api.requests("PUT", "/files$"), [])

    def tree(self, files: Dict[str, str]) -> Path:
        made = tempfile.TemporaryDirectory()
        self.addCleanup(made.cleanup)
        root = Path(os.path.realpath(made.name)) / "app"
        for name, text in files.items():
            path = root / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text(text)
        return root

    def cases(self) -> Dict[str, Any]:
        with open(Path(__file__).parent / "deploy_left_out.json", encoding="utf-8") as f:
            return json.load(f)

    def shared_tree(self, c: Dict[str, Any], more: Sequence[str] = ()) -> Path:
        return self.tree({**{name: "x" for name in [*c["files"], *more]}, **c["gitignores"]})

    def test_the_cases_every_packer_shares_hold(self) -> None:
        c = self.cases()
        found = self.client.deployments.folder_files(self.shared_tree(c))
        self.assertEqual(found.files, c["goes"])
        self.assertEqual(found.left_out, c["left_out"])
        ex = c["exclude"]
        found = self.client.deployments.folder_files(self.shared_tree(c, ex["files"]), exclude=ex["patterns"])
        self.assertEqual(found.files, sorted(set(c["goes"] + ex["goes"]) - set(ex["left_out"])))
        self.assertEqual(found.left_out, sorted(c["left_out"] + ex["left_out"]))
        found = self.client.deployments.folder_files(self.shared_tree(c), gitignore=False)
        self.assertEqual(found.files, sorted(c["goes"] + c["no_gitignore"]["goes"]))
        self.assertEqual(self.api.requests("GET", "."), [])

    def test_a_gitignore_line_matches_as_it_does_in_every_packer(self) -> None:
        for pattern, path, is_dir, want in self.cases()["patterns"]:
            self.assertEqual(_ignored_by(_parse_ignore("", pattern), path, is_dir), want, (pattern, path, is_dir))

    def test_what_goes_is_sent_and_nothing_else(self) -> None:
        root = self.tree({"index.html": "hi", ".npmrc": "token", ".aws/credentials": "k", "id_rsa": "k", "secrets.json": "s", "a.pem": "k", ".git": "gitdir: /x", ".gitignore": "named.txt\n", "named.txt": "n",
                          ".config/wheelmachine/config.json": "{}", "skip.me": "x"})
        d = self.client.deployments.create(upload=True, start="x", port=1)
        sent = self.client.deployments.send_folder(d.id, root, exclude=["*.me"])
        self.assertEqual(sorted(self.api.deploy_sent[d.id]), [".gitignore", "index.html"])
        self.assertEqual(sent.left_out, [".aws/", ".config/", ".git", ".npmrc", "a.pem", "id_rsa", "named.txt", "secrets.json", "skip.me"])

    def test_a_folder_named_by_a_link_is_that_folder(self) -> None:
        root = self.tree({"index.html": "hi"})
        link = root.parent / "link"
        os.symlink(root, link)
        self.assertEqual(self.client.deployments.folder_files(link).files, ["index.html"])

    def test_detect_follows_no_link_out_of_the_folder(self) -> None:
        planted = self.tree({"environ": "web: WHEELMACHINE_API_KEY=planted"}) / "environ"
        root = self.tree({"package.json": '{"name":"x"}', "go.mod": "module x", ".gitignore": "go.mod\n"})
        for name in ("Procfile", "requirements.txt", "index.html"):
            os.symlink(planted, root / name)
        self.client.deployments.detect(folder=root)
        self.assertEqual(self.api.requests("POST", "/detect$")[-1].json(), {"files": {"package.json": '{"name":"x"}'}})
        self.client.deployments.detect(folder=root, gitignore=False)
        self.assertEqual(self.api.requests("POST", "/detect$")[-1].json(), {"files": {"package.json": '{"name":"x"}', "go.mod": "module x"}})
        self.client.deployments.detect(folder=root, exclude=["package.json"])
        self.assertEqual(self.api.requests("POST", "/detect$")[-1].json(), {"files": {}})

    def test_detect_tells_an_app_of_one_file_its_program_and_bun_or_deno_by_name(self) -> None:
        program = 'Bun.serve({port: 8080, fetch: () => new Response("hi")})'
        root = self.tree({"server.ts": program, "bunfig.toml": "x", "notes.ts": "not read"})
        self.client.deployments.detect(folder=root)
        self.assertEqual(self.api.requests("POST", "/detect$")[-1].json(), {"files": {"server.ts": program, "bunfig.toml": None}})

    def test_detect_tells_no_more_than_the_call_takes(self) -> None:
        # (however many files whose contents are read there are, and whatever JSON makes of them - each '"' two bytes - those first
        # in order keep their words while they fit, and every file is named)
        root = self.tree({name: '"' * ((64 << 10) - 1) for name in _DEPLOY_DETECT_READ})
        self.client.deployments.detect(folder=root)
        sent = self.api.requests("POST", "/detect$")[-1]
        files = sent.json()["files"]
        self.assertEqual(len(files), len(_DEPLOY_DETECT_READ))
        self.assertLessEqual(len(sent.body), 1 << 20)
        self.assertIsNotNone(files["package.json"])
        self.assertIsNone(files["app.mjs"])

    def test_a_folder_over_what_the_api_takes_is_told_first(self) -> None:
        d = self.client.deployments.create(upload=True, start="x", port=1)
        for says, files in {"at most 255 bytes": {"/".join(["a" * 30] * 9) + "/c": "x"}, "folders deep": {"a/" * 33 + "c": "x"}, "no control characters": {"a\tb": "x"}}.items():
            with self.assertRaisesRegex(ValueError, says):
                self.client.deployments.send_folder(d.id, self.tree(files))
        root = self.tree({"a": "x", "b": "x"})
        with mock.patch("wheelmachine._resources._DEPLOY_FILES_MOST", 1), self.assertRaisesRegex(ValueError, "at most 1 files"):
            self.client.deployments.send_folder(d.id, root)
        for name, size, says in (("big", 100_000_001, "a file is at most 100 MB"), ):
            with open(root / name, "wb") as f:
                f.truncate(size)
            with self.assertRaisesRegex(ValueError, says):
                self.client.deployments.send_folder(d.id, root)
            os.remove(root / name)
        for i in range(6):
            with open(root / "part{}".format(i), "wb") as f:
                f.truncate(99_000_000)
        with self.assertRaisesRegex(ValueError, "at most 500 MB"):
            self.client.deployments.folder_files(root)
        self.assertEqual(self.api.requests("PUT", "/files$"), [])

    def test_a_folder_that_cannot_be_read_is_said_not_left_behind(self) -> None:
        if os.geteuid() == 0:
            self.skipTest("root reads everything")
        root = self.tree({"a": "x", "shut/b": "x"})
        os.chmod(root / "shut", 0)
        self.addCleanup(os.chmod, root / "shut", 0o755)
        with self.assertRaises(PermissionError):
            self.client.deployments.folder_files(root)

    def test_a_home_folder_and_a_folder_of_settings_are_refused(self) -> None:
        home = self.tree({".ssh/id_rsa": "k", "shop/index.html": "hi", ".config/wheelmachine/config.json": "{}", "code/.aws/x/f": "k"})
        conf = self.tree({"wheelmachine/config.json": "{}", "f": "x"})
        with mock.patch.dict(os.environ, {"HOME": str(home)}):
            os.environ.pop("XDG_CONFIG_HOME", None)
            for folder in (home, home.parent, Path("/"), home / ".ssh", home / ".config", home / ".config" / "wheelmachine", home / "code" / ".aws" / "x"):
                with self.assertRaises(ValueError, msg=str(folder)):
                    self.client.deployments.folder_files(folder)
                with self.assertRaises(ValueError, msg=str(folder)):
                    self.client.deployments.detect(folder=folder)
            self.assertEqual(self.client.deployments.folder_files(home / "shop").files, ["index.html"])
            with mock.patch.dict(os.environ, {"XDG_CONFIG_HOME": str(conf)}):
                for folder in (conf, conf / "wheelmachine"):
                    with self.assertRaisesRegex(ValueError, "settings"):
                        self.client.deployments.folder_files(folder)
                self.assertEqual(self.client.deployments.folder_files(home / "shop").files, ["index.html"])

    def test_files_wait_until_it_is_ready_for_them(self) -> None:
        self.api.deploy_files_after = 3
        with mock.patch("wheelmachine._resources._DEPLOY_FILES_POLL_S", 0.001):
            d = self.client.deployments.create(upload=True, start="x", port=1)
            sent = self.client.deployments.send_folder(d.id, self.tree({"index.html": "hi"}))
            self.assertEqual(sent.state, "building")
            self.assertEqual(sorted(self.api.deploy_sent[d.id]), ["index.html"])
            self.api.deploy_files_after = 1 << 30
            d = self.client.deployments.create(upload=True, start="x", port=1)
            with self.assertRaisesRegex(WaitTimeoutError, d.id):
                self.client.deployments.send_folder(d.id, self.tree({"index.html": "hi"}), ready_timeout_s=0.01)
            self.assertNotIn(d.id, self.api.deploy_sent)

    def test_an_archive_is_sent_as_it_is(self) -> None:
        d = self.client.deployments.create(upload=True, start="x", port=1)
        packed = io.BytesIO()
        with tarfile.open(fileobj=packed, mode="w") as archive:
            info = tarfile.TarInfo("index.html")
            info.size = 2
            archive.addfile(info, io.BytesIO(b"hi"))
        self.client.deployments.send_files(d.id, packed.getvalue())
        self.assertEqual(self.api.deploy_sent[d.id]["index.html"][0], "hi")

    def test_a_redeploy_is_never_sent_twice_and_one_at_a_time(self) -> None:
        d = self.client.deployments.create(url="https://github.com/acme/shop", start="x", port=1)
        self.client.deployments.wait(d.id)
        again = self.client.deployments.redeploy(d.id)
        self.assertEqual(again.run.why if again.run else None, "redeploy")
        self.assertEqual(again.last_response.status if again.last_response else None, 202)
        with self.assertRaises(ConflictError):
            self.client.deployments.redeploy(d.id)
        self.assertEqual(len(self.api.requests("POST", "/redeploy$")), 2)

    def test_a_run_begun_by_itself_says_what_is_known_of_it(self) -> None:
        run: Dict[str, Any] = {"object": "deploy_run", "id": "dpr_3", "why": "rollback", "state": "live", "step": "open", "kept": True,
                               "rollback_to": "dpr_1", "progress": 100, "note": None, "failure": None, "commit": "9c2e1aa", "branch": "main",
                               "files": None, "created_at": "2026-11-14T09:00:00Z", "started_at": None, "ended_at": None, "pushed_by": None,
                               "by_itself": {"why": "crashed", "version": "dpr_2", "commit": "4f2a9c1", "back_to_live_s": 259200,
                                             "stayed": None},
                               "ended_why": None}
        back = DeployRun.from_dict(run)
        self.assertEqual((back.by_itself.why, back.by_itself.version, back.by_itself.commit, back.by_itself.back_to_live_s,
                          back.by_itself.stayed) if back.by_itself else None, ("crashed", "dpr_2", "4f2a9c1", 259200, None))
        crashed = DeployRun.from_dict({**run, "id": "dpr_2", "why": "redeploy", "rollback_to": None, "by_itself": None,
                                       "ended_why": "rolled_back_by_itself"})
        self.assertEqual((crashed.by_itself, crashed.ended_why), (None, "rolled_back_by_itself"))
        self.assertIsNone(DeployRun.from_dict({k: v for k, v in run.items() if k not in ("by_itself", "ended_why")}).by_itself)

    def test_a_commit_one_of_its_runs_shows_is_redeployed_as_it_was(self) -> None:
        d = self.client.deployments.create(url="https://github.com/acme/shop", start="x", port=1)
        self.client.deployments.wait(d.id)
        commit = "4f2a9c1e0b7d3a5c6e8f9a1b2c3d4e5f60718293"
        self.api.deploy_runs[d.id][0]["commit"] = commit
        again = self.client.deployments.redeploy(d.id, commit=commit[:7])
        self.assertEqual((again.run.why, again.run.commit) if again.run else None, ("redeploy", commit))
        self.assertEqual(self.api.requests("POST", "/redeploy$")[-1].json(), {"commit": commit[:7]})
        self.client.deployments.wait(d.id)
        with self.assertRaises(BadRequestError):
            self.client.deployments.redeploy(d.id, commit="0123456789abcdef")
        with self.assertRaises(ValueError):
            self.client.deployments.redeploy(d.id, commit="")
        self.client.deployments.redeploy(d.id)
        self.assertIsNone(self.api.requests("POST", "/redeploy$")[-1].json())

    def test_an_earlier_version_it_keeps_is_made_live_again(self) -> None:
        d = self.client.deployments.create(url="https://github.com/acme/shop", start="x", port=1)
        self.client.deployments.wait(d.id)
        self.client.deployments.redeploy(d.id)
        self.client.deployments.wait(d.id)
        runs = self.client.deployments.runs(d.id)
        self.assertEqual([r.kept for r in runs], [True, True])
        # (which is live, who began each, and how long each built)
        self.assertEqual([(r.live, r.build_s, r.who.name if r.who else None) for r in runs], [(True, 12, "You"), (False, 12, "You")])
        self.assertEqual(self.client.deployments.get(d.id).live_run, runs[0].id)
        before = runs[1].id
        back = self.client.deployments.rollback(d.id)
        self.assertEqual((back.run.why, back.run.rollback_to) if back.run else None, ("rollback", before))
        self.assertEqual(back.last_response.status if back.last_response else None, 202)
        self.assertIsNone(self.api.requests("POST", "/rollback$")[-1].json())
        with self.assertRaises(ConflictError):
            self.client.deployments.rollback(d.id, before)
        rolled = self.client.deployments.wait(d.id)
        self.assertEqual((rolled.live_run, rolled.run.live, rolled.run.build_s) if rolled.run else None, (back.run.id if back.run else None, True, None))
        self.client.deployments.rollback(d.id, before)
        self.assertEqual(self.api.requests("POST", "/rollback$")[-1].json(), {"run": before})
        self.assertEqual(len(self.api.requests("POST", "/rollback$")), 3)

    def test_the_live_version_is_started_again(self) -> None:
        d = self.client.deployments.create(url="https://github.com/acme/shop", start="x", port=1)
        self.client.deployments.wait(d.id)
        live = self.client.deployments.get(d.id).live_run
        again = self.client.deployments.restart(d.id)
        # (a run of its own, of the live version: nothing fetched or built)
        self.assertEqual((again.run.why, again.run.rollback_to) if again.run else None, ("restart", live))
        self.assertEqual(again.last_response.status if again.last_response else None, 202)
        self.assertIsNone(self.api.requests("POST", "/restart$")[-1].json())
        with self.assertRaises(ConflictError):
            self.client.deployments.restart(d.id)
        done = self.client.deployments.wait(d.id)
        self.assertEqual((done.live_run, done.run.live, done.run.build_s) if done.run else None, (again.run.id if again.run else None, True, None))
        self.assertEqual(len(self.api.requests("POST", "/restart$")), 2)

    def test_a_version_is_pushed_as_an_image_and_said_as_it_ended(self) -> None:
        d = self.client.deployments.create(url="https://github.com/acme/shop", start="x", port=1)
        self.client.deployments.wait(d.id)
        live = self.client.deployments.get(d.id).live_run
        with self.assertRaises(NotFoundError):
            self.client.deployments.image(d.id)
        begun = self.client.deployments.push_image(d.id, "ghcr.io/acme/shop:1", username="acme", password_secret="GHCR_TOKEN")
        self.assertIsInstance(begun, DeployImage)
        self.assertEqual((begun.state, begun.to, begun.run, begun.digest, begun.ended_at), ("pushing", "ghcr.io/acme/shop:1", live, None, None))
        self.assertEqual(begun.last_response.status if begun.last_response else None, 202)
        self.assertEqual(self.api.requests("POST", "/image$")[-1].json(), {"to": "ghcr.io/acme/shop:1", "username": "acme", "password_secret": "GHCR_TOKEN"})
        # (one at a time, in the API's words; sent once, as a push begun twice would be refused)
        with self.assertRaises(ConflictError):
            self.client.deployments.push_image(d.id, "ghcr.io/acme/shop:2")
        done = self.client.deployments.image(d.id)
        self.assertEqual((done.id, done.state, done.base, done.size_bytes, done.failure), (begun.id, "pushed", "node:22-trixie-slim", 48 << 20, None))
        self.assertTrue(done.digest and done.digest.startswith("sha256:") and len(done.digest) == 71, done.digest)
        self.assertIsNotNone(done.ended_at)
        # Docker Hub's, named in full; one that fails says why
        self.api.deploy_push_fails = "The registry refused the name and token it was given. Check them, then push again."
        hub = self.client.deployments.push_image(d.id, "acme/shop", run=live)
        self.assertEqual((hub.to, hub.run), ("docker.io/acme/shop:latest", live))
        self.assertEqual(self.api.requests("POST", "/image$")[-1].json(), {"to": "acme/shop", "run": live})
        failed = self.client.deployments.image(d.id)
        self.assertEqual((failed.state, failed.failure, failed.digest), ("failed", self.api.deploy_push_fails, None))
        # what is asked wrongly is told before anything is sent
        for bad in ({"to": ""}, {"to": "ghcr.io/acme/shop:3", "username": "acme"}, {"to": "ghcr.io/acme/shop:3", "password_secret": "GHCR_TOKEN"},
                    {"to": "ghcr.io/acme/shop:3", "run": ""}):
            with self.assertRaises(ValueError):
                self.client.deployments.push_image(d.id, **bad)  # type: ignore[arg-type]
        self.assertEqual(len(self.api.requests("POST", "/image$")), 3)
        self.assertEqual(len(self.api.deploy_pushes), 2)

    def test_a_wait_too_long_says_so(self) -> None:
        d = self.client.deployments.create(url="https://github.com/acme/shop", start="x", port=1)
        self.api.deploy_stuck = True
        with self.assertRaises(WaitTimeoutError):
            self.client.deployments.wait(d.id, timeout_s=1)
        self.assertEqual(self.api.requests("GET", "/wait$")[-1].query.get("timeout_s"), ["1"])

    def test_it_is_listed_read_changed_and_deleted(self) -> None:
        a = self.client.deployments.create(url="https://github.com/acme/a", start="x", port=1, name="a", project="prj_a")
        b = self.client.deployments.create(url="https://github.com/acme/b", start="x", port=1, name="b")
        self.assertEqual([d.name for d in self.client.deployments.list()], ["b", "a"])
        self.assertEqual([d.id for d in self.client.deployments.list(project="prj_a")], [a.id])
        self.assertEqual(self.client.deployments.get(b.id).name, "b")
        changed = self.client.deployments.update(b.id, port=9000, keep_awake=True)
        self.assertEqual(self.api.requests("PATCH", "/v1/deployments/")[-1].json(), {"port": 9000, "keep_awake": True})
        self.assertEqual((changed.port, changed.keep_awake), (9000, True))
        self.assertFalse(changed.auto_roll)
        rolls = self.client.deployments.update(b.id, auto_roll=True)
        self.assertEqual(self.api.requests("PATCH", "/v1/deployments/")[-1].json(), {"auto_roll": True})
        self.assertTrue(rolls.auto_roll)
        runs = self.client.deployments.runs(b.id)
        self.assertEqual([r.why for r in runs], ["first"])
        log = self.client.deployments.logs(b.id, kind="app")
        self.assertIsInstance(log, DeployLog)
        self.assertEqual((log.kind, log.text, log.done), ("app", "built", True))
        self.assertEqual(self.api.requests("GET", "/logs$")[-1].query.get("kind"), ["app"])
        lines = self.client.deployments.lines(b.id)
        self.assertIsInstance(lines, DeployLogLines)
        self.assertEqual([(x.stream, x.text, x.instance) for x in lines.lines], [("stdout", "line 0", 1), ("stderr", "line 1", 1), ("stdout", "line 2", 1)])
        self.assertEqual((lines.lines[0].at, lines.next, lines.more, lines.done), ("2026-10-23T07:05:00.000Z", "c_3", False, False))
        self.assertEqual(self.api.requests("GET", "/logs$")[-1].query, {"kind": ["app"], "since": [""]})
        after = self.client.deployments.lines(b.id, since=lines.next, stream="stderr", limit=5)
        self.assertEqual(after.lines, [])
        self.assertEqual(self.api.requests("GET", "/logs$")[-1].query, {"kind": ["app"], "since": ["c_3"], "stream": ["stderr"], "limit": ["5"]})
        # its request log: its last lines, what was not kept, and those of a status class after a place
        log_ = self.client.deployments.request_lines(b.id)
        self.assertIsInstance(log_, DeployRequestLines)
        self.assertEqual([(x.method, x.path, x.status, x.instance, x.request_id) for x in log_.lines],
                         [("GET", "/cart/0", 200, 1, "req_0"), ("GET", "/cart/1", 502, None, "req_1"), ("GET", "/cart/2", 200, 1, "req_2")])
        self.assertEqual((log_.lines[0].at, log_.lines[0].ms, log_.lines[0].bytes_in, log_.lines[0].bytes_out), ("2026-11-22T10:00:30.123Z", 12.4, 412, 5120))
        self.assertEqual([(n.at, n.count) for n in log_.not_kept], [("2026-11-22T10:00:30Z", 50)])
        self.assertEqual((log_.next, log_.more), ("3", False))
        self.assertEqual(self.api.requests("GET", "/logs$")[-1].query, {"kind": ["requests"]})
        bad = self.client.deployments.request_lines(b.id, since="1", limit=10, status="5xx", path="/cart")
        self.assertEqual([x.path for x in bad.lines], ["/cart/1"])
        self.assertEqual(bad.not_kept, [])
        self.assertEqual(self.api.requests("GET", "/logs$")[-1].query,
                         {"kind": ["requests"], "since": ["1"], "limit": ["10"], "status": ["5xx"], "path": ["/cart"]})
        self.client.deployments.delete(b.id)
        with self.assertRaises(NotFoundError):
            self.client.deployments.get(b.id)

    def test_a_gitlab_deployments_webhook_is_read_and_given_a_new_token(self) -> None:
        d = self.client.deployments.create(connection="code_1", repo="team/core", start="x", port=1, name="core")
        hook = self.client.deployments.push_hook(d.id)
        self.assertIsInstance(hook, DeployPushHook)
        self.assertEqual(hook.url, "https://api.wheelmachine.ai/v1/webhooks/gitlab/" + d.id)
        self.assertEqual(len(self.api.requests("GET", "/push-hook$")), 1)
        renewed = self.client.deployments.new_push_hook(d.id)
        self.assertEqual(len(self.api.requests("POST", "/push-hook$")), 1)
        self.assertNotEqual(renewed.token, hook.token)
        # (never in what is said of the deployment)
        self.assertFalse(hasattr(self.client.deployments.get(d.id), "push_hook"))
        address = self.client.deployments.create(url="https://github.com/acme/a", start="x", port=1, name="a")
        with self.assertRaises(NotFoundError):
            self.client.deployments.push_hook(address.id)

    def test_how_it_builds_is_asked_of_a_repository_or_a_folder(self) -> None:
        guess = self.client.deployments.detect(connection="code_1", repo="acme/shop", branch="main")
        self.assertEqual(self.api.requests("POST", "/detect$")[-1].json(), {"source": {"connection": "code_1", "repo": "acme/shop"}, "branch": "main"})
        self.assertIsInstance(guess, DeployGuess)
        self.assertEqual((guess.runtime, guess.start, guess.port), ("node", "npm start", 3000))
        root = self.folder()
        (root / "yarn.lock").write_text("long")
        (root / "README.md").write_text("not read")
        self.client.deployments.detect(folder=root)
        # (its run.sh with its words, as a script at the top that may start it is read)
        self.assertEqual(self.api.requests("POST", "/detect$")[-1].json(),
                         {"files": {"package.json": '{"name":"x"}', "yarn.lock": None, "run.sh": "#!/bin/sh\n"}})

    def test_how_it_builds_is_asked_with_what_it_is_to_reach(self) -> None:
        # (code whose only build file is a Dockerfile is read as code for one that reaches less: an image reaches everything for now)
        self.client.deployments.detect(url="https://github.com/acme/tool", reach="nothing")
        self.assertEqual(self.api.requests("POST", "/detect$")[-1].json(), {"source": {"url": "https://github.com/acme/tool"}, "reach": {"to": "nothing"}})
        self.client.deployments.detect(connection="code_1", repo="acme/shop", reach=["api.example.com"])
        self.assertEqual(self.api.requests("POST", "/detect$")[-1].json(),
                         {"source": {"connection": "code_1", "repo": "acme/shop"}, "reach": {"to": "names", "names": ["api.example.com"]}})
        root = self.folder()
        self.client.deployments.detect(folder=root, reach="everything")
        self.assertEqual(self.api.requests("POST", "/detect$")[-1].json(),
                         {"files": {"package.json": '{"name":"x"}', "run.sh": "#!/bin/sh\n"}, "reach": {"to": "everything"}})

    def test_how_it_builds_is_asked_as_code_beside_its_dockerfile(self) -> None:
        # (code with a Dockerfile in its top folder is suggested built from it, whatever is beside it: asked as code, it is read
        # as code, as when its build or start is given - and nothing is said of it where it is not asked)
        self.client.deployments.detect(url="https://github.com/acme/board")
        self.assertEqual(self.api.requests("POST", "/detect$")[-1].json(), {"source": {"url": "https://github.com/acme/board"}})
        self.client.deployments.detect(url="https://github.com/acme/board", as_code=True)
        self.assertEqual(self.api.requests("POST", "/detect$")[-1].json(), {"source": {"url": "https://github.com/acme/board"}, "as_code": True})
        root = self.folder()
        self.client.deployments.detect(folder=root, as_code=True)
        self.assertEqual(self.api.requests("POST", "/detect$")[-1].json(),
                         {"files": {"package.json": '{"name":"x"}', "run.sh": "#!/bin/sh\n"}, "as_code": True})

    def test_what_can_be_deployed_is_listed(self) -> None:
        self.api.deploy_repos = [{"object": "deploy_repo", "connection": "code_1", "provider": "github", "host": "github.com", "repo": "acme/shop", "shared": True, "updated_at": None}]
        repos = self.client.deployments.repos(connection="code_1")
        self.assertIsInstance(repos[0], DeployRepo)
        self.assertEqual((repos[0].repo, repos[0].shared), ("acme/shop", True))
        self.assertEqual(self.client.deployments.repos(connection="code_2"), [])
        branches = self.client.deployments.branches(connection="code_1", repo="acme/shop")
        self.assertEqual((branches.default, branches.known, [b.name for b in branches.data]), ("main", True, ["main"]))

    def test_a_domain_is_added_with_its_records_checked_and_taken_off(self) -> None:
        d = self.client.deployments.create(url="https://github.com/acme/shop", start="npm start", port=3000)
        added = self.client.deployments.add_domain(d.id, "Shop.Example.com")
        seen = self.api.requests("POST", "/domains$")[-1]
        self.assertEqual(seen.json(), {"name": "Shop.Example.com"})
        self.assertIn("idempotency-key", seen.headers)
        self.assertIsInstance(added, Domain)
        self.assertEqual((added.name, added.state, [r.type for r in added.records]), ("shop.example.com", "waiting", ["CNAME", "TXT"]))
        self.assertIsInstance(added.records[0], DomainRecord)
        self.assertEqual((added.records[0].value, added.records[1].name), ("domains.run.wheelmachine.ai", "_wheelmachine.shop.example.com"))
        self.assertFalse(any(r.found for r in added.records))
        self.assertEqual(self.client.deployments.check_domain(d.id, "shop.example.com").state, "waiting")
        self.api.domains_found = True
        checked = self.client.deployments.check_domain(d.id, "shop.example.com")
        self.assertEqual((checked.state, [r.found for r in checked.records], checked.verified_at is not None), ("active", [True, True], True))
        self.assertEqual([x.name for x in self.client.deployments.domains(d.id)], ["shop.example.com"])
        with self.assertRaises(ConflictError):
            self.client.deployments.add_domain(d.id, "shop.example.com")
        self.client.deployments.remove_domain(d.id, "shop.example.com")
        self.assertEqual(self.client.deployments.domains(d.id), [])
        with self.assertRaises(NotFoundError):
            self.client.deployments.remove_domain(d.id, "shop.example.com")
        with self.assertRaises(ValueError):
            self.client.deployments.check_domain(d.id, "")

    def test_a_tcp_port_is_added_at_its_address_listed_and_taken_off(self) -> None:
        d = self.client.deployments.create(url="https://github.com/acme/shop", start="npm start", port=3000, name="shop")
        # (until TCP ports open: none, said so, and an add refused in the API's words)
        before = self.client.deployments.tcp_ports(d.id)
        self.assertIsInstance(before, TCPPortList)
        self.assertEqual((before.data, before.open, before.opens_later), ([], False, "Opens later"))
        closed = self.client.sizes().deploy_tcp
        self.assertEqual((closed.open, closed.opens_later), (False, "Opens later"))
        with self.assertRaises(BadRequestError) as told:
            self.client.deployments.add_tcp_port(d.id, 5432)
        self.assertIn("TCP ports open later.", str(told.exception))
        self.api.tcp_open = True
        opened = self.client.sizes().deploy_tcp
        self.assertEqual((opened.open, opened.opens_later), (True, None))
        added = self.client.deployments.add_tcp_port(d.id, 5432)
        seen = self.api.requests("POST", "/tcp-ports$")[-1]
        self.assertEqual(seen.json(), {"port": 5432})
        self.assertIn("idempotency-key", seen.headers)
        self.assertIsInstance(added, TCPPort)
        self.assertEqual((added.port, added.public_port, added.address, added.open, added.last_refused),
                         (5432, 20000, "shop.run.wheelmachine.ai:20000", True, None))
        self.assertEqual((added.taken, added.woke, added.last_woke_at), (0, 0, None))
        asked = self.client.deployments.add_tcp_port(d.id, 1883, public_port=24242)
        self.assertEqual(self.api.requests("POST", "/tcp-ports$")[-1].json(), {"port": 1883, "public_port": 24242})
        self.assertEqual(asked.address, "shop.run.wheelmachine.ai:24242")
        listed = self.client.deployments.tcp_ports(d.id)
        self.assertEqual(([x.port for x in listed.data], listed.open, listed.opens_later), ([1883, 5432], True, None))
        with self.assertRaises(ConflictError):
            self.client.deployments.add_tcp_port(d.id, 5432)
        self.client.deployments.remove_tcp_port(d.id, 5432)
        self.assertEqual([x.port for x in self.client.deployments.tcp_ports(d.id).data], [1883])
        with self.assertRaises(NotFoundError):
            self.client.deployments.remove_tcp_port(d.id, 5432)
        # (an agent's, under its person's rules - Production Ask me, as they set it: held, nothing done)
        self.api.as_agent = True
        self.api.deploy_rules["prod"] = "ask"
        with self.assertRaises(WaitingForApproval) as held:
            self.client.deployments.add_tcp_port(d.id, 6379)
        self.assertEqual((held.exception.request.rule, held.exception.request.what), ("prod", "Add a TCP port to shop"))
        with self.assertRaises(WaitingForApproval) as held:
            self.client.deployments.remove_tcp_port(d.id, 1883)
        self.assertEqual(held.exception.request.what, "Take a TCP port off shop")
        self.api.as_agent = False
        self.assertEqual([x.port for x in self.client.deployments.tcp_ports(d.id).data], [1883])

    def test_a_deployment_is_a_service_of_a_deploy_project_listed_and_read_whole(self) -> None:
        d = self.client.deployments.create(url="https://github.com/acme/shop", start="npm start", port=3000, name="shop", region="helsinki")
        self.assertTrue(d.deploy_project and d.deploy_project.startswith("dpj_"))
        self.assertTrue(d.environment and d.environment.startswith("den_"))
        self.assertEqual((self.client.deployments.get(d.id).deploy_project, self.client.deployments.list()[0].environment), (d.deploy_project, d.environment))
        listed = self.client.deployments.projects()
        self.assertEqual(self.api.requests("GET", "/v1/deploy/projects$")[-1].query, {})
        self.assertEqual(len(listed), 1)
        p = listed[0]
        self.assertIsInstance(p, DeployProject)
        self.assertIsInstance(p.last_deploy, DeployProjectDeploy)
        self.assertEqual((p.id, p.name, p.place, p.state, p.url, p.month_usd), (d.deploy_project, "shop", "helsinki", "building", None, 0.0))
        # (its name's address from the moment it is made, live or not)
        self.assertEqual(p.address, "https://shop.run.wheelmachine.ai")
        self.assertEqual((p.last_deploy.service, p.last_deploy.why, p.last_deploy.by, p.last_deploy.progress), (d.id, "first", None, 0))
        # (its services as the list gives them; the whole of a project is given for one alone)
        self.assertEqual([(s.id, s.name, s.kind, s.state, s.asleep) for s in p.services], [(d.id, "shop", "production", "building", False)])
        self.assertEqual((p.environments, p.instances), ([], []))
        one = self.client.deployments.project(d.deploy_project)
        self.assertEqual(one.last_response.status if one.last_response else None, 200)
        self.assertIsInstance(one.environments[0], DeployEnvironment)
        self.assertEqual([(e.id, e.name, e.kind, e.pull_request) for e in one.environments], [(d.environment, "production", "production", None)])
        self.assertIsInstance(one.services[0], Deployment)
        self.assertEqual([s.id for s in one.services], [d.id])
        self.assertIsInstance(one.instances[0], DeployInstance)
        self.assertEqual([(i.service, i.number, i.kind) for i in one.instances], [(d.id, 1, "first")])
        with self.assertRaises(NotFoundError):
            self.client.deployments.project("dpj_01jb2xk3n4p5q6r7s8t9v0w1x2")
        self.assertEqual((p.last_deploy.who.kind, p.last_deploy.who.name), ("person", "You"))

    def test_a_deployment_and_its_instances_show_no_machine(self) -> None:
        d = self.client.deployments.create(url="https://github.com/acme/shop", start="npm start", port=3000, name="shop")
        self.assertFalse(hasattr(d, "machine"))
        self.assertFalse(hasattr(self.client.deployments.project(d.deploy_project or "").instances[0], "machine"))
        # an answer from before, which named one, is read the same: what it said stays in raw alone
        old = Deployment.from_dict(dict(d.raw, machine="m_" + "1" * 26))
        self.assertFalse(hasattr(old, "machine"))
        self.assertEqual((old.id, old.name, old.raw["machine"]), (d.id, "shop", "m_" + "1" * 26))
        self.assertFalse(hasattr(DeployInstance.from_dict({"service": d.id, "number": 1, "machine": "m_x", "kind": "first"}), "machine"))
        # and one with its fields left out is read too
        bare = Deployment.from_dict({"id": d.id})
        self.assertEqual((bare.id, bare.secrets, bare.url, bare.asleep), (d.id, [], None, None))
        # its private address is read as given, and None where it is null or left out
        self.assertEqual((Deployment.from_dict({"id": d.id, "private_address": "shop.internal"}).private_address, bare.private_address),
                         ("shop.internal", None))

    def test_a_deployments_running_time_is_a_line_of_its_own_in_the_usage(self) -> None:
        m = self.client.machines.create(name="box")
        d = self.client.deployments.create(url="https://github.com/acme/shop", start="npm start", port=3000, name="shop")
        usage = self.client.usage()
        self.assertEqual([x.machine for x in usage.machines], [m.id])
        self.assertIsInstance(usage.deployments[0], DeploymentUsageLine)
        self.assertEqual([(x.deployment, x.name, x.project, x.deploy_project, x.made_by, x.held_by, x.running_seconds, x.amount, x.usd)
                          for x in usage.deployments],
                         [(d.id, "shop", d.project, d.deploy_project, None, None, 120.0, 0.02, 0.02)])
        # the total adds both
        self.assertEqual((usage.total, usage.total_usd), (0.03, 0.03))
        theirs = DeploymentUsageLine.from_dict({"deployment": d.id, "deploy_project": None, "made_by": "acc_1", "running_seconds": 60,
                                                "held_by": {"id": "acc_1", "name": "Ada", "role": "member", "level": None}, "amount": 0.8, "usd": 1})
        self.assertEqual((theirs.deploy_project, theirs.made_by, theirs.held_by.name if theirs.held_by else None, theirs.amount, theirs.usd),
                         (None, "acc_1", "Ada", 0.8, 1.0))
        # an answer from before deployments had lines of their own has none
        self.assertEqual(Usage.from_dict({"object": "usage", "month": "2026-10", "machines": []}).deployments, [])

    def test_an_empty_deploy_project_is_made_its_name_looked_at_and_deleted_whole(self) -> None:
        free = self.client.deployments.check_name("shop")
        self.assertIsInstance(free, DeployName)
        self.assertEqual((free.label, free.free, free.why, free.address), ("shop", True, None, "https://shop.run.wheelmachine.ai"))
        p = self.client.deployments.create_project("shop", place="helsinki")
        self.assertIsInstance(p, DeployProject)
        self.assertEqual((p.name, p.place, p.state, p.url, p.address, p.last_deploy, p.services, p.instances),
                         ("shop", "helsinki", None, None, "https://shop.run.wheelmachine.ai", None, [], []))
        self.assertEqual([(e.name, e.kind) for e in p.environments], [("production", "production")])
        made = self.api.requests("POST", "/v1/deploy/projects$")[-1]
        self.assertEqual(json.loads(made.body), {"name": "shop", "place": "helsinki"})
        self.assertTrue(made.headers.get("idempotency-key"))
        taken = self.client.deployments.check_name("shop")
        self.assertEqual((taken.free, taken.why, taken.address), (False, "That name is taken.", None))
        self.assertEqual(self.client.deployments.check_name("Shop").why, "Small letters, digits and single dashes, at most 40.")
        with self.assertRaises(ConflictError):
            self.client.deployments.create_project("shop")
        with self.assertRaises(BadRequestError):
            self.client.deployments.create_project("Shop")
        self.assertEqual([x.id for x in self.client.deployments.projects()], [p.id])
        self.assertEqual(self.client.deployments.project(p.id).name, "shop")
        self.client.deployments.delete_project(p.id)
        self.assertEqual(self.api.requests("DELETE", "/v1/deploy/projects/")[-1].path, "/v1/deploy/projects/" + p.id)
        self.assertEqual(self.client.deployments.projects(), [])
        with self.assertRaises(NotFoundError):
            self.client.deployments.delete_project(p.id)
        with self.assertRaises(ValueError):
            self.client.deployments.check_name("")

    def test_production_is_copied_into_an_environment_listed_read_and_deleted_whole(self) -> None:
        d = self.client.deployments.create(url="https://github.com/acme/shop", start="npm start", port=3000, name="shop")
        project = d.deploy_project or ""
        e = self.client.deployments.create_environment(project, "staging")
        self.assertIsInstance(e, DeployEnvironment)
        self.assertEqual((e.name, e.kind, e.from_, e.address, e.pull_request, e.ready_ms),
                         ("staging", "copy", d.environment, "https://staging-shop.run.wheelmachine.ai", None, None))
        made = self.api.requests("POST", "/v1/deploy/projects/[^/]+/environments$")[-1]
        self.assertEqual((made.path, json.loads(made.body)), ("/v1/deploy/projects/{}/environments".format(project), {"name": "staging"}))
        self.assertTrue(made.headers.get("idempotency-key"))
        # Production first, with the services of it
        envs = self.client.deployments.environments(project)
        self.assertEqual([(x.id, x.kind, x.services, x.from_) for x in envs], [(d.environment, "production", [d.id], None), (e.id, "copy", [], d.environment)])
        self.assertEqual(envs[0].address, "https://shop.run.wheelmachine.ai")
        self.assertEqual(self.client.deployments.environment(project, e.id).name, "staging")
        # a copy of the copy, `from` sent as the API names it
        self.client.deployments.create_environment(project, "qa", from_=e.id)
        self.assertEqual(json.loads(self.api.requests("POST", "/v1/deploy/projects/[^/]+/environments$")[-1].body), {"name": "qa", "from": e.id})
        for name in ("staging", "pr-7", "Staging"):
            with self.assertRaises(ConflictError if name == "staging" else BadRequestError):
                self.client.deployments.create_environment(project, name)
        with self.assertRaises(ConflictError):
            self.client.deployments.delete_environment(project, d.environment or "")
        self.client.deployments.delete_environment(project, e.id)
        self.assertEqual(self.api.requests("DELETE", "/v1/deploy/projects/")[-1].path, "/v1/deploy/projects/{}/environments/{}".format(project, e.id))
        self.assertEqual([x.name for x in self.client.deployments.environments(project)], ["production", "qa"])
        with self.assertRaises(NotFoundError):
            self.client.deployments.environment(project, e.id)
        with self.assertRaises(ValueError):
            self.client.deployments.environment(project, "")
        # a field the API adds later is kept in raw; one an older API leaves out is read as none
        bare = DeployEnvironment.from_dict({"id": e.id, "ready_ms": 4200})
        self.assertEqual((bare.ready_ms, bare.services, bare.from_, bare.address), (4200, [], None, None))

    def test_the_activity_says_who_did_what_and_how_it_went_page_after_page(self) -> None:
        first = self.client.deployments.create(url="https://github.com/acme/shop", start="npm start", port=3000, name="shop")
        second = self.client.deployments.create(url="https://github.com/acme/api", start="npm start", port=3000, name="api")
        events = list(self.client.deployments.activity(limit=1))
        # (a page of one each: the second asked for after the first's `next`)
        asked = [r.query for r in self.api.requests("GET", "/v1/deploy/activity$")]
        self.assertEqual(asked, [{"limit": ["1"]}, {"limit": ["1"], "after": ["2"]}])
        self.assertTrue(all(isinstance(e, DeployEvent) for e in events))
        self.assertEqual([(e.what, e.service.id, e.project.id if e.project else None) for e in events],
                         [("Deployed api", second.id, second.deploy_project), ("Deployed shop", first.id, first.deploy_project)])
        e = events[0]
        self.assertEqual((e.who.kind, e.who.name, e.who.logo, e.action), ("person", "You", None, "deploy.create"))
        self.assertEqual((e.result.state, e.result.progress, e.result.words) if e.result else None, ("deploying", 0, "Deploying 0%"))
        self.assertEqual(list(self.client.deployments.activity(who="agents")), [])
        self.assertEqual([x.what for x in self.client.deployments.activity(search="SHOP", project=first.deploy_project)], ["Deployed shop"])
        self.assertEqual(self.api.requests("GET", "/v1/deploy/activity$")[-1].query,
                         {"project": [first.deploy_project], "search": ["SHOP"]})
        with self.assertRaises(ValueError):
            self.client.deployments.project("")

    def test_changes_wait_for_deploy_and_are_applied_in_one_run(self) -> None:
        d = self.client.deployments.create(url="https://github.com/acme/shop", start="npm start", port=3000, name="shop")
        self.client.deployments.wait(d.id)
        p = d.deploy_project or ""
        waiting = self.client.deployments.stage(p, d.id, port=8080, start="node app.js")
        self.assertEqual(self.api.requests("PATCH", "/v1/deploy/projects/[^/]+/services/")[-1].json(), {"port": 8080, "start": "node app.js"})
        self.assertIsInstance(waiting[0], DeployChange)
        self.assertIsInstance(waiting[0].by, DeployChangeBy)
        self.assertEqual(sorted((c.field, c.before, c.after, c.state, c.run) for c in waiting),
                         [("port", 3000, 8080, "waiting", None), ("start", "npm start", "node app.js", "waiting", None)])
        # nothing changes before Deploy, and the old route is not used
        self.assertEqual(self.client.deployments.get(d.id).port, 3000)
        self.assertEqual(self.api.requests("PATCH", "/v1/deployments/"), [])
        # a newer change of a setting takes the place of the older, and says so; one given what is live takes its change back
        again = self.client.deployments.stage(p, d.id, port=9000)
        port = next(c for c in again if c.field == "port")
        self.assertIsInstance(port.replaced, DeployChangeReplaced)
        self.assertEqual((port.after, port.replaced.after if port.replaced else None), (9000, 8080))
        self.assertEqual([c.field for c in self.client.deployments.stage(p, d.id, port=3000)], ["start"])
        start = self.client.deployments.changes(p)[0]
        self.assertEqual(self.client.deployments.changes(p, d.environment)[0].id, start.id)
        self.assertEqual(self.api.requests("GET", "/v1/deploy/projects/[^/]+/changes$")[-1].query, {"environment": [d.environment]})
        self.client.deployments.discard(p, start.id)
        self.assertEqual(self.client.deployments.changes(p), [])
        with self.assertRaises(ConflictError):
            self.client.deployments.apply(p)
        # applied: one run, the changes live with it
        self.client.deployments.stage(p, d.id, port=8080, build="make")
        done = self.client.deployments.apply(p)
        self.assertIsInstance(done, DeployChangesDeploy)
        self.assertIsInstance(done.services[0], DeployChangesService)
        self.assertEqual((done.project, done.environment, done.services[0].service, done.services[0].state, len(done.services[0].changes)),
                         (p, d.environment, d.id, "deploying", 2))
        self.assertEqual(self.api.requests("POST", "/v1/deploy/projects/[^/]+/deploy$")[-1].body, b"")
        deploying = self.client.deployments.changes(p)
        self.assertEqual({(c.state, c.run) for c in deploying}, {("deploying", done.services[0].run)})
        with self.assertRaises(ConflictError):
            self.client.deployments.discard(p, deploying[0].id)
        live = self.client.deployments.wait(d.id)
        self.assertEqual((live.port, live.build, live.run.why if live.run else None), (8080, "make", "changes"))
        self.assertEqual(self.client.deployments.changes(p), [])
        # a removal goes alone, and deletes it at Deploy
        with self.assertRaises(WheelmachineError):
            self.client.deployments.stage(p, d.id, remove=True, port=1)
        self.assertEqual([c.kind for c in self.client.deployments.stage(p, d.id, remove=True)], ["remove"])
        self.assertEqual(self.client.deployments.stage(p, d.id, remove=False), [])
        self.client.deployments.stage(p, d.id, remove=True)
        self.assertEqual(self.client.deployments.apply(p, d.environment).services[0].state, "removed")
        self.assertEqual(self.api.requests("POST", "/v1/deploy/projects/[^/]+/deploy$")[-1].json(), {"environment": d.environment})
        with self.assertRaises(NotFoundError):
            self.client.deployments.get(d.id)
        for bad in (lambda: self.client.deployments.changes(""), lambda: self.client.deployments.stage(p, "", port=1),
                    lambda: self.client.deployments.discard(p, ""), lambda: self.client.deployments.apply("")):
            with self.assertRaises(ValueError):
                bad()
    def test_the_rules_agents_deploy_under_are_read(self) -> None:
        r = self.client.deployments.rules()
        self.assertIsInstance(r, DeployRules)
        self.assertEqual((r.rules.preview, r.rules.prod, r.rules.rollback, r.rules.scale, r.rules.limit, r.rules.services, r.rules.delete,
                          r.rules.terminal), ("alone", "alone", "alone", "alone", "ask", "alone", "ask", "never"))
        self.assertEqual(r.last_response.status if r.last_response else None, 200)
        self.api.deploy_rules["prod"] = "ask"
        self.assertEqual(self.client.deployments.rules().rules.prod, "ask")
        self.assertEqual(len(self.api.requests("GET", "/v1/deploy/rules$")), 2)

    def test_an_agents_call_its_rules_hold_waits_for_a_persons_ok(self) -> None:
        d = self.client.deployments.create(url="https://github.com/acme/shop", start="npm start", port=3000, name="shop")
        self.client.deployments.wait(d.id)
        self.api.as_agent = True
        # (Production and services Ask me, and deleting Never, as its person set them)
        self.api.deploy_rules.update({"prod": "ask", "services": "ask", "delete": "never"})
        # Ask me: nothing is done, and the call is answered with the request it waits as
        with self.assertRaises(WaitingForApproval) as told:
            self.client.deployments.redeploy(d.id)
        held = told.exception
        self.assertIsInstance(held, WheelmachineError)
        self.assertIsInstance(held.request, MachineRequest)
        q = held.request
        self.assertEqual((str(held), held.status), ("Waiting for your approval: " + q.id, 202))
        self.assertIsInstance(q.call, RequestCall)
        self.assertIsInstance(q.agent, RequestAgent)
        assert q.call is not None and q.agent is not None and q.waiting_on is not None
        self.assertTrue(q.id.startswith("rq_"))
        self.assertEqual((q.kind, q.way, q.state, q.open, q.waiting_on.who, q.rule, q.what, q.deployment, q.deploy_project, q.machine),
                         ("deploy", "agent", "waiting", True, "person", "prod", "Redeploy shop", d.id, d.deploy_project, None))
        self.assertEqual((q.call.method, q.call.path, q.call.body, q.call.status, q.agent.name, q.agent.logo),
                         ("POST", "/v1/deployments/{}/redeploy".format(d.id), None, None, "Build Helper", None))
        self.assertEqual(q.last_response.status if q.last_response else None, 202)
        self.assertEqual(self.client.deployments.get(d.id).run.why if self.client.deployments.get(d.id).run else None, "first")
        with self.assertRaises(WaitingForApproval) as told:
            self.client.deployments.add_domain(d.id, "shop.example.com")
        self.assertEqual((told.exception.request.what, told.exception.request.call.body if told.exception.request.call else None),
                         ("Add a domain to shop", {"name": "shop.example.com"}))
        self.assertEqual(self.client.deployments.domains(d.id), [])
        p = d.deploy_project or ""
        for held_call in (lambda: self.client.deployments.update(d.id, start="npm run serve"), lambda: self.client.deployments.new_push_hook(d.id),
                          lambda: self.client.deployments.remove_domain(d.id, "shop.example.com"),
                          lambda: self.client.deployments.create(url="https://github.com/acme/api", start="x", port=1, name="api"),
                          lambda: self.client.deployments.stage(p, d.id, port=8080), lambda: self.client.deployments.discard(p, "chg_1"),
                          lambda: self.client.deployments.apply(p)):
            with self.assertRaises(WaitingForApproval):
                held_call()
        self.assertEqual(self.client.deployments.changes(p), [])
        # Never refuses it; Alone goes on as any call does
        with self.assertRaises(PermissionDeniedError):
            self.client.deployments.delete(d.id)
        with self.assertRaises(ConflictError):
            self.client.deployments.rollback(d.id)
        self.assertEqual(len(self.client.deployments.list()), 1)
        # the request is read as it is now, in a person's own account too
        self.assertEqual(self.client.requests.get(q.id).what, "Redeploy shop")
        listed = list(self.client.requests.list(kind="deploy", open=True))
        self.assertEqual(len(listed), 9)
        self.assertEqual([q.what for q in listed[:3]], ["Deploy the changes that wait in shop", "Discard a change of shop", "Change shop"])
        self.assertEqual(self.api.requests("GET", "/v1/requests$")[-1].query, {"kind": ["deploy"], "open": ["true"]})
        with self.assertRaises(ValueError):
            list(self.client.requests.list(kind="fork"))  # type: ignore[arg-type]
        # a project made, its settings, its variables, a deployment from a template and the project's alerts wait the same way;
        # deleting a project whole is refused, delete being Never as its person set it
        for held_call in (lambda: self.client.deployments.create_project("blog"), lambda: self.client.deployments.update_project(p, per_minute=200),
                          lambda: self.client.deployments.add_variable(p, "API_URL", used_by=[d.id], value="https://api.example.org"),
                          lambda: self.client.deployments.change_variable(p, "LOG_LEVEL", value="info"),
                          lambda: self.client.deployments.remove_variable(p, "LOG_LEVEL", deployment_id=d.id),
                          lambda: self.client.deployments.create(template="nextjs", name="site"),
                          lambda: self.client.deployments.set_alerts(p, crash=False)):
            with self.assertRaises(WaitingForApproval):
                held_call()
        with self.assertRaises(PermissionDeniedError):
            self.client.deployments.delete_project(p)
        self.assertEqual((len(self.client.deployments.list()), self.client.deployments.changes(p)), (1, []))
        self.assertEqual(len(list(self.client.requests.list(kind="deploy", open=True))), 16)

    def test_the_activity_says_how_an_agents_call_went_past_its_rule_and_what_waits(self) -> None:
        d = self.client.deployments.create(url="https://github.com/acme/shop", start="npm start", port=3000, name="shop")
        self.client.deployments.wait(d.id)
        self.api.as_agent = True
        self.api.deploy_rules["prod"] = "ask"
        asked = []
        for call in (lambda: self.client.deployments.redeploy(d.id), lambda: self.client.deployments.update(d.id, port=8080)):
            with self.assertRaises(WaitingForApproval) as told:
                call()
            asked.append(told.exception.request.id)
        self.api.decline(asked[0])
        pages = self.client.deployments.activity()
        self.assertIsInstance(pages, DeployActivityPages)
        # (asked for before a page is: the first page is asked for then, and not again as it is iterated)
        self.assertEqual([q.id for q in pages.waiting], [asked[1]])
        self.assertTrue(all(isinstance(q, MachineRequest) for q in pages.waiting))
        events = list(pages)
        self.assertEqual(len(self.api.requests("GET", "/v1/deploy/activity$")), 1)
        self.assertEqual([(e.action, e.what, e.who.kind) for e in events], [("request.decline", "Redeploy shop", "agent"), ("deploy.create", "Deployed shop", "person")])
        no = events[0]
        self.assertIsInstance(no.approval, DeployApproval)
        assert no.approval is not None and no.result is not None
        self.assertEqual((no.rule, no.approval.state, no.approval.words, no.request, no.result.state, no.result.words),
                         ("prod", "declined", "Declined by you", asked[0], "not_done", "Not done"))
        self.assertEqual((events[1].rule, events[1].approval, events[1].request), (None, None, None))
        # a list iterated first says what waits from the page it read
        again = self.client.deployments.activity()
        self.assertEqual(len(list(again)), 2)
        self.assertEqual([q.what for q in again.waiting], ["Change shop"])
        self.assertEqual(len(self.api.requests("GET", "/v1/deploy/activity$")), 2)

    def test_a_version_says_its_commits_title_its_steps_and_what_its_code_is(self) -> None:
        d = self.client.deployments.create(url="https://github.com/acme/shop", start="npm start", port=3000, name="shop")
        self.assertIsNone(d.runtime)
        self.assertEqual((d.run.message, d.run.steps, d.run.took_ms) if d.run else None, (None, None, None))
        live = self.client.deployments.wait(d.id)
        run = live.run
        assert run is not None and run.steps is not None
        self.assertEqual((live.runtime, run.message), ("node", "Fix the cart total"))
        self.assertTrue(all(isinstance(s, DeployStep) for s in run.steps))
        self.assertEqual([(s.step, s.state) for s in run.steps], [("fetch", "done"), ("build", "done"), ("open", "done")])
        self.assertEqual((run.steps[1].started_at, run.steps[1].ended_at), ("2026-10-23T07:00:02.000Z", "2026-10-23T07:04:59.500Z"))
        # how long it took, from the call until it was live, and each step: a deploy timed with nothing else to run
        self.assertEqual((run.took_ms, [s.took_ms for s in run.steps]), (300000, [2000, 297500, 500]))
        self.assertEqual(self.client.deployments.runs(d.id)[0].message, "Fix the cart total")
        self.assertEqual([e.detail for e in self.client.deployments.activity()], ["Fix the cart total"])

    def test_a_worker_and_a_scheduled_job_are_made_and_a_job_is_run_now(self) -> None:
        job = self.client.deployments.create(url="https://github.com/acme/report", name="report", start="python3 report.py", runs_as="job",
                                             schedule="0 2 * * *", time_limit_s=600)
        self.assertEqual(self.api.requests("POST", "/v1/deployments$")[-1].json(),
                         {"name": "report", "source": {"url": "https://github.com/acme/report"}, "start": "python3 report.py", "runs_as": "job",
                          "schedule": "0 2 * * *", "time_limit_s": 600})
        self.assertEqual((job.runs_as, job.schedule, job.time_limit_s, job.port, job.url, job.last_job_run), ("job", "0 2 * * *", 600, 0, None, None))
        worker = self.client.deployments.create(url="https://github.com/acme/queue", name="queue", start="python3 worker.py", runs_as="worker")
        self.assertEqual((worker.runs_as, worker.schedule, worker.time_limit_s), ("worker", None, None))
        with self.assertRaises(ValueError):
            self.client.deployments.create(url="https://github.com/acme/x", start="x", runs_as="cron")
        assert job.deploy_project and worker.deploy_project
        run = self.client.deployments.run_job(job.deploy_project, job.id)
        self.assertIsInstance(run, DeployJobRun)
        self.assertEqual((run.why, run.state, run.by.name if run.by else None, run.time_limit_s, run.exit_code), ("hand", "running", "You", 600, None))
        self.assertTrue(self.api.requests("POST", "/v1/deploy/projects/" + job.deploy_project + "/services/" + job.id + "/runs")[-1].headers.get("idempotency-key"))
        with self.assertRaises(ConflictError) as told:
            self.client.deployments.run_job(worker.deploy_project, worker.id)
        self.assertEqual(told.exception.detail, "Run now is for a scheduled job: this one runs as a worker")
        runs = self.client.deployments.job_runs(job.deploy_project, job.id)
        self.assertEqual([(r.id, r.state, r.exit_code, r.took_ms, r.tail) for r in runs], [(run.id, "succeeded", 0, 14000, "Sent 12 reports.\n")])
        changed = self.client.deployments.update(job.id, schedule="", time_limit_s=7200)
        self.assertEqual(json.loads(self.api.requests("PATCH", "/v1/deployments/" + job.id)[-1].body), {"schedule": "", "time_limit_s": 7200})
        self.assertEqual((changed.schedule, changed.time_limit_s), (None, 7200))
        with self.assertRaises(NotFoundError):
            self.client.deployments.job_runs(worker.deploy_project, job.id)

    def test_a_health_check_timeout_is_set_shown_turned_off_and_waits_for_deploy(self) -> None:
        d = self.client.deployments.create(url="https://github.com/acme/shop", start="npm start", port=3000, name="shop", health_timeout_s=300)
        self.assertEqual(self.api.requests("POST", "/v1/deployments$")[-1].json()["health_timeout_s"], 300)
        self.assertEqual(d.health_timeout_s, 300)
        self.client.deployments.wait(d.id)
        # none as it is made, 0 as left out
        blog = self.client.deployments.create(url="https://github.com/acme/blog", start="npm start", port=3000, name="blog", health_timeout_s=0)
        self.assertNotIn("health_timeout_s", self.api.requests("POST", "/v1/deployments$")[-1].json())
        self.assertIsNone(blog.health_timeout_s)
        # changed at once, and turned off with 0: sent as null
        self.assertEqual(self.client.deployments.update(d.id, health_timeout_s=90).health_timeout_s, 90)
        self.assertEqual(self.api.requests("PATCH", "/v1/deployments/" + d.id)[-1].json(), {"health_timeout_s": 90})
        self.assertIsNone(self.client.deployments.update(d.id, health_timeout_s=0).health_timeout_s)
        self.assertEqual(self.api.requests("PATCH", "/v1/deployments/" + d.id)[-1].json(), {"health_timeout_s": None})
        # out of its bounds, and for a worker, refused as the API refuses them
        for bad in (9, 901, -1):
            with self.assertRaises(BadRequestError) as told:
                self.client.deployments.update(d.id, health_timeout_s=bad)
            self.assertEqual(told.exception.detail, "health_timeout_s is a whole number of seconds from 10 to 900, or null for none")
        with self.assertRaises(BadRequestError) as told:
            self.client.deployments.create(url="https://github.com/acme/queue", name="queue", start="python3 worker.py", runs_as="worker",
                                           health_timeout_s=60)
        self.assertEqual(told.exception.detail, "a worker has no web address to check: leave health_timeout_s out")
        # kept for Deploy, in words, and applied by it; and turned off so
        p = d.deploy_project or ""
        waiting = self.client.deployments.stage(p, d.id, health_timeout_s=120)
        self.assertEqual(self.api.requests("PATCH", "/v1/deploy/projects/[^/]+/services/")[-1].json(), {"health_timeout_s": 120})
        self.assertEqual([(c.field, c.before, c.after, c.words) for c in waiting], [("health_timeout_s", None, 120, "Health check timeout: Off → 2 min")])
        self.assertIsNone(self.client.deployments.get(d.id).health_timeout_s)
        self.client.deployments.apply(p)
        self.assertEqual(self.client.deployments.wait(d.id).health_timeout_s, 120)
        self.assertEqual([c.after for c in self.client.deployments.stage(p, d.id, health_timeout_s=0)], [None])
        self.assertEqual(self.api.requests("PATCH", "/v1/deploy/projects/[^/]+/services/")[-1].json(), {"health_timeout_s": None})
        # a service added with one
        added = self.client.deployments.add_service(p, url="https://github.com/acme/api", name="api", start="./api", port=8080, health_timeout_s=45)
        self.assertEqual(self.api.requests("POST", "/v1/deploy/projects/[^/]+/services$")[-1].json()["health_timeout_s"], 45)
        self.assertEqual(added.health_timeout_s, 45)

    def test_a_command_before_it_starts_is_set_shown_cleared_and_waits_for_deploy(self) -> None:
        d = self.client.deployments.create(url="https://github.com/acme/shop", start="npm start", port=3000, name="shop",
                                           before_start="npm run migrate")
        self.assertEqual(self.api.requests("POST", "/v1/deployments$")[-1].json()["before_start"], "npm run migrate")
        self.assertEqual(d.before_start, "npm run migrate")
        self.client.deployments.wait(d.id)
        # none, as each is made
        blog = self.client.deployments.create(url="https://github.com/acme/blog", start="npm start", port=3000, name="blog")
        self.assertNotIn("before_start", self.api.requests("POST", "/v1/deployments$")[-1].json())
        self.assertIsNone(blog.before_start)
        # changed, and cleared with "": sent as it is said
        self.assertEqual(self.client.deployments.update(d.id, before_start="./app migrate").before_start, "./app migrate")
        self.assertEqual(self.api.requests("PATCH", "/v1/deployments/" + d.id)[-1].json(), {"before_start": "./app migrate"})
        self.assertIsNone(self.client.deployments.update(d.id, before_start="").before_start)
        self.assertEqual(self.api.requests("PATCH", "/v1/deployments/" + d.id)[-1].json(), {"before_start": ""})
        self.assertIsNone(self.client.deployments.get(d.id).before_start)
        # refused as the API refuses it
        with self.assertRaises(BadRequestError) as told:
            self.client.deployments.update(d.id, before_start="x" * 4097)
        self.assertEqual(told.exception.detail, "before_start is a command of at most 4096 bytes")
        # kept for Deploy, in words that never say it, and applied by it; and cleared so
        p = d.deploy_project or ""
        waiting = self.client.deployments.stage(p, d.id, before_start="./app migrate")
        self.assertEqual(self.api.requests("PATCH", "/v1/deploy/projects/[^/]+/services/")[-1].json(), {"before_start": "./app migrate"})
        self.assertEqual([(c.field, c.after, c.words) for c in waiting], [("before_start", "./app migrate", "Command before it starts: none → set")])
        self.assertIsNone(self.client.deployments.get(d.id).before_start)
        self.client.deployments.apply(p)
        self.assertEqual(self.client.deployments.wait(d.id).before_start, "./app migrate")
        self.assertEqual([c.words for c in self.client.deployments.stage(p, d.id, before_start="")], ["Command before it starts: set → none"])
        self.assertEqual(self.api.requests("PATCH", "/v1/deploy/projects/[^/]+/services/")[-1].json(), {"before_start": ""})
        # a service added with one
        added = self.client.deployments.add_service(p, url="https://github.com/acme/api", name="api", start="./api", port=8080,
                                                    before_start="./api migrate")
        self.assertEqual(self.api.requests("POST", "/v1/deploy/projects/[^/]+/services$")[-1].json()["before_start"], "./api migrate")
        self.assertEqual(added.before_start, "./api migrate")

    def test_what_a_deployment_can_reach_is_said_changed_and_waits_for_deploy(self) -> None:
        d = self.client.deployments.create(url="https://github.com/acme/shop", start="npm start", port=3000, name="shop",
                                           reach=["api.example.com", "*.stripe.com"])
        self.assertEqual(self.api.requests("POST", "/v1/deployments$")[-1].json()["reach"],
                         {"to": "names", "names": ["api.example.com", "*.stripe.com"]})
        self.assertIsInstance(d.reach, DeployReach)
        self.assertEqual((d.reach.to, d.reach.names), ("names", ["api.example.com", "*.stripe.com"]))
        # one made without it reaches everything, as every deployment always could - and nothing is sent for it
        other = self.client.deployments.create(url="https://github.com/acme/other", start="npm start", port=3000)
        self.assertNotIn("reach", self.api.requests("POST", "/v1/deployments$")[-1].json())
        self.assertEqual((other.reach.to, other.reach.names), ("everything", []))
        changed = self.client.deployments.update(d.id, reach="nothing")
        self.assertEqual(self.api.requests("PATCH", "/v1/deployments/" + d.id)[-1].json(), {"reach": {"to": "nothing"}})
        self.assertEqual((changed.reach.to, changed.reach.names), ("nothing", []))
        self.client.deployments.wait(d.id)
        # through its project, it waits for Deploy as every setting does
        p = d.deploy_project or ""
        waiting = self.client.deployments.stage(p, d.id, reach=DeployReach(to="names", names=["example.com"]))
        self.assertEqual(self.api.requests("PATCH", "/v1/deploy/projects/[^/]+/services/")[-1].json(), {"reach": {"to": "names", "names": ["example.com"]}})
        self.assertEqual([(c.field, c.before, c.after) for c in waiting],
                         [("reach", {"to": "nothing", "names": []}, {"to": "names", "names": ["example.com"]})])
        self.assertEqual(self.client.deployments.get(d.id).reach.to, "nothing")
        self.client.deployments.apply(p)
        self.assertEqual(self.client.deployments.wait(d.id).reach.names, ["example.com"])
        self.client.deployments.update(d.id, reach="everything")
        self.assertEqual(self.api.requests("PATCH", "/v1/deployments/" + d.id)[-1].json(), {"reach": {"to": "everything"}})
        # what the library takes, before anything is asked: everything, nothing, or a list of names
        for bad in ("some", "example.com", [], "", [3]):
            with self.assertRaises((ValueError, TypeError)):
                self.client.deployments.update(d.id, reach=bad)  # type: ignore[arg-type]
        self.assertEqual(len(self.api.requests("PATCH", "/v1/deployments/" + d.id)), 2)

    def test_the_most_a_request_to_its_address_may_carry_is_set_waits_for_deploy_and_is_turned_off(self) -> None:
        d = self.client.deployments.create(url="https://github.com/acme/shop", start="npm start", port=3000, name="shop", upload_limit_mb=25)
        self.assertEqual(self.api.requests("POST", "/v1/deployments$")[-1].json()["upload_limit_mb"], 25)
        self.assertEqual(d.upload_limit_mb, 25)
        # one made without it has none but the 512 MB every request has - and nothing is sent for it
        other = self.client.deployments.create(url="https://github.com/acme/other", start="npm start", port=3000)
        self.assertNotIn("upload_limit_mb", self.api.requests("POST", "/v1/deployments$")[-1].json())
        self.assertEqual(other.upload_limit_mb, 0)
        # changed at once; 0 is sent, as it is what turns it off
        self.assertEqual(self.client.deployments.update(d.id, upload_limit_mb=10).upload_limit_mb, 10)
        self.assertEqual(self.api.requests("PATCH", "/v1/deployments/" + d.id)[-1].json(), {"upload_limit_mb": 10})
        self.assertEqual(self.client.deployments.update(d.id, upload_limit_mb=0).upload_limit_mb, 0)
        self.assertEqual(self.api.requests("PATCH", "/v1/deployments/" + d.id)[-1].json(), {"upload_limit_mb": 0})
        self.client.deployments.wait(d.id)
        # through its project, it waits for Deploy as every setting does
        p = d.deploy_project or ""
        waiting = self.client.deployments.stage(p, d.id, upload_limit_mb=5)
        self.assertEqual(self.api.requests("PATCH", "/v1/deploy/projects/[^/]+/services/")[-1].json(), {"upload_limit_mb": 5})
        self.assertEqual([(c.field, c.before, c.after) for c in waiting], [("upload_limit_mb", 0, 5)])
        self.assertEqual(self.client.deployments.get(d.id).upload_limit_mb, 0)
        self.client.deployments.apply(p)
        self.assertEqual(self.client.deployments.wait(d.id).upload_limit_mb, 5)
        # a service added with one; a worker has no web address, and the API refuses one for it
        added = self.client.deployments.add_service(p, url="https://github.com/acme/api", start="./api", port=8080, name="api", upload_limit_mb=2)
        self.assertEqual(self.api.requests("POST", "/v1/deploy/projects/[^/]+/services$")[-1].json()["upload_limit_mb"], 2)
        self.assertEqual(added.upload_limit_mb, 2)
        with self.assertRaises(BadRequestError) as told:
            self.client.deployments.create(url="https://github.com/acme/w", start="./w", runs_as="worker", upload_limit_mb=5)
        self.assertIn("has no web address: leave upload_limit_mb out", str(told.exception))
        # what the library takes, before anything is asked, in the API's own words: a whole number from 0 to 512
        asked = len(self.api.seen)
        for bad in (513, -1, 1.5, "5", True):
            for call in (lambda: self.client.deployments.update(d.id, upload_limit_mb=bad),  # type: ignore[arg-type]
                         lambda: self.client.deployments.stage(p, d.id, upload_limit_mb=bad),  # type: ignore[arg-type]
                         lambda: self.client.deployments.create(url="https://github.com/acme/x", start="x", port=1, upload_limit_mb=bad),  # type: ignore[arg-type]
                         lambda: self.client.deployments.add_service(p, url="https://github.com/acme/x", start="x", port=1, upload_limit_mb=bad)):  # type: ignore[arg-type]
                with self.assertRaises(ValueError) as said:
                    call()
                self.assertEqual(str(said.exception), "upload_limit_mb is a whole number of MB from 1 to 512, or 0 for none but the 512 MB every request has")
        self.assertEqual(len(self.api.seen), asked)
        self.assertEqual(self.client.deployments.update(d.id, upload_limit_mb=512).upload_limit_mb, 512)

    def test_watch_paths_are_set_cleared_and_wait_for_deploy(self) -> None:
        d = self.client.deployments.create(connection="code_1", repo="acme/shop", start="npm start", port=3000, name="shop",
                                           watch=["api/**", "!**/*.md"])
        self.assertEqual(self.api.requests("POST", "/v1/deployments$")[-1].json()["watch"], ["api/**", "!**/*.md"])
        self.assertEqual(d.watch, ["api/**", "!**/*.md"])
        # one made without has none, every push deploying it as before - and nothing is sent for it
        other = self.client.deployments.create(url="https://github.com/acme/other", start="npm start", port=3000)
        self.assertNotIn("watch", self.api.requests("POST", "/v1/deployments$")[-1].json())
        self.assertEqual(other.watch, [])
        # changed at once, in place of those it has; an empty list for every push
        changed = self.client.deployments.update(d.id, watch=("/shared/**", "api/**"))
        self.assertEqual(self.api.requests("PATCH", "/v1/deployments/" + d.id)[-1].json(), {"watch": ["/shared/**", "api/**"]})
        self.assertEqual(changed.watch, ["/shared/**", "api/**"])
        self.assertEqual(self.client.deployments.update(d.id, watch=[]).watch, [])
        self.assertEqual(self.api.requests("PATCH", "/v1/deployments/" + d.id)[-1].json(), {"watch": []})
        self.client.deployments.wait(d.id)
        # through its project, it waits for Deploy as every setting does
        p = d.deploy_project or ""
        waiting = self.client.deployments.stage(p, d.id, watch=["api/**"])
        self.assertEqual(self.api.requests("PATCH", "/v1/deploy/projects/[^/]+/services/")[-1].json(), {"watch": ["api/**"]})
        self.assertEqual([(c.field, c.before, c.after, c.words) for c in waiting], [("watch", [], ["api/**"], "Watch paths: every file → 1 pattern")])
        self.assertEqual(self.client.deployments.get(d.id).watch, [])
        self.client.deployments.apply(p)
        self.assertEqual(self.client.deployments.wait(d.id).watch, ["api/**"])
        # a service added with its own, from its folder
        web = self.client.deployments.add_service(p, connection="code_1", repo="acme/shop", root="apps/web", start="npm start", port=3001, name="web",
                                                  watch=["src/**"])
        self.assertEqual(self.api.requests("POST", "/v1/deploy/projects/[^/]+/services$")[-1].json()["watch"], ["src/**"])
        self.assertEqual(web.watch, ["src/**"])
        # what the API refuses, in its words
        with self.assertRaises(BadRequestError) as refused:
            self.client.deployments.update(d.id, watch=["api/**", "!"])
        self.assertIn("! alone leaves out nothing", str(refused.exception))
        # what the library takes, before anything is asked: a list of patterns, never one alone
        asked = len(self.api.requests("PATCH", "/v1/deployments/" + d.id))
        for bad in ("api/**", [3], b"api/**"):
            with self.assertRaises(TypeError):
                self.client.deployments.update(d.id, watch=bad)  # type: ignore[arg-type]
        self.assertEqual(len(self.api.requests("PATCH", "/v1/deployments/" + d.id)), asked)

    def test_a_disk_is_given_read_changed_and_its_files_deleted_only_with_its_name(self) -> None:
        d = self.client.deployments.create(url="https://github.com/acme/db", start="./db", port=3306, name="db", disk={"path": "/var/lib/mysql"})
        self.assertEqual(self.api.requests("POST", "/v1/deployments$")[-1].json()["disk"], {"path": "/var/lib/mysql"})
        self.assertIsInstance(d.disk, DeployDisk)
        self.assertEqual((d.disk.path, d.disk.size_gb, d.disk.used_bytes, d.disk.full) if d.disk else None, ("/var/lib/mysql", 5, None, False))
        # one at /data, of 5 GB, as nothing else is said; none where none is asked for - and nothing sent for it
        other = self.client.deployments.create(url="https://github.com/acme/app", start="./app", port=8080, name="app", disk=True)
        self.assertEqual(self.api.requests("POST", "/v1/deployments$")[-1].json()["disk"], {})
        none = self.client.deployments.create(url="https://github.com/acme/web", start="./web", port=8080, name="web")
        self.assertNotIn("disk", self.api.requests("POST", "/v1/deployments$")[-1].json())
        self.assertIsNone(none.disk)
        p = d.deploy_project or ""
        seen = self.client.deployments.disk(p, d.id)
        self.assertEqual((seen.path, seen.used_bytes, seen.measured_at), ("/var/lib/mysql", 4096, "2026-10-23T07:10:00Z"))
        changed = self.client.deployments.set_disk(p, d.id, size_gb=2)
        self.assertEqual(self.api.requests("PUT", "/disk$")[-1].json(), {"size_gb": 2})
        self.assertEqual((changed.path, changed.size_gb), ("/var/lib/mysql", 2))
        added = self.client.deployments.set_disk(none.deploy_project or "", none.id)
        self.assertEqual((self.api.requests("PUT", "/disk$")[-1].json(), added.path, added.size_gb), ({}, "/data", 5))
        with self.assertRaises(BadRequestError):
            self.client.deployments.set_disk(p, d.id, size_gb=11)
        # its files go only with its name: its removal's, its deletion's
        with self.assertRaises(ValueError):
            self.client.deployments.remove_disk(p, d.id, confirm="")
        with self.assertRaises(BadRequestError):
            self.client.deployments.remove_disk(p, d.id, confirm="Db")
        gone = self.client.deployments.remove_disk(p, d.id, confirm="db")
        self.assertEqual(self.api.requests("DELETE", "/disk$")[-1].query, {"confirm": ["db"]})
        self.assertEqual((gone.path, gone.applied), ("/var/lib/mysql", True))
        with self.assertRaises(NotFoundError):
            self.client.deployments.disk(p, d.id)
        self.assertIsNone(self.client.deployments.get(d.id).disk)
        with self.assertRaises(BadRequestError):
            self.client.deployments.delete(other.id)
        self.client.deployments.delete(other.id, confirm="app")
        self.assertEqual(self.api.requests("DELETE", "/v1/deployments/" + other.id)[-1].query, {"confirm": ["app"]})
        # what the library takes, before anything is asked
        for bad in ("/data", {"path": "/data", "size": 2}):
            with self.assertRaises((ValueError, TypeError)):
                self.client.deployments.create(url="https://github.com/acme/x", start="x", port=1, disk=bad)  # type: ignore[arg-type]

    def test_each_service_added_to_a_project_says_what_it_can_reach(self) -> None:
        p = self.client.deployments.create_project("stack")
        queue = self.client.deployments.add_service(p.id, url="https://github.com/acme/queue", start="python3 worker.py", name="queue", kind="worker",
                                                    reach=["api.example.com"])
        self.assertEqual(self.api.requests("POST", "/v1/deploy/projects/[^/]+/services$")[-1].json()["reach"],
                         {"to": "names", "names": ["api.example.com"]})
        self.assertEqual((queue.reach.to, queue.reach.names), ("names", ["api.example.com"]))
        # beside it, one that waits for Deploy keeps its own
        report = self.client.deployments.add_service(p.id, url="https://github.com/acme/report", start="python3 report.py", name="report", kind="job",
                                                     reach="nothing")
        self.assertEqual(self.api.requests("POST", "/v1/deploy/projects/[^/]+/services$")[-1].json()["reach"], {"to": "nothing"})
        self.assertEqual((report.state, report.reach.to), ("waiting_for_deploy", "nothing"))
        # one added without it reaches everything - and nothing is sent for it
        web = self.client.deployments.add_service(p.id, url="https://github.com/acme/web", start="npm start", port=3000, name="web")
        self.assertNotIn("reach", self.api.requests("POST", "/v1/deploy/projects/[^/]+/services$")[-1].json())
        self.assertEqual(web.reach.to, "everything")
        # what the library takes, before anything is asked
        for bad in ("some", "example.com", [], "", [3]):
            with self.assertRaises((ValueError, TypeError)):
                self.client.deployments.add_service(p.id, url="https://github.com/acme/x", start="x", name="x", kind="worker", reach=bad)  # type: ignore[arg-type]
        self.assertEqual(len(self.api.requests("POST", "/v1/deploy/projects/[^/]+/services$")), 3)

    def test_a_template_is_deployed_by_its_id_and_the_templates_are_listed(self) -> None:
        templates = self.client.deployments.templates()
        self.assertTrue(all(isinstance(t, DeployTemplate) for t in templates))
        nextjs, stack, mysql = templates
        self.assertEqual((nextjs.id, nextjs.category, nextjs.available, nextjs.framework, nextjs.runtime, nextjs.port, nextjs.default_name, nextjs.kinds),
                         ("nextjs", "Frontend", True, "next", "node", 3000, "next-app", ["web"]))
        self.assertEqual((nextjs.services, mysql.services), ([], []))
        # the block of a project each can be made as: none for one of several services
        self.assertEqual((nextjs.block, stack.block, mysql.block), ("frontend", None, "database"))
        self.assertEqual((mysql.available, mysql.opens_later, mysql.build, mysql.port, mysql.files), (False, "Needs a private network between services", None, None, []))
        # one of several services says each, and makes a project, never one deployment
        self.assertEqual((stack.id, stack.available, stack.framework, stack.start, stack.port, stack.default_name, stack.files, [s.name for s in stack.services]),
                         ("next-go-api", True, None, None, None, None, [], ["web", "api"]))
        with self.assertRaises(BadRequestError) as told:
            self.client.deployments.create(template="next-go-api")
        self.assertEqual(told.exception.detail, "Next.js + Go API is a project of several services: make a project from it (POST /v1/deploy/projects)")
        # its id alone: no source, command or port the template says
        d = self.client.deployments.create(template="nextjs")
        self.assertEqual(self.api.requests("POST", "/v1/deployments$")[-1].json(), {"template": "nextjs"})
        self.assertEqual((d.template, d.framework, d.source.kind, d.state, d.name), ("nextjs", "next", "upload", "building", "next-app"))
        self.assertEqual(self.client.deployments.wait(d.id).state, "live")
        self.client.deployments.create(template="nextjs", name="shop", port=8080)
        self.assertEqual(self.api.requests("POST", "/v1/deployments$")[-1].json(), {"name": "shop", "template": "nextjs", "port": 8080})
        with self.assertRaises(BadRequestError) as told:
            self.client.deployments.create(template="mysql")
        self.assertEqual(told.exception.detail, "MySQL opens later: it needs a private network between services.")
        # and a guess says what code is built with
        self.api.deploy_guess["framework"] = "next"
        self.assertEqual(self.client.deployments.detect(url="https://github.com/acme/shop").framework, "next")

    def test_its_metrics_are_asked_for_their_range_and_read_whole(self) -> None:
        d = self.client.deployments.create(url="https://github.com/acme/shop", start="npm start", port=3000, name="shop")
        m = self.client.deployments.metrics(d.id, range="24h")
        self.assertIsInstance(m, DeployMetrics)
        self.assertEqual(self.api.requests("GET", "/v1/deployments/[^/]+/metrics$")[-1].query, {"range": ["24h"]})
        self.assertEqual((m.range, m.step_s, m.services, len(m.points)), ("24h", 900, [d.id], 96))
        self.assertIsInstance(m.points[0], DeployMetricsPoint)
        # (a step before the first minute counted says nothing; one after it with no request says 0)
        before, quiet, last = m.points[0], m.points[-2], m.points[-1]
        self.assertEqual((before.requests, before.p95_ms, quiet.requests, quiet.p95_ms), (None, None, 0, None))
        self.assertEqual((last.requests, last.errors, last.refused, last.p50_ms, last.p90_ms, last.p95_ms, last.p99_ms, last.bytes_out, last.bytes_in),
                         (12, 1, 1, 13.5, 27.0, 39.0, 88.0, 5300, 2100))
        # its CPU, memory and files, the limit of its size, its disk's size and the share busy is said from
        self.assertEqual((last.cpu_percent, last.memory_mb, last.disk_mb, before.cpu_percent, before.memory_mb, before.disk_mb),
                         (34.5, 610.0, 120.5, None, None, None))
        self.assertEqual((m.memory_limit_mb, m.disk_size_gb, m.busy_above_percent), (4096, None, 85))
        self.assertEqual(m.kept_since, quiet.at)
        self.client.deployments.metrics(d.id)
        self.assertEqual(self.api.requests("GET", "/v1/deployments/[^/]+/metrics$")[-1].query, {})
        p = self.client.deployments.project_metrics(d.deploy_project or "", range="7d", service=d.id)
        self.assertEqual((p.step_s, len(p.points), p.services), (3600, 168, [d.id]))
        self.assertEqual(self.api.requests("GET", "/v1/deploy/projects/[^/]+/metrics$")[-1].query, {"range": ["7d"], "service": [d.id]})
        with self.assertRaises(NotFoundError):
            self.client.deployments.project_metrics(d.deploy_project or "", service="dep_01jb2xk3n4p5q6r7s8t9v0w1x2")
        every = self.client.deployments.project_metrics(d.deploy_project or "", service="all")
        self.assertEqual((every.services, self.api.requests("GET", "/v1/deploy/projects/[^/]+/metrics$")[-1].query), ([d.id], {"service": ["all"]}))
        self.assertIsNone(self.client.deployments.get(d.id).busy)
        busy = Deployment.from_dict({**self.api.deployments[0], "busy": {"cpu_percent": 94, "minutes": 6, "slower": 4}}).busy
        self.assertEqual((busy.cpu_percent, busy.minutes, busy.slower) if busy else None, (94.0, 6, 4.0))
        with self.assertRaises(ValueError):
            self.client.deployments.metrics("")

    def test_variables_wait_for_deploy_and_a_secret_is_named_never_sent(self) -> None:
        d = self.client.deployments.create(url="https://github.com/acme/shop", start="npm start", port=3000, name="shop")
        self.client.deployments.wait(d.id)
        p = d.deploy_project or ""
        self.assertEqual(self.client.deployments.variables(p), [])
        # added: a change that waits, its value as it is
        waiting = self.client.deployments.add_variable(p, "LOG_LEVEL", value="debug", used_by=[d.id])
        self.assertEqual(self.api.requests("POST", "/v1/deploy/projects/[^/]+/vars$")[-1].json(), {"name": "LOG_LEVEL", "value": "debug", "used_by": [d.id]})
        self.assertIsInstance(waiting[0], DeployChange)
        self.assertEqual((waiting[0].kind, waiting[0].field, waiting[0].before, waiting[0].after, waiting[0].state),
                         ("var", "LOG_LEVEL", None, {"value": "debug"}, "waiting"))
        # a secret by its name alone: no value goes out, and none comes back
        self.client.secrets.set("STRIPE_KEY", "sk_live_never_in_a_variable")
        self.client.deployments.add_variable(p, "STRIPE_KEY", from_secrets=True, used_by=[d.id])
        self.assertEqual(self.api.requests("POST", "/v1/deploy/projects/[^/]+/vars$")[-1].json(), {"name": "STRIPE_KEY", "from_secrets": True, "used_by": [d.id]})
        listed = {v.name: v for v in self.client.deployments.variables(p, d.environment)}
        self.assertEqual(self.api.requests("GET", "/v1/deploy/projects/[^/]+/vars$")[-1].query, {"environment": [d.environment]})
        level, key = listed["LOG_LEVEL"], listed["STRIPE_KEY"]
        self.assertIsInstance(level, DeployVar)
        self.assertIsInstance(level.change, DeployVarChange)
        self.assertIsInstance(level.changed_by, DeployVarBy)
        self.assertEqual((level.value, level.secret, level.used_by, level.change.kind if level.change else None, level.changed_by.you if level.changed_by else None),
                         ("debug", False, [d.id], "add", True))
        self.assertEqual((key.value, key.secret, key.from_secrets, key.set_by), (None, True, True, None))
        self.assertNotIn("sk_live_never_in_a_variable", json.dumps([v.raw for v in listed.values()]))
        # changed, and removed - one only waiting to be added is let go at once
        self.client.deployments.change_variable(p, "LOG_LEVEL", value="info")
        self.assertEqual(self.api.requests("PATCH", "/v1/deploy/projects/[^/]+/vars/LOG_LEVEL$")[-1].json(), {"value": "info"})
        self.assertEqual(self.client.deployments.remove_variable(p, "STRIPE_KEY"), [])
        self.assertEqual([v.value for v in self.client.deployments.variables(p)], ["info"])
        # nothing changes before Deploy; applied, the deployment gets it
        self.client.deployments.apply(p)
        self.client.deployments.wait(d.id)
        live = self.client.deployments.variables(p)
        self.assertEqual([(v.name, v.value, v.change) for v in live], [("LOG_LEVEL", "info", None)])
        removed = self.client.deployments.remove_variable(p, "LOG_LEVEL", deployment_id=d.id, environment=d.environment)
        self.assertEqual(self.api.requests("DELETE", "/v1/deploy/projects/[^/]+/vars/LOG_LEVEL$")[-1].query,
                         {"environment": [d.environment], "service": [d.id]})
        self.assertEqual([(c.kind, c.before, c.after) for c in removed], [("var", {"value": "info"}, None)])
        self.assertEqual([v.change.kind if v.change else None for v in self.client.deployments.variables(p)], ["remove"])
        for bad in (lambda: self.client.deployments.variables(""), lambda: self.client.deployments.add_variable(p, "lower", value="x", used_by=[d.id]),
                    lambda: self.client.deployments.change_variable(p, "9LIVES", value="x"), lambda: self.client.deployments.remove_variable(p, "")):
            with self.assertRaises(ValueError):
                bad()
        with self.assertRaises(TypeError):
            self.client.deployments.add_variable(p, "API_URL", value="x", used_by=d.id)

    def test_a_service_is_added_to_a_project_and_the_first_is_deployed_at_once(self) -> None:
        p = self.client.deployments.create_project("shop", place="helsinki")
        env = p.environments[0].id
        web = self.client.deployments.add_service(p.id, connection="code_1", repo="acme/shop", root="apps/web", branch="main", build="npm ci",
                                                  start="npm start", port=3000, name="web", kind="app", cpus=4, region="helsinki", secrets=["API_KEY"],
                                                  keep_awake=True, health_path="/health", push_deploys=False, previews=True, previews_get_secrets=False,
                                                  environment=env)
        seen = self.api.requests("POST", "/v1/deploy/projects/[^/]+/services$")[-1]
        self.assertEqual(seen.path, "/v1/deploy/projects/{}/services".format(p.id))
        self.assertEqual(seen.json(), {"name": "web", "kind": "app", "source": {"connection": "code_1", "repo": "acme/shop"}, "root": "apps/web",
                                       "branch": "main", "build": "npm ci", "start": "npm start", "port": 3000, "cpus": 4, "region": "helsinki",
                                       "secrets": ["API_KEY"], "keep_awake": True, "health_path": "/health", "push_deploys": False, "previews": True,
                                       "previews_get_secrets": False, "environment": env})
        self.assertTrue(seen.headers.get("idempotency-key"))
        self.assertIsInstance(web, Deployment)
        self.assertEqual(web.last_response.status if web.last_response else None, 201)
        # (the first of its Production: deployed at once, in its project's team and place, and reached at its project's address)
        self.assertEqual((web.deploy_project, web.environment, web.project, web.region, web.root, web.state, web.run.why if web.run else None),
                         (p.id, env, p.project, "helsinki", "apps/web", "building", "first"))
        self.assertEqual(self.client.deployments.wait(web.id).url, "https://shop.run.wheelmachine.ai")
        self.assertEqual(self.client.deployments.changes(p.id), [])
        # a key given is the key sent
        self.client.deployments.add_service(p.id, url="https://github.com/acme/api", start="./app", port=8080, name="api", idempotency_key="add-api-1")
        self.assertEqual(self.api.requests("POST", "/services$")[-1].headers["idempotency-key"], "add-api-1")
        with self.assertRaises(ValueError):
            self.client.deployments.add_service("", url="https://github.com/acme/x", start="x", port=1)
        with self.assertRaises(ValueError):
            self.client.deployments.add_service(p.id, url="https://github.com/acme/x", start="x", port=0)

    def test_a_service_added_beside_others_waits_for_deploy_and_goes_with_its_change(self) -> None:
        p = self.client.deployments.create_project("shop")
        web = self.client.deployments.add_service(p.id, url="https://github.com/acme/web", start="npm start", port=3000, name="web")
        self.client.deployments.wait(web.id)
        api = self.client.deployments.add_service(p.id, connection="code_1", repo="acme/shop", root="services/api", start="./app", port=8080, name="api")
        # nothing of it runs until Deploy: it waits, with the change that adds it
        self.assertEqual((api.state, api.run, api.root, api.url), ("waiting_for_deploy", None, "services/api", None))
        added = self.client.deployments.changes(p.id)
        self.assertEqual([(c.kind, c.service, c.field, c.before, c.after, c.words, c.state, c.run) for c in added],
                         [("add", api.id, None, None, None, "api is added", "waiting", None)])
        with self.assertRaises(ConflictError) as told:
            self.client.deployments.redeploy(api.id)
        self.assertEqual(told.exception.detail, "it is added with the next Deploy: press Deploy")
        whole = self.client.deployments.project(p.id)
        self.assertEqual(([s.id for s in whole.services], [i.service for i in whole.instances], whole.state, whole.url),
                         ([web.id, api.id], [web.id], "live", "https://shop.run.wheelmachine.ai"))
        self.assertEqual([(s.name, s.state) for s in self.client.deployments.projects()[0].services], [("web", "live"), ("api", "waiting_for_deploy")])
        # Deploy begins its first run; live, it is reached at its own name and its project's
        done = self.client.deployments.apply(p.id)
        self.assertEqual([(s.service, s.state, s.changes) for s in done.services], [(api.id, "deploying", [added[0].id])])
        first = self.client.deployments.get(api.id)
        self.assertEqual((first.state, first.run.why if first.run else None), ("building", "first"))
        self.assertEqual(self.client.deployments.wait(api.id).url, "https://api-shop.run.wheelmachine.ai")
        self.assertEqual(self.client.deployments.changes(p.id), [])
        # two services of a project are never called alike
        with self.assertRaises(ConflictError) as told:
            self.client.deployments.add_service(p.id, url="https://github.com/acme/other", start="x", port=1, name="api")
        self.assertEqual(told.exception.detail, "This project has a service called api already: give it another name.")
        # one of files gets them once Deploy has begun its first run; its change discarded, it is deleted, never having run
        docs = self.client.deployments.add_service(p.id, upload=True, start="npx serve", port=3000, name="docs")
        self.assertEqual(self.api.requests("POST", "/services$")[-1].json(), {"name": "docs", "source": {"upload": True}, "start": "npx serve", "port": 3000})
        packed = io.BytesIO()
        with tarfile.open(fileobj=packed, mode="w") as archive:
            info = tarfile.TarInfo("index.html")
            info.size = 2
            archive.addfile(info, io.BytesIO(b"hi"))
        with self.assertRaises(ConflictError) as told:
            self.client.deployments.send_files(docs.id, packed.getvalue())
        self.assertEqual(told.exception.detail, "it is added with the next Deploy: press Deploy, then send its files")
        self.client.deployments.discard(p.id, self.client.deployments.changes(p.id)[0].id)
        with self.assertRaises(NotFoundError):
            self.client.deployments.get(docs.id)
        self.assertEqual(([s.name for s in self.client.deployments.project(p.id).services], self.client.deployments.changes(p.id)), (["web", "api"], []))

    def test_a_service_that_cannot_be_added_says_why(self) -> None:
        p = self.client.deployments.create_project("shop", place="helsinki")
        repo: Dict[str, Any] = {"url": "https://github.com/acme/shop", "start": "npm start", "port": 3000}
        for asked, words in (({"kind": "worker"}, "a worker has no web address: leave port out"),
                             ({"kind": "cron"}, "kind is app, worker or job"),
                             ({"environment": "den_" + "0" * 26}, "a service is added to Production: leave environment out"),
                             ({"region": "frankfurt"}, "a service runs where its project runs: leave region out"),
                             ({"root": "../web"}, "root is a folder of the repository, such as apps/web")):
            with self.assertRaises(BadRequestError, msg=str(asked)) as told:
                self.client.deployments.add_service(p.id, **repo, **asked)
            self.assertEqual(told.exception.detail, words)
        with self.assertRaises(BadRequestError) as told:
            self.client.deployments.add_service(p.id, upload=True, root="apps/web", start="x", port=1)
        self.assertEqual(told.exception.detail, "root is a folder of a repository: files and templates have none")
        with self.assertRaises(BadRequestError) as told:
            self.client.deployments.add_service(p.id, image="example/shop:1", root="apps/web")
        self.assertEqual(told.exception.detail, "root is a folder of a repository: an image has none")
        with self.assertRaises(BadRequestError) as told:
            self.client.deployments.add_service(p.id, template="next-go-api")
        self.assertEqual(told.exception.detail, "Next.js + Go API is a project of several services: make a project from it (POST /v1/deploy/projects)")
        with self.assertRaises(NotFoundError) as told:
            self.client.deployments.add_service("dpj_01jb2xk3n4p5q6r7s8t9v0w1x2", **repo)
        self.assertEqual(told.exception.detail, "no such deploy project")
        self.assertEqual(self.client.deployments.project(p.id).services, [])
        # a template of one service is added as one
        site = self.client.deployments.add_service(p.id, template="nextjs", name="site")
        self.assertEqual(self.api.requests("POST", "/services$")[-1].json(), {"name": "site", "template": "nextjs"})
        self.assertEqual((site.template, site.source.kind, site.state, site.root), ("nextjs", "upload", "building", None))

    def test_a_service_is_added_from_an_image_or_a_dockerfile_as_a_deployment_is(self) -> None:
        p = self.client.deployments.create_project("stack")
        web = self.client.deployments.add_service(p.id, image="registry.example.com/team/web:3", username="acme", password_secret="REGISTRY_TOKEN")
        self.assertEqual(self.api.requests("POST", "/services$")[-1].json(),
                         {"source": {"image": "registry.example.com/team/web:3", "username": "acme", "password_secret": "REGISTRY_TOKEN"}})
        self.assertEqual((web.source.kind, web.source.image, web.port_from_image), ("image", "registry.example.com/team/web:3", True))
        tool = self.client.deployments.add_service(p.id, url="https://github.com/acme/tool", dockerfile="Dockerfile", name="tool")
        self.assertEqual(self.api.requests("POST", "/services$")[-1].json(),
                         {"name": "tool", "source": {"url": "https://github.com/acme/tool"}, "dockerfile": "Dockerfile"})
        self.assertEqual((tool.dockerfile, tool.build), ("Dockerfile", ""))

    def test_a_worker_and_a_scheduled_job_are_added_as_services(self) -> None:
        p = self.client.deployments.create_project("shop")
        self.client.deployments.add_service(p.id, url="https://github.com/acme/shop", start="npm start", port=3000, name="web")
        job = self.client.deployments.add_service(p.id, url="https://github.com/acme/shop", start="python3 report.py", name="report", kind="job",
                                                  schedule="0 2 * * *", time_limit_s=600)
        self.assertEqual(self.api.requests("POST", "/services$")[-1].json(),
                         {"name": "report", "kind": "job", "source": {"url": "https://github.com/acme/shop"}, "start": "python3 report.py",
                          "schedule": "0 2 * * *", "time_limit_s": 600})
        self.assertEqual((job.runs_as, job.schedule, job.time_limit_s, job.state, job.url), ("job", "0 2 * * *", 600, "waiting_for_deploy", None))
        queue = self.client.deployments.add_service(p.id, url="https://github.com/acme/shop", start="python3 worker.py", name="queue", kind="worker")
        self.assertEqual((queue.runs_as, queue.keep_awake, queue.schedule, queue.time_limit_s), ("worker", True, None, None))
        # a template says how its service runs
        with self.assertRaises(BadRequestError) as told:
            self.client.deployments.add_service(p.id, template="nextjs", kind="job")
        self.assertEqual(told.exception.detail, "a template says how it runs: leave kind out")

    def test_a_service_whose_answer_was_lost_is_given_back_not_added_twice(self) -> None:
        p = self.client.deployments.create_project("shop")
        self.api.fault("POST", "/services$", drop="after")
        d = self.client.deployments.add_service(p.id, url="https://github.com/acme/shop", start="npm start", port=3000, name="web")
        keys = [s.headers.get("idempotency-key") for s in self.api.requests("POST", "/services$")]
        self.assertEqual(len(keys), 2)
        self.assertEqual(keys[0], keys[1])
        self.assertTrue(d.last_response.replayed if d.last_response else False)
        self.assertEqual([s.id for s in self.client.deployments.project(p.id).services], [d.id])

    def test_a_project_is_made_from_a_template_of_several_services_wired_to_each_other(self) -> None:
        p = self.client.deployments.create_project("stack", template="next-go-api")
        made = self.api.requests("POST", "/v1/deploy/projects$")[-1]
        self.assertEqual(made.json(), {"name": "stack", "template": "next-go-api"})
        self.assertTrue(made.headers.get("idempotency-key"))
        self.assertEqual(p.last_response.status if p.last_response else None, 201)
        # each of its services deployed at once, in the template's order
        web, api = p.services
        self.assertEqual([(s.name, s.template, s.framework, s.source.kind, s.state, s.run.why if s.run else None) for s in p.services],
                         [("web", "next-go-api/web", "next", "upload", "building", "first"), ("api", "next-go-api/api", "go", "upload", "building", "first")])
        self.assertEqual((p.state, p.address, [i.service for i in p.instances]), ("building", "https://stack.run.wheelmachine.ai", [web.id, api.id]))
        self.assertEqual([self.client.deployments.wait(s.id).url for s in p.services],
                         ["https://stack.run.wheelmachine.ai", "https://api-stack.run.wheelmachine.ai"])
        # wired: each names the other in its variables, shown as written and as each is resolved now
        wired = {v.name: (v.value, v.references, v.resolved, v.used_by) for v in self.client.deployments.variables(p.id)}
        self.assertEqual(wired, {"API_URL": ("${{api.ADDRESS}}", ["api.ADDRESS"], "https://api-stack.run.wheelmachine.ai", [web.id]),
                                 "WEB_ORIGIN": ("${{web.ADDRESS}}", ["web.ADDRESS"], "https://stack.run.wheelmachine.ai", [api.id])})
        self.assertEqual(self.client.deployments.changes(p.id), [])
        # a template that is not one, or opens later, is refused before anything is made
        for template, words in (("nope", "there is no template nope: GET /v1/deploy/templates lists them"),
                                ("mysql", "MySQL opens later: it needs a private network between services.")):
            with self.assertRaises(BadRequestError) as told:
                self.client.deployments.create_project("data", template=template)
            self.assertEqual(told.exception.detail, words)
        self.assertEqual([x.name for x in self.client.deployments.projects()], ["stack"])
        # a template of one makes a project of one
        one = self.client.deployments.create_project("site", template="nextjs")
        self.assertEqual([(s.name, s.template) for s in one.services], [("next-app", "nextjs")])

    def test_a_project_is_made_of_blocks_each_wired_to_the_others(self) -> None:
        blocks = [{"kind": "worker"}, {"kind": "frontend", "template": "nextjs", "instances": 2}, {"kind": "backend", "name": "core"}]
        p = self.client.deployments.create_project("shop", blocks=blocks)
        self.assertEqual(self.api.requests("POST", "/v1/deploy/projects$")[-1].json(), {"name": "shop", "blocks": blocks})
        # in the order blocks are made: the one from a template deployed at once, an empty one waiting for its code
        self.assertEqual([(s.name, s.runs_as, s.template, s.state, s.needs) for s in p.services],
                         [("web", "app", "nextjs", "building", None), ("core", "app", None, "waiting_for_code", "Send its files and it deploys them."),
                          ("worker", "worker", None, "waiting_for_code", "Send its files and it deploys them.")])
        web, core, worker = p.services
        self.assertEqual(([i.service for i in p.instances], p.address), ([web.id], "https://shop.run.wheelmachine.ai"))
        # wired by their addresses, by the names the blocks have
        wired = {v.name: (v.value, sorted(v.used_by)) for v in self.client.deployments.variables(p.id)}
        self.assertEqual(wired, {"API_URL": ("${{core.ADDRESS}}", sorted([web.id, worker.id])), "WEB_ORIGIN": ("${{web.ADDRESS}}", [core.id])})
        # an empty block's code comes as any files do, and it deploys them
        made = tempfile.TemporaryDirectory()
        self.addCleanup(made.cleanup)
        folder = Path(made.name) / "core"
        folder.mkdir()
        (folder / "package.json").write_text('{"scripts": {"start": "node server.js"}}')
        (folder / "server.js").write_text("// it listens on $PORT")
        sent = self.client.deployments.send_folder(core.id, folder)
        self.assertEqual((sent.state, sent.needs, sent.run.why if sent.run else None), ("building", None, "files"))
        # what a block cannot be is refused, before anything is made
        for asked, words in (([{"kind": "queue"}], "kind is frontend, backend, worker, job or database"),
                             ([{"kind": "frontend"}, {"kind": "frontend"}], "One block of each kind: frontend is given twice."),
                             ([{"kind": "backend", "template": "nextjs"}], "Next.js is a frontend template: choose a backend one, or leave template out for an empty backend."),
                             ([{"kind": "frontend", "template": "next-go-api"}], "Next.js + Go API is a whole project, not a block: give it as template, without blocks."),
                             ([{"kind": "database", "template": "mysql"}], "MySQL opens later: it needs a private network between services."),
                             ([{"kind": "database"}], "Database blocks open later: they need a private network between services."),
                             ([{"kind": "backend", "instances": 2}], "An empty block runs one instance until its code is live: leave instances out.")):
            with self.assertRaises(BadRequestError) as told:
                self.client.deployments.create_project("data", blocks=asked)
            self.assertEqual(told.exception.detail, words)
        with self.assertRaises(BadRequestError) as told:
            self.client.deployments.create_project("data", template="nextjs", blocks=[{"kind": "worker"}])
        self.assertEqual(told.exception.detail, "Give blocks or a template, not both.")
        self.assertEqual([x.name for x in self.client.deployments.projects()], ["shop"])

    def test_a_project_is_put_on_github_a_folder_for_each_service(self) -> None:
        p = self.client.deployments.create_project("shop", blocks=[{"kind": "frontend", "template": "nextjs"}, {"kind": "backend"}])
        moved = self.client.deployments.put_on_github(p.id)
        self.assertEqual(self.api.requests("POST", "/github$")[-1].json(), {})
        self.assertEqual([(s.name, s.source.kind, s.source.repo, s.root, s.push_deploys, s.needs) for s in moved.services],
                         [("web", "repo", "acme/shop", "web", True, None),
                          ("api", "repo", "acme/shop", "api", True, "Push its code to api/ of acme/shop and it deploys it.")])
        # once on GitHub, never again: in the API's words
        with self.assertRaises(ConflictError) as told:
            self.client.deployments.put_on_github(p.id)
        self.assertEqual(told.exception.detail, "web deploys from a repository already: a project goes on GitHub from its files and templates.")
        # its name, its connection and whether it is private, as asked
        blog = self.client.deployments.create_project("blog", blocks=[{"kind": "frontend", "template": "nextjs"}])
        self.client.deployments.put_on_github(blog.id, connection="code_1", name="my-blog", private=False)
        self.assertEqual(self.api.requests("POST", "/github$")[-1].json(), {"connection": "code_1", "name": "my-blog", "private": False})
        sizes = self.client.sizes()
        self.assertEqual((sizes.deploy_github.open, sizes.deploy_github.opens_later) if sizes.deploy_github else None, (True, None))
        self.api.github_later = True
        sizes = self.client.sizes()
        self.assertEqual((sizes.deploy_github.open, sizes.deploy_github.opens_later) if sizes.deploy_github else None, (False, "Opens later"))
        docs = self.client.deployments.create_project("docs", blocks=[{"kind": "frontend", "template": "nextjs"}])
        with self.assertRaises(ConflictError) as told:
            self.client.deployments.put_on_github(docs.id)
        self.assertEqual(told.exception.detail, "Putting a project on GitHub opens later: until then its services take their code as files.")

    def test_a_variable_names_another_service_and_is_shown_resolved(self) -> None:
        p = self.client.deployments.create_project("shop")
        web = self.client.deployments.add_service(p.id, url="https://github.com/acme/web", start="npm start", port=3000, name="web")
        self.client.deployments.wait(web.id)
        api = self.client.deployments.add_service(p.id, url="https://github.com/acme/api", start="./app", port=8080, name="api")
        self.client.deployments.apply(p.id)
        self.client.deployments.wait(api.id)
        self.client.deployments.add_variable(p.id, "LOG_LEVEL", value="debug", used_by=[api.id])
        value = "${{api.ADDRESS}}/v1?port=${{ api.PORT }}&log=${{api.LOG_LEVEL}}"
        self.client.deployments.add_variable(p.id, "API_URL", value=value, used_by=[web.id])
        self.assertEqual(self.api.requests("POST", "/vars$")[-1].json()["value"], value)
        rows = {v.name: v for v in self.client.deployments.variables(p.id)}
        self.assertEqual((rows["API_URL"].value, rows["API_URL"].references, rows["API_URL"].resolved),
                         (value, ["api.ADDRESS", "api.PORT", "api.LOG_LEVEL"], "https://api-shop.run.wheelmachine.ai/v1?port=8080&log=debug"))
        self.assertEqual((rows["LOG_LEVEL"].references, rows["LOG_LEVEL"].resolved), ([], None))
        # what cannot be resolved is refused as it is staged, in words to show as they are
        self.client.secrets.set("DB_PASS", "not-a-real-one")
        self.client.deployments.add_variable(p.id, "DB_PASS", from_secrets=True, used_by=[api.id])
        for asked, words in (("${{nope.ADDRESS}}", "no service of this environment is called nope"),
                             ("${{api.NOPE}}", "api has no variable NOPE"),
                             ("${{api.DB_PASS}}", "DB_PASS of api is a secret, and a secret is never passed on: give it to this service from Secrets"),
                             ("${{api.PRIVATE_ADDRESS}}", "a service's private address is not given: use ${{api.ADDRESS}}"),
                             ("${{api}}", "${{api}} names a service and one of its variables, such as ${{api.ADDRESS}}"),
                             ("${{api.ADDRESS", "a reference ends with }}, such as ${{api.ADDRESS}}")):
            with self.assertRaises(BadRequestError, msg=asked) as told:
                self.client.deployments.add_variable(p.id, "OTHER", value=asked, used_by=[web.id])
            self.assertEqual(told.exception.detail, words)
        # and one that would lead back to itself
        self.client.deployments.add_variable(p.id, "B", value="plain", used_by=[api.id])
        self.client.deployments.add_variable(p.id, "A", value="${{api.B}}", used_by=[web.id])
        with self.assertRaises(BadRequestError) as told:
            self.client.deployments.change_variable(p.id, "B", value="${{web.A}}")
        self.assertEqual(told.exception.detail, "B would refer back to itself: api.B → web.A → api.B")
        self.assertNotIn("OTHER", [v.name for v in self.client.deployments.variables(p.id)])

    def test_what_several_services_say_is_read_from_a_whole_answer(self) -> None:
        by = {"kind": "person", "id": "acc_01jb2xk3n4p5q6r7s8t9v0w1x2", "name": "Ana Lima", "handle": "ana-lima", "logo": None}
        service = Deployment.from_dict({
            "object": "deployment", "id": "dep_01jb2xk3n4p5q6r7s8t9v0w1x3", "name": "api", "project": "prj_01jb2xk3n4p5q6r7s8t9v0w1x2", "held_by": None,
            "deploy_project": "dpj_01jb2xk3n4p5q6r7s8t9v0w1x2", "environment": "den_01jb2xk3n4p5q6r7s8t9v0w1x2", "kind": "production", "parent": None,
            "pull_request": None, "source": {"kind": "repo", "provider": "github", "connection": "code_01jb2xk3n4p5q6r7s8t9v0w1x2", "host": "github.com",
                                             "repo": "acme/shop", "url": None},
            "template": None, "root": "apps/api", "branch": "main", "commit": None, "runtime": None, "framework": None, "build": "go build -o app .",
            "start": "./app", "health_path": None, "port": 8080, "cpus": 2, "type": None, "region": "helsinki", "keep_awake": False, "secrets": [],
            "url": None, "state": "waiting_for_deploy", "last_status": None, "run": None, "live_run": None, "asleep": False, "running_state": None,
            "restarts_24h": 0, "restarted_at": None, "push_deploys": True, "previews": False, "previews_get_secrets": False, "auto_roll": False,
            "plan": None, "created_at": "2026-11-20T09:00:00Z", "updated_at": "2026-11-20T09:00:00Z", "live_at": None, "busy": None, "instances": 0})
        self.assertEqual((service.root, service.state, service.run, service.url, service.template, service.instances),
                         ("apps/api", "waiting_for_deploy", None, None, None, 0))
        part = Deployment.from_dict({**service.raw, "root": None, "template": "next-go-api/web"})
        self.assertEqual((part.root, part.template), (None, "next-go-api/web"))
        add = DeployChange.from_dict({"object": "deploy_change", "id": "chg_01jb2xk3n4p5q6r7s8t9v0w1x2", "project": service.deploy_project,
                                      "environment": service.environment, "service": service.id, "kind": "add", "field": None, "before": None, "after": None,
                                      "words": "api is added", "state": "waiting", "run": None, "failure": None, "replaced": None, "by": by,
                                      "created_at": "2026-11-20T09:00:00Z"})
        self.assertEqual((add.kind, add.field, add.before, add.after, add.words, add.service, add.by.name), ("add", None, None, None, "api is added", service.id, "Ana Lima"))
        var = DeployVar.from_dict({"object": "deploy_var", "name": "API_URL", "environment": service.environment, "value": "${{api.ADDRESS}}/v1", "secret": False,
                                   "from_secrets": False, "set_by": None, "used_by": ["dep_01jb2xk3n4p5q6r7s8t9v0w1x2"], "references": ["api.ADDRESS"],
                                   "resolved": "https://api-shop.run.wheelmachine.ai/v1", "change": None, "changed_at": "2026-11-20T09:00:00Z",
                                   "changed_by": dict(by, you=True)})
        self.assertEqual((var.value, var.references, var.resolved), ("${{api.ADDRESS}}/v1", ["api.ADDRESS"], "https://api-shop.run.wheelmachine.ai/v1"))
        self.assertEqual(DeployVar.from_dict({**var.raw, "resolved": None}).resolved, None)
        template = DeployTemplate.from_dict({
            "object": "deploy_template", "id": "next-go-api", "name": "Next.js + Go API", "category": "Full stack", "kinds": ["web", "api"],
            "marks": ["next", "go"], "available": True, "opens_later": None, "framework": None, "runtime": None, "build": None, "start": None, "port": None,
            "default_name": None, "files": [],
            "services": [{"name": "web", "framework": "next", "runtime": "node", "build": "npm ci && npm run build", "start": "npm start", "port": 3000,
                          "files": [".gitignore", "app/hello.js", "app/layout.js", "app/page.js", "package-lock.json", "package.json"],
                          "variables": {"API_URL": "${{api.ADDRESS}}"}},
                         {"name": "api", "framework": "go", "runtime": "go", "build": "go build -o app .", "start": "./app", "port": 8080,
                          "files": [".gitignore", "go.mod", "main.go"], "variables": {"WEB_ORIGIN": "${{web.ADDRESS}}"}}]})
        self.assertTrue(all(isinstance(s, DeployTemplateService) for s in template.services))
        web, api = template.services
        self.assertEqual((web.name, web.framework, web.runtime, web.build, web.start, web.port, web.files[1], web.variables),
                         ("web", "next", "node", "npm ci && npm run build", "npm start", 3000, "app/hello.js", {"API_URL": "${{api.ADDRESS}}"}))
        self.assertEqual((api.name, api.build, api.port, api.files, api.variables), ("api", "go build -o app .", 8080, [".gitignore", "go.mod", "main.go"],
                                                                                     {"WEB_ORIGIN": "${{web.ADDRESS}}"}))
        self.assertEqual((template.framework, template.port, template.default_name, template.files), (None, None, None, []))
        project = DeployProject.from_dict({"object": "deploy_project", "id": service.deploy_project, "name": "shop", "project": service.project, "place": "helsinki",
                                           "state": "waiting_for_deploy", "url": None, "address": "https://shop.run.wheelmachine.ai", "last_deploy": None,
                                           "month_usd": 0, "created_at": "2026-11-20T09:00:00Z", "services": [service.raw]})
        self.assertEqual((project.state, project.services[0].state, project.services[0].root), ("waiting_for_deploy", "waiting_for_deploy", "apps/api"))
        # an answer from before several services is read the same, with nothing of what they add
        self.assertIsNone(Deployment.from_dict({k: v for k, v in service.raw.items() if k != "root"}).root)
        older = DeployVar.from_dict({k: v for k, v in var.raw.items() if k not in ("references", "resolved")})
        self.assertEqual((older.references, older.resolved), ([], None))
        self.assertEqual(DeployTemplate.from_dict({k: v for k, v in template.raw.items() if k != "services"}).services, [])

    def test_an_agents_service_added_meets_the_rule_for_adding_services(self) -> None:
        p = self.client.deployments.create_project("shop")
        web = self.client.deployments.add_service(p.id, url="https://github.com/acme/web", start="npm start", port=3000, name="web")
        self.client.deployments.wait(web.id)
        api = self.client.deployments.add_service(p.id, url="https://github.com/acme/api", start="./app", port=8080, name="api")
        change = self.client.deployments.changes(p.id)[0]
        self.api.as_agent = True
        # Ask me, as its person set it: held, and nothing added
        self.api.deploy_rules["services"] = "ask"
        with self.assertRaises(WaitingForApproval) as told:
            self.client.deployments.add_service(p.id, url="https://github.com/acme/docs", start="npx serve", port=3000, name="docs")
        q = told.exception.request
        assert q.call is not None
        self.assertEqual((q.rule, q.what, q.deployment, q.call.method, q.call.path, q.call.body),
                         ("services", "Add the service docs", None, "POST", "/v1/deploy/projects/{}/services".format(p.id),
                          {"name": "docs", "source": {"url": "https://github.com/acme/docs"}, "start": "npx serve", "port": 3000}))
        # the change that adds a service, discarded, meets the same rule
        with self.assertRaises(WaitingForApproval) as told:
            self.client.deployments.discard(p.id, change.id)
        self.assertEqual((told.exception.request.rule, told.exception.request.deployment), ("services", api.id))
        self.assertEqual([s.name for s in self.client.deployments.project(p.id).services], ["web", "api"])
        # Never refuses both
        self.api.deploy_rules["services"] = "never"
        with self.assertRaises(PermissionDeniedError) as told:
            self.client.deployments.add_service(p.id, url="https://github.com/acme/docs", start="npx serve", port=3000, name="docs")
        self.assertEqual(told.exception.detail, "Your rules don't let agents add a service, or change a copy.")
        with self.assertRaises(PermissionDeniedError):
            self.client.deployments.discard(p.id, change.id)
        self.assertEqual([c.kind for c in self.client.deployments.changes(p.id)], ["add"])

    def test_a_call_while_deploy_is_shut_says_so(self) -> None:
        self.api.deploy_closed = True
        with self.assertRaises(WheelmachineError) as told:
            self.client.deployments.list()
        self.assertEqual(getattr(told.exception, "code", None), "not_open")


if __name__ == "__main__":
    unittest.main()
