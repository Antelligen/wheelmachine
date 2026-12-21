"""Sandboxes, jobs, file links, CI, CD and Code Mode: each call's method, path, query and body, against a stand-in that records them."""

from __future__ import annotations

import base64
import json
import threading
import unittest
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from typing import Any, Callable, Dict, List, Optional, Tuple

from wheelmachine import ConflictError, Wheelmachine, WheelmachineError

KEY = "ak_live_" + "b" * 40
M = "m_" + "a" * 26
SB = "m_" + "b" * 26
SANDBOX = {"object": "sandbox", "id": SB, "machine": M, "name": "dev-sandbox", "state": "running", "agent": None, "doing": "try 1", "secrets": False,
           "created_at": "2026-11-27T10:00:00Z"}


class Stub:
    def __init__(self, answer: Callable[[Dict[str, Any]], Optional[Tuple[int, Any]]]) -> None:
        self.seen: List[Dict[str, Any]] = []
        stub = self

        class Handler(BaseHTTPRequestHandler):
            def _do(self) -> None:
                from urllib.parse import parse_qsl, urlsplit

                n = int(self.headers.get("content-length") or 0)
                raw = self.rfile.read(n).decode() if n else ""
                u = urlsplit(self.path)
                call = {"method": self.command, "path": u.path, "query": dict(parse_qsl(u.query)), "headers": {k.lower(): v for k, v in self.headers.items()},
                        "raw": raw, "json": json.loads(raw) if raw.startswith("{") else None}
                stub.seen.append(call)
                status, body = answer(call) or (404, {"code": "not_found", "title": "Not found", "status": 404})
                data = body if isinstance(body, str) else json.dumps(body)
                self.send_response(status)
                self.send_header("content-type", "text/plain" if isinstance(body, str) else ("application/problem+json" if status >= 400 else "application/json"))
                self.send_header("content-length", str(len(data.encode())))
                self.end_headers()
                if status != 204:
                    self.wfile.write(data.encode())

            do_GET = do_POST = do_PUT = do_PATCH = do_DELETE = _do

            def log_message(self, *a: Any) -> None:
                pass

        self.server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        threading.Thread(target=self.server.serve_forever, daemon=True).start()
        self.url = "http://127.0.0.1:{}".format(self.server.server_address[1])

    def stop(self) -> None:
        self.server.shutdown()
        self.server.server_close()


class Work(unittest.TestCase):
    def rig(self, answer: Callable[[Dict[str, Any]], Optional[Tuple[int, Any]]]) -> Tuple[Wheelmachine, Stub]:
        stub = Stub(answer)
        self.addCleanup(stub.stop)
        client = Wheelmachine(api_key=KEY, base_url=stub.url, max_retries=0)
        self.addCleanup(client.close)
        return client, stub

    def test_a_sandbox_is_made_from_a_machines_id_or_name_with_the_task_as_what_it_is_doing(self) -> None:
        def answer(c: Dict[str, Any]) -> Optional[Tuple[int, Any]]:
            if c["method"] == "GET" and c["path"] == "/v1/machines":
                return 200, {"object": "list", "data": [{"id": M, "name": "dev"}], "next": None}
            if c["method"] == "POST" and c["path"] == "/v1/machines/{}/sandboxes".format(M):
                return 201, SANDBOX
            return None

        client, stub = self.rig(answer)
        made = client.sandboxes.create("dev", task="try 1", secrets=False)
        self.assertEqual(made.id, SB)
        post = [c for c in stub.seen if c["method"] == "POST"][0]
        self.assertEqual(post["json"], {"doing": "try 1", "secrets": False})
        self.assertTrue(post["headers"]["idempotency-key"])
        client.sandboxes.create(M)
        self.assertEqual(len([c for c in stub.seen if c["path"] == "/v1/machines"]), 1)
        with self.assertRaisesRegex(WheelmachineError, 'no machine of yours is named "nope"'):
            client.sandboxes.create("nope")

    def test_a_sandbox_with_no_machine_is_made_from_the_template_in_one_call_and_the_templates_are_listed(self) -> None:
        made_from_template = dict(SANDBOX, machine=None, template="default", name="sandbox")

        def answer(c: Dict[str, Any]) -> Optional[Tuple[int, Any]]:
            if c["method"] == "POST" and c["path"] == "/v1/sandboxes":
                return 201, made_from_template
            if c["method"] == "GET" and c["path"] == "/v1/sandboxes":
                return 200, {"object": "list", "data": [made_from_template]}
            return None

        client, stub = self.rig(answer)
        made = client.sandboxes.create(task="try 1")
        self.assertEqual(made.id, SB)
        self.assertIsNone(made.machine)
        self.assertEqual(made.template, "default")
        post = [c for c in stub.seen if c["method"] == "POST"][0]
        self.assertEqual(post["json"], {"doing": "try 1"})
        self.assertTrue(post["headers"]["idempotency-key"])
        self.assertEqual(len([c for c in stub.seen if c["path"] == "/v1/machines"]), 0)
        self.assertEqual(len(client.sandboxes.list()), 1)
        with self.assertRaises(ValueError):
            client.sandboxes.create(copy="live")
        with self.assertRaises(ValueError):
            client.sandboxes.create(secrets=True)

    def test_a_sandbox_is_made_as_copy_asks_left_to_the_api_when_not_given_and_one_still_being_made_is_answered_starting(self) -> None:
        how = "made from its files: the programs it was running were not copied"
        still: List[bool] = []

        def answer(c: Dict[str, Any]) -> Optional[Tuple[int, Any]]:
            if c["method"] != "POST" or c["path"] != "/v1/machines/{}/sandboxes".format(M):
                return None
            return (202, dict(SANDBOX, state="starting")) if still else (201, dict(SANDBOX, live=False, copy="files", how=how))

        client, stub = self.rig(answer)
        made = client.sandboxes.create(M, copy="files")
        self.assertEqual(stub.seen[-1]["json"], {"copy": "files"})
        self.assertEqual((made.copy, made.how), ("files", how))
        client.sandboxes.create(M, task="try 2")
        self.assertEqual(stub.seen[-1]["json"], {"doing": "try 2"}, "copy is not sent when it is not given")
        # still being made as its wait ends: a sandbox, not an error
        still.append(True)
        starting = client.sandboxes.create(M, copy="live", wait_s=5)
        self.assertEqual(stub.seen[-1]["json"], {"copy": "live", "wait_s": 5})
        self.assertEqual(starting.last_response.status if starting.last_response else None, 202)
        self.assertEqual((starting.state, starting.id), ("starting", SB))

    def test_a_sandboxs_root_and_disk_are_sent_as_given_and_left_to_the_api_when_not(self) -> None:
        def answer(c: Dict[str, Any]) -> Optional[Tuple[int, Any]]:
            if c["method"] != "POST" or c["path"] != "/v1/machines/{}/sandboxes".format(M):
                return None
            asked = c["json"] or {}
            return 201, dict(SANDBOX, root=asked.get("root", False), disk_gb=asked.get("disk_gb", 20))

        client, stub = self.rig(answer)
        made = client.sandboxes.create(M, root=True, disk_gb=50)
        self.assertEqual(stub.seen[-1]["json"], {"root": True, "disk_gb": 50})
        self.assertEqual((made.root, made.disk_gb), (True, 50))
        client.sandboxes.create(M, root=False)
        self.assertEqual(stub.seen[-1]["json"], {"root": False}, "root false is sent: as its user, whatever its machine runs as")
        client.sandboxes.create(M)
        self.assertEqual(stub.seen[-1]["json"], {}, "neither is sent when it is not given")

    def test_a_sandbox_is_run_in_read_written_saved_rewound_applied_and_deleted(self) -> None:
        def answer(c: Dict[str, Any]) -> Optional[Tuple[int, Any]]:
            p = c["path"]
            if p == "/v1/machines/{}/sandboxes".format(M):
                return 200, {"object": "list", "data": [SANDBOX]}
            if p == "/v1/sandboxes/" + SB and c["method"] == "GET":
                return 200, SANDBOX
            if p == "/v1/sandboxes/" + SB and c["method"] == "DELETE":
                return 204, ""
            if p == "/v1/machines/{}/exec".format(SB):
                return 200, {"exit_code": 0, "stdout": "ok\n", "stderr": "", "duration_ms": 5, "truncated": False}
            if p == "/v1/machines/{}/files".format(SB):
                return (200, "hello") if c["method"] == "GET" else (204, "")
            if p == "/v1/sandboxes/{}/saves".format(SB):
                return (201, {"object": "save", "id": "sv_1"}) if c["method"] == "POST" else (200, {"object": "list", "data": [{"id": "sv_1"}]})
            if p == "/v1/sandboxes/{}/rewind".format(SB):
                return 200, {"object": "rewound", "before": {"id": "sv_2"}}
            if p == "/v1/sandboxes/{}/changes".format(SB):
                return 200, {"object": "changes", "repositories": [], "files": [], "truncated": False}
            if p == "/v1/sandboxes/{}/apply".format(SB):
                return 200, {"object": "applied", "state": "checked", "applied": [], "conflicts": [], "sandbox_deleted": False}
            if p == "/v1/sandboxes/{}/update".format(SB):
                return 200, {"object": "update", "clean": False, "updated": [], "clashes": [{"path": "work/a", "why": "both changed the same lines"}],
                             "message": "Updated, but 1 file clash"}
            if p == "/v1/machines/{}/applies".format(M):
                return 200, {"object": "list", "data": [{"object": "apply", "id": "ap_1", "state": "applied", "can_undo": True}]}
            if p == "/v1/machines/{}/applies/ap_1/undo".format(M):
                return 200, {"object": "undo", "state": "partly", "restored": [], "left": [{"path": "work/a", "why": "changed since the apply"}]}
            return None

        client, stub = self.rig(answer)
        self.assertEqual(len(client.sandboxes.list(M)), 1)
        self.assertEqual(client.sandboxes.get(SB).doing, "try 1")
        r = client.sandboxes.run(SB, "npm test")
        self.assertEqual(stub.seen[-1]["json"], {"shell": "npm test"})
        self.assertEqual((r.exit_code, r.stdout), (0, "ok\n"))
        client.sandboxes.run(SB, ["ls", "-la"])
        self.assertEqual(stub.seen[-1]["json"], {"command": ["ls", "-la"]})
        self.assertEqual(client.sandboxes.read_file(SB, "work/a.txt"), "hello")
        self.assertEqual(stub.seen[-1]["query"], {"path": "work/a.txt"})
        client.sandboxes.write_file(SB, "work/b.txt", "text")
        self.assertEqual(stub.seen[-1]["raw"], "text")
        self.assertEqual(client.sandboxes.save(SB).id, "sv_1")
        self.assertEqual(len(client.sandboxes.saves(SB)), 1)
        self.assertEqual(client.sandboxes.rewind(SB, "sv_1").before.id, "sv_2")
        self.assertEqual(stub.seen[-1]["json"], {"save": "sv_1"})
        client.sandboxes.changes(SB, diff=False)
        self.assertEqual(stub.seen[-1]["query"], {"diff": "false"})
        client.sandboxes.apply(SB, dry_run=True, on_conflict="machine", choose={"work/a": "both"})
        self.assertEqual(stub.seen[-1]["json"], {"dry_run": True, "on_conflict": "machine", "choose": {"work/a": "both"}})
        client.sandboxes.keep(SB)
        self.assertEqual(stub.seen[-1]["json"], {"keep": True})
        updated = client.sandboxes.update(SB)
        self.assertEqual((stub.seen[-1]["method"], stub.seen[-1]["path"]), ("POST", "/v1/sandboxes/{}/update".format(SB)))
        self.assertEqual((updated.clean, updated.clashes[0].path), (False, "work/a"))
        self.assertEqual(client.sandboxes.applies(M)[0].id, "ap_1")
        undone = client.sandboxes.undo(M, "ap_1", put_back=["work/a"])
        self.assertEqual(stub.seen[-1]["json"], {"put_back": ["work/a"]})
        self.assertEqual((undone.state, undone.left[0].why), ("partly", "changed since the apply"))
        client.sandboxes.delete(SB)
        self.assertEqual(stub.seen[-1]["method"], "DELETE")

    def test_jobs_start_are_read_waiting_for_the_end_listed_and_stopped_and_file_links_are_made_once(self) -> None:
        reads = [0]

        def job(state: str) -> Dict[str, Any]:
            return {"object": "job", "id": "job_" + "a" * 26, "machine": SB, "state": state, "log": "abc", "offset": 0, "next_offset": 3}

        def answer(c: Dict[str, Any]) -> Optional[Tuple[int, Any]]:
            p = c["path"]
            if c["method"] == "POST" and p == "/v1/machines/{}/jobs".format(SB):
                return 201, job("running")
            if c["method"] == "GET" and p.startswith("/v1/machines/{}/jobs/job_".format(SB)):
                reads[0] += 1
                return 200, job("exited" if c["query"].get("wait_s") else "running")
            if p == "/v1/machines/{}/jobs".format(SB):
                return 200, {"object": "list", "data": [job("exited")]}
            if p.endswith("/stop"):
                return 200, job("stopped")
            if p == "/v1/machines/{}/transfers".format(SB):
                return 201, {"object": "transfer", "url": "https://x/t", "method": c["json"]["method"]}
            return None

        client, stub = self.rig(answer)
        j = client.jobs.start(SB, shell="sleep 1")
        self.assertEqual(stub.seen[-1]["json"], {"shell": "sleep 1"})
        with self.assertRaises(ValueError):
            client.jobs.start(SB)
        done = client.jobs.get(SB, j.id, wait_s=30, max_bytes=100)
        self.assertEqual((done.state, reads[0]), ("exited", 1))
        self.assertEqual(stub.seen[-1]["query"], {"max_bytes": "100", "wait_s": "30"})
        reads[0] = 0
        self.assertEqual(client.jobs.get(SB, j.id).state, "running")
        self.assertEqual(len(client.jobs.list(SB)), 1)
        self.assertEqual(client.jobs.stop(SB, j.id).state, "stopped")
        client.files.upload_link(SB, "work/x", expires_in_s=60)
        self.assertEqual(stub.seen[-1]["json"], {"path": "work/x", "method": "PUT", "expires_in_s": 60})
        client.files.download_link(SB, "work", archive="tar.gz")
        self.assertEqual(stub.seen[-1]["json"], {"path": "work", "method": "GET", "archive": "tar.gz"})

    def test_ci_reads_repos_and_runs_starts_waits_to_the_end_reads_a_log_cancels_runs_again_and_starts_one_that_waits(self) -> None:
        R, C, SHA = "cir_" + "a" * 26, "ci_" + "a" * 26, "f" * 40
        waits = [0]

        def run(state: str) -> Dict[str, Any]:
            return {"object": "ci_run", "id": R, "ci_repo": C, "state": state, "commit": SHA, "steps": {"total": 4, "passed": waits[0], "failed": 0}}

        def answer(c: Dict[str, Any]) -> Optional[Tuple[int, Any]]:
            p = c["path"]
            if p == "/v1/ci/repos" and c["method"] == "POST":
                return 201, {"id": C}
            if p == "/v1/ci/repos/" + C and c["method"] == "DELETE":
                return 204, ""
            if p == "/v1/ci/repos/{}/refresh".format(C) and c["method"] == "POST":
                return 202, {"id": C, "worker": {"state": "warming"}}
            if p == "/v1/ci/repos/" + C and c["method"] == "PATCH":
                return 200, {"id": C, "timeout": "1h"}
            if p == "/v1/ci/repos":
                return 200, {"object": "list", "data": [{"id": C}], "next": None}
            if p == "/v1/ci/repos/" + C:
                return 200, {"id": C}
            if c["method"] == "GET" and p == "/v1/ci/runs":
                return 200, {"object": "list", "data": [run("passed")], "next": None}
            if c["method"] == "POST" and p == "/v1/ci/runs":
                return 201, run("queued")
            if p == "/v1/ci/runs/{}/wait".format(R):
                waits[0] += 1
                return 200, run("running" if waits[0] < 3 else "failed")
            if p == "/v1/ci/runs/{}/log".format(R):
                return 200, "FAIL TestX\n"
            if p == "/v1/ci/runs/{}/cancel".format(R):
                return 200, run("canceled")
            if p == "/v1/ci/runs/{}/rerun".format(R):
                return 201, run("queued")
            if p == "/v1/ci/runs/{}/start".format(R):
                return 200, run("queued")
            if p == "/v1/ci/runs/" + R:
                return 200, run("failed")
            return None

        client, stub = self.rig(answer)
        self.assertEqual(len(client.ci.repos.list()), 1)
        self.assertEqual(client.ci.repos.get(C).id, C)
        self.assertEqual(client.ci.repos.create("o/n", cpus=4).id, C)
        self.assertEqual(stub.seen[-1]["json"], {"repo": "o/n", "cpus": 4})
        self.assertEqual(client.ci.repos.refresh(C).worker.state, "warming")
        self.assertEqual((stub.seen[-1]["method"], stub.seen[-1]["path"]), ("POST", "/v1/ci/repos/{}/refresh".format(C)))
        self.assertEqual(client.ci.repos.update(C, timeout="1h").timeout, "1h")
        self.assertEqual((stub.seen[-1]["method"], stub.seen[-1]["path"], stub.seen[-1]["json"]), ("PATCH", "/v1/ci/repos/" + C, {"timeout": "1h"}))
        client.ci.repos.update(C, keep="90d")
        self.assertEqual(stub.seen[-1]["json"], {"keep": "90d"})
        client.ci.repos.update(C, new_badge=True)
        self.assertEqual(stub.seen[-1]["json"], {"new_badge": True})
        client.ci.repos.update(C, paused=False)
        self.assertEqual(stub.seen[-1]["json"], {"paused": False})
        client.ci.repos.update(C, skip_marked=False)
        self.assertEqual(stub.seen[-1]["json"], {"skip_marked": False})
        client.ci.repos.update(C, cancel_older=False)
        self.assertEqual(stub.seen[-1]["json"], {"cancel_older": False})
        client.ci.repos.update(C, agents_rerun=False)
        self.assertEqual(stub.seen[-1]["json"], {"agents_rerun": False})
        client.ci.repos.update(C, forks="off", first_timers="run")
        self.assertEqual(stub.seen[-1]["json"], {"forks": "off", "first_timers": "run"})
        client.ci.repos.update(C, oidc=False)
        self.assertEqual(stub.seen[-1]["json"], {"oidc": False})
        client.ci.repos.update(C, cpus=8)
        self.assertEqual(stub.seen[-1]["json"], {"cpus": 8})
        client.ci.repos.update(C, webhook="https://hooks.example.com/wheelflow", webhook_on=True)
        self.assertEqual(stub.seen[-1]["json"], {"webhook": "https://hooks.example.com/wheelflow", "webhook_on": True})
        client.ci.repos.update(C, webhook="")
        self.assertEqual(stub.seen[-1]["json"], {"webhook": ""})
        client.ci.repos.update(C, alerts={"fixed": False, "slack": "https://hooks.slack.com/services/T0/B0/x1y2"})
        self.assertEqual(stub.seen[-1]["json"], {"alerts": {"fixed": False, "slack": "https://hooks.slack.com/services/T0/B0/x1y2"}})
        seen = len(stub.seen)
        with self.assertRaises(ValueError):
            client.ci.repos.update(C, alerts={"sms": True})
        self.assertEqual(len(stub.seen), seen)
        client.ci.repos.delete(C)
        self.assertEqual(stub.seen[-1]["method"], "DELETE")
        client.ci.runs.list(ci_repo=C, limit=5)
        self.assertEqual(stub.seen[-1]["query"], {"ci_repo": C, "limit": "5"})
        self.assertEqual(client.ci.runs.start(C, branch="main").state, "queued")
        self.assertEqual(stub.seen[-1]["json"], {"ci_repo": C, "branch": "main"})
        self.assertEqual(client.ci.runs.wait(R, timeout_s=600).state, "failed")
        waited = [c for c in stub.seen if c["path"].endswith("/wait")]
        self.assertEqual((len(waited), waited[1]["query"].get("since"), waited[1]["query"].get("state")), (3, "1", "running"))
        self.assertEqual(client.ci.runs.log(R, "go test"), "FAIL TestX\n")
        self.assertEqual(stub.seen[-1]["query"], {"step": "go test"})
        self.assertEqual(client.ci.runs.log(R, "2", job="test (18)"), "FAIL TestX\n")
        self.assertEqual(stub.seen[-1]["query"], {"step": "2", "job": "test (18)"})
        self.assertEqual(client.ci.runs.cancel(R).state, "canceled")
        self.assertEqual(client.ci.runs.rerun(R).state, "queued")
        self.assertEqual((stub.seen[-1]["method"], stub.seen[-1]["path"], stub.seen[-1]["json"]), ("POST", "/v1/ci/runs/{}/rerun".format(R), {}))
        client.ci.runs.rerun(R, job="go test ./api")
        self.assertEqual(stub.seen[-1]["json"], {"job": "go test ./api"})
        client.ci.runs.rerun(R, failed=True)
        self.assertEqual(stub.seen[-1]["json"], {"failed": True})
        self.assertEqual(client.ci.runs.start_waiting(R).state, "queued")
        self.assertEqual((stub.seen[-1]["method"], stub.seen[-1]["path"]), ("POST", "/v1/ci/runs/{}/start".format(R)))
        client.ci.runs.start(C, commit=SHA, job="go test ./api")
        self.assertEqual(stub.seen[-1]["json"], {"ci_repo": C, "commit": SHA, "job": "go test ./api"})
        client.ci.runs.start(C, branch="main", stack=[{"pull": 12}, {"pull": 13, "head": SHA}])
        self.assertEqual(stub.seen[-1]["json"], {"ci_repo": C, "branch": "main", "stack": [{"pull": 12}, {"pull": 13, "head": SHA}]})
        client.ci.runs.start(C, branch="main", workflow="ci.yml")
        self.assertEqual(stub.seen[-1]["json"], {"ci_repo": C, "branch": "main", "workflow": "ci.yml"})
        client.ci.runs.start(C, branch="main", workflow="deploy.yml", inputs={"environment": "staging", "dry": False})
        self.assertEqual(stub.seen[-1]["json"], {"ci_repo": C, "branch": "main", "workflow": "deploy.yml",
                                                 "inputs": {"environment": "staging", "dry": False}})
        client.ci.runs.start(C, workflow="deploy.yml", inputs={})
        self.assertEqual(stub.seen[-1]["json"], {"ci_repo": C, "workflow": "deploy.yml", "inputs": {}})
        # (a checkout kept checking: run again each time its machine settles with a newer change)
        client.ci.runs.start(C, machine="m_01kzq7c3x4y5z6a7b8c9d0e1f2", folder="work/shop", keep_checking=True)
        self.assertEqual(stub.seen[-1]["json"], {"ci_repo": C, "machine": "m_01kzq7c3x4y5z6a7b8c9d0e1f2", "folder": "work/shop",
                                                 "keep_checking": True})
        # (a change not pushed, sent whole: its base, its branch, and its patch in base64, as the API takes it)
        patch = base64.b64encode(b"diff --git a/x b/x\n").decode()
        client.ci.runs.start(C, change={"base": SHA, "branch": "main", "patch": patch})
        self.assertEqual(stub.seen[-1]["json"], {"ci_repo": C, "change": {"base": SHA, "branch": "main", "patch": patch}})
        self.assertTrue(stub.seen[-1]["headers"].get("idempotency-key"))

    def test_ci_reads_a_repositorys_workflows_at_its_workers_commit_or_at_one_asked_for(self) -> None:
        C, SHA = "ci_" + "a" * 26, "f" * 40
        check = {"name": "test (ubuntu-24.04, 20)", "runs_here": True, "words": ""}
        job = {"key": "test", "name": "test", "needs": [], "runs_on": ["ubuntu-24.04"], "legs": 1, "runs_here": True, "words": "",
               "checks": [check]}

        def answer(c: Dict[str, Any]) -> Optional[Tuple[int, Any]]:
            if c["path"] != "/v1/ci/repos/{}/workflows".format(C):
                return None
            return 200, {"object": "ci_workflows", "ci_repo": C, "commit": c["query"].get("commit", ""), "words": "",
                         "workflows": [{"path": ".github/workflows/ci.yml", "name": "CI", "valid": True, "problems": [], "triggers": [],
                                        "inputs": [], "jobs": [job], "secrets_missing": ["NPM_TOKEN"], "vars_missing": []}]}

        client, stub = self.rig(answer)
        got = client.ci.workflows.list(C)
        self.assertEqual((got.workflows[0].jobs[0].checks[0].name, got.workflows[0].secrets_missing), ("test (ubuntu-24.04, 20)", ["NPM_TOKEN"]))
        self.assertEqual((stub.seen[-1]["method"], stub.seen[-1]["query"]), ("GET", {}))
        self.assertEqual(client.ci.workflows.list(C, commit=SHA).commit, SHA)
        self.assertEqual(stub.seen[-1]["query"], {"commit": SHA})

    def test_cis_merge_queue_reads_a_line_and_an_entry_adds_a_pull_request_first_and_takes_it_out(self) -> None:
        C = "ci_" + "q" * 26

        def entry(place: Optional[int], **more: Any) -> Dict[str, Any]:
            return dict({"object": "ci_queue_entry", "ci_repo": C, "pull": 12, "place": place, "state": "waiting" if place else "left", "ahead": []}, **more)

        def answer(c: Dict[str, Any]) -> Optional[Tuple[int, Any]]:
            p, m = c["path"], c["method"]
            if m == "GET" and p == "/v1/ci/repos/{}/queue".format(C):
                return 200, {"object": "ci_queue", "ci_repo": C, "branch": c["query"].get("branch", "main"), "by": "wheelflow", "entries": [entry(1)]}
            if m == "POST" and p == "/v1/ci/repos/{}/queue".format(C):
                return 201, entry(1, jumped=True, restarted=2)
            if m == "GET" and p == "/v1/ci/repos/{}/queue/12".format(C):
                return 200, entry(1)
            if m == "DELETE" and p == "/v1/ci/repos/{}/queue/12".format(C):
                return 200, entry(None, why="removed")
            if m == "PATCH" and p == "/v1/ci/repos/" + C:
                return 200, {"id": C, "queue": "on"}
            return None

        client, stub = self.rig(answer)
        line = client.ci.queue.get(C)
        self.assertEqual((line.by, line.branch, line.entries[0].place), ("wheelflow", "main", 1))
        self.assertEqual(stub.seen[-1]["query"], {})
        self.assertEqual(client.ci.queue.get(C, branch="release/2").branch, "release/2")
        self.assertEqual(stub.seen[-1]["query"], {"branch": "release/2"})
        added = client.ci.queue.add(C, 12, jump=True)
        self.assertEqual((stub.seen[-1]["method"], stub.seen[-1]["json"]), ("POST", {"pull": 12, "jump": True}))
        self.assertEqual(added.restarted, 2)
        client.ci.queue.add(C, 12)
        self.assertEqual(stub.seen[-1]["json"], {"pull": 12})
        self.assertEqual(client.ci.queue.entry(C, 12).place, 1)
        out = client.ci.queue.remove(C, 12)
        self.assertEqual((stub.seen[-1]["method"], out.why, out.place), ("DELETE", "removed", None))
        calls = len(stub.seen)
        for bad in (0, -3, True, 1.5):
            with self.assertRaises(ValueError):
                client.ci.queue.entry(C, bad)  # type: ignore[arg-type]
        self.assertEqual(len(stub.seen), calls)
        client.ci.repos.update(C, queue="on", queue_branches=("main", "release/*"), queue_depth=3, queue_method="squash", queue_retry_off=True)
        self.assertEqual(stub.seen[-1]["json"], {"queue": "on", "queue_branches": ["main", "release/*"], "queue_depth": 3, "queue_method": "squash",
                                                 "queue_retry_off": True})
        client.ci.repos.update(C, queue_branches=[])
        self.assertEqual(stub.seen[-1]["json"], {"queue_branches": []})

    def test_cis_runners_are_listed_made_once_with_their_token_in_that_answer_alone_and_withdrawn(self) -> None:
        C = "ci_" + "r" * 26
        N = "crn_" + "r" * 26
        TOKEN = "wmcr_" + "t" * 43
        computer = {"id": "box-1", "version": "0.1.9", "os": "linux", "arch": "amd64", "cpus": 4, "memory_mb": 8192, "disk_free_mb": 40960,
                    "ci_run": "cir_" + "e" * 26, "linked_s": 12.5}
        refused: List[bool] = []

        def runner(name: str, token: Optional[str] = None) -> Dict[str, Any]:
            # (its fields in the order the API says them: a token, where there is one, beside its name)
            out: Dict[str, Any] = {"id": N, "object": "ci_runner", "ci_repo": C, "name": name}
            if token is not None:
                out["token"] = token
            out.update({"linked": 0, "busy": 0, "computers": [], "created_at": "2026-12-19T10:00:00Z", "seen_at": None})
            return out

        def answer(c: Dict[str, Any]) -> Optional[Tuple[int, Any]]:
            p, m = c["path"], c["method"]
            if refused:
                return 503, {"code": "unavailable", "title": "Unavailable", "status": 503}
            if m == "GET" and p == "/v1/ci/repos/{}/runners".format(C):
                listed = dict(runner("laptops"), linked=1, busy=1, computers=[computer], seen_at="2026-12-19T10:05:00Z")
                return 200, {"object": "list", "data": [listed]}
            if m == "POST" and p == "/v1/ci/repos/{}/runners".format(C):
                return 201, runner((c["json"] or {}).get("name", "runner"), token=TOKEN)
            if m == "DELETE" and p == "/v1/ci/repos/{}/runners/{}".format(C, N):
                return 204, ""
            return None

        client, stub = self.rig(answer)
        listed = client.ci.runners.list(C)
        self.assertEqual((stub.seen[-1]["method"], stub.seen[-1]["path"]), ("GET", "/v1/ci/repos/{}/runners".format(C)))
        self.assertEqual([(r.id, r.name, r.linked, r.busy, r.seen_at, "token" in r) for r in listed],
                         [(N, "laptops", 1, 1, "2026-12-19T10:05:00Z", False)])
        self.assertEqual((listed[0].computers[0].id, listed[0].computers[0].ci_run, listed[0].computers[0].linked_s), ("box-1", "cir_" + "e" * 26, 12.5))
        made = client.ci.runners.create(C)
        post = stub.seen[-1]
        self.assertEqual((post["method"], post["path"], post["raw"]), ("POST", "/v1/ci/repos/{}/runners".format(C), ""))
        self.assertNotIn("idempotency-key", post["headers"])
        self.assertEqual((made.id, made.name, made.token, made.last_response.status if made.last_response else None), (N, "runner", TOKEN, 201))
        self.assertNotIn(TOKEN, repr(made))
        self.assertIn(N, repr(made))
        client.ci.runners.create(C, name="laptops")
        self.assertEqual(stub.seen[-1]["json"], {"name": "laptops"})
        self.assertIsNone(client.ci.runners.delete(C, N))
        self.assertEqual((stub.seen[-1]["method"], stub.seen[-1]["path"]), ("DELETE", "/v1/ci/repos/{}/runners/{}".format(C, N)))
        # one made is never sent again, not even when refused for a moment; a list is
        patient = Wheelmachine(api_key=KEY, base_url=stub.url, max_retries=2)
        self.addCleanup(patient.close)
        waits: List[float] = []
        patient._sleep = waits.append  # type: ignore[assignment]
        refused.append(True)
        before = len(stub.seen)
        with self.assertRaises(WheelmachineError) as caught:
            patient.ci.runners.create(C, name="laptops")
        self.assertEqual((caught.exception.status, len(stub.seen) - before, waits), (503, 1, []))
        with self.assertRaises(WheelmachineError):
            patient.ci.runners.list(C)
        self.assertEqual(len(stub.seen) - before, 4)
        calls = len(stub.seen)
        for bad in (lambda: client.ci.runners.list(""), lambda: client.ci.runners.create(""), lambda: client.ci.runners.delete(C, "")):
            with self.assertRaises(ValueError):
                bad()
        self.assertEqual(len(stub.seen), calls)

    def test_a_runner_is_asked_for_with_its_claim_in_that_answer_alone_and_claimed_once_with_its_code_in_place_of_the_key(self) -> None:
        C = "ci_" + "q" * 26
        N = "crn_" + "q" * 26
        Q = "rq_" + "q" * 26
        CODE = "wmcc_" + "c" * 43
        TOKEN = "wmcr_" + "t" * 43
        PAIR = "p" * 43
        person = {"id": "acct_ada", "name": "Ada", "email": "ada@example.com", "avatar_url": None}
        asked = {"id": Q, "object": "request", "kind": "runner", "way": "runner", "machine": None, "holder": person, "receiver": person,
                 "asked_by": person, "why": "my own GPU", "state": "waiting", "waiting_on": {"who": "asker", "name": "Ada"},
                 "repo": "acme/api", "ci_repo": C, "runner_name": "laptop", "claimed": False, "result": None,
                 "created_at": "2026-12-19T10:00:00Z", "expires_at": "2026-12-20T10:00:00Z", "done_at": None}
        claims: List[int] = []
        paired: List[str] = []

        def answer(c: Dict[str, Any]) -> Optional[Tuple[int, Any]]:
            p, m = c["path"], c["method"]
            if m == "POST" and p == "/v1/requests":
                return 201, dict(asked, claim={"code": CODE, "command": "WM_CI_RUNNER_CLAIM=" + CODE + " wm ci runner",
                                               "expires_at": "2026-12-20T10:00:00Z"})
            if m == "POST" and p == "/v1/ci/runners/claim":
                pair = (c["json"] or {}).get("pair")
                paired.append(pair) if not paired else None
                if pair != paired[0]:
                    return 409, {"code": "conflict", "title": "Conflict", "status": 409,
                                 "detail": "another computer claimed this ask first, and the Requests page names it: if it is not yours, decline the ask, or withdraw its runner once it is made, and ask again"}
                claims.append(1)
                if len(claims) == 1:
                    return 202, {"object": "ci_runner_claim", "state": "waiting", "request": Q, "retry_after_s": 5}
                if len(claims) == 2:
                    return 201, {"object": "ci_runner_claim", "state": "claimed", "request": Q, "runner": {
                        "object": "ci_runner", "id": N, "ci_repo": C, "name": "laptop", "linked": 0, "busy": 0, "computers": [],
                        "created_at": "2026-12-19T10:00:00Z", "seen_at": None}, "token": TOKEN}
                return 404, {"code": "not_found", "title": "Not found", "status": 404, "detail": "no such claim"}
            if m == "GET" and p == "/v1/requests":
                return 200, {"object": "list", "data": [dict(asked, claimed=True, result=N, state="done", waiting_on=None, computer="build-box")],
                             "next": None}
            return None

        client, stub = self.rig(answer)
        # asked by the repository's path, with its name and why: the request, its claim with it, the code never printed
        ask = client.ci.runners.ask("acme/api", name="laptop", why="my own GPU")
        post = stub.seen[-1]
        self.assertEqual((post["method"], post["path"], post["json"]), ("POST", "/v1/requests", {"kind": "runner", "repo": "acme/api", "name": "laptop",
                                                                                                "why": "my own GPU"}))
        self.assertTrue(post["headers"].get("idempotency-key"))
        self.assertEqual(post["headers"]["authorization"], "Bearer " + KEY)
        self.assertEqual((ask.kind, ask.way, ask.state, ask.ci_repo, ask.runner_name, ask.claimed, ask.computer),
                         ("runner", "runner", "waiting", C, "laptop", False, None))
        assert ask.claim is not None
        self.assertEqual((ask.claim.code, ask.claim.command), (CODE, "WM_CI_RUNNER_CLAIM=" + CODE + " wm ci runner"))
        self.assertNotIn(CODE, repr(ask))
        client.ci.runners.ask(C)
        self.assertEqual(stub.seen[-1]["json"], {"kind": "runner", "repo": C})
        # claimed with the code, never the key, and this computer's own secret, the same each time: waiting first - the ask paired
        # with this computer by it, and its name - then the runner and its token, once; then no such claim
        waiting = client.ci.runners.claim(CODE, PAIR, computer="build-box")
        sent = stub.seen[-1]
        self.assertEqual((sent["method"], sent["path"], sent["json"], sent["headers"]["authorization"]),
                         ("POST", "/v1/ci/runners/claim", {"pair": PAIR, "computer": "build-box"}, "Bearer " + CODE))
        self.assertFalse(sent["headers"].get("idempotency-key"))
        self.assertEqual((waiting.state, waiting.request, waiting.retry_after_s, "token" in waiting), ("waiting", Q, 5, False))
        self.assertEqual(waiting.last_response.status if waiting.last_response else None, 202)
        # another computer's secret is refused, saying so; the code still claims on the computer it is paired with
        with self.assertRaises(ConflictError) as other:
            client.ci.runners.claim(CODE, "q" * 43, computer="elsewhere")
        self.assertEqual((other.exception.status, other.exception.detail),
                         (409, "another computer claimed this ask first, and the Requests page names it: if it is not yours, decline the ask, or withdraw its runner once it is made, and ask again"))
        claimed = client.ci.runners.claim(CODE, PAIR)
        self.assertEqual(stub.seen[-1]["json"], {"pair": PAIR})
        self.assertEqual((claimed.state, claimed.runner.id, claimed.token), ("claimed", N, TOKEN))
        self.assertNotIn(TOKEN, repr(claimed))
        with self.assertRaises(WheelmachineError) as caught:
            client.ci.runners.claim(CODE, PAIR)
        self.assertEqual((caught.exception.status, caught.exception.detail, len(claims)), (404, "no such claim", 3))
        # the asks for runners, listed as the other kinds are, each with the computer its claim is paired with
        listed = list(client.requests.list(kind="runner"))
        self.assertEqual(stub.seen[-1]["query"], {"kind": "runner"})
        self.assertEqual([(q.kind, q.claimed, q.result, q.claim, q.computer) for q in listed], [("runner", True, N, None, "build-box")])
        calls = len(stub.seen)
        for bad in (lambda: client.ci.runners.ask(""), lambda: client.ci.runners.claim(KEY, PAIR), lambda: client.ci.runners.claim(CODE, "short"),
                    lambda: client.ci.runners.claim(CODE, PAIR + " "), lambda: client.ci.runners.claim(CODE, "p" * 129),
                    lambda: client.ci.runners.claim(CODE, PAIR, computer="my laptop"), lambda: client.ci.runners.claim(CODE, PAIR, computer="")):
            with self.assertRaises(ValueError):
                bad()
        self.assertEqual(len(stub.seen), calls)

    def test_ci_reads_a_repositorys_runs_by_day_and_each_error_by_its_cause(self) -> None:
        C = "ci_" + "d" * 26
        day = {"day": "2026-12-10", "runs": 3, "passed": 1, "failed": 1, "canceled": 0, "errors": 1, "error_causes": {"worker": 1},
               "started_again": 1, "started_again_causes": {"copy": 1}}

        def answer(c: Dict[str, Any]) -> Optional[Tuple[int, Any]]:
            if c["method"] == "GET" and c["path"] == "/v1/ci/repos/{}/days".format(C):
                sums = {k: v for k, v in day.items() if k != "day"}
                return 200, dict({"object": "ci_days", "ci_repo": C, "repo": "acme/shop", "since": "2026-12-04", "until": "2026-12-10", "days": [day]},
                                 **sums)
            return None

        client, stub = self.rig(answer)
        got = client.ci.repos.days(C)
        self.assertEqual(stub.seen[-1]["query"], {})
        self.assertEqual((got.object, got.since, got.until, got.errors, got.error_causes["worker"]), ("ci_days", "2026-12-04", "2026-12-10", 1, 1))
        self.assertEqual((got.days[0].day, got.days[0].started_again_causes["copy"]), ("2026-12-10", 1))
        client.ci.repos.days(C, days=14)
        self.assertEqual((stub.seen[-1]["method"], stub.seen[-1]["query"]), ("GET", {"days": "14"}))

    def test_cis_clash_fixes_are_asked_for_listed_read_with_their_logs_and_undone(self) -> None:
        C = "ci_" + "f" * 26
        F = "cfx_" + "f" * 26

        def fix(state: str, **more: Any) -> Dict[str, Any]:
            return dict({"object": "ci_fix", "id": F, "ci_repo": C, "pull": 12, "state": state, "why": None, "files": []}, **more)

        def answer(c: Dict[str, Any]) -> Optional[Tuple[int, Any]]:
            p, m = c["path"], c["method"]
            if m == "POST" and p == "/v1/ci/fixes":
                return 201, fix("working")
            if m == "GET" and p == "/v1/ci/fixes":
                return 200, {"object": "list", "data": [fix("failed", why="no_key", kind="clash", failed_run=None),
                                                        fix("pushed", kind="failure", failed_run="cir_" + "e" * 26),
                                                        fix("pushed", kind="revert", failed_run="cir_" + "d" * 26, pull=15,
                                                            pull_branch="wheelflow/revert-ddddddd", head_before="d" * 40)], "next": None}
            if m == "GET" and p == "/v1/ci/fixes/" + F:
                return 200, fix("pushed", head_after="b" * 40)
            if m == "GET" and p == "/v1/ci/fixes/{}/log".format(F):
                return 200, {"object": "ci_fix_log", "ci_fix": F, "steps": [{"kind": "merge", "what": "Merged main", "took_ms": 40}], "cut": False}
            if m == "POST" and p == "/v1/ci/fixes/{}/undo".format(F):
                return 200, fix("undone")
            if m == "PATCH" and p == "/v1/ci/repos/" + C:
                return 200, {"id": C, "fix_clashes": "off"}
            return None

        client, stub = self.rig(answer)
        made = client.ci.fixes.create(C, 12)
        self.assertEqual((made.state, stub.seen[-1]["json"]), ("working", {"ci_repo": C, "pull": 12}))
        self.assertTrue(stub.seen[-1]["headers"]["idempotency-key"])
        listed = client.ci.fixes.list(C, pull=12, state="failed", limit=5)
        self.assertEqual(listed[0].why, "no_key")
        self.assertEqual([(x.kind, x.failed_run) for x in listed], [("clash", None), ("failure", "cir_" + "e" * 26), ("revert", "cir_" + "d" * 26)])
        self.assertEqual((listed[2].pull, listed[2].pull_branch, listed[2].head_before), (15, "wheelflow/revert-ddddddd", "d" * 40))
        self.assertEqual(stub.seen[-1]["query"], {"ci_repo": C, "pull": "12", "state": "failed", "limit": "5"})
        client.ci.fixes.list()
        self.assertEqual(stub.seen[-1]["query"], {})
        self.assertEqual(client.ci.fixes.get(F).head_after, "b" * 40)
        log = client.ci.fixes.log(F)
        self.assertEqual((log.steps[0].kind, log.cut), ("merge", False))
        undone = client.ci.fixes.undo(F)
        self.assertEqual((stub.seen[-1]["method"], undone.state), ("POST", "undone"))
        calls = len(stub.seen)
        for bad in (0, -3, True, 1.5):
            with self.assertRaises(ValueError):
                client.ci.fixes.create(C, bad)  # type: ignore[arg-type]
        with self.assertRaises(ValueError):
            client.ci.fixes.list(pull=12)
        self.assertEqual(len(stub.seen), calls)
        client.ci.repos.update(C, fix_clashes="off", fix_scope="clashes", fix_cap_usd=1, fix_month_usd=20.5)
        self.assertEqual(stub.seen[-1]["json"], {"fix_clashes": "off", "fix_scope": "clashes", "fix_cap_usd": 1, "fix_month_usd": 20.5})
        client.ci.repos.update(C, fix_failures="pulls")
        self.assertEqual(stub.seen[-1]["json"], {"fix_failures": "pulls"})
        client.ci.repos.update(C, revert_breaks="pulls")
        self.assertEqual(stub.seen[-1]["json"], {"revert_breaks": "pulls"})
        client.ci.repos.update(C, revert_breaks="off", fix_failures="off")
        self.assertEqual(stub.seen[-1]["json"], {"fix_failures": "off", "revert_breaks": "off"})

    def test_ci_lists_a_runs_tests_page_after_page_of_a_state_and_a_part_of_their_names(self) -> None:
        R = "cir_" + "a" * 26
        failed = {"object": "ci_test", "name": "TestAdd", "suite": "calc", "state": "failed", "ms": 3, "step": "go .", "file": "calc_test.go",
                  "line": 7, "words": "calc_test.go:7: want 3"}

        def answer(c: Dict[str, Any]) -> Optional[Tuple[int, Any]]:
            if c["path"] != "/v1/ci/runs/{}/tests".format(R):
                return None
            if c["query"].get("after") == "1":
                return 200, {"object": "list", "data": [dict(failed, name="TestSub")], "next": None, "counts": {}, "left_out": 0}
            return 200, {"object": "list", "data": [failed], "next": "1", "counts": {"passed": 0, "failed": 2, "skipped": 0, "flaky": 0}, "left_out": 0}

        client, stub = self.rig(answer)
        got = list(client.ci.runs.tests(R, state="failed", q="t", limit=1))
        self.assertEqual([t.name for t in got], ["TestAdd", "TestSub"])
        self.assertEqual((got[0].file, got[0].line), ("calc_test.go", 7))
        self.assertEqual([c["query"] for c in stub.seen], [{"state": "failed", "q": "t", "limit": "1"}, {"state": "failed", "q": "t", "limit": "1", "after": "1"}])

    def test_ci_lists_the_files_a_run_saved_page_after_page_and_reads_one_by_its_name(self) -> None:
        R = "cir_" + "a" * 26

        def answer(c: Dict[str, Any]) -> Optional[Tuple[int, Any]]:
            if c["path"] == "/v1/ci/runs/{}/files".format(R):
                if c["query"].get("after") == "1":
                    return 200, {"object": "list", "data": [{"object": "ci_file", "name": "coverage/lcov.info", "size": 4}], "next": None,
                                 "left_out": 0, "words": None}
                return 200, {"object": "list", "data": [{"object": "ci_file", "name": "dist/app.js", "size": 15}], "next": "1", "left_out": 0,
                             "words": None}
            if c["path"] == "/v1/ci/runs/{}/files/dist%2Fapp.js".format(R):
                return 200, "console.log(1)\n"
            return None

        client, stub = self.rig(answer)
        got = list(client.ci.runs.files(R, limit=1))
        self.assertEqual([(f.name, f.size) for f in got], [("dist/app.js", 15), ("coverage/lcov.info", 4)])
        self.assertEqual([c["query"] for c in stub.seen], [{"limit": "1"}, {"limit": "1", "after": "1"}])
        self.assertEqual(client.ci.runs.file(R, "dist/app.js"), b"console.log(1)\n")
        self.assertEqual(stub.seen[-1]["path"], "/v1/ci/runs/{}/files/dist%2Fapp.js".format(R))

    def test_ci_waits_until_the_first_failed_step_while_the_other_steps_still_run(self) -> None:
        R, C = "cir_" + "e" * 26, "ci_" + "e" * 26
        failure = {"step": "lint", "file": "tools/lint.sh", "line": 3, "words": "not tidy", "log": "logs/lint.log"}
        # (one step passed, then one failed while the third still runs, then the run's end)
        at = [
            {"object": "ci_run", "id": R, "state": "running", "steps": {"total": 3, "passed": 1, "failed": 0, "reused": 0}, "failures": []},
            {"object": "ci_run", "id": R, "state": "running", "steps": {"total": 3, "passed": 1, "failed": 1, "reused": 0}, "failures": [failure]},
            {"object": "ci_run", "id": R, "state": "failed", "steps": {"total": 3, "passed": 2, "failed": 1, "reused": 0}, "failures": [failure]},
        ]
        waits = [0]

        def answer(c: Dict[str, Any]) -> Optional[Tuple[int, Any]]:
            p = c["path"]
            if p == "/v1/ci/repos":
                return 200, {"object": "list", "data": [{"id": C, "repo": "acme/api", "host": "github.com"}], "next": None}
            if c["method"] == "POST" and p == "/v1/ci/runs":
                return 201, {"object": "ci_run", "id": R, "state": "queued", "failures": []}
            if p == "/v1/ci/runs/{}/wait".format(R):
                waits[0] += 1
                return 200, at[min(waits[0] - 1, 2)]
            return None

        client, stub = self.rig(answer)
        first = client.ci.runs.wait(R, timeout_s=600, until="failure")
        self.assertEqual((first.state, waits[0], len(first.raw["failures"])), ("running", 2, 1))
        # (until is not the API's: the wait asks as ever)
        self.assertNotIn("until", stub.seen[-1]["query"])
        self.assertEqual(client.ci.runs.wait(R, timeout_s=600, until="end").state, "failed")
        waits[0] = 0
        run = client.ci.run("acme/api", branch="main", until="failure")
        self.assertEqual((run.state, run.failure.step, run.failure.line), ("running", "lint", 3))
        with self.assertRaises(WheelmachineError):
            client.ci.runs.wait(R, until="never")  # type: ignore[arg-type]
        posts = len([c for c in stub.seen if c["method"] == "POST"])
        with self.assertRaises(WheelmachineError):
            client.ci.run("acme/api", branch="main", until="never")  # type: ignore[arg-type]
        self.assertEqual(len([c for c in stub.seen if c["method"] == "POST"]), posts)

    def test_ci_waits_until_a_steps_failure_never_one_said_early_and_each_wait_says_the_failures_seen(self) -> None:
        R = "cir_" + "f" * 26
        early = {"step": "go-test", "file": "calc/add_test.go", "line": 12, "words": "add_test.go:12: got 3, want 4", "log": None,
                 "early": True, "test": "TestAdd"}
        own = {"step": "go-test", "file": "calc/add_test.go", "line": 12, "words": "--- FAIL: TestAdd", "log": "logs/go-test.log"}
        # (a failure said early while its step still runs - it fails no step - then the step's own failure in its place, then the
        # end)
        at = [
            {"object": "ci_run", "id": R, "state": "running", "steps": {"total": 3, "passed": 1, "failed": 0, "reused": 0}, "failures": []},
            {"object": "ci_run", "id": R, "state": "running", "steps": {"total": 3, "passed": 1, "failed": 0, "reused": 0}, "failures": [early]},
            {"object": "ci_run", "id": R, "state": "running", "steps": {"total": 3, "passed": 1, "failed": 1, "reused": 0}, "failures": [own]},
            {"object": "ci_run", "id": R, "state": "failed", "steps": {"total": 3, "passed": 2, "failed": 1, "reused": 0}, "failures": [own]},
        ]
        waits = [0]

        def answer(c: Dict[str, Any]) -> Optional[Tuple[int, Any]]:
            if c["path"] == "/v1/ci/runs/{}/wait".format(R):
                waits[0] += 1
                return 200, at[min(waits[0] - 1, 3)]
            return None

        client, stub = self.rig(answer)
        # (answered at its step's own failure: the one said early fails no step, and the wait goes on past it)
        first = client.ci.runs.wait(R, timeout_s=600, until="failure")
        self.assertEqual((first.state, first.raw["steps"]["failed"], first.raw["failures"]), ("running", 1, [own]))
        self.assertEqual([c["query"].get("failures") for c in stub.seen], [None, "0", "1"])
        # (to its end: each wait after the first says how many failures were seen, the one said early among them)
        waits[0] = 0
        self.assertEqual(client.ci.runs.wait(R, timeout_s=600).state, "failed")
        self.assertEqual([c["query"].get("failures") for c in stub.seen[3:]], [None, "0", "1", "1"])

    def test_ci_waits_until_a_failure_go_on_past_one_said_early_which_its_step_may_take_back(self) -> None:
        R, C = "cir_" + "g" * 26, "ci_" + "g" * 26
        early = {"step": "go-test", "file": "calc/add_test.go", "line": 12, "words": "add_test.go:12: got 3, want 4", "log": None,
                 "early": True, "test": "TestAdd"}
        other = {"step": "lint", "file": "tools/lint.sh", "line": 3, "words": "not tidy", "log": "logs/lint.log"}
        # (a Go test said early as it failed beside its step's others, and passed run again alone: its step passed, and took it
        # back)
        flaky = [
            {"object": "ci_run", "id": R, "state": "running", "steps": {"total": 3, "passed": 1, "failed": 0, "reused": 0}, "failures": []},
            {"object": "ci_run", "id": R, "state": "running", "steps": {"total": 3, "passed": 1, "failed": 0, "reused": 0}, "failures": [early]},
            {"object": "ci_run", "id": R, "state": "running", "steps": {"total": 3, "passed": 2, "failed": 0, "reused": 0}, "failures": []},
            {"object": "ci_run", "id": R, "state": "passed", "steps": {"total": 3, "passed": 3, "failed": 0, "reused": 0}, "failures": []},
        ]
        # (said early, then another step failed while the first still ran: the failed step's failure is the run's)
        both = [
            {"object": "ci_run", "id": R, "state": "running", "steps": {"total": 3, "passed": 0, "failed": 0, "reused": 0}, "failures": [early]},
            {"object": "ci_run", "id": R, "state": "running", "steps": {"total": 3, "passed": 0, "failed": 1, "reused": 0},
             "failures": [early, other]},
        ]
        runs = [flaky]
        waits = [0]

        def answer(c: Dict[str, Any]) -> Optional[Tuple[int, Any]]:
            if c["method"] == "POST" and c["path"] == "/v1/ci/runs":
                return 201, {"object": "ci_run", "id": R, "state": "queued", "failures": []}
            if c["path"] == "/v1/ci/runs/{}/wait".format(R):
                waits[0] += 1
                return 200, runs[0][min(waits[0] - 1, len(runs[0]) - 1)]
            return None

        client, stub = self.rig(answer)
        passed = client.ci.runs.wait(R, timeout_s=600, until="failure")
        self.assertEqual((passed.state, passed.raw["failures"]), ("passed", []))
        self.assertEqual([c["query"].get("failures") for c in stub.seen], [None, "0", "1", "0"])
        waits[0] = 0
        ran = client.ci.run(C, branch="main", until="failure")
        self.assertEqual((ran.state, ran.failure), ("passed", None))
        runs[0], waits[0] = both, 0
        failed = client.ci.run(C, branch="main", until="failure")
        self.assertEqual((failed.state, failed.raw["failures"]), ("running", [early, other]))
        self.assertEqual((failed.failure.step, failed.failure.line), ("lint", 3))

    def test_ci_run_checks_the_changes_where_it_runs_and_answers_the_end_with_its_first_failure(self) -> None:
        import os
        import tempfile
        R, C, M = "cir_" + "b" * 26, "ci_" + "b" * 26, "m_" + "b" * 26

        def answer(c: Dict[str, Any]) -> Optional[Tuple[int, Any]]:
            p = c["path"]
            if p == "/v1/ci/repos":
                return 200, {"object": "list", "data": [{"id": C, "repo": "acme/api", "host": "github.com"}], "next": None}
            if c["method"] == "POST" and p == "/v1/ci/runs":
                return 201, {"object": "ci_run", "id": R, "state": "queued", "failures": []}
            if p == "/v1/ci/runs/{}/wait".format(R):
                return 200, {"object": "ci_run", "id": R, "state": "failed", "steps": {"passed": 1, "failed": 1},
                             "failures": [{"step": "go test ./api", "file": "api/a.go", "line": 7, "words": "want 2"}]}
            return None

        client, stub = self.rig(answer)
        home = tempfile.mkdtemp()
        os.makedirs(os.path.join(home, "api", ".git"))
        os.makedirs(os.path.join(home, "api", "src"))
        was = {k: os.environ.get(k) for k in ("WHEELMACHINE_MACHINE_ID", "WHEELMACHINE_HOME", "WHEELMACHINE_MACHINE_TREE")}
        try:
            os.environ["WHEELMACHINE_MACHINE_ID"], os.environ["WHEELMACHINE_HOME"] = M, home
            os.environ.pop("WHEELMACHINE_MACHINE_TREE", None)
            ended = client.ci.run(repo="acme/api", path=os.path.join(home, "api", "src"))
            self.assertEqual((ended.state, ended.failure.file, ended.failure.line), ("failed", "api/a.go", 7))
            started = [c for c in stub.seen if c["method"] == "POST" and c["path"] == "/v1/ci/runs"]
            self.assertEqual(started[-1]["json"], {"ci_repo": C, "machine": M, "folder": "home/api"})
            client.ci.run(C, path="work/api", machine="m_" + "c" * 26)
            self.assertEqual(stub.seen[-2]["json"], {"ci_repo": C, "machine": "m_" + "c" * 26, "folder": "work/api"})
            client.ci.run(C, branch="main")
            self.assertEqual(stub.seen[-2]["json"], {"ci_repo": C, "branch": "main"})
            client.ci.run(C, stack=[{"pull": 12}, {"pull": 13}])
            self.assertEqual(stub.seen[-2]["json"], {"ci_repo": C, "stack": [{"pull": 12}, {"pull": 13}]})
            client.ci.run(C, commit="f" * 40, workflow="ci.yml")
            self.assertEqual(stub.seen[-2]["json"], {"ci_repo": C, "commit": "f" * 40, "workflow": "ci.yml"})
            client.ci.run(C, commit="f" * 40, workflow="deploy.yml", inputs={"replicas": 3})
            self.assertEqual(stub.seen[-2]["json"], {"ci_repo": C, "commit": "f" * 40, "workflow": "deploy.yml", "inputs": {"replicas": 3}})
            with self.assertRaises(WheelmachineError):
                client.ci.run(C, inputs={})
            with self.assertRaises(WheelmachineError):
                client.ci.run(C, path=".", workflow="ci.yml")
            with self.assertRaises(WheelmachineError):
                client.ci.run(C, workflow="ci.yml", only_reached=True)
            with self.assertRaises(WheelmachineError):
                client.ci.run(C, path=".", commit="f" * 40)
            with self.assertRaises(WheelmachineError):
                client.ci.run(C, path=".", stack=[{"pull": 12}])
            del os.environ["WHEELMACHINE_MACHINE_ID"]
            with self.assertRaises(WheelmachineError):
                client.ci.run(C, path=".")
            with self.assertRaises(WheelmachineError):
                client.ci.run("acme/nope", branch="main")
        finally:
            for k, v in was.items():
                if v is None:
                    os.environ.pop(k, None)
                else:
                    os.environ[k] = v
        passed = {"object": "ci_run", "id": R, "state": "passed", "failures": []}
        from wheelmachine._work import CIRunResult
        self.assertIsNone(CIRunResult(passed).failure)

    def test_cd_reads_and_the_answers_of_people_are_there_for_their_keys(self) -> None:
        E, RL = "cde_" + "a" * 26, "cdr_" + "a" * 26

        def answer(c: Dict[str, Any]) -> Optional[Tuple[int, Any]]:
            p = c["path"]
            if p == "/v1/cd/environments":
                return 200, {"object": "list", "data": [{"id": E, "name": "staging"}], "next": None}
            if p == "/v1/cd/environments/" + E:
                return 200, {"id": E}
            if p.endswith("/promote"):
                return 202, {"id": RL, "state": "waiting"}
            if p.endswith("/rollback"):
                return 200, {"id": RL, "state": "live"}
            if p == "/v1/cd/releases":
                return 200, {"object": "list", "data": [{"id": RL}], "next": None}
            if p.endswith("/approve") or p.endswith("/deny"):
                return 403, {"code": "forbidden", "title": "A person answers", "status": 403}
            if p == "/v1/cd/previews":
                return 200, {"object": "list", "data": [{"id": "cdp_1"}], "next": None}
            if p == "/v1/cd/previews/cdp_1":
                return 200, {"id": "cdp_1"}
            return None

        client, stub = self.rig(answer)
        self.assertEqual(client.cd.environments.list()[0].name, "staging")
        client.cd.environments.list("ci_1")
        self.assertEqual(stub.seen[-1]["query"], {"ci_repo": "ci_1"})
        client.cd.releases.list(state="waiting", limit=3)
        self.assertEqual(stub.seen[-1]["query"], {"state": "waiting", "limit": "3"})
        self.assertEqual(len(client.cd.previews.list(pull_request=7)), 1)
        self.assertEqual(client.cd.previews.get("cdp_1").id, "cdp_1")
        self.assertEqual(client.cd.environments.promote(E, branch="main", ask=True).state, "waiting")
        self.assertEqual(stub.seen[-1]["json"], {"branch": "main", "ask": True})
        self.assertEqual(client.cd.environments.rollback(E).state, "live")
        for call in (client.cd.releases.approve, client.cd.releases.deny):
            with self.assertRaises(WheelmachineError) as caught:
                call(RL)
            self.assertEqual(caught.exception.status, 403)

    def test_code_mode_runs_a_program_follows_it_stops_it_lists_runs_and_searches_the_typed_calls(self) -> None:
        def run(state: str) -> Dict[str, Any]:
            return {"object": "code_run", "id": "run_1", "state": state, "result": {"ok": 1}, "logs": "", "error": None, "calls": {"total": 0}, "duration_ms": 3}

        def answer(c: Dict[str, Any]) -> Optional[Tuple[int, Any]]:
            p = c["path"]
            if c["method"] == "POST" and p == "/v1/code/runs":
                return 201, run("running")
            if c["method"] == "GET" and p == "/v1/code/runs":
                return 200, {"object": "list", "data": [run("done")]}
            if p == "/v1/code/runs/run_1" and c["method"] == "GET":
                return 200, run("done")
            if p == "/v1/code/runs/run_1/stop":
                return 200, run("stopped")
            if p == "/v1/code/search":
                return 200, {"object": "code_search", "q": c["query"].get("q", ""), "text": "declare ..."}
            return None

        client, stub = self.rig(answer)
        r = client.code_mode.run("return 1", timeout_s=10, wait_s=1)
        self.assertEqual((r.state, r.result.ok), ("running", 1))
        self.assertEqual(stub.seen[-1]["json"], {"code": "return 1", "timeout_s": 10, "wait_s": 1})
        with self.assertRaises(ValueError):
            client.code_mode.run("")
        self.assertEqual(client.code_mode.get("run_1", wait_s=5).state, "done")
        self.assertEqual(stub.seen[-1]["query"], {"wait_s": "5"})
        self.assertEqual(len(client.code_mode.runs()), 1)
        self.assertEqual(client.code_mode.stop("run_1").state, "stopped")
        self.assertEqual(client.code_mode.search("sandbox run").q, "sandbox run")
        client.code_mode.search()
        self.assertEqual(stub.seen[-1]["query"], {})


if __name__ == "__main__":
    unittest.main()
