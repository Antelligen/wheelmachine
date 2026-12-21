"""Wheelbase's databases: each call's method, path, query and body, against a stand-in that records them - the TypeScript
library's calls, by the same routes - and how an answer comes back: a Record, a page after page, a step its rules hold
raised as WaitingForApproval with the request, a wait asked again, a file sent as it is."""

from __future__ import annotations

import json
import unittest
from datetime import datetime, timezone
from typing import Any, Callable, Dict, List, Optional, Tuple

from test_work import Stub

from wheelmachine import Record, WaitingForApproval, Wheelmachine
from wheelmachine._databases import _filter_text

KEY = "ak_live_" + "c" * 40
DB = "db_" + "0" * 25 + "a"
B = "/v1/databases/" + DB
T = B + "/tables/public/orders"
HELD = {"object": "request", "id": "rq_1", "kind": "database", "way": "agent", "state": "waiting", "why": "the database's rules hold it",
        "machine": None, "holder": {"id": "p_1", "name": "", "email": ""}, "receiver": {"id": "p_1", "name": "", "email": ""},
        "asked_by": {"id": "p_1", "name": "", "email": ""}, "created_at": "2026-12-10T10:00:00Z", "expires_at": "2026-12-11T10:00:00Z"}

# (what is called, its method, its path, its query, its body: None for none)
CALLS: List[Tuple[Callable[[Any], Any], str, str, Dict[str, str], Any]] = [
    (lambda d: d.create("shop", "eu-central", size="nano", wait_s=999), "POST", "/v1/databases", {}, {"name": "shop", "place": "eu-central", "size": "nano", "wait_s": 240}),
    (lambda d: d.get(DB), "GET", B, {}, None),
    (lambda d: d.update(DB, name="shop2", forks_for={"previews": True}), "PATCH", B, {}, {"name": "shop2", "forks_for": {"previews": True}}),
    (lambda d: d.update(DB, pause_after_s=None), "PATCH", B, {}, {"pause_after_s": None}),
    (lambda d: d.delete(DB, now=True), "DELETE", B, {"now": "true"}, None),
    (lambda d: d.undelete(DB), "POST", B + "/undelete", {}, None),
    (lambda d: d.security(DB), "GET", B + "/security", {}, None),
    (lambda d: d.pause(DB), "POST", B + "/pause", {}, None),
    (lambda d: d.pause(DB, force=True), "POST", B + "/pause", {}, {"force": True}),
    (lambda d: d.resume(DB), "POST", B + "/resume", {}, None),
    (lambda d: d.connect(DB), "GET", B + "/connect", {}, None),
    (lambda d: d.activity(DB, since="1h", step="1m"), "GET", B + "/activity", {"since": "1h", "step": "1m"}, None),
    (lambda d: d.password(DB, "SCRAM-SHA-256$x"), "POST", B + "/password", {}, {"password_scram": "SCRAM-SHA-256$x"}),
    (lambda d: d.check_name("shop"), "GET", "/v1/database-names/shop", {}, None),
    (lambda d: d.sizes(), "GET", "/v1/database-sizes", {}, None),
    (lambda d: d.sql.run(DB, "select 1"), "POST", B + "/sql", {}, {"sql": "select 1"}),
    (lambda d: d.sql.pages(DB, "select 1"), "POST", B + "/sql", {}, {"sql": "select 1", "pages": True}),
    (lambda d: d.sql.next(DB, "cur_1"), "POST", B + "/sql", {}, {"cursor": "cur_1"}),
    (lambda d: d.sql.analytics(DB, "select 1"), "POST", B + "/sql", {}, {"sql": "select 1", "engine": "analytics"}),
    (lambda d: d.sql.ask(DB, "how many orders?"), "POST", B + "/ask", {}, {"question": "how many orders?"}),
    (lambda d: d.sql.stats(DB, sort="mean", limit=5), "GET", B + "/query-stats", {"sort": "mean", "limit": "5"}, None),
    (lambda d: d.sql.check(DB, "drop table t"), "POST", B + "/check-sql", {}, {"sql": "drop table t"}),
    (lambda d: d.sql.forecast(DB, "select at, n from s", horizon=7, each_column=True), "POST", B + "/forecast", {},
     {"sql": "select at, n from s", "horizon": 7, "each_column": True}),
    (lambda d: d.sql.execute(DB, "delete from t", confirm_destructive=True, write_id="w-1"), "POST", B + "/execute", {},
     {"sql": "delete from t", "confirm_destructive": True, "write_id": "w-1"}),
    (lambda d: d.sql.outcome(DB, "w-1"), "POST", B + "/sql", {}, {"write_id": "w-1"}),
    (lambda d: d.sql.move_in(DB, {"url": "https://x.example/a.csv"}, "orders", format="csv"), "POST", B + "/move-in", {},
     {"from": {"url": "https://x.example/a.csv"}, "table": "orders", "format": "csv"}),
    (lambda d: d.sql.move_in_dump(DB, {"bucket": "mine", "path": "a.dump"}, schemas=["public", "shop"]), "POST", B + "/move-in/dump", {},
     {"from": {"bucket": "mine", "path": "a.dump"}, "schemas": ["public", "shop"]}),
    (lambda d: d.migrations.list(DB), "GET", B + "/migrations", {}, None),
    (lambda d: d.migrations.apply(DB, "add_t", "create table t()"), "POST", B + "/migrations", {}, {"name": "add_t", "sql": "create table t()"}),
    (lambda d: d.migrations.propose(DB, "add_t", "create table t()", apply=False), "POST", B + "/migrations/propose", {},
     {"name": "add_t", "sql": "create table t()", "apply": False}),
    (lambda d: d.keys.list(DB), "GET", B + "/keys", {}, None),
    (lambda d: d.keys.create(DB, "public", never_ends=True), "POST", B + "/keys", {}, {"kind": "public", "never_ends": True}),
    (lambda d: d.forks.create(DB), "POST", B + "/forks", {}, None),
    (lambda d: d.forks.create(DB, name="try", wait_s=20), "POST", B + "/forks", {}, {"name": "try", "wait_s": 20}),
    (lambda d: d.replicas.create(DB, name="r1"), "POST", B + "/replicas", {}, {"name": "r1"}),
    (lambda d: d.replicas.list(DB), "GET", B + "/replicas", {}, None),
    (lambda d: d.embeddings.list(DB), "GET", B + "/embeddings", {}, None),
    (lambda d: d.embeddings.get(DB, "public", "orders"), "GET", T + "/embeddings", {}, None),
    (lambda d: d.embeddings.set(DB, "public", "orders", ["title", "notes"]), "PUT", T + "/embeddings", {}, {"from": ["title", "notes"]}),
    (lambda d: d.embeddings.off(DB, "public", "orders"), "DELETE", T + "/embeddings", {}, None),
    (lambda d: d.embeddings.search(DB, "public", "orders", "red shoes"), "POST", T + "/embeddings/search", {}, {"text": "red shoes", "limit": 10}),
    (lambda d: d.ai_columns.list(DB), "GET", B + "/ai-columns", {}, None),
    (lambda d: d.ai_columns.get(DB, "public", "orders", "mood"), "GET", T + "/ai-columns/mood", {}, None),
    (lambda d: d.ai_columns.set(DB, "public", "orders", "mood", "the note's mood", choices=["glad", "cross"]), "PUT", T + "/ai-columns/mood", {},
     {"prompt": "the note's mood", "choices": ["glad", "cross"]}),
    (lambda d: d.ai_columns.off(DB, "public", "orders", "mood"), "DELETE", T + "/ai-columns/mood", {}, None),
    (lambda d: d.sandboxes.create(DB, doing="try an index"), "POST", B + "/sandboxes", {}, {"doing": "try an index"}),
    (lambda d: d.sandboxes.list(DB), "GET", B + "/sandboxes", {}, None),
    (lambda d: d.sandboxes.changes(DB), "GET", B + "/changes", {}, None),
    (lambda d: d.sandboxes.apply(DB), "POST", B + "/apply", {}, None),
    (lambda d: d.snapshots.list(DB), "GET", B + "/snapshots", {}, None),
    (lambda d: d.snapshots.create(DB), "POST", B + "/snapshots", {}, {}),
    (lambda d: d.snapshots.restore(DB, "sn_1"), "POST", B + "/snapshots/sn_1/restore", {}, {}),
    (lambda d: d.functions.list(DB), "GET", B + "/functions", {}, None),
    (lambda d: d.functions.get(DB, "hello"), "GET", B + "/functions/hello", {}, None),
    (lambda d: d.functions.deploy(DB, "hello", {"index.ts": "export default 1"}, verify_jwt=False), "PUT", B + "/functions/hello", {},
     {"files": {"index.ts": "export default 1"}, "verify_jwt": False}),
    (lambda d: d.functions.delete(DB, "hello"), "DELETE", B + "/functions/hello", {}, None),
    (lambda d: d.functions.restore(DB, "hello", version="previous"), "POST", B + "/functions/hello/restore", {}, {"version": "previous"}),
    (lambda d: d.functions.files(DB, "hello"), "GET", B + "/functions/hello/files", {}, None),
    (lambda d: d.functions.logs(DB, "hello"), "GET", B + "/functions/hello/logs", {}, None),
    (lambda d: d.function_secrets.list(DB), "GET", B + "/function-secrets", {}, None),
    (lambda d: d.function_secrets.set(DB, "TOKEN", "v"), "PUT", B + "/function-secrets/TOKEN", {}, {"value": "v"}),
    (lambda d: d.function_secrets.delete(DB, "TOKEN"), "DELETE", B + "/function-secrets/TOKEN", {}, None),
    (lambda d: d.shares.list(DB), "GET", B + "/shares", {}, None),
    (lambda d: d.shares.shared_with_me(), "GET", "/v1/databases/shared", {}, None),
    (lambda d: d.shares.read("sh_1", "select 1"), "POST", "/v1/databases/shared/sh_1/sql", {}, {"sql": "select 1"}),
    (lambda d: d.buckets.list(DB), "GET", B + "/buckets", {}, None),
    (lambda d: d.buckets.set(DB, "mine", "s3", "s3://mine", region="eu-central-1"), "PUT", B + "/buckets/mine", {},
     {"kind": "s3", "url": "s3://mine", "region": "eu-central-1"}),
    (lambda d: d.buckets.delete(DB, "mine"), "DELETE", B + "/buckets/mine", {}, None),
    (lambda d: d.exports.list(DB), "GET", B + "/exports", {}, None),
    (lambda d: d.exports.create(DB, {"link": "mine", "path": "o/"}, table="orders", format="parquet"), "POST", B + "/exports", {},
     {"table": "orders", "to": {"link": "mine", "path": "o/"}, "format": "parquet"}),
    (lambda d: d.imports.list(DB), "GET", B + "/imports", {}, None),
    (lambda d: d.imports.create(DB, {"link": "mine", "path": "o/"}, "orders", mode="append"), "POST", B + "/imports", {},
     {"from": {"link": "mine", "path": "o/"}, "table": "orders", "mode": "append"}),
    (lambda d: d.kits.list(DB), "GET", B + "/kits", {}, None),
    (lambda d: d.kits.add(DB, "auth"), "POST", B + "/kits", {}, {"kit": "auth"}),
    (lambda d: d.rules.list(DB), "GET", B + "/rules", {}, None),
    (lambda d: d.rules.set(DB, "no_negative", "select * from t where n < 0"), "PUT", B + "/rules/no_negative", {}, {"sql": "select * from t where n < 0"}),
    (lambda d: d.rules.delete(DB, "no_negative"), "DELETE", B + "/rules/no_negative", {}, None),
    (lambda d: d.rules.check(DB), "POST", B + "/rules/check", {}, {}),
    (lambda d: d.schedules.list(DB), "GET", B + "/schedules", {}, None),
    (lambda d: d.schedules.set(DB, "nightly", when="0 3 * * *", sql=["vacuum", "analyze"], active=True), "PUT", B + "/schedules/nightly", {},
     {"when": "0 3 * * *", "sql": ["vacuum", "analyze"], "active": True}),
    (lambda d: d.schedules.delete(DB, "nightly"), "DELETE", B + "/schedules/nightly", {}, None),
    (lambda d: d.schedules.runs(DB, "nightly"), "GET", B + "/schedules/nightly/runs", {}, None),
    (lambda d: d.schedules.run(DB, "nightly"), "POST", B + "/schedules/nightly/run", {}, {}),
    (lambda d: d.history.get(DB), "GET", B + "/history", {}, None),
    (lambda d: d.history.restore(DB, datetime(2026, 11, 30, 8, 0, tzinfo=timezone.utc)), "POST", B + "/history/restore", {},
     {"to": "2026-11-30T08:00:00Z"}),
    (lambda d: d.memory.remember(DB, "likes tea", tags=["pref"]), "POST", B + "/memory", {}, {"text": "likes tea", "tags": ["pref"]}),
    (lambda d: d.memory.recall(DB, query="tea", limit=3), "POST", B + "/memory/recall", {}, {"query": "tea", "limit": 3}),
    (lambda d: d.memory.forget(DB, memory="mem_1"), "DELETE", B + "/memory/mem_1", {}, None),
    (lambda d: d.memory.forget(DB, tag="pref"), "DELETE", B + "/memory", {"tag": "pref"}, None),
    (lambda d: d.dashboards.list(DB), "GET", B + "/dashboards", {}, None),
    (lambda d: d.dashboards.get(DB, "Sales"), "GET", B + "/dashboards/Sales", {}, None),
    (lambda d: d.dashboards.make(DB, "Sales", [{"sql": "select 1", "title": "One"}]), "PUT", B + "/dashboards/Sales", {},
     {"tiles": [{"sql": "select 1", "title": "One"}]}),
    (lambda d: d.dashboards.run(DB, "Sales"), "POST", B + "/dashboards/Sales/run", {}, {}),
    (lambda d: d.dashboards.remove(DB, "Sales"), "DELETE", B + "/dashboards/Sales", {}, None),
    (lambda d: d.dashboards.restore(DB, "Sales"), "POST", B + "/dashboards/Sales/restore", {}, {}),
    (lambda d: d.tables.list(DB), "GET", B + "/tables", {}, None),
    (lambda d: d.tables.get(DB, "public", "orders"), "GET", T, {}, None),
    (lambda d: d.tables.readers(DB, "public", "orders"), "GET", T + "/readers", {}, None),
    (lambda d: d.tables.set_readers(DB, "public", "orders", "signed_in"), "PUT", T + "/readers", {}, {"readers": "signed_in"}),
    (lambda d: d.rows.add(DB, "public", "orders", [{"n": 1}], overriding=True), "POST", T + "/rows", {}, {"rows": [{"n": 1}], "overriding": True}),
    (lambda d: d.rows.change(DB, "public", "orders", [{"id": 1}], {"n": 2}), "PATCH", T + "/rows", {}, {"keys": [{"id": 1}], "set": {"n": 2}}),
    (lambda d: d.rows.remove(DB, "public", "orders", [{"id": 1}]), "DELETE", T + "/rows", {}, {"keys": [{"id": 1}]}),
    (lambda d: d.catalog.get(DB, limit=50), "GET", B + "/catalog", {"limit": "50"}, None),
    (lambda d: d.catalog.set(DB, "public", "orders", description=None, tags=["sales"]), "PATCH", B + "/catalog/public/orders", {},
     {"tags": ["sales"], "description": None}),
    (lambda d: d.links.list(DB), "GET", B + "/links", {}, None),
    (lambda d: d.agents.list(DB), "GET", B + "/agents", {}, None),
    (lambda d: d.agents.rules(DB), "GET", B + "/agents/rules", {}, None),
    (lambda d: d.live_tables.list(DB), "GET", B + "/live-tables", {}, None),
    (lambda d: d.live_tables.set(DB, "public", "orders", True), "PUT", B + "/live-tables/public/orders", {}, {"live": True}),
    (lambda d: d.analytics.list(DB), "GET", B + "/analytics-tables", {}, None),
    (lambda d: d.analytics.set(DB, "public", "orders", False), "PUT", B + "/analytics-tables/public/orders", {}, {"on": False}),
    (lambda d: d.storage.list_buckets(DB), "GET", B + "/storage/buckets", {}, None),
    (lambda d: d.storage.create_bucket(DB, "pics", public=True), "POST", B + "/storage/buckets", {}, {"name": "pics", "public": True}),
    (lambda d: d.storage.s3(DB), "GET", B + "/storage/s3", {}, None),
    (lambda d: d.storage.change_bucket(DB, "pics", file_size_limit=None), "PATCH", B + "/storage/buckets/pics", {}, {"file_size_limit": None}),
    (lambda d: d.storage.delete_bucket(DB, "pics"), "DELETE", B + "/storage/buckets/pics", {}, None),
    (lambda d: d.storage.list_objects(DB, "pics", limit=10, after="a.png"), "GET", B + "/storage/buckets/pics/objects", {"limit": "10", "after": "a.png"}, None),
    (lambda d: d.storage.delete_objects(DB, "pics", ["a.png"]), "DELETE", B + "/storage/buckets/pics/objects", {}, {"names": ["a.png"]}),
    (lambda d: d.storage.make_link(DB, "pics", "a.png", "read", seconds=60), "POST", B + "/storage/buckets/pics/links", {},
     {"name": "a.png", "for": "read", "seconds": 60}),
    (lambda d: d.cors.get(DB), "GET", B + "/cors", {}, None),
    (lambda d: d.cors.set(DB, ["https://shop.example"]), "PUT", B + "/cors", {}, {"origins": ["https://shop.example"]}),
    (lambda d: d.network.get(DB), "GET", B + "/network", {}, None),
    (lambda d: d.network.set(DB, "only", list=["203.0.113.0/24", {"address": "198.51.100.7"}]), "PUT", B + "/network", {},
     {"allow": "only", "list": ["203.0.113.0/24", {"address": "198.51.100.7"}]}),
    (lambda d: d.network.unblock(DB, " 2001:db8::/48 "), "DELETE", B + "/network/blocked/2001%3Adb8%3A%3A%2F48", {}, None),
    (lambda d: d.signin.get(DB), "GET", B + "/signin", {}, None),
    (lambda d: d.signin.set(DB, confirm_email=True, two_factor=True), "PUT", B + "/signin", {}, {"confirm_email": True, "two_factor": True}),
    (lambda d: d.signin.set(DB, site_url=None, allowed_return_addresses=["https://shop.example/back"]), "PUT", B + "/signin", {},
     {"site_url": None, "allowed_return_addresses": ["https://shop.example/back"]}),
    (lambda d: d.signin.set_way(DB, "github", True, client_id="cid", secret="s"), "PUT", B + "/signin/ways/github", {},
     {"on": True, "client_id": "cid", "secret": "s"}),
    (lambda d: d.signin.set_sso(DB, True, providers=[{"metadata_url": "https://idp.example/m", "domains": ["shop.example"]}]), "PUT",
     B + "/signin/sso", {}, {"on": True, "providers": [{"metadata_url": "https://idp.example/m", "domains": ["shop.example"]}]}),
    (lambda d: d.signin.emails(DB, limit=2, to="a@example.com"), "GET", B + "/signin/emails", {"limit": "2", "to": "a@example.com"}, None),
    (lambda d: d.users.list(DB, limit=20, search="ana"), "GET", B + "/users", {"limit": "20", "search": "ana"}, None),
    (lambda d: d.webhooks.list(DB), "GET", B + "/webhooks", {}, None),
    (lambda d: d.webhooks.calls(DB, "wh_1"), "GET", B + "/webhooks/wh_1/calls", {}, None),
    (lambda d: d.webhooks.make(DB, "orders", ["insert"], "https://hook.example"), "POST", B + "/webhooks", {},
     {"table": "orders", "on": ["insert"], "url": "https://hook.example"}),
    (lambda d: d.webhooks.delete(DB, "wh_1"), "DELETE", B + "/webhooks/wh_1", {}, None),
    (lambda d: d.connectors.list(DB), "GET", B + "/connectors", {}, None),
    (lambda d: d.connectors.make(DB, "webhook", table="orders", url="https://hook.example", signed=True), "POST", B + "/connectors", {},
     {"kind": "webhook", "table": "orders", "url": "https://hook.example", "signed": True}),
    (lambda d: d.connectors.delete(DB, "cn_1"), "DELETE", B + "/connectors/cn_1", {}, None),
    (lambda d: d.extensions.list(DB), "GET", B + "/extensions", {}, None),
    (lambda d: d.extensions.set(DB, "vector", True), "PUT", B + "/extensions/vector", {}, {"on": True}),
    (lambda d: d.queues.list(DB), "GET", B + "/queues", {}, None),
    (lambda d: d.queues.make(DB, "jobs", tries=3, function="worker"), "PUT", B + "/queues/jobs", {}, {"tries": 3, "function": "worker"}),
    (lambda d: d.queues.drop(DB, "jobs"), "DELETE", B + "/queues/jobs", {}, None),
    (lambda d: d.queues.send(DB, "jobs", [{"id": 1}], delay_s=5), "POST", B + "/queues/jobs/messages", {}, {"messages": [{"id": 1}], "delay_s": 5}),
    (lambda d: d.queues.peek(DB, "jobs", archived=True), "GET", B + "/queues/jobs/messages", {"archived": "true"}, None),
    (lambda d: d.queues.read(DB, "jobs", limit=2, hide_s=30), "POST", B + "/queues/jobs/read", {}, {"limit": 2, "hide_s": 30}),
    (lambda d: d.queues.put_back(DB, "jobs", ids=[4]), "POST", B + "/queues/jobs/put-back", {}, {"ids": [4]}),
    (lambda d: d.queues.done(DB, "jobs", 4, archive=True), "DELETE", B + "/queues/jobs/messages/4", {"archive": "true"}, None),
    (lambda d: d.requests.list(DB, status="500", path="/rest/v1/orders"), "GET", B + "/requests", {"status": "500", "path": "/rest/v1/orders"}, None),
    (lambda d: d.queries.list(DB), "GET", B + "/queries", {}, None),
    (lambda d: d.queries.save(DB, "top", "select 1"), "POST", B + "/queries", {}, {"name": "top", "sql": "select 1"}),
    (lambda d: d.queries.rename(DB, "q_1", "top2"), "PATCH", B + "/queries/q_1", {}, {"name": "top2"}),
    (lambda d: d.queries.delete(DB, "q_1"), "DELETE", B + "/queries/q_1", {}, None),
    (lambda d: d.emails.list(DB), "GET", B + "/emails", {}, None),
    (lambda d: d.emails.set(DB, "signup", "Welcome", "Hello {{ .Email }}"), "PUT", B + "/emails/signup", {}, {"subject": "Welcome", "body": "Hello {{ .Email }}"}),
]


class DatabasesCalls(unittest.TestCase):
    def rig(self, answer: Callable[[Dict[str, Any]], Optional[Tuple[int, Any]]]) -> Tuple[Wheelmachine, Stub]:
        stub = Stub(answer)
        self.addCleanup(stub.stop)
        client = Wheelmachine(api_key=KEY, base_url=stub.url, max_retries=0)
        self.addCleanup(client.close)
        return client, stub

    def test_each_call_goes_by_its_route_with_its_query_and_body(self) -> None:
        client, stub = self.rig(lambda c: (200, {"object": "x", "id": "x_1", "data": [], "next": None}))
        for i, (call, method, path, query, body) in enumerate(CALLS):
            with self.subTest(i=i, path=path):
                before = len(stub.seen)
                call(client.databases)
                self.assertEqual(len(stub.seen), before + 1)
                seen = stub.seen[-1]
                self.assertEqual((seen["method"], seen["path"]), (method, path))
                self.assertEqual(seen["query"], query)
                self.assertEqual(json.loads(seen["raw"]) if seen["raw"] else None, body)

    def test_a_call_that_makes_something_carries_an_idempotency_key_kept_when_given(self) -> None:
        client, stub = self.rig(lambda c: (201, {"object": "database", "id": DB, "state": "running"}))
        db = client.databases.create("shop", "eu-central", idempotency_key="k-1")
        self.assertEqual(stub.seen[-1]["headers"].get("idempotency-key"), "k-1")
        self.assertIsInstance(db, Record)
        self.assertEqual((db.id, db.state), (DB, "running"))
        assert db.last_response is not None
        self.assertEqual(db.last_response.status, 201)
        for make in (lambda d: d.keys.create(DB, "public"), lambda d: d.forks.create(DB), lambda d: d.snapshots.create(DB),
                     lambda d: d.rows.add(DB, "public", "orders", [{"n": 1}]), lambda d: d.queries.save(DB, "q", "select 1"),
                     lambda d: d.sql.move_in(DB, {"url": "https://x.example/a.csv"}, "a")):
            make(client.databases)
            self.assertTrue(stub.seen[-1]["headers"].get("idempotency-key"))

    def test_a_step_the_databases_rules_hold_raises_waiting_for_approval_with_the_request(self) -> None:
        client, _ = self.rig(lambda c: (202, HELD))
        for held in (lambda d: d.delete(DB), lambda d: d.pause(DB), lambda d: d.resume(DB), lambda d: d.undelete(DB),
                     lambda d: d.update(DB, size="small"), lambda d: d.signin.set(DB, two_factor=True),
                     lambda d: d.signin.set_way(DB, "google", True), lambda d: d.signin.set_sso(DB, False),
                     lambda d: d.network.set(DB, "anywhere"), lambda d: d.network.unblock(DB, "203.0.113.7"),
                     lambda d: d.webhooks.delete(DB, "wh_1"), lambda d: d.connectors.delete(DB, "cn_1"),
                     lambda d: d.tables.set_readers(DB, "public", "orders", "anyone"), lambda d: d.cors.set(DB, []),
                     lambda d: d.storage.change_bucket(DB, "pics", public=True)):
            with self.assertRaises(WaitingForApproval) as caught:
                held(client.databases)
            self.assertEqual((caught.exception.request.id, caught.exception.request.kind), ("rq_1", "database"))

    def test_the_requests_a_databases_rules_hold_are_listed_of_one_database(self) -> None:
        client, stub = self.rig(lambda c: (200, {"object": "list", "data": [HELD], "next": None}))
        held = list(client.requests.list(kind="database", database=DB, open=True))
        self.assertEqual([(r.id, r.kind, r.state) for r in held], [("rq_1", "database", "waiting")])
        self.assertEqual((stub.seen[-1]["path"], stub.seen[-1]["query"]), ("/v1/requests", {"kind": "database", "database": DB, "open": "true"}))
        with self.assertRaises(ValueError):
            client.requests.list(database=DB)
        with self.assertRaises(ValueError):
            client.requests.list(kind="machines")  # type: ignore[arg-type]

    def test_a_202_that_is_not_a_request_is_the_answer(self) -> None:
        client, _ = self.rig(lambda c: (202, {"object": "import", "id": "im_1", "state": "running"}))
        made = client.databases.imports.create(DB, {"url": "https://x.example/a.csv"}, "a")
        self.assertEqual((made.object, made.state), ("import", "running"))

    def test_lists_page_after_page_and_a_list_of_its_own_is_its_items(self) -> None:
        pages = {None: ([{"id": "db_1"}, {"id": "db_2"}], "db_2"), "db_2": ([{"id": "db_3"}], None)}

        def answer(c: Dict[str, Any]) -> Optional[Tuple[int, Any]]:
            if c["path"] in ("/v1/databases", B + "/forks", B + "/memory"):
                items, nxt = pages[c["query"].get("after")]
                return 200, {"object": "list", "data": items, "next": nxt}
            if c["path"] == B + "/replicas":
                return 200, {"object": "list", "data": [{"id": "db_r", "replay_lag_s": 40}]}
            return None

        client, stub = self.rig(answer)
        self.assertEqual([d.id for d in client.databases.list(q="shop", limit=2)], ["db_1", "db_2", "db_3"])
        self.assertEqual([c["query"] for c in stub.seen], [{"q": "shop", "limit": "2"}, {"q": "shop", "limit": "2", "after": "db_2"}])
        self.assertEqual([f.id for f in client.databases.forks.list(DB)], ["db_1", "db_2", "db_3"])
        self.assertEqual(len(list(client.databases.memory.list(DB, tag="pref"))), 3)
        self.assertEqual(stub.seen[-1]["query"], {"tag": "pref", "after": "db_2"})
        replicas = client.databases.replicas.list(DB)
        self.assertEqual([(r.id, r.replay_lag_s) for r in replicas], [("db_r", 40)])

    def test_wait_asks_for_the_state_and_its_time(self) -> None:
        client, stub = self.rig(lambda c: (200, {"object": "database", "id": DB, "state": "running"}))
        self.assertEqual(client.databases.wait(DB, timeout_s=12.5).state, "running")
        self.assertEqual((stub.seen[-1]["path"], stub.seen[-1]["query"]), (B + "/wait", {"for": "running", "timeout_s": "13"}))
        with self.assertRaises(ValueError):
            client.databases.wait(DB, timeout_s=-1)

    def test_a_file_for_a_move_in_is_sent_as_it_is(self) -> None:
        client, stub = self.rig(lambda c: (201, {"object": "move_in_file", "name": "a.csv", "url": "https://files.example/a.csv"}))
        put = client.databases.imports.put_file(DB, "a.csv", b"id,n\n1,2\n")
        self.assertEqual((stub.seen[-1]["method"], stub.seen[-1]["path"], stub.seen[-1]["raw"]), ("PUT", B + "/move-in/files/a.csv", "id,n\n1,2\n"))
        self.assertEqual(put.url, "https://files.example/a.csv")

    def test_rows_are_filtered_as_the_api_writes_a_filter(self) -> None:
        # each filter is column.op.value, a value that is not a string as its JSON, or column.op where it takes none
        self.assertEqual([_filter_text(f) for f in ({"column": "n", "op": "gt", "value": 2}, {"column": "note", "op": "is_null"}, "state.eq.paid",
                                                    {"column": "id", "op": "in", "value": [1, 2]}, {"column": "s", "op": "eq", "value": "a.b"})],
                         ["n.gt.2", "note.is_null", "state.eq.paid", "id.in.[1,2]", "s.eq.a.b"])
        client, stub = self.rig(lambda c: (200, {"object": "rows", "rows": []}))
        client.databases.rows.list(DB, "public", "orders", limit=5, order="id.desc", filter=[{"column": "n", "op": "gt", "value": 2}])
        self.assertEqual((stub.seen[-1]["path"], stub.seen[-1]["query"]), (T + "/rows", {"limit": "5", "order": "id.desc", "filter": "n.gt.2"}))

    def test_what_is_wrong_is_said_before_anything_is_sent(self) -> None:
        client, stub = self.rig(lambda c: (200, {}))
        d = client.databases
        for bad in (lambda: d.sql.next(DB, ""), lambda: d.sql.outcome(DB, "no spaces"), lambda: d.sql.execute(DB, "x", write_id="a" * 65),
                    lambda: d.memory.forget(DB), lambda: d.memory.forget(DB, memory="m", tag="t"), lambda: d.network.unblock(DB, "  "),
                    lambda: d.history.restore(DB, datetime(2026, 11, 30)), lambda: d.get(""), lambda: d.signin.emails(DB, limit=0)):
            with self.assertRaises(ValueError):
                bad()
        with self.assertRaises(TypeError):
            d.queues.done(DB, "jobs", True)  # type: ignore[arg-type]
        self.assertEqual(stub.seen, [])


if __name__ == "__main__":
    unittest.main()
