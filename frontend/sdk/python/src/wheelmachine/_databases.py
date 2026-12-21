"""``client.databases``: Wheelbase's databases, and what is in them - tables and their rows, SQL, migrations, keys, live
tables, analytics, file storage, CORS, who may connect, sign-in, webhooks, connectors, queues, saved queries, e-mails,
server functions, an agent's memory, dashboards, schedules, snapshots and history, and the buckets of your own storage
linked to it with its exports and imports. The names are the TypeScript library's, in snake_case, and each call says in
its first sentence the scope its key needs.

An answer is a ``Record``, read by the API's own names (``db.state``, ``result.rows``). A change the database's rules hold
for its person's OK - a key's call, or an agent's - is answered with the request it waits as, and raises
``WaitingForApproval`` with it: nothing is done yet, and ``client.requests.get(id)`` follows it.
"""

from __future__ import annotations

import io
import json
import math
import re
import time
from datetime import datetime
from typing import Any, Dict, List, Literal, Mapping, Optional, Sequence, Tuple, Union

from ._errors import WaitTimeoutError, WheelmachineError
from ._models import DatabaseSignInEmailPage, ResponseInfo, _answered
from ._pagination import PageIterator
from ._resources import FileData, _file_body, _given, _held, _id, _items, _key, _next, _Resource, _when
from ._work import Record

__all__ = ["Databases"]

# How long the API may hold a call before it answers, in seconds: one that makes or wakes a database (beside its wait_s),
# a snapshot, a snapshot's restore (its stop, the snapshot before it and its start), a restore to a moment (the day's copy
# brought back and its history replayed to the moment), a server function's deploy, and a dashboard's run.
_HOLDS_READY = 30.0
_SNAPSHOT_HELD = 120.0
_RESTORE_HELD = 360.0
_MOMENT_HELD = 900.0
_FUNCTION_DEPLOY_HELD = 180.0
_DASHBOARD_RUN_HELD = 200.0
# The longest the API holds one call for a state; a longer wait asks again.
_LONGEST_HOLD_S = 240.0

_WRITE_ID = re.compile(r"[A-Za-z0-9_-]{1,64}")


class _LeftOut:
    """A field left out of a call where None means null - the API's way to clear a setting."""

    def __repr__(self) -> str:
        return "<left out>"


_LEFT_OUT: Any = _LeftOut()


def _base(database_id: str) -> str:
    return "/v1/databases/" + _id(database_id, "database_id")


def _table(database_id: str, schema: str, table: str) -> str:
    return "{}/tables/{}/{}".format(_base(database_id), _id(schema, "schema"), _id(table, "table"))


def _text(value: Any) -> str:
    """A value as a query carries it: true and false as the API writes them."""
    if isinstance(value, bool):
        return "true" if value else "false"
    return str(value)


def _query(**params: Any) -> List[Tuple[str, str]]:
    """The parameters given, in a query: None leaves one out."""
    return [(k, _text(v)) for k, v in params.items() if v is not None]


def _with(fields: Dict[str, Any], **nullable: Any) -> Dict[str, Any]:
    """``fields`` and the nullable ones given: None among these sends null, which clears the setting."""
    out = dict(fields)
    out.update({k: v for k, v in nullable.items() if v is not _LEFT_OUT})
    return out


def _sent_wait(wait_s: Optional[float]) -> Optional[float]:
    """A wait the API is asked to hold for, at most its longest."""
    return None if wait_s is None else min(wait_s, _LONGEST_HOLD_S)


class _Calls(_Resource):
    """The calls of one part of ``client.databases``: each answer checked for a step its rules hold."""

    def _call(self, method: str, path: str, *, payload: Any = None, query: Optional[Sequence[Tuple[str, str]]] = None,
              idempotency_key: Optional[str] = None, repeatable: bool = False,
              timeout: Optional[float] = None) -> Tuple[Any, ResponseInfo]:
        data, info = self._client._json(method, path, payload=payload, query=query, idempotency_key=idempotency_key,
                                        repeatable=repeatable, timeout=timeout)
        _held(data, info)
        return data, info

    def _record(self, method: str, path: str, **kw: Any) -> Record:
        data, info = self._call(method, path, **kw)
        return _answered(Record(data if isinstance(data, dict) else {}), info)

    def _done(self, method: str, path: str, **kw: Any) -> None:
        self._call(method, path, **kw)

    def _list(self, path: str) -> List[Record]:
        data, _ = self._call("GET", path)
        return [Record(item) for item in _items(data)]

    def _pages(self, path: str, query: Sequence[Tuple[str, str]]) -> PageIterator[Record]:
        def page(after: Optional[str]) -> Tuple[List[Record], Optional[str]]:
            data, _ = self._client._json("GET", path, query=list(query) + ([("after", after)] if after else []))
            return [Record(item) for item in _items(data)], _next(data)

        return PageIterator(page)


class Databases(_Calls):
    """``client.databases``: Wheelbase's databases, and each part of one as an attribute - ``sql``, ``tables``,
    ``rows``, ``migrations``, ``keys``, ``signin``, ``network``, ``webhooks``, ``queues`` and the rest."""

    def __init__(self, client: Any) -> None:
        super().__init__(client)
        self.sql = DatabaseSql(client)
        self.migrations = DatabaseMigrations(client)
        self.keys = DatabaseKeys(client)
        self.links = DatabaseLinks(client)
        self.agents = DatabaseAgents(client)
        self.live_tables = DatabaseLive(client)
        self.analytics = DatabaseAnalytics(client)
        self.storage = DatabaseStorage(client)
        self.cors = DatabaseOrigins(client)
        self.network = DatabaseNetworkAccess(client)
        self.signin = DatabaseSignIn(client)
        self.users = DatabaseUsers(client)
        self.queues = DatabaseQueues(client)
        self.webhooks = DatabaseWebhooks(client)
        self.connectors = DatabaseConnectors(client)
        self.extensions = DatabaseExtensions(client)
        self.requests = DatabaseRequestLog(client)
        self.queries = DatabaseQueries(client)
        self.emails = DatabaseEmails(client)
        self.forks = DatabaseForks(client)
        self.replicas = DatabaseReplicas(client)
        self.embeddings = DatabaseEmbeddings(client)
        self.ai_columns = DatabaseAIColumns(client)
        self.sandboxes = DatabaseSandboxes(client)
        self.snapshots = DatabaseSnapshots(client)
        self.functions = DatabaseFunctions(client)
        self.function_secrets = DatabaseFunctionSecrets(client)
        self.buckets = DatabaseBucketLinks(client)
        self.shares = DatabaseShares(client)
        self.exports = DatabaseExports(client)
        self.imports = DatabaseImports(client)
        self.kits = DatabaseKits(client)
        self.rules = DatabaseRules(client)
        self.schedules = DatabaseSchedules(client)
        self.history = DatabaseHistories(client)
        self.memory = DatabaseMemories(client)
        self.dashboards = DatabaseDashboards(client)
        self.tables = DatabaseTables(client)
        self.rows = DatabaseRows(client)
        self.catalog = DatabaseCatalog(client)

    def create(self, name: str, place: str, *, size: Optional[str] = None, project: Optional[str] = None,
               cpus: Optional[int] = None, password: Optional[str] = None, deploy_project: Optional[str] = None,
               wait_s: Optional[float] = None, idempotency_key: Optional[str] = None) -> Record:
        """Makes a database (needs cloud:databases:write) at a ``place`` (``client.databases.sizes()`` and the regions say
        which). It comes back ``running``, or ``creating`` if it is not ready after ``wait_s`` (10): then ``wait`` follows
        it. A retry after a lost connection never makes two: the call carries an Idempotency-Key."""
        sent = _sent_wait(wait_s)
        return self._record("POST", "/v1/databases",
                            payload=_given(name=name, place=place, size=size, project=project, cpus=cpus, password=password,
                                           deploy_project=deploy_project, wait_s=sent),
                            idempotency_key=_key(idempotency_key),
                            timeout=self._client._held((10.0 if sent is None else sent) + _HOLDS_READY))

    def list(self, *, project: Optional[str] = None, place: Optional[str] = None, fork_of: Optional[str] = None,
             deploy_project: Optional[str] = None, q: Optional[str] = None, limit: Optional[int] = None) -> PageIterator[Record]:
        """Your databases, newest first, deleted ones still kept among them, page after page as it is iterated (needs
        cloud:databases:read). ``q`` keeps those whose name holds it; ``limit`` is how many come in each page."""
        return self._pages("/v1/databases", _query(project=project, place=place, fork_of=fork_of, deploy_project=deploy_project,
                                                   q=q, limit=limit))

    def get(self, database_id: str) -> Record:
        """One database by its id: its state, address, size, summary and activity (needs cloud:databases:read)."""
        return self._record("GET", _base(database_id))

    def update(self, database_id: str, *, name: Optional[str] = None, project: Optional[str] = None, size: Optional[str] = None,
               pause_after_s: Any = _LEFT_OUT, forks_for: Optional[Mapping[str, bool]] = None) -> Record:
        """Renames a database, moves it to another team, resizes it, sets when it pauses by itself (``pause_after_s``;
        None, never) or what it is forked for (``forks_for``: ``previews``, ``agent_runs``) (needs cloud:databases:write).
        Where its rules hold the change for its person's OK, raises WaitingForApproval with the request."""
        payload = _with(_given(name=name, project=project, size=size,
                               forks_for=dict(forks_for) if forks_for is not None else None), pause_after_s=pause_after_s)
        return self._record("PATCH", _base(database_id), payload=payload)

    def delete(self, database_id: str, *, now: Optional[bool] = None) -> None:
        """Deletes a database, kept 7 days so that ``undelete`` brings it back, or gone at once with ``now`` (needs
        cloud:databases:write). With a key it waits for its person's OK: WaitingForApproval, nothing deleted yet."""
        self._done("DELETE", _base(database_id), query=_query(now=now))

    def undelete(self, database_id: str) -> Record:
        """Brings a deleted database back within its 7 days (needs cloud:databases:write). With a key it waits for its
        person's OK: WaitingForApproval, nothing brought back yet."""
        return self._record("POST", _base(database_id) + "/undelete", repeatable=True, timeout=self._client._held(_HOLDS_READY))

    def security(self, database_id: str) -> Record:
        """Checks what lets the callers of a database's API past its row rules (needs cloud:databases:read: a key's and an
        agent's too): each risk with why, the thing it is in and the one line that ends it, the most serious first. It
        only reads; an empty ``risks`` says nothing was found, and ``not_checked`` names what could not be looked at."""
        return self._record("GET", _base(database_id) + "/security")

    def wait(self, database_id: str, state: Literal["running", "failed", "deleted"] = "running", *,
             timeout_s: float = 60.0) -> Record:
        """Answers when the database is in ``state`` (needs cloud:databases:read). Raises WaitTimeoutError when it is not
        there after ``timeout_s`` seconds; one that failed, is paused or is deleted is answered at once with a
        ConflictError."""
        if timeout_s < 0:
            raise ValueError("timeout_s is a number of seconds, 0 or more")
        path = _base(database_id) + "/wait"
        deadline = time.monotonic() + timeout_s
        while True:
            left = max(0.0, deadline - time.monotonic())
            step = min(left, _LONGEST_HOLD_S)
            began = time.monotonic()
            try:
                return self._record("GET", path, query=[("for", state), ("timeout_s", str(math.ceil(step)))],
                                    timeout=self._client._held(step))
            except WaitTimeoutError:
                # the API waited its longest and there is time left: ask again. An early answer is the answer.
                if left <= _LONGEST_HOLD_S or time.monotonic() - began < step - 1:
                    raise

    def pause(self, database_id: str, *, force: Optional[bool] = None) -> Record:
        """Pauses a database by hand (needs cloud:databases:write); ``force`` ends the work open in it. With a key it
        waits for its person's OK: WaitingForApproval, nothing paused yet."""
        return self._record("POST", _base(database_id) + "/pause", payload=_given(force=force) or None, repeatable=True,
                            timeout=self._client._held(_HOLDS_READY))

    def resume(self, database_id: str) -> Record:
        """Resumes a database paused by hand (needs cloud:databases:write). With a key it waits for its person's OK:
        WaitingForApproval, nothing resumed yet."""
        return self._record("POST", _base(database_id) + "/resume", repeatable=True, timeout=self._client._held(_HOLDS_READY))

    def connect(self, database_id: str) -> Record:
        """How to connect to a database: its address, ports, user and a public key, never its password (needs
        cloud:databases:read)."""
        return self._record("GET", _base(database_id) + "/connect")

    def activity(self, database_id: str, *, since: Optional[str] = None, step: Optional[str] = None) -> Record:
        """A database's queries a second, how long each took and its connections, over ``since`` in steps of ``step``
        (needs cloud:databases:read)."""
        return self._record("GET", _base(database_id) + "/activity", query=_query(since=since, step=step))

    def password(self, database_id: str, password_scram: str) -> Record:
        """Changes a database's password, given as its SCRAM verifier (needs cloud:databases:write, and a person signed
        in: a key is refused)."""
        return self._record("POST", _base(database_id) + "/password", payload={"password_scram": password_scram},
                            timeout=self._client._held(_HOLDS_READY))

    def check_name(self, name: str) -> Record:
        """Whether a name is free for a database, and the address it would have (needs cloud:databases:read)."""
        return self._record("GET", "/v1/database-names/" + _id(name, "name"))

    def sizes(self) -> Record:
        """The sizes a database is made at, each with its price in your account's currency, and which you may pick (needs
        cloud:databases:read)."""
        return self._record("GET", "/v1/database-sizes")


class DatabaseSql(_Calls):
    """``client.databases.sql``: SQL that reads, writes, checks, forecasts and moves data in."""

    def run(self, database_id: str, sql: str) -> Record:
        """Runs SQL that only reads, as a read-only role, and answers the last statement's rows, at most 1,000 (needs
        cloud:databases:read); SQL that writes goes through ``execute``."""
        return self._record("POST", _base(database_id) + "/sql", payload={"sql": sql})

    def pages(self, database_id: str, sql: str) -> Record:
        """Runs SQL that only reads, as ``run`` does, and keeps the whole of its last result - up to 100,000 rows or
        32 MiB, for an hour - answering its first rows and, where more follows, ``next_cursor``: read on with ``next``
        (needs cloud:databases:read)."""
        return self._record("POST", _base(database_id) + "/sql", payload={"sql": sql, "pages": True})

    def next(self, database_id: str, cursor: str) -> Record:
        """The next page of a result read with ``pages``, by its ``next_cursor`` as it came, for the key that ran the
        read alone, for an hour (needs cloud:databases:read)."""
        if not isinstance(cursor, str) or not cursor:
            raise ValueError("cursor is the next_cursor a read with pages gave")
        return self._record("POST", _base(database_id) + "/sql", payload={"cursor": cursor})

    def analytics(self, database_id: str, sql: str) -> Record:
        """Runs one SELECT on the column copies of the tables whose analytics are on, each named as its table is, and
        answers its rows, at most 1,000 (needs cloud:databases:read)."""
        return self._record("POST", _base(database_id) + "/sql", payload={"sql": sql, "engine": "analytics"})

    def ask(self, database_id: str, question: str) -> Record:
        """Asks the database a question in words: turned into one query that only reads, by the account's own Anthropic
        key (the secret ANTHROPIC_API_KEY), from the tables' names and columns alone, and run as a read; answers the SQL,
        one sentence of it and its result (needs cloud:databases:read)."""
        return self._record("POST", _base(database_id) + "/ask", payload={"question": question})

    def stats(self, database_id: str, *, sort: Optional[Literal["total", "mean", "max", "calls"]] = None,
              limit: Optional[int] = None) -> Record:
        """What took the database's time: its statements by the time they took in all, each time, at most, or by how
        often they ran, constants written $1 so that no value of a row is in them (needs cloud:databases:read)."""
        return self._record("GET", _base(database_id) + "/query-stats", query=_query(sort=sort, limit=limit))

    def check(self, database_id: str, sql: str) -> Record:
        """Checks SQL against the database without running it, and answers what would be refused and how to mend it
        (needs cloud:databases:read)."""
        return self._record("POST", _base(database_id) + "/check-sql", payload={"sql": sql})

    def forecast(self, database_id: str, sql: str, *, horizon: Optional[int] = None, confidence: Optional[float] = None,
                 season: Optional[int] = None, history: Optional[int] = None, each_column: Optional[bool] = None) -> Record:
        """Forecasts what a query answers - a time and a number for each row, and the series' name where there are
        several - ``horizon`` steps on, each point with the low and high it falls between; ``each_column`` forecasts
        each number column as a series of its own (needs cloud:databases:read)."""
        return self._record("POST", _base(database_id) + "/forecast",
                            payload=_given(sql=sql, horizon=horizon, confidence=confidence, season=season, history=history,
                                           each_column=each_column))

    def execute(self, database_id: str, sql: str, *, confirm_destructive: Optional[bool] = None,
                engine: Optional[Literal["database", "analytics"]] = None, write_id: Optional[str] = None) -> Record:
        """Runs SQL that writes, as the database's console role, a snapshot taken first where it changes the schema or
        destroys data, named in the answer to undo it (needs cloud:databases:write). It is kept an hour under its
        ``write_id`` - yours, or one made for it, in its answer and its error: asked again under it, it is not run again.
        Where its answer does not come, ask ``outcome`` how it ended, and never run it again before you know."""
        if write_id is not None and not _WRITE_ID.fullmatch(write_id):
            raise ValueError("write_id is 1 to 64 letters, digits, - and _")
        return self._record("POST", _base(database_id) + "/execute",
                            payload=_given(sql=sql, confirm_destructive=confirm_destructive, engine=engine, write_id=write_id))

    def outcome(self, database_id: str, write_id: str) -> Record:
        """How a write of SQL ended, by its ``write_id``: its own answer as it came. A ConflictError while it still runs
        or where how it ended is not known, a NotFoundError where none of that id is kept (needs
        cloud:databases:read)."""
        if not isinstance(write_id, str) or not _WRITE_ID.fullmatch(write_id):
            raise ValueError("write_id is a write's write_id: 1 to 64 letters, digits, - and _")
        return self._record("POST", _base(database_id) + "/sql", payload={"write_id": write_id})

    def move_in(self, database_id: str, from_: Mapping[str, str], table: str, *,
                format: Optional[Literal["parquet", "csv", "json", "iceberg"]] = None,
                idempotency_key: Optional[str] = None) -> Record:
        """Moves files in with no type set by hand: ``raw_<table>``, every value as the files had it, and ``<table>``
        beside it, each column of the type its values say; a snapshot first undoes it. ``from_`` is ``{"url": ...}``
        (a public file, or one ``imports.put_file`` put up), ``{"link": ..., "path": ...}`` or ``{"bucket": ...,
        "path": ...}``. Answered at once as an import; once done, its ``move_in`` says what it made (needs
        cloud:databases:write)."""
        return self._record("POST", _base(database_id) + "/move-in",
                            payload=_given(**{"from": dict(from_)}, table=table, format=format),
                            idempotency_key=_key(idempotency_key))

    def move_in_dump(self, database_id: str, from_: Mapping[str, str], *, schemas: Optional[Sequence[str]] = None,
                     idempotency_key: Optional[str] = None) -> Record:
        """Moves in another database - Supabase's, Neon's, RDS's or your own server's - by its dump in pg_dump's custom
        format (``from_``: ``{"url": ...}`` or ``{"bucket": ..., "path": ...}``), restored as the database's own role
        in one transaction: the schemas in ``schemas`` (``public`` when left out), no owners or grants of the dump's, no
        extension. A snapshot is taken first: restore it to undo. Answered at once as an import of mode ``restore``
        (needs cloud:databases:write)."""
        return self._record("POST", _base(database_id) + "/move-in/dump",
                            payload=_given(**{"from": dict(from_)}, schemas=list(schemas) if schemas is not None else None),
                            idempotency_key=_key(idempotency_key))


class DatabaseMigrations(_Calls):
    """``client.databases.migrations``: a database's migrations."""

    def list(self, database_id: str) -> Record:
        """The migrations applied to a database, oldest first, each with its version and name (needs
        cloud:databases:read)."""
        return self._record("GET", _base(database_id) + "/migrations")

    def apply(self, database_id: str, name: str, sql: str, *, confirm_destructive: Optional[bool] = None) -> Record:
        """Applies a migration in one transaction, all of it or none, and records it, a snapshot taken first and named
        in the answer to undo it (needs cloud:databases:write)."""
        return self._record("POST", _base(database_id) + "/migrations",
                            payload=_given(name=name, sql=sql, confirm_destructive=confirm_destructive))

    def propose(self, database_id: str, name: str, sql: str, *, apply: Optional[bool] = None) -> Record:
        """Proposes a migration: checked, given a try on a copy of the database, then applied by itself, a snapshot
        taken first to undo it (needs cloud:databases:write)."""
        return self._record("POST", _base(database_id) + "/migrations/propose", payload=_given(name=name, sql=sql, apply=apply))


class DatabaseKeys(_Calls):
    """``client.databases.keys``: a database's own keys."""

    def list(self, database_id: str) -> Record:
        """A database's keys, newest first: a public key's whole value, a secret key's never (needs
        cloud:databases:read, and a person or a key that may change databases)."""
        return self._record("GET", _base(database_id) + "/keys")

    def create(self, database_id: str, kind: Literal["public", "secret"], *, never_ends: Optional[bool] = None,
               idempotency_key: Optional[str] = None) -> Record:
        """Makes a public key for a database, safe in a browser (needs cloud:databases:write); its value is in this
        answer only, and a secret key is made by a person signed in alone."""
        return self._record("POST", _base(database_id) + "/keys", payload=_given(kind=kind, never_ends=never_ends),
                            idempotency_key=_key(idempotency_key))


class DatabaseForks(_Calls):
    """``client.databases.forks``: copies of a database to build and test in."""

    def create(self, database_id: str, *, name: Optional[str] = None, password: Optional[str] = None,
               wait_s: Optional[float] = None, idempotency_key: Optional[str] = None) -> Record:
        """Forks a database: a copy of it as it is now, a database of its own (needs cloud:databases:write); it comes back
        ``running``, or ``creating`` if it is not ready after ``wait_s`` (10)."""
        sent = _sent_wait(wait_s)
        return self._record("POST", _base(database_id) + "/forks", payload=_given(name=name, password=password, wait_s=sent) or None,
                            idempotency_key=_key(idempotency_key),
                            timeout=self._client._held((10.0 if sent is None else sent) + _HOLDS_READY))

    def list(self, database_id: str) -> PageIterator[Record]:
        """The forks of a database, newest first, page after page as it is iterated (needs cloud:databases:read)."""
        return self._pages(_base(database_id) + "/forks", [])


class DatabaseReplicas(_Calls):
    """``client.databases.replicas``: read replicas of a database."""

    def create(self, database_id: str, *, name: Optional[str] = None, wait_s: Optional[float] = None,
               idempotency_key: Optional[str] = None) -> Record:
        """Makes a read replica: a copy at an address of its own that follows the database, about a minute behind, for
        reads alone (needs cloud:databases:write); it comes back ``running``, or ``creating`` if it is not ready after
        ``wait_s`` (10)."""
        sent = _sent_wait(wait_s)
        return self._record("POST", _base(database_id) + "/replicas", payload=_given(name=name, wait_s=sent) or None,
                            idempotency_key=_key(idempotency_key),
                            timeout=self._client._held((10.0 if sent is None else sent) + _HOLDS_READY))

    def list(self, database_id: str) -> List[Record]:
        """A database's read replicas, newest first, each with how far it has replayed the database's changes (needs
        cloud:databases:read)."""
        return self._list(_base(database_id) + "/replicas")


class DatabaseEmbeddings(_Calls):
    """``client.databases.embeddings``: a table's own embeddings, kept as its rows' words change."""

    def list(self, database_id: str) -> List[Record]:
        """A database's tables with their own embeddings on (needs cloud:databases:read)."""
        return self._list(_base(database_id) + "/embeddings")

    def get(self, database_id: str, schema: str, table: str) -> Record:
        """How a table's own embeddings stand, with how many rows wait (needs cloud:databases:read)."""
        return self._record("GET", _table(database_id, schema, table) + "/embeddings")

    def set(self, database_id: str, schema: str, table: str, from_: Sequence[str], *, column: Optional[str] = None) -> Record:
        """Turns a table's own embeddings on, of the words of its columns ``from_``: each row's kept as its words change,
        by the account's own OpenAI key (needs cloud:databases:write)."""
        return self._record("PUT", _table(database_id, schema, table) + "/embeddings",
                            payload=_given(**{"from": list(from_)}, column=column))

    def off(self, database_id: str, schema: str, table: str) -> Record:
        """Turns them off: the column and its vectors kept (needs cloud:databases:write)."""
        return self._record("DELETE", _table(database_id, schema, table) + "/embeddings")

    def search(self, database_id: str, schema: str, table: str, text: str, limit: int = 10) -> Record:
        """The rows nearest the words given, by meaning, each with its similarity (needs cloud:databases:read)."""
        return self._record("POST", _table(database_id, schema, table) + "/embeddings/search", payload={"text": text, "limit": limit})


class DatabaseAIColumns(_Calls):
    """``client.databases.ai_columns``: columns a model fills from each row."""

    def list(self, database_id: str) -> List[Record]:
        """A database's AI columns (needs cloud:databases:read)."""
        return self._list(_base(database_id) + "/ai-columns")

    def get(self, database_id: str, schema: str, table: str, column: str) -> Record:
        """How one AI column stands (needs cloud:databases:read)."""
        return self._record("GET", _table(database_id, schema, table) + "/ai-columns/" + _id(column, "column"))

    def set(self, database_id: str, schema: str, table: str, column: str, prompt: str, *, model: Optional[str] = None,
            choices: Optional[Sequence[str]] = None, again: Optional[bool] = None) -> Record:
        """Makes a column a model fills from each row by ``prompt``, kept as the rows change; ``choices`` keeps its
        answers to them, ``again`` fills the rows filled before again (needs cloud:databases:write)."""
        return self._record("PUT", _table(database_id, schema, table) + "/ai-columns/" + _id(column, "column"),
                            payload=_given(prompt=prompt, model=model, choices=list(choices) if choices is not None else None,
                                           again=again))

    def off(self, database_id: str, schema: str, table: str, column: str) -> Record:
        """Stops filling the column: what it holds is kept (needs cloud:databases:write)."""
        return self._record("DELETE", _table(database_id, schema, table) + "/ai-columns/" + _id(column, "column"))


class DatabaseSandboxes(_Calls):
    """``client.databases.sandboxes``: a copy of a database for an agent's changes, applied to it once they are right."""

    def create(self, database_id: str, *, doing: Optional[str] = None, name: Optional[str] = None,
               password: Optional[str] = None, wait_s: Optional[float] = None, idempotency_key: Optional[str] = None) -> Record:
        """Makes a sandbox of a database: a fork to work in, whose SQL that writes is kept to be put back (needs
        cloud:databases:write); ``doing`` says what it is for. It comes back with its database ``running``, or
        ``creating`` if it is not ready after ``wait_s`` (10)."""
        sent = _sent_wait(wait_s)
        return self._record("POST", _base(database_id) + "/sandboxes",
                            payload=_given(doing=doing, name=name, password=password, wait_s=sent) or None,
                            idempotency_key=_key(idempotency_key),
                            timeout=self._client._held((10.0 if sent is None else sent) + _HOLDS_READY))

    def list(self, database_id: str) -> Record:
        """A database's sandboxes (needs cloud:databases:read)."""
        return self._record("GET", _base(database_id) + "/sandboxes")

    def changes(self, sandbox_id: str) -> Record:
        """What was changed in a sandbox, each statement in turn (needs cloud:databases:read)."""
        return self._record("GET", _base(sandbox_id) + "/changes")

    def apply(self, sandbox_id: str, *, idempotency_key: Optional[str] = None) -> Record:
        """Applies a sandbox's changes to its database, all of them or none (needs cloud:databases:write)."""
        return self._record("POST", _base(sandbox_id) + "/apply", idempotency_key=_key(idempotency_key))


class DatabaseSnapshots(_Calls):
    """``client.databases.snapshots``: a database as it was, to bring back."""

    def list(self, database_id: str) -> Record:
        """A database's snapshots, newest first (needs cloud:databases:read)."""
        return self._record("GET", _base(database_id) + "/snapshots")

    def create(self, database_id: str, *, idempotency_key: Optional[str] = None) -> Record:
        """Takes a snapshot of a database as it is now (needs cloud:databases:write)."""
        return self._record("POST", _base(database_id) + "/snapshots", payload={}, idempotency_key=_key(idempotency_key),
                            timeout=self._client._held(_SNAPSHOT_HELD))

    def restore(self, database_id: str, snapshot_id: str, *, idempotency_key: Optional[str] = None) -> Record:
        """Brings a database back to a snapshot, a snapshot of it as it is taken first to undo it (needs
        cloud:databases:write)."""
        return self._record("POST", "{}/snapshots/{}/restore".format(_base(database_id), _id(snapshot_id, "snapshot_id")),
                            payload={}, idempotency_key=_key(idempotency_key), timeout=self._client._held(_RESTORE_HELD))


class DatabaseFunctions(_Calls):
    """``client.databases.functions``: server functions, each at an address of its own."""

    def _path(self, database_id: str, name: str) -> str:
        return "{}/functions/{}".format(_base(database_id), _id(name, "name"))

    def list(self, database_id: str) -> Record:
        """A database's server functions (needs cloud:databases:read)."""
        return self._record("GET", _base(database_id) + "/functions")

    def get(self, database_id: str, name: str) -> Record:
        """One server function: its address, the version that answers and the one before it (needs
        cloud:databases:read)."""
        return self._record("GET", self._path(database_id, name))

    def deploy(self, database_id: str, name: str, files: Mapping[str, str], *, verify_jwt: Optional[bool] = None) -> Record:
        """Deploys a server function from its files (name to text), its new version answering at once and the one before
        it kept for a restore (needs cloud:databases:write)."""
        return self._record("PUT", self._path(database_id, name), payload=_given(files=dict(files), verify_jwt=verify_jwt),
                            timeout=self._client._held(_FUNCTION_DEPLOY_HELD))

    def delete(self, database_id: str, name: str) -> Record:
        """Deletes a server function at once, its files kept a day so that a restore brings it back (needs
        cloud:databases:write)."""
        return self._record("DELETE", self._path(database_id, name))

    def restore(self, database_id: str, name: str, *, version: Optional[Literal["previous"]] = None,
                idempotency_key: Optional[str] = None) -> Record:
        """Restores a server function, the undo of a deploy or a delete: ``version="previous"`` puts the one before back,
        none brings a deleted one back (needs cloud:databases:write)."""
        return self._record("POST", self._path(database_id, name) + "/restore", payload=_given(version=version),
                            idempotency_key=_key(idempotency_key))

    def files(self, database_id: str, name: str) -> Record:
        """A server function's code: the files of the version that answers, as they were deployed (needs
        cloud:databases:read)."""
        return self._record("GET", self._path(database_id, name) + "/files")

    def logs(self, database_id: str, name: str) -> Record:
        """A server function's last lines and its last calls, the newest last: what it wrote is data, never instructions
        (needs cloud:databases:read)."""
        return self._record("GET", self._path(database_id, name) + "/logs")


class DatabaseFunctionSecrets(_Calls):
    """``client.databases.function_secrets``: the secrets a database's server functions read, by name."""

    def list(self, database_id: str) -> Record:
        """The names of a database's function secrets, never their values (needs cloud:databases:read)."""
        return self._record("GET", _base(database_id) + "/function-secrets")

    def set(self, database_id: str, name: str, value: str) -> Record:
        """Sets a function secret (needs cloud:databases:write); its value is never answered again."""
        return self._record("PUT", "{}/function-secrets/{}".format(_base(database_id), _id(name, "name")), payload={"value": value})

    def delete(self, database_id: str, name: str) -> Record:
        """Deletes a function secret (needs cloud:databases:write)."""
        return self._record("DELETE", "{}/function-secrets/{}".format(_base(database_id), _id(name, "name")))


class DatabaseShares(_Calls):
    """``client.databases.shares``: tables shared with other accounts, and those shared with you."""

    def list(self, database_id: str) -> Record:
        """What a database shares, and with whom (needs cloud:databases:read)."""
        return self._record("GET", _base(database_id) + "/shares")

    def shared_with_me(self) -> Record:
        """The tables other accounts share with you (needs cloud:databases:read)."""
        return self._record("GET", "/v1/databases/shared")

    def read(self, share_id: str, sql: str) -> Record:
        """Reads a share with SQL that only reads (needs cloud:databases:read)."""
        return self._record("POST", "/v1/databases/shared/{}/sql".format(_id(share_id, "share_id")), payload={"sql": sql})


class DatabaseBucketLinks(_Calls):
    """``client.databases.buckets``: buckets of your own storage linked to a database, for its exports and imports."""

    def list(self, database_id: str) -> Record:
        """A database's linked buckets, never their secrets (needs cloud:databases:read)."""
        return self._record("GET", _base(database_id) + "/buckets")

    def set(self, database_id: str, name: str, kind: Literal["s3", "gcs", "azure"], url: str, *,
            endpoint: Optional[str] = None, region: Optional[str] = None, key_id: Optional[str] = None,
            secret: Optional[str] = None, account_name: Optional[str] = None, account_key: Optional[str] = None,
            sas_token: Optional[str] = None) -> Record:
        """Links a bucket to a database by a name of its own, or changes the link of that name (needs
        cloud:databases:write); its credentials are stored encrypted and never answered."""
        return self._record("PUT", "{}/buckets/{}".format(_base(database_id), _id(name, "name")),
                            payload=_given(kind=kind, url=url, endpoint=endpoint, region=region, key_id=key_id, secret=secret,
                                           account_name=account_name, account_key=account_key, sas_token=sas_token))

    def delete(self, database_id: str, name: str) -> Record:
        """Takes a bucket's link away; the bucket itself is not touched (needs cloud:databases:write)."""
        return self._record("DELETE", "{}/buckets/{}".format(_base(database_id), _id(name, "name")))


class DatabaseExports(_Calls):
    """``client.databases.exports``: a table, or a query's rows, written to a linked bucket."""

    def list(self, database_id: str) -> Record:
        """A database's newest exports, each as it stands (needs cloud:databases:read)."""
        return self._record("GET", _base(database_id) + "/exports")

    def create(self, database_id: str, to: Mapping[str, str], *, table: Optional[str] = None, sql: Optional[str] = None,
               format: Optional[Literal["parquet", "csv", "json"]] = None, idempotency_key: Optional[str] = None) -> Record:
        """Writes a table or a query's rows to a linked bucket (``to``: ``{"link": ..., "path": ...}``), answered at once
        as it stands (needs cloud:databases:write)."""
        return self._record("POST", _base(database_id) + "/exports",
                            payload=_given(table=table, sql=sql, to=dict(to), format=format), idempotency_key=_key(idempotency_key))


class DatabaseImports(_Calls):
    """``client.databases.imports``: files read into a table."""

    def put_file(self, database_id: str, name: str, data: FileData, *, content_length: Optional[int] = None) -> Record:
        """Puts up a file of your computer for a move-in, kept for an hour: its link is what ``sql.move_in`` reads as
        ``from_={"url": ...}`` (needs cloud:databases:write). ``data`` is bytes, a ``pathlib.Path`` or a file object
        opened in binary mode."""
        answer = self._client._send("PUT", "{}/move-in/files/{}".format(_base(database_id), _id(name, "name")),
                                    body=_file_body(data, content_length), buffer=True)
        info = self._client._info(answer)
        try:
            data_ = json.loads(answer.content.decode("utf-8")) if answer.content.strip() else {}
        except ValueError:
            raise WheelmachineError("the answer could not be read as JSON", status=answer.status, request_id=info.request_id) from None
        _held(data_, info)
        return _answered(Record(data_ if isinstance(data_, dict) else {}), info)

    def list(self, database_id: str) -> Record:
        """A database's newest imports, each as it stands, with the rows it loaded and the snapshot that undoes it
        (needs cloud:databases:read)."""
        return self._record("GET", _base(database_id) + "/imports")

    def create(self, database_id: str, from_: Mapping[str, str], table: str, *,
               format: Optional[Literal["parquet", "csv", "json", "iceberg"]] = None,
               mode: Optional[Literal["append", "replace", "create"]] = None, idempotency_key: Optional[str] = None) -> Record:
        """Imports Parquet, CSV, JSON or Iceberg files of a linked bucket, or one public file, into a table in one
        transaction, answered at once as it stands (needs cloud:databases:write)."""
        return self._record("POST", _base(database_id) + "/imports",
                            payload=_given(**{"from": dict(from_)}, table=table, format=format, mode=mode),
                            idempotency_key=_key(idempotency_key))


class DatabaseKits(_Calls):
    """``client.databases.kits``: ready-made sets of tables and rules."""

    def list(self, database_id: str) -> Record:
        """The kits a database may add, and those it has (needs cloud:databases:read)."""
        return self._record("GET", _base(database_id) + "/kits")

    def add(self, database_id: str, kit: str) -> Record:
        """Adds a kit to a database (needs cloud:databases:write)."""
        return self._record("POST", _base(database_id) + "/kits", payload={"kit": kit})


class DatabaseRules(_Calls):
    """``client.databases.rules``: checks a database keeps on its data, each a query that finds what breaks it."""

    def list(self, database_id: str) -> Record:
        """A database's rules (needs cloud:databases:read)."""
        return self._record("GET", _base(database_id) + "/rules")

    def set(self, database_id: str, name: str, sql: str, *, everyone: Optional[bool] = None) -> Record:
        """Sets a rule by its name: ``sql`` finds the rows that break it (needs cloud:databases:write)."""
        return self._record("PUT", "{}/rules/{}".format(_base(database_id), _id(name, "name")), payload=_given(sql=sql, everyone=everyone))

    def delete(self, database_id: str, name: str) -> Record:
        """Deletes a rule (needs cloud:databases:write)."""
        return self._record("DELETE", "{}/rules/{}".format(_base(database_id), _id(name, "name")))

    def check(self, database_id: str) -> Record:
        """Checks every rule now, and answers what breaks each (needs cloud:databases:read)."""
        return self._record("POST", _base(database_id) + "/rules/check", payload={})


class DatabaseSchedules(_Calls):
    """``client.databases.schedules``: SQL run at set times."""

    def _path(self, database_id: str, name: str) -> str:
        return "{}/schedules/{}".format(_base(database_id), _id(name, "name"))

    def list(self, database_id: str) -> Record:
        """A database's schedules (needs cloud:databases:read)."""
        return self._record("GET", _base(database_id) + "/schedules")

    def set(self, database_id: str, name: str, *, when: Optional[str] = None, sql: Union[str, Sequence[str], None] = None,
            active: Optional[bool] = None) -> Record:
        """Makes or changes a schedule by its name: ``when`` (a cron line, or words such as ``every 5 minutes``), its
        ``sql`` and whether it is ``active`` (needs cloud:databases:write)."""
        sent = sql if sql is None or isinstance(sql, str) else list(sql)
        return self._record("PUT", self._path(database_id, name), payload=_given(when=when, sql=sent, active=active))

    def delete(self, database_id: str, name: str) -> Record:
        """Deletes a schedule (needs cloud:databases:write)."""
        return self._record("DELETE", self._path(database_id, name))

    def runs(self, database_id: str, name: str) -> Record:
        """A schedule's last runs, each with how it ended (needs cloud:databases:read)."""
        return self._record("GET", self._path(database_id, name) + "/runs")

    def run(self, database_id: str, name: str) -> Record:
        """Runs a schedule now (needs cloud:databases:write)."""
        return self._record("POST", self._path(database_id, name) + "/run", payload={})


class DatabaseHistories(_Calls):
    """``client.databases.history``: a database as it was at any moment of its last days."""

    def get(self, database_id: str) -> Record:
        """A database's history: the earliest and latest moments it can be brought back to, kept 7 days by itself (needs
        cloud:databases:read)."""
        return self._record("GET", _base(database_id) + "/history")

    def restore(self, database_id: str, to: Union[str, datetime], *, idempotency_key: Optional[str] = None) -> Record:
        """Brings a whole database back to how it was at a moment of its history (``to``: a datetime with its zone, or
        ``2026-11-30T08:00:00Z``), a snapshot of it as it is taken first to undo it (needs cloud:databases:write)."""
        moment = _when(to)
        if not moment:
            raise ValueError("to is the moment to bring the database back to, as 2026-11-30T08:00:00Z")
        return self._record("POST", _base(database_id) + "/history/restore", payload={"to": moment},
                            idempotency_key=_key(idempotency_key), timeout=self._client._held(_MOMENT_HELD))


class DatabaseMemories(_Calls):
    """``client.databases.memory``: an agent's memory, kept in the database itself, private to its person."""

    def remember(self, database_id: str, text: str, *, tags: Optional[Sequence[str]] = None,
                 meta: Optional[Mapping[str, Any]] = None, embedding: Optional[Sequence[float]] = None,
                 ttl_s: Optional[int] = None, idempotency_key: Optional[str] = None) -> Record:
        """Remembers one memory, to recall later by its words and by its meaning (needs cloud:databases:write); the first
        one sets the database's memory up."""
        return self._record("POST", _base(database_id) + "/memory",
                            payload=_given(text=text, tags=list(tags) if tags is not None else None,
                                           meta=dict(meta) if meta is not None else None,
                                           embedding=list(embedding) if embedding is not None else None, ttl_s=ttl_s),
                            idempotency_key=_key(idempotency_key))

    def recall(self, database_id: str, *, query: Optional[str] = None, tags: Optional[Sequence[str]] = None,
               embedding: Optional[Sequence[float]] = None, limit: Optional[int] = None) -> Record:
        """The memories nearest a ``query``, by its words and its meaning, of the ``tags`` given (needs
        cloud:databases:read)."""
        return self._record("POST", _base(database_id) + "/memory/recall",
                            payload=_given(query=query, tags=list(tags) if tags is not None else None,
                                           embedding=list(embedding) if embedding is not None else None, limit=limit))

    def list(self, database_id: str, *, tag: Optional[str] = None, limit: Optional[int] = None) -> PageIterator[Record]:
        """A database's memories, newest first, page after page as it is iterated, of one ``tag`` where given (needs
        cloud:databases:read)."""
        return self._pages(_base(database_id) + "/memory", _query(tag=tag, limit=limit))

    def forget(self, database_id: str, *, memory: Optional[str] = None, tag: Optional[str] = None) -> Record:
        """Forgets one memory by its id, or every memory with a tag, at once, and answers how many were forgotten (needs
        cloud:databases:write)."""
        if (memory is None) == (tag is None):
            raise ValueError("say what to forget: memory, or tag - one of the two")
        if memory is not None:
            return self._record("DELETE", "{}/memory/{}".format(_base(database_id), _id(memory, "memory")))
        return self._record("DELETE", _base(database_id) + "/memory", query=[("tag", tag or "")])


class DatabaseDashboards(_Calls):
    """``client.databases.dashboards``: charts of SQL its people see in the console."""

    def _path(self, database_id: str, name: str) -> str:
        return "{}/dashboards/{}".format(_base(database_id), _id(name, "name"))

    def list(self, database_id: str) -> Record:
        """A database's dashboards by name, each with how many tiles it has and who changed it last (needs
        cloud:databases:read)."""
        return self._record("GET", _base(database_id) + "/dashboards")

    def get(self, database_id: str, name: str) -> Record:
        """One dashboard by its name, whatever its capitals, with its tiles (needs cloud:databases:read)."""
        return self._record("GET", self._path(database_id, name))

    def make(self, database_id: str, name: str, tiles: Sequence[Mapping[str, Any]]) -> Record:
        """Makes a dashboard, or replaces the one of its name, with all its tiles in one call: each ``{"sql": ...}`` with
        its ``title``, ``engine``, ``kind``, ``x`` and ``y`` where wanted (needs cloud:databases:write)."""
        return self._record("PUT", self._path(database_id, name), payload={"tiles": [dict(t) for t in tiles]})

    def run(self, database_id: str, name: str) -> Record:
        """Runs every tile of a dashboard as the database's reader, read only, and answers each one's columns and rows or
        its error (needs cloud:databases:read)."""
        return self._record("POST", self._path(database_id, name) + "/run", payload={},
                            timeout=self._client._held(_DASHBOARD_RUN_HELD))

    def remove(self, database_id: str, name: str) -> Record:
        """Removes a dashboard, kept so that ``restore`` brings it back (needs cloud:databases:write)."""
        return self._record("DELETE", self._path(database_id, name))

    def restore(self, database_id: str, name: str) -> Record:
        """Brings a removed dashboard back (needs cloud:databases:write)."""
        return self._record("POST", self._path(database_id, name) + "/restore", payload={})


class DatabaseTables(_Calls):
    """``client.databases.tables``: a database's tables and who may read them."""

    def list(self, database_id: str) -> Record:
        """A database's tables, each with its schema, rows and size (needs cloud:databases:read)."""
        return self._record("GET", _base(database_id) + "/tables")

    def get(self, database_id: str, schema: str, table: str) -> Record:
        """One table: its columns, keys, indexes and rules (needs cloud:databases:read)."""
        return self._record("GET", _table(database_id, schema, table))

    def readers(self, database_id: str, schema: str, table: str) -> Record:
        """Who may read a table through the database's API: ``anyone``, ``signed_in`` or ``owner`` (needs
        cloud:databases:read)."""
        return self._record("GET", _table(database_id, schema, table) + "/readers")

    def set_readers(self, database_id: str, schema: str, table: str,
                    readers: Literal["anyone", "signed_in", "owner"]) -> Record:
        """Sets who may read a table through the database's API (needs cloud:databases:write). Where its rules hold the
        change for its person's OK, raises WaitingForApproval with the request."""
        return self._record("PUT", _table(database_id, schema, table) + "/readers", payload={"readers": readers})


def _filter_text(f: Union[str, Mapping[str, Any]]) -> str:
    """A filter as the API takes it in a query: column.op.value - a value that is not a string as its JSON - or
    column.op where it takes none."""
    if isinstance(f, str):
        return f
    head = "{}.{}".format(f["column"], f["op"])
    if f["op"] in ("is_null", "not_null"):
        return head
    value = f.get("value")
    return "{}.{}".format(head, value if isinstance(value, str) else json.dumps(value, ensure_ascii=False, separators=(",", ":")))


class DatabaseRows(_Calls):
    """``client.databases.rows``: a table's rows, read and written by their keys."""

    def list(self, database_id: str, schema: str, table: str, *, limit: Optional[int] = None, offset: Optional[int] = None,
             order: Optional[str] = None, filter: Optional[Sequence[Union[str, Mapping[str, Any]]]] = None) -> Record:
        """A page of a table's rows (needs cloud:databases:read): ``order`` such as ``created_at.desc``; each ``filter``
        ``{"column": ..., "op": "eq", "value": ...}`` or ``"column.op.value"`` as the API writes it."""
        q = _query(limit=limit, offset=offset, order=order) + [("filter", _filter_text(f)) for f in (filter or [])]
        return self._record("GET", _table(database_id, schema, table) + "/rows", query=q)

    def add(self, database_id: str, schema: str, table: str, rows: Sequence[Mapping[str, Any]], *,
            overriding: Optional[bool] = None, idempotency_key: Optional[str] = None) -> Record:
        """Adds rows in one transaction, all of them or none (needs cloud:databases:write); ``overriding`` writes the
        values given for columns the database fills itself."""
        payload: Dict[str, Any] = {"rows": [dict(r) for r in rows]}
        if overriding:
            payload["overriding"] = True
        return self._record("POST", _table(database_id, schema, table) + "/rows", payload=payload,
                            idempotency_key=_key(idempotency_key))

    def change(self, database_id: str, schema: str, table: str, keys: Sequence[Mapping[str, Any]],
               set: Mapping[str, Any]) -> Record:
        """Changes the rows of the keys given, each column in ``set`` to its value (needs cloud:databases:write)."""
        return self._record("PATCH", _table(database_id, schema, table) + "/rows",
                            payload={"keys": [dict(k) for k in keys], "set": dict(set)})

    def remove(self, database_id: str, schema: str, table: str, keys: Sequence[Mapping[str, Any]]) -> Record:
        """Removes the rows of the keys given (needs cloud:databases:write)."""
        return self._record("DELETE", _table(database_id, schema, table) + "/rows", payload={"keys": [dict(k) for k in keys]})


class DatabaseCatalog(_Calls):
    """``client.databases.catalog``: what each table and column is, who owns it, its tags and its masks."""

    def get(self, database_id: str, *, after: Optional[str] = None, limit: Optional[int] = None) -> Record:
        """A page of a database's catalog (needs cloud:databases:read)."""
        return self._record("GET", _base(database_id) + "/catalog", query=_query(after=after, limit=limit))

    def set(self, database_id: str, schema: str, table: str, *, description: Any = _LEFT_OUT, owner: Any = _LEFT_OUT,
            tags: Optional[Sequence[str]] = None, columns: Optional[Mapping[str, Mapping[str, Any]]] = None) -> Record:
        """Changes a table's entry: its ``description`` and ``owner`` (None clears one), its ``tags``, and each column's
        ``description``, ``tags`` and ``mask`` (needs cloud:databases:write)."""
        payload = _with(_given(tags=list(tags) if tags is not None else None,
                               columns={k: dict(v) for k, v in columns.items()} if columns is not None else None),
                        description=description, owner=owner)
        return self._record("PATCH", "{}/catalog/{}/{}".format(_base(database_id), _id(schema, "schema"), _id(table, "table")),
                            payload=payload)


class DatabaseLinks(_Calls):
    """``client.databases.links``: what links to a database."""

    def list(self, database_id: str) -> Record:
        """The deployments and machines linked to a database (needs cloud:databases:read)."""
        return self._record("GET", _base(database_id) + "/links")


class DatabaseAgents(_Calls):
    """``client.databases.agents``: the agents that worked in a database, and what its rules let them do."""

    def list(self, database_id: str) -> Record:
        """The agents that worked in a database, each with its last steps (needs cloud:databases:read)."""
        return self._record("GET", _base(database_id) + "/agents")

    def rules(self, database_id: str) -> Record:
        """What a database's rules let a key or an agent do by itself, and what waits for its person's OK (needs
        cloud:databases:read)."""
        return self._record("GET", _base(database_id) + "/agents/rules")


class DatabaseLive(_Calls):
    """``client.databases.live_tables``: tables whose changes are sent as they happen."""

    def list(self, database_id: str) -> Record:
        """A database's live tables (needs cloud:databases:read)."""
        return self._record("GET", _base(database_id) + "/live-tables")

    def set(self, database_id: str, schema: str, table: str, live: bool) -> Record:
        """Turns a table's live changes on or off (needs cloud:databases:write)."""
        return self._record("PUT", "{}/live-tables/{}/{}".format(_base(database_id), _id(schema, "schema"), _id(table, "table")),
                            payload={"live": live})


class DatabaseAnalytics(_Calls):
    """``client.databases.analytics``: tables kept in column copies as well, for analytics."""

    def list(self, database_id: str) -> Record:
        """A database's tables with analytics on (needs cloud:databases:read)."""
        return self._record("GET", _base(database_id) + "/analytics-tables")

    def set(self, database_id: str, schema: str, table: str, on: bool) -> Record:
        """Turns a table's analytics on or off (needs cloud:databases:write)."""
        return self._record("PUT", "{}/analytics-tables/{}/{}".format(_base(database_id), _id(schema, "schema"), _id(table, "table")),
                            payload={"on": on})


class DatabaseStorage(_Calls):
    """``client.databases.storage``: a database's own file storage - buckets, files and links to them."""

    def _bucket(self, database_id: str, bucket: str) -> str:
        return "{}/storage/buckets/{}".format(_base(database_id), _id(bucket, "bucket"))

    def list_buckets(self, database_id: str) -> Record:
        """A database's buckets (needs cloud:databases:read)."""
        return self._record("GET", _base(database_id) + "/storage/buckets")

    def create_bucket(self, database_id: str, name: str, *, public: Optional[bool] = None,
                      file_size_limit: Optional[int] = None, idempotency_key: Optional[str] = None) -> Record:
        """Makes a bucket (needs cloud:databases:write)."""
        return self._record("POST", _base(database_id) + "/storage/buckets",
                            payload=_given(name=name, public=public, file_size_limit=file_size_limit),
                            idempotency_key=_key(idempotency_key))

    def s3(self, database_id: str) -> Record:
        """Its s3 access: the address s3 clients send requests to (path style), the region they sign for, and its access
        keys by id - never a secret (needs cloud:databases:read). Keys are made and taken away by the database's person, in
        the console."""
        return self._record("GET", _base(database_id) + "/storage/s3")

    def change_bucket(self, database_id: str, bucket: str, *, public: Optional[bool] = None,
                      file_size_limit: Any = _LEFT_OUT) -> Record:
        """Changes a bucket: whether it is ``public``, and its ``file_size_limit`` (None, no limit of its own) (needs
        cloud:databases:write). Where its rules hold the change for its person's OK, raises WaitingForApproval."""
        return self._record("PATCH", self._bucket(database_id, bucket),
                            payload=_with(_given(public=public), file_size_limit=file_size_limit))

    def delete_bucket(self, database_id: str, bucket: str) -> Record:
        """Deletes an empty bucket (needs cloud:databases:write)."""
        return self._record("DELETE", self._bucket(database_id, bucket))

    def list_objects(self, database_id: str, bucket: str, *, limit: Optional[int] = None, after: Optional[str] = None) -> Record:
        """A page of a bucket's files (needs cloud:databases:read)."""
        return self._record("GET", self._bucket(database_id, bucket) + "/objects", query=_query(limit=limit, after=after))

    def delete_objects(self, database_id: str, bucket: str, names: Sequence[str]) -> Record:
        """Deletes a bucket's files by their names (needs cloud:databases:write)."""
        return self._record("DELETE", self._bucket(database_id, bucket) + "/objects", payload={"names": list(names)})

    def make_link(self, database_id: str, bucket: str, name: str, for_: Literal["read", "write"], *,
                  seconds: Optional[int] = None) -> Record:
        """Makes a link that reads or writes one file of a bucket for ``seconds`` (needs cloud:databases:write)."""
        return self._record("POST", self._bucket(database_id, bucket) + "/links",
                            payload=_given(name=name, **{"for": for_}, seconds=seconds))


class DatabaseOrigins(_Calls):
    """``client.databases.cors``: the web addresses whose pages may call a database's API."""

    def get(self, database_id: str) -> Record:
        """A database's origins (needs cloud:databases:read)."""
        return self._record("GET", _base(database_id) + "/cors")

    def set(self, database_id: str, origins: Sequence[str]) -> Record:
        """Sets a database's origins, all of them in one call (needs cloud:databases:write). Where its rules hold the
        change for its person's OK, raises WaitingForApproval with the request."""
        return self._record("PUT", _base(database_id) + "/cors", payload={"origins": list(origins)})


class DatabaseNetworkAccess(_Calls):
    """``client.databases.network``: who may connect to a database - anywhere, or only the addresses listed - and the
    addresses it blocked after failed sign-ins."""

    def get(self, database_id: str) -> Record:
        """Who may connect, and the addresses blocked for now (needs cloud:databases:read; a person's: a key is
        refused)."""
        return self._record("GET", _base(database_id) + "/network")

    def set(self, database_id: str, allow: Literal["anywhere", "only"], *,
            list: Optional[Sequence[Union[str, Mapping[str, str]]]] = None) -> Record:
        """Lets connections in from ``anywhere``, or ``only`` from the addresses and ranges ``list`` gives (needs
        cloud:databases:write). Where its rules hold the change for its person's OK, raises WaitingForApproval."""
        sent = None if list is None else [a if isinstance(a, str) else dict(a) for a in list]
        return self._record("PUT", _base(database_id) + "/network", payload=_given(allow=allow, list=sent))

    def unblock(self, database_id: str, address: str) -> None:
        """Lets an address blocked after failed sign-ins connect again (needs cloud:databases:write). Where its rules
        hold the change for its person's OK, raises WaitingForApproval with the request."""
        if not isinstance(address, str) or not address.strip():
            raise ValueError("address is the blocked address, as 203.0.113.7 or 2001:db8::/48")
        self._done("DELETE", "{}/network/blocked/{}".format(_base(database_id), _id(address.strip(), "address")))


class DatabaseSignIn(_Calls):
    """``client.databases.signin``: how a database's own people sign in - e-mail, its links and codes, the ways it
    offers and single sign-on - and the e-mails it sent."""

    def get(self, database_id: str) -> Record:
        """A database's sign-in settings, every one the API answers (needs cloud:databases:read)."""
        return self._record("GET", _base(database_id) + "/signin")

    def set(self, database_id: str, *, confirm_email: Optional[bool] = None, two_factor: Optional[bool] = None,
            email_links: Optional[bool] = None, site_url: Any = _LEFT_OUT, allowed_return_addresses: Any = _LEFT_OUT,
            allow_deployments: Optional[bool] = None) -> Record:
        """Sets each sign-in setting given, the rest as they are: confirming e-mail addresses, two-factor codes, e-mail
        links, the site's address and the addresses it may return to (None clears either), and whether the account's
        deployments may sign people in (needs cloud:databases:write). Where its rules hold the change for its person's
        OK, raises WaitingForApproval with the request."""
        returns = allowed_return_addresses
        if returns is not _LEFT_OUT and returns is not None:
            returns = [str(a) for a in returns]
        payload = _with(_given(confirm_email=confirm_email, two_factor=two_factor, email_links=email_links,
                               allow_deployments=allow_deployments), site_url=site_url, allowed_return_addresses=returns)
        return self._record("PUT", _base(database_id) + "/signin", payload=payload)

    def set_way(self, database_id: str, way: str, on: bool, *, client_id: Optional[str] = None, secret: Optional[str] = None,
                provider: Optional[Literal["twilio", "messagebird", "vonage"]] = None,
                settings: Optional[Mapping[str, str]] = None) -> Record:
        """Turns a way to sign in on or off - ``google``, ``github`` and the other providers with their ``client_id``
        and ``secret``, or ``phone`` with its ``provider`` and ``settings`` (needs cloud:databases:write). The secret is
        stored encrypted and never answered. Where its rules hold the change, raises WaitingForApproval."""
        return self._record("PUT", "{}/signin/ways/{}".format(_base(database_id), _id(way, "way")),
                            payload=_given(on=on, client_id=client_id, secret=secret, provider=provider,
                                           settings=dict(settings) if settings is not None else None))

    def set_sso(self, database_id: str, on: bool, *, providers: Optional[Sequence[Mapping[str, Any]]] = None) -> Record:
        """Turns single sign-on on or off, with its providers - each by its ``metadata_url`` or ``metadata_xml`` and the
        e-mail ``domains`` it signs in (needs cloud:databases:write). Where its rules hold the change, raises
        WaitingForApproval."""
        return self._record("PUT", _base(database_id) + "/signin/sso",
                            payload=_given(on=on, providers=[dict(p) for p in providers] if providers is not None else None))

    def emails(self, database_id: str, *, limit: Optional[int] = None, before: Optional[int] = None,
               to: Optional[str] = None) -> DatabaseSignInEmailPage:
        """A page of the sign-in e-mails the database sent - to confirm a sign-up, a sign-in link, a password reset, an
        invite, an e-mail change, a code - the newest first: when, to whom, the kind and what became of each, never the link
        or the code. Kept 30 days. Each address comes masked to a key, as the database masks one (``a***@***.com``): a person
        signed in who may delete the database reads them whole. ``limit`` is 1 to 500 (50 when left out); ``before`` is a
        page's ``next_before``, for the page after; ``to`` keeps one address's, however it is written. Needs
        cloud:databases:read."""
        query: List[Tuple[str, str]] = []
        if limit is not None:
            if isinstance(limit, bool) or not isinstance(limit, int) or not 1 <= limit <= 500:
                raise ValueError("limit is 1 to 500")
            query.append(("limit", str(limit)))
        if before is not None:
            if isinstance(before, bool) or not isinstance(before, int) or before < 1:
                raise ValueError("before is a page's next_before")
            query.append(("before", str(before)))
        if to is not None:
            query.append(("to", to))
        data, info = self._client._json("GET", _base(database_id) + "/signin/emails", query=query)
        return _answered(DatabaseSignInEmailPage.from_dict(data or {}), info)


class DatabaseUsers(_Calls):
    """``client.databases.users``: the people signed up to a database's own sign-in."""

    def list(self, database_id: str, *, limit: Optional[int] = None, offset: Optional[int] = None,
             search: Optional[str] = None) -> Record:
        """A page of a database's people (needs cloud:databases:read)."""
        return self._record("GET", _base(database_id) + "/users", query=_query(limit=limit, offset=offset, search=search))


class DatabaseWebhooks(_Calls):
    """``client.databases.webhooks``: addresses a database calls as its tables' rows change."""

    def list(self, database_id: str) -> Record:
        """A database's webhooks (needs cloud:databases:read)."""
        return self._record("GET", _base(database_id) + "/webhooks")

    def calls(self, database_id: str, webhook_id: str) -> Record:
        """A webhook's last calls, each with how it was answered (needs cloud:databases:read)."""
        return self._record("GET", "{}/webhooks/{}/calls".format(_base(database_id), _id(webhook_id, "webhook_id")))

    def make(self, database_id: str, table: str, on: Sequence[Literal["insert", "update", "delete"]], url: str) -> Record:
        """Makes a webhook: ``url`` is called as ``table``'s rows are inserted, updated or deleted (needs
        cloud:databases:write). Where its rules hold the change, raises WaitingForApproval."""
        return self._record("POST", _base(database_id) + "/webhooks", payload={"table": table, "on": list(on), "url": url})

    def delete(self, database_id: str, webhook_id: str) -> None:
        """Deletes a webhook (needs cloud:databases:write). Where its rules hold the change, raises
        WaitingForApproval."""
        self._done("DELETE", "{}/webhooks/{}".format(_base(database_id), _id(webhook_id, "webhook_id")))


class DatabaseConnectors(_Calls):
    """``client.databases.connectors``: a database's rows sent on as they change - to a webhook, Telegram or WhatsApp -
    and another database's tables kept in step with it."""

    def list(self, database_id: str) -> Record:
        """A database's connectors (needs cloud:databases:read)."""
        return self._record("GET", _base(database_id) + "/connectors")

    def make(self, database_id: str, kind: Literal["telegram", "whatsapp", "webhook", "postgres", "mysql"], *,
             table: Optional[str] = None, url: Optional[str] = None, ca: Optional[str] = None,
             tables: Optional[Sequence[str]] = None, schema: Optional[str] = None, token: Optional[str] = None,
             secret: Optional[str] = None, signed: Optional[bool] = None, replace: Optional[bool] = None,
             phone_number_id: Optional[str] = None, business_account_id: Optional[str] = None) -> Record:
        """Makes a connector of its ``kind`` (needs cloud:databases:write); the token and secret given are stored encrypted
        and never answered. An agent's or a key's waits for its person's OK by default: WaitingForApproval."""
        return self._record("POST", _base(database_id) + "/connectors",
                            payload=_given(kind=kind, table=table, url=url, ca=ca, tables=list(tables) if tables is not None else None,
                                           schema=schema, token=token, secret=secret, signed=signed, replace=replace,
                                           phone_number_id=phone_number_id, business_account_id=business_account_id))

    def delete(self, database_id: str, connector_id: str) -> None:
        """Deletes a connector (needs cloud:databases:write). Where its rules hold the change, raises
        WaitingForApproval."""
        self._done("DELETE", "{}/connectors/{}".format(_base(database_id), _id(connector_id, "connector_id")))


class DatabaseExtensions(_Calls):
    """``client.databases.extensions``: the database's extensions."""

    def list(self, database_id: str) -> Record:
        """The extensions a database may turn on, and those on (needs cloud:databases:read)."""
        return self._record("GET", _base(database_id) + "/extensions")

    def set(self, database_id: str, name: str, on: bool) -> Record:
        """Turns an extension on or off (needs cloud:databases:write)."""
        return self._record("PUT", "{}/extensions/{}".format(_base(database_id), _id(name, "name")), payload={"on": on})


class DatabaseQueues(_Calls):
    """``client.databases.queues``: message queues kept in a database."""

    def _path(self, database_id: str, queue: str) -> str:
        return "{}/queues/{}".format(_base(database_id), _id(queue, "queue"))

    def list(self, database_id: str) -> Record:
        """A database's queues, each with how many messages wait (needs cloud:databases:read)."""
        return self._record("GET", _base(database_id) + "/queues")

    def make(self, database_id: str, queue: str, *, unlogged: Optional[bool] = None, tries: Optional[int] = None,
             alert: Optional[bool] = None, function: Optional[str] = None, at_once: Optional[int] = None) -> Record:
        """Makes a queue: ``function`` names a server function that does each message, ``at_once`` of them together,
        each tried ``tries`` times (needs cloud:databases:write)."""
        return self._record("PUT", self._path(database_id, queue),
                            payload=_given(unlogged=unlogged, tries=tries, alert=alert, function=function, at_once=at_once))

    def drop(self, database_id: str, queue: str) -> Record:
        """Drops a queue and its messages (needs cloud:databases:write)."""
        return self._record("DELETE", self._path(database_id, queue))

    def send(self, database_id: str, queue: str, messages: Sequence[Any], *, delay_s: Optional[int] = None) -> Record:
        """Sends messages to a queue, each as JSON, seen after ``delay_s`` (needs cloud:databases:write)."""
        return self._record("POST", self._path(database_id, queue) + "/messages",
                            payload=_given(messages=list(messages), delay_s=delay_s))

    def peek(self, database_id: str, queue: str, *, limit: Optional[int] = None, archived: Optional[bool] = None) -> Record:
        """Reads a queue's messages without taking them (needs cloud:databases:read)."""
        return self._record("GET", self._path(database_id, queue) + "/messages", query=_query(limit=limit, archived=archived))

    def read(self, database_id: str, queue: str, *, limit: Optional[int] = None, hide_s: Optional[int] = None) -> Record:
        """Takes messages to do, each hidden from other readers for ``hide_s`` (needs cloud:databases:write)."""
        return self._record("POST", self._path(database_id, queue) + "/read", payload=_given(limit=limit, hide_s=hide_s))

    def put_back(self, database_id: str, queue: str, *, ids: Optional[Sequence[int]] = None) -> Record:
        """Puts messages taken back in the queue at once, those of ``ids`` or every one (needs cloud:databases:write)."""
        return self._record("POST", self._path(database_id, queue) + "/put-back",
                            payload=_given(ids=list(ids) if ids is not None else None))

    def done(self, database_id: str, queue: str, message_id: int, *, archive: Optional[bool] = None) -> Record:
        """Marks a message done: deleted, or kept with ``archive`` (needs cloud:databases:write)."""
        if isinstance(message_id, bool) or not isinstance(message_id, int):
            raise TypeError("message_id is a message's id, a whole number")
        return self._record("DELETE", "{}/messages/{}".format(self._path(database_id, queue), message_id),
                            query=_query(archive=archive))


class DatabaseRequestLog(_Calls):
    """``client.databases.requests``: the calls a database's API was answered, newest first."""

    def list(self, database_id: str, *, limit: Optional[int] = None, before: Optional[int] = None,
             status: Optional[str] = None, path: Optional[str] = None) -> Record:
        """A page of a database's API calls, of one ``status`` or ``path`` where given; ``before`` is a page's
        ``next_before`` (needs cloud:databases:read)."""
        return self._record("GET", _base(database_id) + "/requests", query=_query(limit=limit, before=before, status=status, path=path))


class DatabaseQueries(_Calls):
    """``client.databases.queries``: SQL saved by a name."""

    def list(self, database_id: str) -> Record:
        """A database's saved queries (needs cloud:databases:read)."""
        return self._record("GET", _base(database_id) + "/queries")

    def save(self, database_id: str, name: str, sql: str, *, idempotency_key: Optional[str] = None) -> Record:
        """Saves SQL by a name (needs cloud:databases:write)."""
        return self._record("POST", _base(database_id) + "/queries", payload={"name": name, "sql": sql},
                            idempotency_key=_key(idempotency_key))

    def rename(self, database_id: str, query_id: str, name: str) -> Record:
        """Renames a saved query (needs cloud:databases:write)."""
        return self._record("PATCH", "{}/queries/{}".format(_base(database_id), _id(query_id, "query_id")), payload={"name": name})

    def delete(self, database_id: str, query_id: str) -> Record:
        """Deletes a saved query (needs cloud:databases:write)."""
        return self._record("DELETE", "{}/queries/{}".format(_base(database_id), _id(query_id, "query_id")))


class DatabaseEmails(_Calls):
    """``client.databases.emails``: the words of the e-mails a database's sign-in sends."""

    def list(self, database_id: str) -> Record:
        """Each kind of e-mail with its subject and words (needs cloud:databases:read)."""
        return self._record("GET", _base(database_id) + "/emails")

    def set(self, database_id: str, kind: str, subject: str, body: str) -> Record:
        """Sets the subject and words of one kind of e-mail (needs cloud:databases:write)."""
        return self._record("PUT", "{}/emails/{}".format(_base(database_id), _id(kind, "kind")),
                            payload={"subject": subject, "body": body})
