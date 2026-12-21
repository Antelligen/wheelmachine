"""A stand-in for the Wheelmachine API on 127.0.0.1, in a thread, for the tests: no network.

It answers the way the API does - problem+json errors with a code and the call's id, X-Request-Id and RateLimit
headers, pages of `{object, data, next}` followed with `?after=`, 201/202 on create, Idempotency-Key replays - and
refuses a field it does not know, so a test fails when the library sends something the API would refuse. Faults can be
set on a route: a status, an answer that never comes (before or after the call was acted on), or a slow answer.
"""

from __future__ import annotations

import base64
import hashlib
import io
import json
import math
import re
import secrets
import socket
import tarfile
import threading
import time
from datetime import datetime, timedelta, timezone
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from typing import Any, Dict, List, Optional, Set, Tuple
from urllib.parse import parse_qs, unquote, urlsplit

KEY = "ak_live_" + "a" * 40
REVOKED_KEY = "ak_live_" + "r" * 40

TITLES = {
    "invalid_request": "The request is not right",
    "unauthorized": "No key, or a key that does not work",
    "key_revoked": "This key was revoked",
    "forbidden": "This key may not do that",
    "not_found": "Not found",
    "conflict": "Not possible in the state it is in",
    "project_not_empty": "The project still holds machines or deployments",
    "payment_required": "Nothing left to spend",
    "rate_limited": "Too many calls just now",
    "limit_reached": "A limit is reached",
    "unavailable": "Not available just now",
    "timeout": "Not in time",
    "not_open": "Not available",
    "no_apps": "This machine has no apps",
    "internal": "Something went wrong on our side",
    "login_denied": "The sign-in was refused",
    "login_expired": "The sign-in's code is no longer good",
}

#: A part of the API's table of AI keys (GET /v1/secrets/presets), as much of it as the tests ask.
PRESETS = [
    {"object": "secret_preset", "id": "anthropic", "title": "Anthropic", "names": ["ANTHROPIC_API_KEY"], "hosts": ["api.anthropic.com"],
     "headers": [{"name": "x-api-key", "format": "{value}"}, {"name": "authorization", "format": "Bearer {value}"}], "query": []},
    {"object": "secret_preset", "id": "gemini", "title": "Gemini", "names": ["GEMINI_API_KEY", "GOOGLE_API_KEY"],
     "hosts": ["generativelanguage.googleapis.com"],
     "headers": [{"name": "x-goog-api-key", "format": "{value}"}, {"name": "authorization", "format": "Bearer {value}"}], "query": ["key"]},
]

CREATES = [
    ("POST", re.compile(r"^/v1/machines$")),
    ("POST", re.compile(r"^/v1/machines/[^/]+/(fork|copy)$")),
    ("POST", re.compile(r"^/v1/machines/[^/]+/(fork-for|hand-off|take-back|give-back)$")),
    ("POST", re.compile(r"^/v1/requests$")),
    ("POST", re.compile(r"^/v1/machines/[^/]+/backups$")),
    ("POST", re.compile(r"^/v1/machines/[^/]+/pull-requests$")),
    ("POST", re.compile(r"^/v1/projects$")),
    ("POST", re.compile(r"^/v1/keys$")),
    ("POST", re.compile(r"^/v1/deploy/projects/[^/]+/services$")),
    ("POST", re.compile(r"^/v1/deploy/projects/[^/]+/github$")),
    ("POST", re.compile(r"^/v1/code/connections/[^/]+/repos$")),
]

#: the models of the account's AI keys, and the agents of its machines, as GET /v1/models and /v1/agents answer them
MODELS = [
    {"object": "model", "id": "openai/gpt-6.1-sol", "supplier": "openai", "model": "gpt-6.1-sol", "name": "gpt-6.1-sol",
     "created_at": None, "retiring_at": None, "agents": ["codex", "aider"],
     "price": {"input_per_million_usd": 2, "output_per_million_usd": 10, "source": "OpenAI",
               "url": "https://developers.openai.com/api/docs/pricing", "as_of": "2026-11-02"},
     "intelligence": {"score": 1481, "source": "LMArena text leaderboard", "url": "https://lmarena.ai/leaderboard/text",
                      "license": "CC BY 4.0", "as_of": "2026-10-28"}},
    {"object": "model", "id": "deepseek/deepseek-v4-pro", "supplier": "deepseek", "model": "deepseek-v4-pro", "name": "DeepSeek-V4-Pro",
     "created_at": None, "retiring_at": None, "agents": ["aider"],
     "price": {"input_per_million_usd": 1.32, "output_per_million_usd": 3.96, "source": "DeepSeek",
               "url": "https://api-docs.deepseek.com/quick_start/pricing", "as_of": "2026-11-02"},
     "intelligence": None},
]
SUPPLIERS = [
    {"object": "model_supplier", "id": "openai", "title": "OpenAI", "key": "OPENAI_API_KEY", "whose": "account", "state": "listed",
     "listed_at": "2026-10-23T07:00:00Z", "detail": None},
    {"object": "model_supplier", "id": "deepseek", "title": "DeepSeek", "key": "DEEPSEEK_API_KEY", "whose": "account", "state": "unreachable",
     "listed_at": "2026-10-23T06:20:00Z", "detail": "DeepSeek did not answer; this list is from 40 minutes ago."},
]
AGENTS = [
    {"name": "codex", "title": "Codex", "suppliers": [{"id": "openai", "title": "OpenAI", "default": None}]},
    {"name": "aider", "title": "Aider", "suppliers": [{"id": "openai", "title": "OpenAI", "default": "gpt-6.1-sol"},
                                                    {"id": "deepseek", "title": "DeepSeek", "default": None}]},
]

#: the ports a machine uses for itself, which are never opened, and how many one machine may have open
RESERVED_PORTS = frozenset({5900, 6080, 7070, 9222, 9223, 9224})
MOST_PORTS = 20

#: the apps a machine made since apps came carries, as each is when the machine is new
APPS = [
    {"name": "desktop", "title": "Desktop", "kind": "web", "port": 6901, "path": "/vnc.html?autoconnect=1&resize=remote&reconnect=1",
     "on": False, "running": False, "command": None, "added": True},
    {"name": "editor", "title": "Code editor", "kind": "web", "port": 13337, "path": "/", "on": False, "running": False, "command": None,
     "added": True},
    {"name": "openclaw", "title": "OpenClaw", "kind": "web", "port": 18789, "path": "/", "on": False, "running": False, "command": None,
     "added": True},
    {"name": "ollama", "title": "Ollama", "kind": "service", "port": None, "path": None, "on": False, "running": False, "command": None,
     "added": False, "bytes": 412000000},
    {"name": "codex", "title": "Codex", "kind": "agent", "port": None, "path": None, "on": True, "running": False, "command": "codex",
     "added": True},
    {"name": "gemini", "title": "Gemini CLI", "kind": "terminal", "port": None, "path": None, "on": None, "running": None, "command": "gemini",
     "added": True},
]
#: the apps new machines come with, and the AI apps an account may turn on for them, as GET /v1/apps lists them
ACCOUNT_APPS = [
    ("tools", "Agent tools", "service", True), ("cloud", "Local cloud", "service", True), ("desktop", "Screen", "web", True),
    ("editor", "Code editor", "web", True), ("docker", "Docker", "service", True), ("codex", "Codex", "agent", False),
    ("gemini", "Gemini CLI", "agent", False), ("qwen", "Qwen Code", "agent", False), ("aider", "Aider", "agent", False),
    ("goose", "Goose", "agent", False), ("hermes", "Hermes Agent", "agent", False), ("openclaw", "OpenClaw", "web", False),
    ("ollama", "Ollama", "service", False),
]
#: what turning openclaw on answers in `token`: made up, nobody's
APP_TOKEN = "oc" + "0123456789abcdef" * 2

#: the price list, as GET /v1/sizes answers it: each of Machines' sizes and of Deployments' - its ID, its CPU as a multiple,
#: its GB of memory, its hour and its month in dollars, and why it cannot be made yet (None when it can)
MACHINE_SIZES = [
    ("ultra-1x-2gb", 1, 2, 0.025, 18.25, "Ultra CPU 1X · 2 GB opens later."), ("ultra-2x-4gb", 2, 4, 0.05, 36.5, None),
    ("ultra-4x-8gb", 4, 8, 0.1, 73, None), ("ultra-8x-16gb", 8, 16, 0.2, 146, None),
    ("standard-8x-2gb", 8, 2, 0.023, 16.8, "Standard opens later."), ("standard-8x-4gb", 8, 4, 0.0395, 28.8, "Standard opens later."),
]
#: CI's own sizes, listed apart from a machine's (`ci`): 2 CPUs and 8 GB open, the two made ready opening later
CI_SIZES = [
    ("ultra-2x-8gb", 2, 8, 0.1, 73, None), ("ultra-4x-16gb", 4, 16, 0.2, 146, "CI's 4 CPUs and 16 GB opens later."),
    ("ultra-8x-32gb", 8, 32, 0.4, 292, "CI's 8 CPUs and 32 GB opens later."),
]
DEPLOY_SIZES = [
    ("standard-1x-256mb", 1, 0.25, 0.0029, 2.1, "Opens later"), ("standard-2x-512mb", 2, 0.5, 0.0058, 4.2, None),
    ("standard-4x-1gb", 4, 1, 0.0115, 8.4, None), ("standard-6x-1.5gb", 6, 1.5, 0.0173, 12.6, None),
    ("standard-8x-2gb", 8, 2, 0.023, 16.8, None),
    ("ultra-1x-2gb", 1, 2, 0.025, 18.25, None), ("ultra-2x-4gb", 2, 4, 0.05, 36.5, None),
    ("ultra-4x-8gb", 4, 8, 0.1, 73, None), ("ultra-6x-12gb", 6, 12, 0.15, 109.5, None),
    ("ultra-8x-16gb", 8, 16, 0.2, 146, None),
]


def _machine_size(size: str, cpus: Optional[int], memory_gb: float, hour: float, month: float, later: Optional[str]) -> Dict[str, Any]:
    return {"cpus": cpus, "memory_gb": memory_gb, "size": size, "kind": size.split("-")[0], "currency": "USD", "price_per_hour": hour,
            "price_per_hour_usd": hour, "price_per_month": month, "price_per_month_usd": month, "available": later is None, "opens_later": later}


def _estimate_of(size: str) -> Optional[Dict[str, Any]]:
    """What one instance at a size comes to, as the API says it of a deployment (DeployEstimate): its hour and its month left on,
    in dollars, and the line saying both; None for a size the list does not price."""
    for each, _, _, hour, month, _ in DEPLOY_SIZES:
        if each == size:
            hourly = ("%.4f" % hour).rstrip("0")
            hourly += "0" * max(0, 2 - len(hourly.split(".")[1]))
            return {"size": size, "instances": 1, "currency": "USD", "hour": hour, "month": month,
                    "words": "About ${:.2f} if left on all month: ${} an hour, charged by the second while it runs.".format(month, hourly)}
    return None


def _said_or(ids: List[str]) -> str:
    """IDs as a refusal names them: "a, b or c"."""
    return ", ".join(ids[:-1]) + " or " + ids[-1] if len(ids) > 1 else "".join(ids)


# A build of Next.js, Go or Rust, as the API reads one where nothing else says what it is (deploy_plans.go deployBuildsGo and on).
_BUILDS_MORE = re.compile(r"(?:^|[\s;&|(])(?:go\s+build|cargo\s+build|(?:npm|pnpm|yarn|bun)(?:\s+run)?\s+build|(?:npx\s+|bunx\s+)?next\s+build)\b")


def _deploy_fits(framework: Optional[str], image: Optional[str], dockerfile: Optional[str], build: Optional[str]) -> str:
    """The size a deployment that names none is made at, as the API makes it (deploy_plans.go deploySizeOfNone): the smallest
    that fits what it is - by its template's framework, else its image, else its Dockerfile, else its build. Standard CPU 4X ·
    1 GB for Next.js, Go, Rust and a Dockerfile, Ultra CPU 2X · 4 GB for MySQL's image, Standard CPU 2X · 512 MB for the rest."""
    if framework:
        return "standard-4x-1gb" if framework in ("next", "go", "rust") else "standard-2x-512mb"
    if image:
        return "ultra-2x-4gb" if re.match(r"^(?:docker\.io/)?(?:library/)?mysql(?:[:@]|$)", image) else "standard-2x-512mb"
    return "standard-4x-1gb" if dockerfile or _BUILDS_MORE.search(build or "") else "standard-2x-512mb"


def _deploy_size_of(b: Dict[str, Any], fits: str) -> Tuple[str, int]:
    """A deployment's size as the API takes it (deploy_plans.go): ``plan.size`` by its ID - said once, not with ``cpus`` or
    ``type``, and one that is open - else Ultra at ``cpus``, CPU 2X for a type; where none of them is said, ``fits``, the
    smallest that fits what it is (``_deploy_fits``). Its ID and its CPU."""
    plan = _only(b.get("plan"), ("size",))
    if "size" not in plan and "cpus" not in b and "type" not in b:
        return fits, next(s[1] for s in DEPLOY_SIZES if s[0] == fits)
    if "size" not in plan:
        cpus = b.get("cpus", 2)
        return "ultra-%dx-%dgb" % (cpus, 2 * cpus), cpus
    if "cpus" in b or "type" in b:
        raise Problem(400, "invalid_request", "say its size once: plan.size, or cpus or type")
    sized = next((s for s in DEPLOY_SIZES if s[0] == plan["size"]), None)
    if sized is None:
        raise Problem(400, "invalid_request", "plan.size is a size as GET /v1/sizes lists them under deploy: " + _said_or([s[0] for s in DEPLOY_SIZES]))
    if sized[5] is not None:
        memory = "%d MB" % (sized[2] * 1024) if sized[2] < 1 else "%g GB" % sized[2]
        raise Problem(400, "invalid_request", "{} CPU {}X · {} opens later. Choose {}.".format(
            sized[0].split("-")[0].capitalize(), sized[1], memory, _said_or([s[0] for s in DEPLOY_SIZES if s[5] is None])))
    return sized[0], sized[1]


def _size_words(size: Optional[str]) -> str:
    """A deployment's size in words, as the API says it in a change: "Standard · CPU 2X · 512 MB"."""
    sized = next((s for s in DEPLOY_SIZES if s[0] == size), None)
    if sized is None:
        return size or ""
    memory = "%d MB" % (sized[2] * 1024) if sized[2] < 1 else "%g GB" % sized[2]
    return "{} · CPU {}X · {}".format(sized[0].split("-")[0].capitalize(), sized[1], memory)


def _size_change_of(d: Dict[str, Any], plan: Any) -> str:
    """A deployment's new size, as the API takes one (deploy_size.go): plan.size, of Deployments' list and open now; never a
    preview's, nor one made from a type."""
    if d["kind"] == "preview":
        raise Problem(400, "invalid_request", "a preview follows its pull request: change its size on the deployment it was made from")
    if "size" not in _only(plan, ("size",)):
        raise Problem(400, "invalid_request", "plan.size is its new size, as GET /v1/sizes lists them under deploy: " +
                      _said_or([s[0] for s in DEPLOY_SIZES if s[5] is None]))
    if d.get("type"):
        raise Problem(400, "invalid_request", "one made from a type is the size the type says")
    return _deploy_size_of({"plan": plan}, "")[0]


def _sized_at(size: str) -> Dict[str, Any]:
    """A deployment at a size: its plan, its CPU and what it comes to."""
    return {"plan": {"kind": size.split("-")[0], "size": size}, "cpus": next(s[1] for s in DEPLOY_SIZES if s[0] == size), "estimate": _estimate_of(size)}


def _deploy_price(size: str, vcpus: Optional[int], memory_gb: float, hour: float, month: float, later: Optional[str]) -> Dict[str, Any]:
    return {"size": size, "vcpus": vcpus, "memory_gb": memory_gb, "kind": size.split("-")[0], "hour": hour, "month": month,
            "available": later is None, "opens_later": later}


class Seen:
    """A request as it came."""

    def __init__(self, method: str, path: str, query: Dict[str, List[str]], headers: Dict[str, str], body: bytes,
                 rid: str) -> None:
        self.rid = rid
        self.method = method
        self.path = path
        self.query = query
        self.headers = headers
        self.body = body

    def json(self) -> Any:
        return json.loads(self.body) if self.body else None

    def __repr__(self) -> str:
        return "Seen({} {} {})".format(self.method, self.path, self.query)


class Fault:
    def __init__(
        self,
        method: str,
        path: str,
        *,
        status: Optional[int] = None,
        code: Optional[str] = None,
        detail: str = "a fault set by the test",
        retry_after: Optional[float] = None,
        drop: Optional[str] = None,
        delay: float = 0.0,
        raw: Optional[Tuple[str, bytes]] = None,
        times: int = 1,
        not_run: bool = False,
    ) -> None:
        self.method = method
        self.pattern = re.compile(path)
        self.status = status
        self.code = code
        self.detail = detail
        self.retry_after = retry_after
        self.drop = drop
        self.delay = delay
        self.raw = raw
        self.times = times
        self.not_run = not_run


class Problem(Exception):
    def __init__(self, status: int, code: str, detail: str, retry_after: Optional[float] = None,
                 confirm: Optional[Dict[str, Any]] = None, not_run: bool = False) -> None:
        super().__init__(detail)
        self.not_run = not_run
        self.confirm = confirm
        self.status = status
        self.code = code
        self.detail = detail
        self.retry_after = retry_after


_HEALTH_TIMEOUT_RULE = "health_timeout_s is a whole number of seconds from 10 to 900, or null for none"


def _health_timeout(b: Dict[str, Any], runs_as: str) -> Optional[int]:
    """A health check timeout asked, as the API reads it: its seconds, or None for none (null) - refused out of its bounds, and
    for a worker or a job, which have no address to check."""
    if runs_as != "app":
        raise Problem(400, "invalid_request", "a {} has no web address to check: leave health_timeout_s out".format(
            {"worker": "worker", "job": "scheduled job"}[runs_as]))
    given = b["health_timeout_s"]
    if given is None:
        return None
    if isinstance(given, bool) or not isinstance(given, int) or not 10 <= given <= 900:
        raise Problem(400, "invalid_request", _HEALTH_TIMEOUT_RULE)
    return given


def _health_timeout_words(before: Optional[int], after: Optional[int]) -> str:
    """A change of it in words, as the API says it: Health check timeout: Off → 5 min."""
    def said(n: Optional[int]) -> str:
        if not n:
            return "Off"
        if n % 60 == 0:
            return "{} min".format(n // 60)
        return "{} s".format(n) if n < 60 else "{} min {} s".format(n // 60, n % 60)
    return "Health check timeout: {} → {}".format(said(before), said(after))


def _only(body: Any, allowed: Tuple[str, ...]) -> Dict[str, Any]:
    if body is None:
        return {}
    if not isinstance(body, dict):
        raise Problem(400, "invalid_request", "the body is not JSON")
    for k in body:
        if k not in allowed:
            raise Problem(400, "invalid_request", 'no field "{}" here'.format(k))
    return body


def _made_variables(b: Dict[str, Any]) -> Dict[str, Dict[str, str]]:
    """A deployment's own variables as the API takes them as it is made (taken out of ``b``): each a plain value by a variable's
    name, none given from Secrets as well - refused in the API's words before anything is made, never saying a value. Kept as
    its variables live."""
    given = b.pop("variables", None) or {}
    if not isinstance(given, dict):
        raise Problem(400, "invalid_request", "variables must be an object")
    for name in sorted(given):
        if not re.fullmatch(r"[A-Z_][A-Z0-9_]{0,63}", name):
            raise Problem(400, "invalid_request", "a variable's name is capitals, digits and _, not beginning with a digit, at most 64: API_URL")
        if name in ("PORT", "HOST", "PATH", "HOME") or name.startswith("WM_DEPLOY_"):
            raise Problem(400, "invalid_request", "{} is set by Wheelmachine as the app starts: the app reads PORT for the port it listens on".format(name))
        if name in (b.get("secrets") or []):
            raise Problem(400, "invalid_request", "{} is given in both variables and secrets: give it in one of them".format(name))
        if not isinstance(given[name], str):
            raise Problem(400, "invalid_request", "variables.{} must be text".format(name))
    return {name: {"value": value} for name, value in given.items()}


#: the names a database linked to a deployment gives it, as the API gives them: its address, then its public key
_DATABASE_NAMES = (("SUPABASE_URL", "address"), ("NEXT_PUBLIC_SUPABASE_URL", "address"), ("VITE_SUPABASE_URL", "address"),
                   ("SUPABASE_ANON_KEY", "public_key"), ("SUPABASE_PUBLISHABLE_KEY", "public_key"), ("NEXT_PUBLIC_SUPABASE_ANON_KEY", "public_key"),
                   ("NEXT_PUBLIC_SUPABASE_PUBLISHABLE_KEY", "public_key"), ("VITE_SUPABASE_ANON_KEY", "public_key"),
                   ("VITE_SUPABASE_PUBLISHABLE_KEY", "public_key"))


_BEFORE_START_RULE = 'before_start is a command, such as "npm run migrate", or null for none'


def _before_start_of(v: Any) -> Optional[str]:
    """A command before it starts, as the API keeps it and refuses it: a command as a start command is one, trimmed - None
    (null) for none, as "" and spaces alone are."""
    if v is None:
        return None
    if not isinstance(v, str):
        raise Problem(400, "invalid_request", _BEFORE_START_RULE)
    v = v.strip()
    if len(v.encode()) > 4096 or "\x00" in v:
        raise Problem(400, "invalid_request", "before_start is a command of at most 4096 bytes")
    return v or None


def _before_start_words(was: Optional[str], will: Optional[str]) -> str:
    """A change of it in words, as the API says it: never the command, which only who reads its commands reads."""
    if not was and will:
        return "Command before it starts: none → set"
    if not will:
        return "Command before it starts: set → none"
    return "Command before it starts changes"


def _watch_of(v: Any, kind: str) -> List[str]:
    """A deployment's watch paths, as the API keeps them and refuses them: a list of at most 20 patterns, each trimmed, for a
    repository of a connection; null or empty for none. How each pattern matches is the API's own, and not repeated here."""
    if v is None:
        return []
    if not isinstance(v, list) or not all(isinstance(x, str) for x in v):
        raise Problem(400, "invalid_request", 'watch is a list of file patterns, such as ["api/**", "!**/*.md"]')
    if len(v) > 20:
        raise Problem(400, "invalid_request", "watch holds at most 20 patterns")
    out = []
    for x in (x.strip() for x in v):
        if not x:
            raise Problem(400, "invalid_request", "a pattern of watch is empty: leave it out")
        if len(x) > 200:
            raise Problem(400, "invalid_request", "a pattern of watch is at most 200 characters")
        if x == "!":
            raise Problem(400, "invalid_request", "! alone leaves out nothing: say what it leaves out, such as !**/*.md")
        if ".." in x.lstrip("!").split("/"):
            raise Problem(400, "invalid_request", x + " goes up a folder with ..: begin it with / to start from the repository's top")
        out.append(x)
    if out and kind != "repo":
        raise Problem(400, "invalid_request", "watch is for a repository of a GitHub, GitLab or Bitbucket connection: an address and files send no pushes")
    return out


def _watch_words(watch: List[str]) -> str:
    return "every file" if not watch else "1 pattern" if len(watch) == 1 else "{} patterns".format(len(watch))


def _upload_limit_of(v: Any, runs_as: str) -> int:
    """An upload limit as the API takes one, refused in its words: a whole number of MB from 1 to 512, or 0 for none but the 512
    MB every request has - and none but 0 for a worker or a job, which have no web address."""
    if isinstance(v, bool) or not isinstance(v, int) or not 0 <= v <= 512:
        raise Problem(400, "invalid_request", "upload_limit_mb is a whole number of MB from 1 to 512, or 0 for none but the 512 MB every request has")
    if v and runs_as != "app":
        raise Problem(400, "invalid_request", "a {} has no web address: leave upload_limit_mb out".format({"worker": "worker", "job": "scheduled job"}[runs_as]))
    return v


def _idle_after_checked(after: Any, runs_as: str, typed: bool, keep_awake: Any, sleeps: bool) -> None:
    """A time to wait with no visit before sleeping, asked at a making or after (None where none is said), refused in the API's
    words and in the order it checks them: only one that sleeps when idle has one - a worker always runs, a job sleeps between
    its runs, one made from a type sleeps as the type says, one kept awake never does - from 5 minutes to a day. ``sleeps`` is
    whether it sleeps when idle once asked."""
    if after is None:
        return
    if runs_as == "worker":
        raise Problem(400, "invalid_request", "a worker always runs: leave idle_after_s out")
    if runs_as == "job":
        raise Problem(400, "invalid_request", "a scheduled job sleeps between its runs: leave idle_after_s out")
    if typed:
        raise Problem(400, "invalid_request", "one made from a type sleeps as the type says: leave idle_after_s out")
    if keep_awake is True:
        raise Problem(400, "invalid_request", "with keep_awake true it never sleeps: leave idle_after_s out")
    if not sleeps:
        raise Problem(400, "invalid_request", "idle_after_s is for one that sleeps when idle: send keep_awake false with it")
    if isinstance(after, bool) or not isinstance(after, int) or not 300 <= after <= 86400:
        raise Problem(400, "invalid_request", "idle_after_s is from 300 (5 minutes) to 86400 (a day)")


def _idle_after_shown(d: Dict[str, Any], after: Optional[int]) -> Optional[int]:
    """How long it waits with no visit before it sleeps, as the API says it: the time it was given, half an hour where none
    was, while it sleeps when idle; None where it never does so by itself - kept awake, a worker or a scheduled job."""
    if d.get("keep_awake") or d.get("runs_as") in ("worker", "job"):
        return None
    return after or 1800


def _reach_of(v: Any) -> Dict[str, Any]:
    """What a deployment can reach, as the API keeps it and says it: everything where nothing is said; the API's checks of
    each name are its own, and not repeated here."""
    if v is None:
        return {"to": "everything", "names": []}
    r = _only(v, ("to", "names"))
    if r.get("to") not in ("everything", "names", "nothing"):
        raise Problem(400, "invalid_request", "reach.to is everything, names or nothing")
    if r["to"] != "names":
        if r.get("names"):
            raise Problem(400, "invalid_request", "reach.names is only for names: leave it out for everything and nothing")
        return {"to": r["to"], "names": []}
    names = [str(n).strip().lower() for n in r.get("names") or []]
    if not names:
        raise Problem(400, "invalid_request", "Only these names needs at least one name.")
    return {"to": "names", "names": names}


def _port_number(v: Any) -> int:
    if isinstance(v, bool) or not isinstance(v, int) or not 1 <= v <= 65535:
        raise Problem(400, "invalid_request", "a port is a number from 1 to 65535")
    return v


#: what a chat is connected with, in the shapes the API takes: a Slack or a Discord webhook's address, a Telegram bot's token
#: and its chat; and the deploy news a chat may take
CHAT_SHAPES = {
    "slack": re.compile(r"^https://hooks\.slack\.com/services/[A-Z0-9]{4,40}/[A-Z0-9]{4,40}/[A-Za-z0-9]{8,80}$"),
    "discord": re.compile(r"^https://(?:discord|discordapp|canary\.discord|ptb\.discord)\.com/api/webhooks/[0-9]{5,25}/[A-Za-z0-9_-]{20,120}$"),
    "bot_token": re.compile(r"^[0-9]{3,20}:[A-Za-z0-9_-]{30,60}$"),
    "chat_id": re.compile(r"^(?:-?[0-9]{1,20}|@[A-Za-z][A-Za-z0-9_]{3,31})$"),
}
CHAT_NEWS = ("deploy_live", "deploy_fails", "rolled_back", "job_fails")


def _chat_settings(row: Dict[str, Any], b: Dict[str, Any]) -> None:
    """A chat's name, what it takes and whether it is on, set as given, each checked as the API checks it."""
    if "name" in b:
        name = b["name"].strip() if isinstance(b["name"], str) else None
        if name is None or len(name) > 80 or any(c < " " or c == "\x7f" for c in name):
            raise Problem(400, "invalid_request", "name is at most 80 characters, on one line")
        row["name"] = name
    for k in ("alerts", "on"):
        if k in b:
            if not isinstance(b[k], bool):
                raise Problem(400, "invalid_request", k + " must be true or false")
            row[k] = b[k]
    if "news" in b:
        if not isinstance(b["news"], list):
            raise Problem(400, "invalid_request", "news must be a list")
        news: List[str] = []
        for n in b["news"]:
            if n not in CHAT_NEWS:
                raise Problem(400, "invalid_request", 'no deploy news "%s": they are deploy_live, deploy_fails, rolled_back and job_fails' % n)
            if n in news:
                raise Problem(400, "invalid_request", "%s is in news twice" % n)
            news.append(n)
        row["news"] = news


class FakeAPI:
    def __init__(self) -> None:
        self.lock = threading.RLock()
        self.seen: List[Seen] = []
        self.own_limit: Any = None
        self.faults: List[Fault] = []
        self.machines: Dict[str, Dict[str, Any]] = {}
        #: the credit as GET /v1/credit answers it: what is left, and its entries, the newest first; and whether credit
        #: can be bought (POST /v1/credit/purchases)
        self.buy_open = False
        #: the other amount, where it is offered: any whole amount from its min to its max, on its price so many times
        self.buy_other: Optional[Dict[str, Any]] = None
        #: the credit's balance in the account's currency (``currency``; fixed once ``currency_fixed``), and each currency's
        #: units to a dollar, as the API says its ``*_usd`` amounts by
        self.credit_usd = 5.0
        #: each database's sign-in e-mails, the oldest first, by the database's id: the account's databases are these alone
        self.signin_emails: Dict[str, List[Dict[str, Any]]] = {}
        self.currency = "USD"
        self.currency_fixed = False
        #: the account's plan as GET /v1/billing/plan answers it; None, as the stand-in starts: plans are not open, both
        #: of their routes answer 501 not_open, and no answer names a plan
        self.plan: Optional[Dict[str, Any]] = None
        #: the account's bills as GET /v1/billing/invoices answers them, the newest first: not open while there is no plan
        self.invoices: List[Dict[str, Any]] = []
        self.rates = {"USD": 1.0, "GBP": 0.8, "EUR": 0.9}
        self.credit_entries: List[Dict[str, Any]] = [
            {"id": "ce_" + "w" * 26, "object": "credit_entry", "kind": "welcome", "amount_usd": 5, "reason": "Free credit to start with",
             "machine": None, "machine_name": None, "deployment": None, "deployment_name": None, "at": "2026-10-23T12:00:00Z",
             "updated_at": "2026-10-23T12:00:00Z"}]
        self.projects: Dict[str, Dict[str, Any]] = {}
        self.keys: Dict[str, Dict[str, Any]] = {}
        # the code a key with full access needs, as POST /v1/confirm-codes "e-mails" it; None: none is asked
        self.confirm_code: Optional[str] = None
        # each deploy project's autoscaling switch, on or off, and when it was last turned
        self.deploy_autoscale: Dict[str, bool] = {}
        self.deploy_autoscale_at: Dict[str, str] = {}
        # the deployments whose scaling its person set: the switch never takes one past its Most
        self.deploy_scaling_set: Set[str] = set()
        self.files: Dict[Tuple[str, str], bytes] = {}
        #: My files' files, by path
        self.folder_files: Dict[str, bytes] = {}
        #: every backup taken, the oldest first
        self.backups: List[Dict[str, Any]] = []
        #: what a machine reaches of its team's repositories, as GET /v1/machines/{id}/repositories answers them
        self.repositories: List[Dict[str, Any]] = []
        #: by name: the value as it reached the API (never in an answer), and when it was made and set
        self.secrets: Dict[str, Dict[str, str]] = {}
        # the model chosen, by agent ("*": every agent), as GET /v1/agents shows it
        self.chosen: Dict[str, str] = {}
        #: the organisation's lists of the models its people may use, as /v1/models/allowed keeps them; and the one that
        #: holds the key's own choices, which the models listed, the agents and a choice stand by
        self.allowed: List[Dict[str, Any]] = []
        self.held_to: Optional[Dict[str, Any]] = None
        #: each machine's points, by its id, as GET /v1/machines/{id}/metrics answers them
        self.metrics: Dict[str, List[Dict[str, Any]]] = {}
        #: Deploy: answered not_open while closed; a wait never ends while stuck; what can be deployed; what files were sent
        self.deploy_closed = False
        #: what each project put on GitHub was asked with, oldest first; and whether that opens later here
        self.github_asked: List[Dict[str, Any]] = []
        self.github_later = False
        self.deploy_stuck = False
        #: how many looks at a new deployment of files find it still getting ready to run the app: files sent until then are refused
        self.deploy_files_after = 0
        self.deploy_images_open = False
        #: what a deployment's runs say of its live run's restarts - how many times its app was started again, when it last was
        #: and how it had ended - as the API reads them from what keeps it running; None for none
        self.deploy_restarts: Optional[Dict[str, Any]] = None
        #: what a deployment read alone - GET, and its wait - says of a cheaper size its last day shows would do (size_note); None
        #: for none
        self.deploy_size_note: Optional[Dict[str, Any]] = None
        self.deployments: List[Dict[str, Any]] = []
        #: the changes that wait for Deploy, and those being deployed, the oldest first
        self.deploy_changes: List[Dict[str, Any]] = []
        #: each deployment's variables as they are live, by name: a plain value or an address another sets (a secret it gets
        #: by name is on its list of secrets)
        self.deploy_vars: Dict[str, Dict[str, Dict[str, Any]]] = {}
        #: the account's databases a deployment may be linked to (``database``), their names by their ids: any other is no
        #: such database, as the API says it
        self.databases: Dict[str, str] = {}
        #: the deploy projects made empty, alone, the oldest first
        self.deploy_alone: List[Dict[str, Any]] = []
        #: the copies made of each deploy project's Production, by project, the oldest first
        self.deploy_envs: Dict[str, List[Dict[str, Any]]] = {}
        self.deploy_runs: Dict[str, List[Dict[str, Any]]] = {}
        self.deploy_sent: Dict[str, Dict[str, Any]] = {}
        self.deploy_repos: List[Dict[str, Any]] = []
        #: how many times each deployment's GitLab webhook was given a new token
        self.deploy_hooks: Dict[str, int] = {}
        #: each deployment's newest push of a version as an image, which the first look at it ends: pushed, or failed with
        #: deploy_push_fails' words; and what each push was asked, the oldest first
        self.deploy_images: Dict[str, Dict[str, Any]] = {}
        self.deploy_push_fails: Optional[str] = None
        self.deploy_pushes: List[Dict[str, Any]] = []
        #: each scheduled job's runs, the newest first
        self.job_runs: Dict[str, List[Dict[str, Any]]] = {}
        self.deploy_guess: Dict[str, Any] = {"object": "deploy_guess", "runtime": "node", "framework": None, "build": "npm ci", "start": "npm start", "port": 3000,
                                             "note": None}
        #: what a deployment can start from: one is deployed by its id, one that opens later refused; one of several services
        #: makes a project (POST /v1/deploy/projects with template), never one deployment
        self.deploy_templates: List[Dict[str, Any]] = [
            {"object": "deploy_template", "id": "nextjs", "name": "Next.js", "category": "Frontend", "block": "frontend", "kinds": ["web"], "marks": ["next"], "available": True,
             "opens_later": None, "framework": "next", "runtime": "node", "build": "npm install && npm run build", "start": "npm start", "runs_as": "app",
             "port": 3000, "default_name": "next-app", "dockerfile": None, "size": "standard-4x-1gb", "files": [".gitignore", "app/layout.js", "app/page.js", "package.json"],
             "services": []},
            {"object": "deploy_template", "id": "next-go-api", "name": "Next.js + Go API", "category": "Full stack", "block": None, "kinds": ["web", "api"],
             "marks": ["next", "go"], "available": True, "opens_later": None, "framework": None, "runtime": None, "build": None, "start": None,
             "runs_as": None, "port": None, "default_name": None, "dockerfile": None, "size": None, "files": [],
             "services": [
                 {"name": "web", "framework": "next", "runtime": "node", "build": "npm ci && npm run build", "start": "npm start", "port": 3000,
                  "size": "standard-4x-1gb", "files": [".gitignore", "app/hello.js", "app/layout.js", "app/page.js", "package-lock.json", "package.json"],
                  "variables": {"API_URL": "${{api.ADDRESS}}"}},
                 {"name": "api", "framework": "go", "runtime": "go", "build": "go build -o app .", "start": "./app", "port": 8080,
                  "size": "standard-4x-1gb", "files": [".gitignore", "go.mod", "main.go"], "variables": {"WEB_ORIGIN": "${{web.ADDRESS}}"}},
             ]},
            {"object": "deploy_template", "id": "mysql", "name": "MySQL", "category": "Data", "block": "database", "kinds": ["mysql"], "marks": ["mysql"], "available": False,
             "opens_later": "Needs a private network between services", "framework": None, "runtime": None, "build": None, "start": None,
             "runs_as": None, "port": None, "default_name": None, "dockerfile": None, "size": None, "files": [], "services": []},
        ]
        #: each deployment's own domains; a check finds their records while domains_found
        self.domains: Dict[str, List[Dict[str, Any]]] = {}
        self.domains_found = False
        #: each deployment's TCP ports, and whether they are open yet
        self.tcp_ports: Dict[str, List[Dict[str, Any]]] = {}
        self.tcp_open = False
        #: each deploy project's protection, by its id, once it is changed
        self.deploy_protection: Dict[str, Dict[str, Any]] = {}
        #: each deploy project's alerts, by its id, once they are set; and the address the person behind the key signs in
        #: with, where they go until then
        self.deploy_alerts: Dict[str, Dict[str, Any]] = {}
        self.you_email = "you@example.com"
        #: each deploy project's chats, by its id, the first connected first; what each was connected with, by the chat's id,
        #: as it reached the API (never in an answer); when each was last tested, by the clock; and, while it is set, why a
        #: test does not go
        self.deploy_chats: Dict[str, List[Dict[str, Any]]] = {}
        self.chat_secrets: Dict[str, str] = {}
        self.chat_tested: Dict[str, float] = {}
        self.chats_refuse: Optional[str] = None
        self.paused_from: Dict[str, str] = {}  # (a paused deployment's state before it was paused)
        #: the account's rules for agents on Deploy, as GET /v1/deploy/rules answers them; while `as_agent`, the calls are an
        #: agent's, made through the hosted MCP server's sign-in, and meet them: Ask me holds a write as a request of kind
        #: deploy (`deploy_requests`, by id), Never refuses it
        self.deploy_rules: Dict[str, str] = {"preview": "alone", "prod": "alone", "rollback": "alone", "scale": "alone", "limit": "ask",
                                             "services": "alone", "delete": "ask", "terminal": "never"}
        self.as_agent = False
        self.deploy_requests: Dict[str, Dict[str, Any]] = {}
        #: each machine's open ports, by number
        self.ports: Dict[str, Dict[int, Dict[str, Any]]] = {}
        #: every link made, in order (a link's answer that was lost is still one made)
        self.links: List[Dict[str, Any]] = []
        #: each machine's apps, by name, made as APPS the first time they are asked for; and the machines made before
        #: apps came, which have none
        self.apps: Dict[str, Dict[str, Dict[str, Any]]] = {}
        self.old_machines: set = set()
        #: the keys and connected agents let add and remove each machine's AI apps, and what agents added and removed
        #: there, newest first: by machine
        self.permissions: Dict[str, List[Dict[str, Any]]] = {}
        self.app_changes: Dict[str, List[Dict[str, Any]]] = {}
        #: the ports an app opened as it was turned on, by machine and number: the app's name
        self.app_ports: Dict[str, Dict[int, str]] = {}
        self.idem: Dict[str, Tuple[str, int, bytes, Dict[str, str]]] = {}
        self.execs: List[Dict[str, Any]] = []
        self.screen_actions: List[Dict[str, Any]] = []
        self.connections = 0
        #: programs signing in through the browser, by their device code; `decide` says what the person did at each
        #: ask for the key (from 1): "pending", "approved", "denied" or "expired"
        self.logins: Dict[str, Dict[str, Any]] = {}
        self.decide = lambda ask: "approved"
        #: the organisation the one key that works was made in, with the person who made it, their role, teams and
        #: limits there ({"id", "name", "person", "role", "teams", "limits"}); None for a key of a person's own account
        self.org: Optional[Dict[str, Any]] = None
        #: what GET /v1/orgs answers a key of a person's own account
        self.orgs: List[Dict[str, Any]] = []
        #: the account's events, the newest first, as GET /v1/audit pages them and GET /v1/audit/export gives them
        self.audit: List[Dict[str, Any]] = []
        #: the key's person's notices, the newest first, as GET /v1/notices pages them; POST /v1/notices/{id}/read marks
        #: one read, keeping the time it was first
        self.notices: List[Dict[str, Any]] = []
        #: the organisation's other people a machine is given to, or asked of, by id ({"id", "name", "email",
        #: "github_login"}); the requests to fork a machine for one of them or hand it off, by id; each team's rules as
        #: set, by its project; and whether a fork for someone or a hand-off waits for a manager - as the rules' Ask has it - or is done at once
        self.people: Dict[str, Dict[str, Any]] = {}
        self.machine_requests: Dict[str, Dict[str, Any]] = {}
        self.rules: Dict[str, Dict[str, Any]] = {}
        self.gives_wait = False
        #: close every connection after its answer without saying so, as a server that times idle connections out does
        self.close_after_answer = False
        self._n = 0
        self.first_project = self.add_project("Default")["id"]
        self.server = _Server(("127.0.0.1", 0), _Handler)
        self.server.api = self  # type: ignore[attr-defined]
        self.thread = threading.Thread(target=self.server.serve_forever, kwargs={"poll_interval": 0.02}, daemon=True)

    # --- running it ---

    def start(self) -> "FakeAPI":
        self.thread.start()
        return self

    def stop(self) -> None:
        self.server.shutdown()
        self.server.server_close()

    @property
    def url(self) -> str:
        return "http://127.0.0.1:{}".format(self.server.server_address[1])

    def fault(self, method: str, path: str, **kw: Any) -> Fault:
        f = Fault(method, path, **kw)
        with self.lock:
            self.faults.append(f)
        return f

    def add_signin_email(self, database: str, to: str, kind: str, state: str, *, reason: Optional[str] = None,
                         service_id: Optional[str] = None) -> Dict[str, Any]:
        """A sign-in e-mail the database sent, as its log keeps it: never a link or a code."""
        with self.lock:
            line = {"id": self._next(), "at": "2026-12-05T09:00:00Z", "to": to, "kind": kind, "state": state, "reason": reason,
                    "service_id": service_id}
            self.signin_emails.setdefault(database, []).append(line)
            return line

    def requests(self, method: str, path: str) -> List[Seen]:
        pattern = re.compile(path)
        return [s for s in self.seen if s.method == method and pattern.search(s.path)]

    # --- what it holds ---

    def _next(self) -> int:
        with self.lock:
            self._n += 1
            return self._n

    def add_project(self, name: str) -> Dict[str, Any]:
        n = self._next()
        p = {"id": "prj_%026d" % n, "object": "project", "name": name, "created_at": "2026-10-23T07:00:00Z"}
        self.projects[p["id"]] = p
        return p

    def add_machine(self, name: str = "", project: Optional[str] = None, labels: Optional[Dict[str, str]] = None,
                    state: str = "running") -> Dict[str, Any]:
        n = self._next()
        m: Dict[str, Any] = {
            "id": "m_%026d" % n,
            "object": "machine",
            "name": name,
            "project": project or self.first_project,
            "state": state,
            "size": {"cpus": 2, "memory_gb": 4, "disk_gb": 32},
            "location": {"city": "Helsinki", "country": "FI"},
            "cpus": 2,
            "memory_gb": 4,
            "sleep_when_idle": True,
            "idle_after_s": 1800,
            "labels": dict(labels or {}),
            "secrets": [],
            "network": {"internet": "open", "allow": []},
            "files_sealed": True,
            "running_seconds": 1.5,
            "created_at": "2026-10-23T07:00:00Z",
            "last_used_at": None,
            "made_by": self.made_by(),
            "held_by": self.held_by(),
        }
        self.machines[m["id"]] = m
        return m

    def made_by(self) -> Optional[str]:
        """Who what is made now is said to be made by: in an organisation, the person who made the key."""
        return self.org["person"]["id"] if self.org else None

    def held_by(self) -> Optional[Dict[str, Any]]:
        """Whose what is made now is said to be: in an organisation, the person who made the key, with their role."""
        if not self.org:
            return None
        return {"id": self.org["person"]["id"], "name": self.org["person"]["name"], "role": self.org["role"], "level": None}

    def key_view(self, n: int = 1) -> Dict[str, Any]:
        return {
            "id": "key_%016x" % n,
            "object": "key",
            "name": "test",
            "scopes": ["cloud:*"],
            "projects": [],
            "shown": "ak_live_aaaa…aaaa",
            "state": "active",
            "rate_per_minute": None,
            "created_at": "2026-10-23T07:00:00Z",
            "expires_at": None,
            "last_used_at": None,
            "made_by": self.made_by(),
        }

    # --- answering ---

    def handle(self, h: "_Handler") -> None:
        url = urlsplit(h.path)
        path, query = url.path, parse_qs(url.query, keep_blank_values=True)
        headers = {k.lower(): v for k, v in h.headers.items()}
        rid = "req_%06d" % self._next()
        method = h.command

        if "chunked" in headers.get("transfer-encoding", "").lower():
            self.send(h, rid, *self.problem(rid, Problem(411, "invalid_request", "say how long the body is")), close=True)
            return
        length = int(headers.get("content-length") or 0)
        m = re.match(r"^/v1/machines/([^/]+)/files$", path)
        if method == "PUT" and m and m.group(1) not in self.machines:
            # refused before the body is read, as the API does, and the connection closed
            with self.lock:
                self.seen.append(Seen(method, path, query, headers, b"", rid))
            self.send(h, rid, *self.problem(rid, Problem(404, "not_found", "no such machine")), close=True)
            return
        body = h.rfile.read(length) if length else b""
        with self.lock:
            self.seen.append(Seen(method, path, query, headers, body, rid))

        # a program signing in has no key yet
        signing_in = method == "POST" and path in ("/v1/login/devices", "/v1/login/devices/token")
        if not signing_in and headers.get("authorization") != "Bearer " + KEY:
            code = "key_revoked" if headers.get("authorization") == "Bearer " + REVOKED_KEY else "unauthorized"
            self.send(h, rid, *self.problem(rid, Problem(401, code, "this key is not known")))
            return

        fault = None
        with self.lock:
            for f in self.faults:
                if f.times > 0 and f.method == method and f.pattern.search(path):
                    f.times -= 1
                    fault = f
                    break
        if fault is not None:
            if fault.delay:
                time.sleep(fault.delay)
            if fault.drop == "before":
                h.close_connection = True
                return
            if fault.raw is not None:
                ctype, data = fault.raw
                self.send(h, rid, fault.status or 502, data, {"Content-Type": ctype})
                return
            if fault.status is not None:
                problem = Problem(fault.status, fault.code or "conflict", fault.detail, fault.retry_after, not_run=fault.not_run)
                self.send(h, rid, *self.problem(rid, problem))
                return

        status, payload, extra = self.idempotent(method, path, query, headers, body, rid)
        if fault is not None and fault.drop == "after":
            h.close_connection = True  # acted on, and the answer lost
            return
        self.send(h, rid, status, payload, extra)

    def idempotent(self, method: str, path: str, query: Dict[str, List[str]], headers: Dict[str, str], body: bytes,
                   rid: str) -> Tuple[int, Any, Dict[str, str]]:
        key = headers.get("idempotency-key")
        create = any(method == m and p.search(path) for m, p in CREATES)
        if not key or not create:
            return self.route(method, path, query, headers, body, rid)
        digest = hashlib.sha256((method + " " + path + "\n").encode() + body).hexdigest()
        with self.lock:
            kept = self.idem.get(key)
            if kept is not None:
                if kept[0] != digest:
                    return self.problem(rid, Problem(422, "invalid_request", "this Idempotency-Key was used with a different request"))
                extra = dict(kept[3])
                extra["Idempotent-Replayed"] = "true"
                return kept[1], kept[2], extra
            status, payload, extra = self.route(method, path, query, headers, body, rid)
            if status < 500 and status != 429:
                data = payload if isinstance(payload, bytes) else json.dumps(payload).encode()
                self.idem[key] = (digest, status, data, {k: v for k, v in extra.items() if k in ("Location", "Content-Type")})
            return status, payload, extra

    def problem(self, rid: str, p: Problem) -> Tuple[int, Any, Dict[str, str]]:
        doc: Dict[str, Any] = {
            "type": "https://docs.wheelmachine.ai/errors/" + p.code,
            "title": TITLES.get(p.code, ""),
            "status": p.status,
            "detail": p.detail,
            "code": p.code,
            "request_id": rid,
        }
        extra = {"Content-Type": "application/problem+json"}
        if p.retry_after:
            doc["retry_after_s"] = p.retry_after
            extra["Retry-After"] = str(int(math.ceil(p.retry_after)))
        if p.confirm:
            doc["confirm"] = p.confirm
        if p.not_run:
            doc["not_run"] = True
        return p.status, doc, extra

    def send(self, h: "_Handler", rid: str, status: int, payload: Any, extra: Optional[Dict[str, str]] = None,
             close: bool = False) -> None:
        extra = dict(extra or {})
        if isinstance(payload, (bytes, bytearray)):
            data = bytes(payload)
            extra.setdefault("Content-Type", "application/octet-stream")
        elif payload is None:
            data = b""
        else:
            data = json.dumps(payload).encode()
            extra.setdefault("Content-Type", "application/json")
        h.send_response(status)
        h.send_header("X-Request-Id", rid)
        h.send_header("RateLimit-Policy", '"key";q=600;w=60')
        h.send_header("RateLimit", '"key";r=599;t=1')
        for k, v in extra.items():
            h.send_header(k, v)
        if close:
            h.send_header("Connection", "close")
        if status != 204:
            h.send_header("Content-Length", str(len(data)))
        h.end_headers()
        if status != 204:
            h.wfile.write(data)
        h.wfile.flush()
        if close or self.close_after_answer:
            h.close_connection = True

    # --- the routes ---

    def usd(self, v: Any) -> Any:
        """An amount in the account's currency, in dollars at its rate: as the API says each ``*_usd`` amount."""
        return None if v is None else round(v / self.rates[self.currency], 6)

    def limits_answer(self) -> Dict[str, Any]:
        """GET /v1/usage/limits as the API answers it, with the account's own limit as last set."""
        cap = self.own_limit
        return {"object": "usage_limits", "month": "2026-10", "currency": self.currency, "resets_at": "2026-11-01T00:00:00Z",
                "alert_percents": [50, 75, 90, 100],
                "account": {"name": "Test", "kind": "person", "currency": self.currency, "month_cap": cap, "month_cap_usd": self.usd(cap),
                            "in_force_amount": cap, "in_force_usd": self.usd(cap), "in_force": "account" if cap is not None else "",
                            "spent": 12.5, "spent_usd": self.usd(12.5), "percent": None if not cap else int(12.5 / cap * 100), "limited": cap is not None,
                            "set_by": None, "set_at": None,
                            "wheelmachine": {"month_cap": None, "month_cap_usd": None, "max_machines": 100, "max_vcpus": None},
                            "changed_by": ["owner"], "you_change": True},
                "teams": [], "people": [], "yours": [] if cap is None else [{"scope": "account", "name": "Test", "limit": cap, "limit_usd": self.usd(cap),
                                                                           "spent": 12.5, "spent_usd": self.usd(12.5),
                                                                           "percent": int(12.5 / cap * 100), "reached": False}],
                "passed": []}

    def credit_answer(self, page: List[Dict[str, Any]], nxt: Any) -> Dict[str, Any]:
        """GET /v1/credit as the API answers it: its amounts in the account's currency, and in dollars beside them."""
        buy = ({"open": True, "amounts": [10, 25, 50, 100], "amounts_usd": [10, 25, 50, 100],
                "paddle": {"environment": "sandbox", "client_token": "test_madeup0123"}, "other": self.buy_other}
               if self.buy_open else {"open": False, "amounts": [], "amounts_usd": [], "paddle": None, "other": None})
        entries = [dict(e, amount=e.get("amount", e["amount_usd"]), amount_usd=self.usd(e.get("amount", e["amount_usd"]))) for e in page]
        out = {"object": "credit", "account": "acct_test", "currency": self.currency, "currency_fixed": self.currency_fixed,
               "balance": self.credit_usd, "balance_usd": self.usd(self.credit_usd), "empty": self.credit_usd <= 0, "buy": buy,
               "low": 1, "low_usd": self.usd(1), "data": entries, "next": nxt}
        if self.plan is not None:
            out["plan"] = self.plan_brief()
        return out

    def plan_brief(self) -> Optional[Dict[str, Any]]:
        """The stand-in's plan in short, as /v1/me, /v1/credit and /v1/usage/limits say it: None for an account with none."""
        p = self.plan or {}
        if not p.get("plan"):
            return None
        return {"id": p["plan"], "name": p.get("name"), "state": p.get("state"), "period_end": (p.get("period") or {}).get("end"),
                "included_left": (p.get("included") or {}).get("left"), "extra_used": (p.get("extra") or {}).get("used"),
                "extra_limit": (p.get("extra") or {}).get("limit")}

    def route(self, method: str, path: str, query: Dict[str, List[str]], headers: Dict[str, str], body: bytes,
              rid: str) -> Tuple[int, Any, Dict[str, str]]:
        try:
            parsed = json.loads(body) if body and headers.get("content-type", "").startswith("application/json") else None
        except ValueError:
            return self.problem(rid, Problem(400, "invalid_request", "the body is not JSON"))
        try:
            with self.lock:
                # (the call's headers, for the routes that read one: a risky step's code)
                self._headers = headers
                status, payload, extra = self._route(method, path, query, parsed, body)
                return status, self._with_ai_keys(payload), extra
        except Problem as p:
            return self.problem(rid, p)

    def _with_ai_keys(self, payload: Any) -> Any:
        """A machine as answered, with the AI keys that reach it as the API says them: an open machine every key on
        every machine, one that reaches only its list those with a host on it, a closed one none."""
        if isinstance(payload, dict) and payload.get("object") == "list" and isinstance(payload.get("data"), list):
            return dict(payload, data=[self._with_ai_keys(x) for x in payload["data"]])
        if not (isinstance(payload, dict) and payload.get("object") == "machine"):
            return payload
        net = payload.get("network") or {"internet": "open", "allow": []}
        keys = []
        for name in sorted(self.secrets):
            kept = self.secrets[name]
            outside = kept.get("outside")
            if not kept.get("every_machine") or outside is None or payload.get("state") == "deleted":
                continue
            allow = net.get("allow") or []
            if net.get("internet") == "closed":
                continue
            if net.get("internet") == "allowed" and not any(h == a or a.startswith("*.") and (h == a[2:] or h.endswith(a[1:]))
                                                             for h in outside["hosts"] for a in allow):
                continue
            keys.append(name)
        return dict(payload, ai_keys=keys)

    def _agents(self) -> Dict[str, Any]:
        """The agents as the API shows them with the choices made: an agent's own, then the one for every agent where it
        can use its provider, else its default with its first provider's key."""
        out = []
        for a in AGENTS:
            first = a["suppliers"][0]
            v = dict(a, object="agent", model=None, chosen_by=None, note=None,
                     starts_on=first["id"] + "/" + first["default"] if first["default"] else None,
                     state="default" if first["default"] else "own")
            held = self.held_to["models"] if self.held_to else None
            for who, by in ((a["name"], "you"), ("*", "every_agent")):
                model = self.chosen.get(who)
                if model and any(x["id"] == model.split("/")[0] for x in a["suppliers"]) and (held is None or model in held):
                    v.update(model=model, chosen_by=by, starts_on=model, state="chosen")
                    break
            else:
                if held is not None:
                    # limited to a list, with no choice it holds: the list's first model it can use, else none
                    first = next((m for m in held if any(x["id"] == m.split("/")[0] for x in a["suppliers"])), None)
                    if first:
                        v.update(model=first, chosen_by="allowed", starts_on=first, state="chosen")
                    else:
                        v.update(state="not_allowed", note="None of the models you may use works with " + a["title"] + ".")
            out.append(v)
        every = self.chosen.get("*")
        if every and self.held_to and every not in self.held_to["models"]:
            every = None
        return {"object": "list", "data": out, "every_agent": {"model": every, "chosen_by": "you"} if every else None,
                "allowed": self.held_to}

    def _machine(self, mid: str) -> Dict[str, Any]:
        m = self.machines.get(mid)
        if m is None:
            raise Problem(404, "not_found", "no such machine")
        return m

    def _route(self, method: str, path: str, q: Dict[str, List[str]], body: Any, raw: bytes) -> Tuple[int, Any, Dict[str, str]]:

        def one(k: str) -> Optional[str]:
            got = q.get(k)
            return got[0] if got else None

        if (method, path) == ("POST", "/v1/login/devices"):
            asked = _only(body, ("name", "scopes", "account"))
            if "account" in asked and not re.fullmatch(r"acc_[0-9a-z]{26}", str(asked["account"])):
                raise Problem(400, "invalid_request", "account is an organisation's id, acc_ and 26 letters and digits")
            device = "wmd_" + "d" * 40 + str(len(self.logins))
            self.logins[device] = {"name": asked.get("name") or "A program", "scopes": asked.get("scopes") or ["cloud:*"], "asks": 0,
                                   "done": False}
            return 200, {"object": "device_login_start", "device_code": device, "user_code": "BCDF-GHJK",
                         "verification_uri": self.url + "/device", "expires_in": 600, "expires_at": "2026-10-23T12:10:00Z", "interval": 5}, {}
        if (method, path) == ("POST", "/v1/login/devices/token"):
            login = self.logins.get(_only(body, ("device_code",)).get("device_code") or "")
            if login is None:
                raise Problem(404, "not_found", "no such sign-in: start again")
            if login["done"]:
                raise Problem(410, "login_expired", "this sign-in was used already: start again")
            login["asks"] += 1
            said = self.decide(login["asks"])
            if said == "pending":
                return 202, {"object": "device_login", "state": "pending", "interval": 5}, {}
            if said == "denied":
                raise Problem(403, "login_denied", "the sign-in was refused at the dashboard")
            if said == "expired":
                raise Problem(410, "login_expired", "this sign-in's code expired: start again")
            if said == "slow":
                raise Problem(429, "rate_limited", "ask once every 5 seconds", 5)
            if said == "full":
                login["done"] = True
                raise Problem(429, "limit_reached", "an account holds at most 50 API keys; revoke one first")
            login["done"] = True
            made = dict(self.key_view(len(self.keys) + 2), name=login["name"], scopes=login["scopes"], secret=KEY)
            return 201, made, {}
        if (method, path) == ("GET", "/v1/me"):
            me = {"object": "me", "account": {"id": "acct_test", "kind": "person", "name": "Test Person"},
                  "person": {"id": "acct_test", "name": "Test Person", "email": None, "github_login": None}, "role": "owner",
                  "teams": None, "limits": None, "scopes": ["cloud:*"], "key": self.key_view(),
                  "standing": {"can_spend": True, "currency": self.currency, "balance": 10.0, "balance_usd": self.usd(10.0),
                               "credit": self.credit_usd, "credit_usd": self.usd(self.credit_usd)}, "levels": {}}
            if self.org:
                me.update(account={"id": self.org["id"], "kind": "org", "name": self.org["name"]}, person=self.org["person"],
                          role=self.org["role"], teams=self.org["teams"], limits=self.org["limits"], levels=self.org.get("levels", {}))
            if self.plan is not None:
                me["plan"] = self.plan_brief()
            return 200, me, {}
        if (method, path) == ("GET", "/v1/orgs"):
            if self.org:
                raise Problem(403, "forbidden", "an organisation's key does not list the other organisations of the person who made it")
            return 200, {"object": "list", "data": self.orgs}, {}
        if (method, path) in (("GET", "/v1/audit"), ("GET", "/v1/audit/export")):
            return self._audit(path.endswith("/export"), q)
        if (method, path) == ("GET", "/v1/notices"):
            return self._notices(q)
        found = re.match(r"^/v1/notices/([^/]+)/read$", path)
        if found and method == "POST":
            return self._read_notice(unquote(found.group(1)), body)
        if (method, path) == ("GET", "/v1/regions"):
            return 200, {"object": "list", "data": [{"id": "mumbai", "city": "Mumbai", "country": "IN"},
                                                    {"id": "helsinki", "city": "Helsinki", "country": "FI"}]}, {}
        if (method, path) == ("GET", "/v1/sizes"):
            # (the price list of 2026-11-20: a machine's sizes and a deployment's, those that cannot be made yet listed with
            # the rest, saying why)
            return 200, {"object": "list", "currency": "USD", "data": [_machine_size(*s) for s in MACHINE_SIZES],
                         "ci": [_machine_size(*s) for s in CI_SIZES], "deploy": [_deploy_price(*s) for s in DEPLOY_SIZES],
                         "deploy_images": {"open": self.deploy_images_open, "opens_later": None if self.deploy_images_open else "Opens later"},
                         "deploy_github": {"open": not self.github_later, "opens_later": "Opens later" if self.github_later else None},
                         "deploy_tcp": {"open": self.tcp_open, "opens_later": None if self.tcp_open else "Opens later"}}, {}
        if (method, path) == ("GET", "/v1/credit"):
            limit, after = self._page(q)
            start = int(after) if after else 0
            page = self.credit_entries[start:start + limit]
            nxt = str(start + limit) if start + limit < len(self.credit_entries) else None
            return 200, self.credit_answer(page, nxt), {}
        if (method, path) == ("GET", "/v1/billing/invoices"):
            if self.plan is None:
                raise Problem(501, "not_open", "Plans are not open yet")
            return 200, {"object": "list", "data": [dict(b, object="invoice") for b in self.invoices]}, {}
        if (method, path) in (("GET", "/v1/billing/plan"), ("PUT", "/v1/billing/plan/limit")):
            if self.plan is None:
                raise Problem(501, "not_open", "Plans are not open yet")
            if method == "PUT":
                b = _only(body, ("limit",))
                limit = b.get("limit", "none")
                if limit == "none" or isinstance(limit, bool) or not (limit is None or isinstance(limit, (int, float)) and limit >= 0):
                    raise Problem(400, "invalid_request", "say limit: the most extra usage a period may come to, 0 for never, or null for the plan's own")
                if self.plan.get("plan") == "trial":
                    raise Problem(409, "conflict", "A free trial never bills extra usage. Choose a plan to set a spending limit.")
                extra = self.plan.setdefault("extra", {"used": 0})
                extra["limit"], extra["limit_set"] = (self.plan.get("price") if limit is None else limit), limit is not None
                extra["left"] = max(extra["limit"] - extra.get("used", 0), 0)
            return 200, dict(self.plan, object="billing_plan", account="acct_test"), {}
        if (method, path) == ("PUT", "/v1/credit/currency"):
            b = _only(body, ("currency",))
            if b.get("currency") not in ("USD", "GBP", "EUR"):
                raise Problem(400, "invalid_request", "say currency: USD, GBP or EUR")
            if self.currency_fixed:
                raise Problem(409, "conflict", "this account's currency is fixed: Wheelmachine's support can change it if it was set wrongly")
            self.currency = b["currency"]
            return 200, self.credit_answer([], None), {}
        if (method, path) == ("POST", "/v1/credit/purchases"):
            b = _only(body, ("amount", "amount_usd"))
            if not self.buy_open:
                raise Problem(501, "not_open", "buying credit is not open yet")
            if "amount" not in b and "amount_usd" in b and self.currency != "USD":
                raise Problem(400, "invalid_request", "this account is counted in another currency: send amount")
            amount = b.get("amount", b.get("amount_usd"))
            other = self.buy_other
            if amount not in (10, 25, 50, 100) and not (other and isinstance(amount, int) and other["min"] <= amount <= other["max"]):
                raise Problem(400, "invalid_request", "amount is a whole number from %d to %d" % (other["min"], other["max"]) if other
                              else "amount is 10, 25, 50 or 100")
            prices = [{"amount": a, "amount_usd": a, "price_id": "pri_" + str(a).rjust(26, "0")} for a in (10, 25, 50, 100)]
            price, quantity = ("pri_" + str(amount).rjust(26, "0"), 1) if amount in (10, 25, 50, 100) else (other["price_id"], amount)
            return 201, {"object": "credit_purchase", "id": "cp_" + "t" * 26, "account": "acct_test", "currency": self.currency,
                         "amount": amount, "amount_usd": self.usd(amount),
                         "checkout": {"provider": "paddle", "environment": "sandbox", "client_token": "test_madeup0123", "currency": self.currency,
                                      "transaction_id": None, "price_id": price, "quantity": quantity, "prices": prices, "other": other,
                                      "custom_data": {"wheelmachine_account": "acct_test", "wheelmachine_purchase": "cp_" + "t" * 26},
                                      "url": "https://app.wheelmachine.ai/billing?purchase=cp_" + "t" * 26},
                         "created_at": "2026-11-02T09:30:00Z"}, {}
        if (method, path) == ("GET", "/v1/folders"):
            return 200, {"object": "list", "on": True, "file_most_bytes": 5000000000, "data": [{"object": "shared_folder", "id": "fld_own", "kind": "own",
                "name": "My files", "person": None, "left_at": None, "goes_at": None, "access": "edit", "teams": [],
                "bytes": sum(len(b) for b in self.folder_files.values()), "changed_at": None, "made_at": "2026-11-04T10:00:00Z"}]}, {}
        fm = re.match(r"^/v1/folders/fld_own/(list|files|move)$", path)
        if fm:
            where = (q.get("path") or [""])[0]
            if fm.group(1) == "files" and method == "PUT":
                self.folder_files[where] = raw
                return 200, {"name": where.rsplit("/", 1)[-1], "type": "file", "size": len(raw), "changed_at": "2026-11-04T10:00:00Z",
                             "changed_by": {"id": "acc_1", "name": "Ada"}}, {}
            if fm.group(1) == "files" and method in ("GET", "DELETE"):
                if where not in self.folder_files:
                    raise Problem(404, "not_found", "no file is at " + where)
                if method == "GET":
                    return 200, self.folder_files[where], {"Content-Type": "application/octet-stream"}
                del self.folder_files[where]
                return 200, {"object": "shared_trash", "id": "ftr_1", "folder": "fld_own", "path": where, "type": "file", "bytes": 0,
                             "deleted_at": "2026-11-04T10:00:00Z", "deleted_by": None, "goes_at": "2026-12-04T10:00:00Z"}, {}
            if fm.group(1) == "list":
                # a page of `limit` entries at most, from the place in the listing `after` says
                entries = [{"name": k, "type": "file", "size": len(v), "changed_at": "2026-11-04T10:00:00Z", "changed_by": None}
                           for k, v in sorted(self.folder_files.items())]
                start = int((q.get("after") or ["0"])[0])
                end = start + int((q.get("limit") or [str(len(entries) or 1)])[0])
                return 200, {"object": "shared_listing", "folder": "fld_own", "path": where, "entries": entries[start:end],
                             "next": str(end) if end < len(entries) else None}, {}
            if fm.group(1) == "move":
                b = body or {}
                self.folder_files[b["to"]] = self.folder_files.pop(b["from"])
                return 200, {"object": "shared_moved", "folder": "fld_own", "path": b["to"]}, {}
        if (method, path) == ("GET", "/v1/code"):
            return 200, {"object": "code", "github": True, "bitbucket": False, "connections": [{"object": "code_connection", "id": "code_1", "provider": "github",
                "host": "github.com", "name": "acme", "suspended": False, "added_at": "2026-11-03T10:00:00Z"}], "grants": []}, {}
        if (method, path) == ("GET", "/v1/code/connections/code_1/repos"):
            return 200, {"object": "list", "data": [{"object": "code_repo", "repo": "acme/api", "host": "github.com", "connection": "code_1"}]}, {}
        if method == "PUT" and path.startswith("/v1/projects/") and path.endswith("/code"):
            b = body or {}
            return 200, {"object": "code_grant", "id": "cg_1", "project": path.split("/")[3], "connection": b.get("connection"), "host": "github.com",
                         "repo": b.get("repo"), "access": b.get("access"), "granted_at": "2026-11-03T10:00:00Z"}, {}
        rm = re.match(r"^/v1/code/connections/([^/]+)/repos$", path)
        if method == "POST" and rm:
            # a repository made on the connection's host and given to a team at once: the one team, by default
            if rm.group(1) != "code_1":
                raise Problem(404, "not_found", "no such connection")
            b = _only(body, ("name", "private", "description", "project", "access"))
            if b.get("name") == "api":
                raise Problem(409, "conflict", "acme has a repository called api already: give the new one another name")
            repo = "acme/" + b["name"]
            grant = {"object": "code_grant", "id": "cg_2", "project": b.get("project") or "prj_00000000000000000000000001", "connection": "code_1",
                     "host": "github.com", "repo": repo, "access": b.get("access") or "write", "push": None, "granted_at": "2026-11-03T10:00:00Z"}
            return 201, {"object": "code_repo_made", "connection": "code_1", "host": "github.com", "repo": repo, "url": "https://github.com/" + repo,
                         "private": b.get("private", True), "grant": grant, "note": None}, {}
        if (method, path) == ("GET", "/v1/usage/limits"):
            limits = self.limits_answer()
            if self.plan is not None:
                limits = dict(limits, plan=self.plan_brief())
            return 200, limits, {}
        if (method, path) == ("PUT", "/v1/usage/limits/account"):
            b = _only(body, ("month_cap", "month_cap_usd"))
            if "month_cap" not in b and "month_cap_usd" in b and self.currency != "USD":
                raise Problem(400, "invalid_request", "this account is counted in another currency: set month_cap")
            self.own_limit = b.get("month_cap", b.get("month_cap_usd"))
            return 200, self.limits_answer(), {}
        if (method, path) == ("GET", "/v1/usage"):
            month = one("month") or "2026-10"
            rate = self.rates[self.currency]
            lines = [{"machine": mid, "name": m["name"], "project": m["project"], "made_by": m.get("made_by"),
                      "held_by": m.get("held_by"), "running_seconds": 60.0, "amount": round(0.01 * rate, 4), "usd": 0.01}
                     for mid, m in self.machines.items() if one("project") in (None, m["project"])]
            # a deployment's line beside the machines', never among them: 120 s each here
            deployed = [{"deployment": d["id"], "name": d["name"], "project": d["project"], "deploy_project": d["deploy_project"],
                         "made_by": None, "held_by": d["held_by"], "running_seconds": 120.0, "amount": round(0.02 * rate, 4), "usd": 0.02}
                        for d in self.deployments if one("project") in (None, d["project"])]
            total = round(sum(x["usd"] for x in lines + deployed), 4)
            return 200, {"object": "usage", "month": month, "currency": self.currency, "machines": lines, "deployments": deployed,
                         "total": round(total * rate, 4), "total_usd": total}, {}

        # projects
        if (method, path) == ("GET", "/v1/projects"):
            limit, after = self._page(q)
            rows = sorted((p for p in self.projects.values() if after is None or p["id"] > after), key=lambda p: p["id"])
            page = rows[:limit]
            nxt = page[-1]["id"] if len(rows) > limit else None
            return 200, {"object": "list", "data": page, "next": nxt}, {}
        if (method, path) == ("POST", "/v1/projects"):
            b = _only(body, ("name",))
            if not b.get("name"):
                raise Problem(400, "invalid_request", "a project needs a name")
            p = self.add_project(b["name"])
            return 201, p, {"Location": "/v1/projects/" + p["id"]}
        found = re.match(r"^/v1/projects/([^/]+)$", path)
        if found:
            proj = self.projects.get(found.group(1))
            if proj is None:
                raise Problem(404, "not_found", "no such project")
            if method == "GET":
                return 200, proj, {}
            if method == "PATCH":
                b = _only(body, ("name",))
                proj["name"] = b.get("name") or proj["name"]
                return 200, proj, {}
            if method == "DELETE":
                if any(x["project"] == proj["id"] and x["state"] != "deleted" for x in self.machines.values()):
                    raise Problem(409, "project_not_empty", "delete its machines first")
                del self.projects[proj["id"]]
                return 204, None, {}

        found = re.match(r"^/v1/projects/([^/]+)/rules$", path)
        if found and method == "GET":
            self._in_org()
            proj = self.projects.get(found.group(1))
            if proj is None:
                raise Problem(404, "not_found", "no such project")
            return 200, self._rules(proj["id"]), {}

        # a database's sign-in e-mails, the newest first, a page at a time (another account's database, or none: not found)
        found = re.match(r"^/v1/databases/([^/]+)/signin/emails$", path)
        if found and method == "GET":
            lines = self.signin_emails.get(found.group(1))
            if lines is None:
                raise Problem(404, "not_found", "no such database")
            limit = 50
            if one("limit") is not None:
                if not (one("limit") or "").isdigit() or not 1 <= int(one("limit") or 0) <= 500:
                    raise Problem(400, "invalid_request", "limit is 1 to 500")
                limit = int(one("limit") or 0)
            rows = list(reversed(lines))
            if one("before") is not None:
                if not (one("before") or "").isdigit() or int(one("before") or 0) < 1:
                    raise Problem(400, "invalid_request", "before is an e-mail's id, as next_before gives it")
                rows = [r for r in rows if r["id"] < int(one("before") or 0)]
            to = one("to")
            if to is not None:
                if "@" not in to:
                    raise Problem(400, "invalid_request", "to is one e-mail address, such as ana@example.com")
                rows = [r for r in rows if r["to"].lower() == to.lower()]
            page = rows[:limit]
            nxt = page[-1]["id"] if len(page) == limit else None
            return 200, {"object": "list", "database": found.group(1), "delivery_followed": True, "data": page, "next_before": nxt}, {}

        # the requests to fork a machine for someone, or hand it off
        if (method, path) == ("GET", "/v1/requests"):
            kind = one("kind")
            if kind not in (None, "deploy"):
                raise Problem(400, "invalid_request", "kind is deploy, or left out for forks and hand-offs")
            if kind is None:
                self._in_org()
            limit, after = self._page(q)
            rows = sorted((self.deploy_requests if kind else self.machine_requests).values(), key=lambda r: r["id"], reverse=True)
            if one("open") == "true":
                rows = [r for r in rows if r["state"] in ("waiting", "approved")]
            if one("machine"):
                rows = [r for r in rows if (r["machine"] or {}).get("id") == one("machine") or r["result"] == one("machine")]
            if after is not None:
                rows = [r for r in rows if r["id"] < after]
            page = rows[:limit]
            nxt = page[-1]["id"] if len(rows) > limit else None
            return 200, {"object": "list", "data": page, "next": nxt}, {}
        if (method, path) == ("POST", "/v1/requests") and (body or {}).get("kind") == "repo":
            return self._ask_repo(body)
        if (method, path) == ("POST", "/v1/requests"):
            self._in_org()
            b = _only(body, ("kind", "of", "team", "why"))
            if b.get("kind") not in ("fork", "hand_off"):
                raise Problem(400, "invalid_request", "kind is fork or hand_off")
            holder = self._teammate(b.get("of"))
            me = self.org["person"]  # type: ignore[index]
            for r in self.machine_requests.values():
                if r["state"] == "waiting" and r["way"] == "ask" and r["kind"] == b["kind"] and r["holder"]["id"] == holder["id"]:
                    return 200, r, {}
            q_ = self._request(b["kind"], "ask", None, holder, me, b.get("why", ""))
            # (made with a key: the OK of the person who made the key first, in the dashboard - approve() here)
            q_["waiting_on"] = {"who": "asker", "name": me["name"]}
            return 201, q_, {"Location": "/v1/requests/" + q_["id"]}
        found = re.match(r"^/v1/requests/([^/]+)$", path)
        if found and method == "GET" and found.group(1) in self.deploy_requests:
            # (an agent's held call: read in any account)
            return 200, self.deploy_requests[found.group(1)], {}
        if found:
            self._in_org()
            r = self.machine_requests.get(found.group(1))
            if r is None:
                raise Problem(404, "not_found", "no such request")
            if method == "GET":
                return 200, r, {}
            if method == "DELETE":
                if r["asked_by"]["id"] != self.org["person"]["id"]:  # type: ignore[index]
                    raise Problem(403, "forbidden", "Only {} takes it back".format(r["asked_by"]["name"]))
                if r["state"] == "waiting":
                    r.update(state="taken_back", waiting_on=None, decided_by=dict(r["asked_by"]))
                elif r["state"] != "taken_back":
                    raise Problem(409, "conflict", "Decided already")
                return 200, r, {}

        # keys
        if (method, path) == ("GET", "/v1/keys"):
            return 200, {"object": "list", "data": list(self.keys.values())}, {}
        if (method, path) == ("POST", "/v1/confirm-codes"):
            b = _only(body, ("step", "org", "to", "account"))
            return 201, dict(b, object="confirm_code", expires_at="2026-11-04T15:30:00Z", sent_to="a…@example.com"), {}
        if (method, path) == ("POST", "/v1/keys"):
            b = _only(body, ("name", "scopes", "projects", "expires_at", "rate_per_minute"))
            if self.confirm_code and "cloud:*" in (b.get("scopes") or []):
                ask = {"step": "full_access_key", "account": "acc_01jb2xk3n4p5q6r7s8t9v0w1x2"}
                said = self._headers.get("x-confirm-code")
                if not said:
                    raise Problem(403, "confirm_required", "this needs a code we e-mail you", confirm=ask)
                if said != self.confirm_code:
                    raise Problem(403, "confirm_wrong", "that code is not right: 4 tries left", confirm=ask)
            n = self._next()
            k = self.key_view(n)
            k.update(name=b.get("name"), scopes=b.get("scopes") or [], projects=b.get("projects") or [],
                     expires_at=b.get("expires_at"), rate_per_minute=b.get("rate_per_minute"))
            self.keys[k["id"]] = k
            return 201, dict(k, secret="ak_live_" + "s" * 40), {"Location": "/v1/keys/" + k["id"]}
        found = re.match(r"^/v1/keys/([^/]+)$", path)
        if found and method == "DELETE":
            if self.keys.pop(found.group(1), None) is None:
                raise Problem(404, "not_found", "no such key")
            return 204, None, {}

        # the models of the keys, and the model each agent starts on
        if (method, path) == ("GET", "/v1/models"):
            agent = next((a for a in AGENTS if a["name"] == one("agent")), None)
            if one("agent") is not None and agent is None:
                raise Problem(404, "not_found", "no such agent")
            providers = [x["id"] for x in agent["suppliers"]] if agent else None
            held = self.held_to["models"] if self.held_to else None
            return 200, {"object": "list", "data": [m for m in MODELS if (providers is None or m["supplier"] in providers) and (held is None or m["id"] in held)],
                         "suppliers": [x for x in SUPPLIERS if providers is None or x["id"] in providers], "allowed": self.held_to}, {}
        # the organisation's lists of the models its people may use: its owners' and admins'
        if path == "/v1/models/allowed" or path.startswith("/v1/models/allowed/"):
            if not self.org:
                raise Problem(409, "conflict", "lists of the models people may use are an organisation's: a person's own account keeps none")
            if self.org["role"] not in ("owner", "admin"):
                raise Problem(403, "forbidden", "the models people may use are set by the organisation's owners and admins")
            if (method, path) == ("GET", "/v1/models/allowed"):
                return 200, {"object": "list", "data": self.allowed}, {}
            found = re.match(r"^/v1/models/allowed/(?:(organisation)|(teams|roles|people)/([^/]+))$", path)
            if found:
                level = {"teams": "team", "roles": "role", "people": "person"}.get(found.group(2) or "", "organisation")
                lid = self.org["id"] if level == "organisation" else unquote(found.group(3))
                if level == "role" and lid not in ("member", "approver", "manager", "full"):
                    raise Problem(404, "not_found", "no such role")
                self.allowed = [x for x in self.allowed if (x["level"], x["id"]) != (level, lid)]
                if method == "DELETE":
                    return 204, None, {}
                if method == "PUT":
                    models = _only(body, ("models",)).get("models")
                    if not isinstance(models, list) or not 1 <= len(models) <= 10:
                        raise Problem(400, "invalid_request", "name the models people may use in `models`, one to 10")
                    if any(not any(m["id"] == x for m in MODELS) for x in models):
                        raise Problem(400, "invalid_request", "the provider does not list that model for the organisation's key")
                    name = {"organisation": self.org["name"], "role": {"member": "Members", "approver": "Approvers", "manager": "Team managers",
                            "full": "Full managers"}.get(lid, "")}.get(level, "")
                    row = {"object": "allowed_models", "level": level, "id": lid, "name": name, "models": list(models),
                           "set_by": {"id": self.org["person"]["id"], "name": self.org["person"]["name"]}, "set_at": "2026-11-02T09:00:00Z"}
                    self.allowed.append(row)
                    return 200, row, {}
        if (method, path) == ("GET", "/v1/agents"):
            return 200, self._agents(), {}
        found = re.match(r"^/v1/agents/(?:([^/]+)/)?model$", path)
        if found:
            who = found.group(1) or "*"
            agent = next((a for a in AGENTS if a["name"] == who), None)
            if who != "*" and agent is None:
                raise Problem(404, "not_found", "no such agent")
            if method == "PUT":
                model = _only(body, ("model",)).get("model")
                if not any(m["id"] == model for m in MODELS):
                    raise Problem(400, "invalid_request", "the provider does not list that model for your key")
                if self.held_to and model not in self.held_to["models"]:
                    raise Problem(403, "forbidden", str(model) + " is not one of the models you may use: " + ", ".join(self.held_to["models"]))
                if agent is not None and not any(x["id"] == str(model).split("/")[0] for x in agent["suppliers"]):
                    raise Problem(400, "invalid_request", agent["title"] + " cannot use that provider's models")
                if who == "*":
                    self.chosen = {}
                self.chosen[who] = str(model)
                listed = self._agents()
                return 200, (listed if who == "*" else next(a for a in listed["data"] if a["name"] == who)), {}
            if method == "DELETE":
                self.chosen.pop(who, None)
                return 204, None, {}

        # secrets: never a value in an answer
        if (method, path) == ("GET", "/v1/secrets/presets"):
            return 200, {"object": "list", "data": PRESETS}, {}
        if (method, path) == ("GET", "/v1/secrets"):
            return 200, {"object": "list", "data": [self._secret_view(n) for n in sorted(self.secrets)]}, {}
        found = re.match(r"^/v1/secrets/([^/]+)$", path)
        if found:
            name = found.group(1)
            if not re.fullmatch(r"[A-Z_][A-Z0-9_]{0,63}", name):
                raise Problem(400, "invalid_request", "a secret's name is capitals, digits and _")
            if method == "PUT":
                b = _only(body, ("value", "outside", "every_machine"))
                value = b.get("value")
                if not isinstance(value, str) or not value or len(value.encode()) > 32768:
                    raise Problem(400, "invalid_request", "give the secret's value in `value`, at most 32 KiB")
                outside, every = self._kept_as(name, b)
                made = name not in self.secrets
                kept = self.secrets.setdefault(name, {"created_at": "2026-10-23T07:00:00Z"})
                kept.update(value=value, updated_at="2026-10-23T07:0%d:00Z" % min(self._next() % 10, 9), outside=outside,
                            every_machine=every)
                return (201 if made else 200), self._secret_view(name), {}
            if method == "DELETE":
                if self.secrets.pop(name, None) is None:
                    raise Problem(404, "not_found", "no such secret")
                for m in self.machines.values():
                    m["secrets"] = [n for n in m["secrets"] if n != name]
                return 204, None, {}

        # machines
        if (method, path) == ("GET", "/v1/machines"):
            limit, after = self._page(q)
            rows = sorted(self.machines.values(), key=lambda x: x["id"], reverse=True)
            rows = [x for x in rows if x["state"] != "deleted"]
            if one("project"):
                rows = [x for x in rows if x["project"] == one("project")]
            if one("state"):
                rows = [x for x in rows if x["state"] == one("state")]
            for label in q.get("label", []):
                name, _, value = label.partition("=")
                rows = [x for x in rows if x["labels"].get(name) == value]
            if after is not None:
                rows = [x for x in rows if x["id"] < after]
            page = rows[:limit]
            nxt = page[-1]["id"] if len(rows) > limit else None
            return 200, {"object": "list", "data": page, "next": nxt}, {}
        if (method, path) == ("POST", "/v1/machines"):
            b = _only(body, ("name", "project", "region", "cpus", "labels", "secrets", "network", "sleep_when_idle", "idle_after_s", "desktop", "root",
                             "wait_s"))
            secrets = self._secret_names(b.get("secrets"))
            policy = self._policy(b.get("network"))
            if b.get("cpus") == 16:
                raise Problem(400, "invalid_request", "16 CPUs are not offered yet: choose 2, 4 or 8")
            if b.get("cpus") is not None and b["cpus"] not in (2, 4, 8):
                raise Problem(400, "invalid_request", "cpus is 2, 4 or 8")
            starting = b.get("wait_s") == 0
            mach = self.add_machine(b.get("name") or "", b.get("project"), b.get("labels"), "starting" if starting else "running")
            mach["secrets"] = secrets or []
            if policy is not None:
                mach["network"] = policy
            if b.get("cpus") is not None:
                mach["cpus"], mach["memory_gb"] = b["cpus"], 2 * b["cpus"]
                mach["size"] = {"cpus": b["cpus"], "memory_gb": 2 * b["cpus"], "disk_gb": 32}
            if b.get("sleep_when_idle") is False:
                mach["sleep_when_idle"], mach["idle_after_s"] = False, None
            elif b.get("idle_after_s") is not None:
                mach["idle_after_s"] = b["idle_after_s"]
            mach["root"] = b.get("root") is True
            made = dict(mach)
            if not starting:
                made["ready_ms"] = 12.5
            return (202 if starting else 201), made, {"Location": "/v1/machines/" + mach["id"]}
        if (method, path) == ("GET", "/v1/backups"):
            return 200, {"object": "list", "data": self._backups(q)}, {}

        found = re.match(r"^/v1/machines/([^/]+)/(fork-for|hand-off)$", path)
        if found and method == "POST":
            return self._give(self._machine(found.group(1)), "fork" if found.group(2) == "fork-for" else "hand_off", body)

        found = re.match(r"^/v1/deploy/projects/([^/]+)$", path)
        if found and method == "PATCH":
            held = self._deploy_ruled(method, path, body)
            if held is not None:
                return held
            return self._deploy_settings(found.group(1), body)
        found = re.match(r"^/v1/deploy/projects/([^/]+)/alerts$", path)
        if found and method in ("GET", "PUT"):
            held = self._deploy_ruled(method, path, body)
            if held is not None:
                return held
            return self._deploy_alerts(method, found.group(1), body)
        found = re.match(r"^/v1/deploy/projects/([^/]+)/chats(?:/([^/]+)(/test)?)?$", path)
        if found:
            return self._deploy_chats(method, path, found.group(1), found.group(2), found.group(3) is not None, body)

        if path == "/v1/deployments" or path.startswith("/v1/deployments/"):
            return self._deployments(method, path, q, body, raw)
        if path == "/v1/deploy/activity":
            return self._deploy_activity(method, q)
        if path == "/v1/deploy/rules":
            return self._deploy_rules(method)
        if path == "/v1/deploy/projects" or path.startswith("/v1/deploy/projects/"):
            return self._deploy_projects(method, path, q, body)
        if path.startswith("/v1/deploy/names/"):
            return self._deploy_name(method, path)
        if (method, path) == ("GET", "/v1/deploy/templates"):
            if self.deploy_closed:
                raise Problem(501, "not_open", "Deploy is not open yet")
            return 200, {"object": "list", "data": self.deploy_templates, "next": None}, {}

        found = re.match(r"^/v1/machines/([^/]+)/(take-back|give-back)$", path)
        if found and method == "POST":
            return self._back(self._machine(found.group(1)), found.group(2) == "take-back", body)

        found = re.match(r"^/v1/machines/([^/]+)/screen/(picture|actions)$", path)
        if found:
            mach = self._machine(found.group(1))
            mach["state"] = "running"
            if (method, found.group(2)) == ("GET", "picture"):
                scale = float(one("scale") or 0.5)
                return 200, self._picture(scale, one("format") or "png"), {}
            if (method, found.group(2)) == ("POST", "actions"):
                b = _only(body, ("actions", "scale", "picture", "settle_ms"))
                if not b.get("actions") or len(b["actions"]) > 64:
                    raise Problem(400, "invalid_request", "actions holds 1 to 64 actions")
                self.screen_actions.append(b)
                out: Dict[str, Any] = {"done": len(b["actions"])}
                if b.get("picture"):
                    out["picture"] = self._picture(float(b.get("scale", 0.5)), "png")
                return 200, out, {}
            raise Problem(404, "not_found", "no such route")

        found = re.match(r"^/v1/apps(?:/([^/]+)/(on|off))?$", path)
        if found:
            return self._account_apps(method, found.group(1), found.group(2), body)

        found = re.match(r"^/v1/machines/([^/]+)/apps(?:/([^/]+)/(on|off|link|show))?$", path)
        if found:
            return self._apps(method, self._machine(found.group(1)), found.group(2), found.group(3), body)

        found = re.match(r"^/v1/machines/([^/]+)/permissions(?:/([^/]+))?$", path)
        if found:
            return self._permissions(method, self._machine(found.group(1)), found.group(2), body)

        found = re.match(r"^/v1/machines/([^/]+)/app-changes(?:/([^/]+)/undo)?$", path)
        if found:
            return self._app_changes(method, self._machine(found.group(1)), found.group(2), body)

        found = re.match(r"^/v1/machines/([^/]+)/ports(?:/([^/]+)(/link)?)?$", path)
        if found:
            return self._ports(method, self._machine(found.group(1)), found.group(2), found.group(3) is not None, body)

        found = re.match(r"^/v1/machines/([^/]+)(?:/([a-z-]+))?$", path)
        if not found:
            raise Problem(404, "not_found", "no such route")
        mid, action = found.group(1), found.group(2)
        mach = self._machine(mid)
        if action is None:
            if method == "GET":
                return 200, mach, {}
            if method == "PATCH":
                b = _only(body, ("name", "labels", "secrets", "network"))
                if "secrets" in b:
                    mach["secrets"] = self._secret_names(b["secrets"])
                if b.get("network") is not None:
                    mach["network"] = self._policy(b["network"])
                if "name" in b:
                    mach["name"] = b["name"]
                for k, v in (b.get("labels") or {}).items():
                    if v is None:
                        mach["labels"].pop(k, None)
                    else:
                        mach["labels"][k] = v
                return 200, mach, {}
            if method == "DELETE":
                mach["state"] = "deleted"
                return 204, None, {}
        if method == "GET" and action == "backups":
            # (a deleted machine has none)
            return 200, {"object": "list", "data": self._backups(q, mid)}, {}
        if mach["state"] == "deleted":
            raise Problem(404, "not_found", "no such machine")
        if method == "POST" and action in ("start", "pause", "stop", "archive"):
            _only(body, ("wait_s",) if action == "start" else ())
            mach["state"] = {"start": "running", "pause": "paused", "stop": "stopped", "archive": "archived"}[action]
            return 200, mach, {}
        if method == "POST" and action in ("fork", "copy"):
            b = _only(body, ("name", "labels", "backup", "cpus", "wait_s"))
            backup = self._fork_from(mach, b)
            if self.org and self.org["role"] == "member" and self.org.get("levels", {}).get(mach["project"]) != "full":
                return self._own_fork(mach, backup, b.get("cpus"))
            cp = self.add_machine(b.get("name", mach["name"]), mach["project"], b.get("labels", mach["labels"]))
            cp["secrets"] = list(mach["secrets"])
            # the original's size, or the one asked of a fork from a backup
            cpus = b.get("cpus") or mach["cpus"]
            cp.update(cpus=cpus, memory_gb=2 * cpus, size={"cpus": cpus, "memory_gb": 2 * cpus, "disk_gb": 32})
            return 201, dict(cp, ready_ms=3.0), {"Location": "/v1/machines/" + cp["id"]}
        if method == "POST" and action == "backups":
            b = _only(body, ("note",))
            made = {"id": "20261023t070000z-%d" % self._next(), "object": "backup", "machine": mid, "note": b.get("note", ""),
                    "created_at": "2026-10-23T07:00:00Z"}
            self.backups.append(made)
            return 201, made, {}
        if method == "GET" and action == "repositories":
            return 200, {"object": "list", "data": self.repositories, "protected_branches": ["main", "master", "release/**"]}, {}
        if method == "POST" and action == "pull-requests":
            b = _only(body, ("repository", "host", "head", "base", "title", "body", "draft"))
            for r in self.repositories:
                if r["repository"] == b.get("repository") and r["access"] == "write":
                    made = {"object": "pull_request", "opened": True, "provider": r["provider"], "host": r["host"], "repository": r["repository"],
                            "head": b["head"], "base": b["base"], "draft": b.get("draft", False), "number": None, "url": None, "run": None, "note": None}
                    if r["provider"] == "gitlab":
                        made.update(opened=False, run="git push -o merge_request.create origin " + b["head"], note="Nothing is open yet.")
                        return 200, made, {}
                    number = self._next()
                    made.update(number=number, url="https://%s/%s/pull/%d" % (r["host"], r["repository"], number))
                    return 201, made, {}
            raise Problem(404, "not_found", "this machine does not reach that repository")
        if method == "GET" and action == "metrics":
            step = one("step") or "60"
            if step not in ("60", "300", "3600"):
                raise Problem(400, "invalid_request", "step is whole minutes from 1 to 60")
            points = self.metrics.get(mid, [])
            return 200, {"object": "metrics", "machine": mid, "step_s": int(step), "cpus": mach["cpus"],
                         "kept_since": points[0]["at"] if points else None, "points": points}, {}
        if method == "GET" and action == "wait":
            want = one("state")
            if want == "running" and mach["state"] == "starting":
                mach["state"] = "running"
            if mach["state"] == want:
                return 200, mach, {}
            raise Problem(408, "timeout", "the machine is {}, not {}".format(mach["state"], want))
        if method == "POST" and action == "exec":
            b = _only(body, ("command", "shell", "env", "cwd", "user", "binary_output"))
            if bool(b.get("command")) == bool(b.get("shell")):
                raise Problem(400, "invalid_request", "give `command` or `shell`, not both")
            self.execs.append(b)
            argv = b.get("command") or ["/bin/sh", "-lc", b["shell"]]
            mach["state"] = "running"
            out: Dict[str, Any] = {"exit_code": 0, "stderr": "", "duration_ms": 3.2, "truncated": False}
            if argv[0] == "exit":
                out.update(exit_code=int(argv[1]), stderr="bye\n")
            text = " ".join(argv[1:]) + "\n" if argv[0] == "echo" else "ran {}\n".format(argv)
            if b.get("binary_output"):
                out["stdout_base64"] = base64.b64encode(b"\x00\x01\xffbinary").decode()
            else:
                out["stdout"] = text
            return 200, out, {}
        if action == "files":
            where = one("path") or ""
            if not re.match(r"^(home|work)/.+", where):
                raise Problem(400, "invalid_request", "a path begins with home/ or work/")
            if method == "PUT":
                self.files[(mid, where)] = raw
                return 204, None, {}
            if method == "GET":
                if (mid, where) not in self.files:
                    raise Problem(404, "not_found", "no such file in the machine")
                return 200, self.files[(mid, where)], {"Content-Type": "application/octet-stream"}
        raise Problem(404, "not_found", "no such route")

    def _in_org(self) -> None:
        if not self.org:
            raise Problem(409, "conflict", "Only an organisation's machines are handed off")

    def _teammate(self, who: Any) -> Dict[str, Any]:
        """A person of the organisation by their id, e-mail address or GitHub login, as the API finds them."""
        for p in list(self.people.values()) + ([self.org["person"]] if self.org else []):
            if who and who in (p["id"], p.get("email"), p.get("github_login")):
                return {"id": p["id"], "name": p["name"]}
        raise Problem(404, "not_found", "no such teammate")

    def _rules(self, project: str) -> Dict[str, Any]:
        rules = {"object": "team_rules", "project": project, "hand_offs": "ask", "forks": "ask", "open_internet": True,
                 "month_budget_usd": None, "spent_usd": 0.0, "open_machines": 0, "models": "any", "set_by": None, "set_at": None}
        rules.update(self.rules.get(project, {}))
        return rules

    def _request(self, kind: str, way: str, mach: Optional[Dict[str, Any]], holder: Dict[str, Any], receiver: Dict[str, Any],
                 why: str) -> Dict[str, Any]:
        me = self.org["person"]  # type: ignore[index]
        q = {"id": "rq_%026d" % self._next(), "object": "request", "kind": kind, "way": way,
             "machine": {"id": mach["id"], "name": mach["name"]} if mach else None,
             "holder": {"id": holder["id"], "name": holder["name"]}, "receiver": {"id": receiver["id"], "name": receiver["name"]},
             "asked_by": {"id": me["id"], "name": me["name"]}, "from_team": mach["project"] if mach else None, "to_team": None,
             "why": why, "state": "waiting", "waiting_on": None, "decided_by": None, "decision_why": "", "result": None,
             "backup": None, "cpus": None, "failure": None, "restarted": False, "keys_revoked": 0, "created_at": "2026-10-27T07:00:00Z",
             "expires_at": "2026-10-28T07:00:00Z", "done_at": None}
        self.machine_requests[q["id"]] = q
        return q

    def _ask_repo(self, body: Any) -> Tuple[int, Any, Dict[str, str]]:
        """A repository asked for a team of the person's, as the API takes it: waiting on the OK of the person who made the
        key (approve()), then on a full manager of the team; a team the person is not in is no such team."""
        if not self.org:
            raise Problem(409, "conflict", "repositories are asked for in an organisation: in your own account, you give a project its repositories yourself")
        b = _only(body, ("kind", "team", "repo", "access", "connection", "why"))
        if not b.get("team") or not b.get("repo") or b.get("access") not in ("read", "write"):
            raise Problem(400, "invalid_request", "team, repo and access (read or write) are each required")
        if b["team"] not in self.projects or b["team"] not in (self.org.get("teams") or []):
            raise Problem(404, "not_found", "no such team")
        me = self.org["person"]
        for r in self.machine_requests.values():
            if r["state"] == "waiting" and r["kind"] == "repo" and r["from_team"] == b["team"] and r["repo"].lower() == b["repo"].lower():
                return 200, r, {}
        q = self._request("repo", "team", None, me, me, b.get("why", ""))
        q.update(from_team=b["team"], repo=b["repo"], access=b["access"], connection=b.get("connection"),
                 waiting_on={"who": "asker", "name": me["name"]})
        return 201, q, {"Location": "/v1/requests/" + q["id"]}

    def _give(self, mach: Dict[str, Any], kind: str, body: Any) -> Tuple[int, Any, Dict[str, str]]:
        """A machine forked for a teammate, or handed off to them, with a key: waiting on the OK of the person who made the key (approve()),
        then done, or waiting on a manager when gives wait; refused where the team's rules say Off, and for the person
        who holds it already."""
        self._in_org()
        b = _only(body, ("to", "team", "why"))
        if not b.get("to"):
            raise Problem(400, "invalid_request", "to is the teammate: their id, e-mail address or GitHub login")
        receiver = self._teammate(b["to"])
        holder = mach.get("held_by") or {}
        if receiver["id"] == holder.get("id"):
            raise Problem(409, "conflict", "it is theirs already")
        rule = self._rules(mach["project"])["forks" if kind == "fork" else "hand_offs"]
        team = self.projects[mach["project"]]["name"]
        if rule == "off":
            raise Problem(403, "forbidden", "{}: Off in {}".format("Forks" if kind == "fork" else "Hand-offs", team))
        for r in self.machine_requests.values():
            if r["state"] == "waiting" and r["kind"] == kind and (r["machine"] or {}).get("id") == mach["id"] and r["receiver"]["id"] == receiver["id"]:
                return 200, r, {}
        q = self._request(kind, "give", mach, {"id": holder.get("id", ""), "name": holder.get("name", "")}, receiver, b.get("why", ""))
        if b.get("team"):
            if b["team"] not in self.projects:
                raise Problem(404, "not_found", "no such project of theirs")
            q["to_team"] = b["team"]
        q["waiting_on"] = {"who": "asker", "name": q["asked_by"]["name"]}
        return 201, q, {"Location": "/v1/requests/" + q["id"]}

    def _back(self, mach: Dict[str, Any], taking: bool, body: Any) -> Tuple[int, Any, Dict[str, str]]:
        """A machine handed off, back with the one who handed it off - taken back by them, or given back by its holder -
        with a key: waiting on the OK of the person who made the key (approve()); refused for one handed off by nobody, and for its holder
        taking it back."""
        self._in_org()
        b = _only(body or {}, ("team",))
        giver, holder = mach.get("given_by"), mach.get("held_by") or {}
        me = {"id": self.org["person"]["id"], "name": self.org["person"]["name"]}
        if taking and holder.get("id") == me["id"]:
            raise Problem(409, "conflict", "it is yours already")
        if taking and (giver or {}).get("id") != me["id"]:
            raise Problem(403, "forbidden", "only the person who handed this machine off takes it back")
        if not taking and not giver:
            raise Problem(409, "conflict", "it was not handed to you: there is nobody to give it back to")
        q = self._request("hand_off", "back", mach, {"id": holder.get("id", ""), "name": holder.get("name", "")}, giver or me, "")
        if b.get("team"):
            q["to_team"] = b["team"]
        q["waiting_on"] = {"who": "asker", "name": q["asked_by"]["name"]}
        return 201, q, {"Location": "/v1/requests/" + q["id"]}

    def _fork_from(self, mach: Dict[str, Any], b: Dict[str, Any]) -> Optional[str]:
        """The backup a fork is asked from, by its id - the machine's newest for `latest` - checked with the size asked
        of it as the API checks them; None for a fork of the machine as it is, which keeps its size."""
        asked, cpus = b.get("backup"), b.get("cpus")
        if cpus == 16:
            raise Problem(400, "invalid_request", "16 CPUs are not offered yet: choose 2, 4 or 8")
        if cpus is not None and cpus not in (2, 4, 8):
            raise Problem(400, "invalid_request", "cpus is 2, 4 or 8")
        if asked is None:
            if cpus is not None:
                raise Problem(400, "invalid_request", "cpus is only for a fork from a backup: a fork of the machine as it is now keeps its size")
            return None
        its = [x["id"] for x in reversed(self.backups) if x["machine"] == mach["id"] and asked in ("latest", x["id"])]
        if its:
            return its[0]
        if asked != "latest":
            raise Problem(404, "not_found", "no such backup")
        raise Problem(409, "conflict", "no backup of it yet: back it up first")

    def _own_fork(self, mach: Dict[str, Any], backup: Optional[str],
                  cpus: Optional[int]) -> Tuple[int, Any, Dict[str, str]]:
        """A member's fork of a machine they hold - of it as it is, or from one of its backups - but a full manager's of
        its team, with a key: nothing made, but a request of theirs to them, its backup and size as asked, answered 202
        and waiting on the OK of the person who made the key (approve()), then on a full manager's; the one there is when asked again while
        it waits; refused where the team's rules say Off."""
        me = {"id": self.org["person"]["id"], "name": self.org["person"]["name"]}  # type: ignore[index]
        if self._rules(mach["project"])["forks"] == "off":
            raise Problem(403, "forbidden", "Forks: Off in {}".format(self.projects[mach["project"]]["name"]))
        for r in self.machine_requests.values():
            if r["state"] == "waiting" and r["kind"] == "fork" and (r["machine"] or {}).get("id") == mach["id"] and r["receiver"]["id"] == me["id"]:
                return 200, r, {}
        q = self._request("fork", "give", mach, me, me, "")
        q.update(backup=backup, cpus=cpus, waiting_on={"who": "asker", "name": me["name"]})
        return 202, q, {"Location": "/v1/requests/" + q["id"]}

    def approve(self, request_id: str) -> Dict[str, Any]:
        """The OK of the person who made the key, of a request that waits for it, as they give it signed in to the dashboard: an ask then
        waits for its holder's pick; a member's own fork for a full manager; a hand-off for a manager when gives wait and
        the team's rules ask, else it is carried out - a fork made for its receiver, or the machine theirs, paused."""
        q = self.machine_requests[request_id]
        assert q["state"] == "waiting" and (q["waiting_on"] or {}).get("who") == "asker", q
        if q["kind"] == "repo":
            # (a repository asked for a team waits for a full manager of it, an owner or an admin)
            q["waiting_on"] = {"who": "manager", "name": None}
            return q
        if q["way"] == "ask":
            q["waiting_on"] = {"who": "holder", "name": q["holder"]["name"]}
            return q
        if q["kind"] == "fork" and q["holder"]["id"] == q["receiver"]["id"]:
            # (every member's fork waits for a full manager, whatever gives_wait says)
            q["waiting_on"] = {"who": "manager", "name": None}
            return q
        mach = self.machines[q["machine"]["id"]]
        kind, receiver = q["kind"], q["receiver"]
        rule = self._rules(mach["project"])["forks" if kind == "fork" else "hand_offs"]
        if self.gives_wait and rule == "ask":
            q["waiting_on"] = {"who": "manager", "name": None}
            return q
        given = {"id": receiver["id"], "name": receiver["name"], "role": "member", "level": None}
        if kind == "fork":
            made = self.add_machine(mach["name"] + "-fork", q["to_team"] or mach["project"], mach["labels"])
            made.update(held_by=given, origin={"kind": "fork", "from": q["holder"], "machine_name": mach["name"], "at": "2026-10-27T07:00:00Z"})
            q["result"] = made["id"]
        elif q["way"] == "back":
            mach.update(held_by=given, origin=None, given_by=None, state="paused")
        else:
            mach.update(held_by=given, origin={"kind": "hand_off", "from": q["holder"], "machine_name": mach["name"], "at": "2026-10-27T07:00:00Z"},
                        given_by=q["holder"], state="paused")
            if q["to_team"]:
                mach["project"] = q["to_team"]
        q.update(state="done", waiting_on=None, decided_by=q["asked_by"], done_at="2026-10-27T07:00:01Z")
        return q

    def _secret_view(self, name: str) -> Dict[str, Any]:
        kept = self.secrets[name]
        used = sorted(m["id"] for m in self.machines.values() if name in m["secrets"] and m["state"] != "deleted")
        deployed = sorted(d["id"] for d in self.deployments if name in d["secrets"])
        return {"object": "secret", "name": name, "machines": used, "deployments": deployed, "outside": kept.get("outside"),
                "every_machine": bool(kept.get("every_machine")), "created_at": kept["created_at"], "updated_at": kept["updated_at"]}

    @staticmethod
    def _kept_as(name: str, b: Dict[str, Any]) -> Tuple[Optional[Dict[str, Any]], bool]:
        """How a secret is kept, as the API says it: `outside` left out (or null) the name's preset when it has one,
        true the preset (refused for a name with none), false an ordinary secret, an object a policy of its own;
        `every_machine` left out true for a preset's, and only for a secret kept outside."""
        preset = next((p for p in PRESETS if name in p["names"]), None)
        as_preset = None if preset is None else {"preset": preset["id"], "hosts": preset["hosts"], "header": preset["headers"][0]["name"],
                                                  "format": preset["headers"][0]["format"], "headers": preset["headers"], "query": preset["query"]}
        given = b.get("outside")
        if given is None:
            outside = as_preset
        elif given is True:
            if as_preset is None:
                raise Problem(400, "invalid_request", "{} is not a name the API knows as an AI key".format(name))
            outside = as_preset
        elif given is False:
            outside = None
        elif isinstance(given, dict) and given.get("hosts") and given.get("header"):
            fmt = given.get("format") or "{value}"
            outside = {"preset": None, "hosts": list(given["hosts"]), "header": given["header"], "format": fmt,
                       "headers": [{"name": given["header"], "format": fmt}], "query": []}
        else:
            raise Problem(400, "invalid_request", "`outside` is true, false, or an object of hosts, header and format")
        every = b.get("every_machine")
        if every is None:
            every = outside is not None and outside["preset"] is not None
        if not isinstance(every, bool):
            raise Problem(400, "invalid_request", "every_machine must be bool")
        if every and outside is None:
            raise Problem(400, "invalid_request", "only a secret kept outside the machines can be on every machine")
        return outside, every

    def _secret_names(self, names: Any) -> Optional[List[str]]:
        if names is None:
            return None
        if not isinstance(names, list):
            raise Problem(400, "invalid_request", "secrets is a list of names")
        for n in names:
            if n not in self.secrets:
                raise Problem(400, "invalid_request", "no secret {}: set it first (PUT /v1/secrets/{})".format(n, n))
        return sorted(set(names))

    def _deployments(self, method: str, path: str, q: Dict[str, List[str]], body: Any, raw: bytes) -> Tuple[int, Any, Dict[str, str]]:
        """Deploy, as the API answers it: a run ends at a wait, or goes on for ever while ``deploy_stuck``."""
        if self.deploy_closed:
            raise Problem(501, "not_open", "Deploy is not open yet")
        held = self._deploy_ruled(method, path, body)
        if held is not None:
            return held
        if re.match(r"^/v1/deployments/[^/]+/domains(?:/|$)", path):
            return self._domains(method, path, body)
        if re.match(r"^/v1/deployments/[^/]+/tcp-ports(?:/|$)", path):
            return self._tcp_ports(method, path, body)
        if (method, path) == ("GET", "/v1/deployments"):
            kept = [d for d in reversed(self.deployments) if "project" not in q or d["project"] == q["project"][0]]
            return 200, {"object": "list", "data": kept, "next": None}, {}
        if (method, path) == ("POST", "/v1/deployments"):
            b = dict(_only(body, ("name", "project", "source", "template", "branch", "build", "start", "port", "cpus", "plan", "type", "region", "secrets",
                                  "keep_awake", "idle_after_s", "runs_as", "schedule", "time_limit_s", "health_timeout_s", "dockerfile", "reach", "disk",
                                  "upload_limit_mb", "watch", "before_start", "variables", "database")))
            variables = _made_variables(b)
            variables.update(self._linked(b, variables))
            d = self._deployment_from(b)
            self._begin_first_run(d)
            self.deployments.append(d)
            if variables:
                self.deploy_vars[d["id"]] = variables
            return 201, d, {}
        if (method, path) == ("POST", "/v1/deployments/detect"):
            b = _only(body, ("source", "branch", "files", "reach", "as_code", "image"))
            if "image" in b:
                # (an image by its name, asked alone: the size a deployment of it starts at, as create() makes it with none, and
                # nothing read of it - as the API says it)
                if len(b) > 1:
                    raise Problem(400, "invalid_request", 'give an image alone: {"image": "mysql:8.4"}')
                return 200, {"object": "deploy_guess", "runtime": "docker", "framework": None, "build": "", "start": "", "port": 0, "note": None,
                             "dockerfile": None, "size": _deploy_fits(None, b["image"], None, None)}, {}
            if not b.get("source") and b.get("files") is None:
                raise Problem(400, "invalid_request", "say which code")
            # (with the smallest size that fits it, where the guess set for a test says none: by its Dockerfile where it is built
            # from one, whatever framework is beside it, as the API says it)
            g = self.deploy_guess
            framework = None if g.get("dockerfile") else g.get("framework")
            return 200, dict(g, size=g.get("size") or _deploy_fits(framework, None, g.get("dockerfile"), g.get("build"))), {}
        if (method, path) == ("GET", "/v1/deployments/repos"):
            kept = [r for r in self.deploy_repos if "connection" not in q or r["connection"] == q["connection"][0]]
            return 200, {"object": "list", "data": kept, "next": None}, {}
        if (method, path) == ("GET", "/v1/deployments/branches"):
            return 200, {"object": "list", "data": [{"object": "deploy_branch", "name": "main", "commit": "abc"}], "default": "main", "known": True, "next": None}, {}
        found = re.match(r"^/v1/deployments/([^/]+)(?:/([a-z-]+))?$", path)
        if not found:
            raise Problem(404, "not_found", "no such route")
        d = next((x for x in self.deployments if x["id"] == found.group(1)), None)
        if d is None:
            raise Problem(404, "not_found", "no such deployment")
        action = found.group(2)
        if action is None and method == "GET":
            if d["state"] == "waiting_for_files" and d["run"]["step"] == "machine":
                self.deploy_files_after -= 1
                if self.deploy_files_after <= 0:
                    d["run"]["step"] = "files"
            return 200, self._read_alone(d), {}
        if action is None and method == "PATCH":
            b = dict(_only(body, ("name", "branch", "build", "start", "port", "keep_awake", "idle_after_s", "auto_roll", "schedule", "time_limit_s",
                                  "health_timeout_s", "dockerfile", "image", "username", "password_secret", "reach", "upload_limit_mb", "watch", "before_start",
                                  "plan")))
            # (how long it waits idle before it sleeps: checked before anything of the change is made, against whether it sleeps once
            # it is - and the time it has kept where it sleeps on with none said, half an hour where it is let sleep with none)
            sleeps = not d.get("keep_awake") if "keep_awake" not in b else b["keep_awake"] is False
            _idle_after_checked(b.get("idle_after_s"), d.get("runs_as") or "app", bool(d.get("type")), b.get("keep_awake"), sleeps)
            idle_after = b.pop("idle_after_s", None) or (d.get("idle_after_s") if sleeps and not d.get("keep_awake") else None)
            # (its size: moved by a run of its live version, begun now - never while it is paused or a deploy of it goes)
            size = _size_change_of(d, b.pop("plan")) if "plan" in b else None
            if size == (d.get("plan") or {}).get("size"):
                size = None
            elif size is not None and d["state"] == "paused":
                raise Problem(409, "conflict", "it is paused: resume it first, then change its size")
            elif size is not None and d["run"] and d["run"]["ended_at"] is None:
                raise Problem(409, "conflict", "a deploy of it is under way: change its size once it ends")
            if "watch" in b:
                b["watch"] = _watch_of(b["watch"], d["source"]["kind"])
            if "before_start" in b:
                b["before_start"] = _before_start_of(b["before_start"])
                if b["before_start"] and d["kind"] == "preview":
                    raise Problem(400, "invalid_request", "a preview never runs a command before it starts")
            if ("schedule" in b or "time_limit_s" in b) and d.get("runs_as") != "job":
                raise Problem(400, "invalid_request", "schedule is for a scheduled job")
            if "health_timeout_s" in b:
                b["health_timeout_s"] = _health_timeout(b, d.get("runs_as") or "app")
            if "upload_limit_mb" in b:
                _upload_limit_of(b["upload_limit_mb"], d.get("runs_as") or "app")
            for k in ("image", "username", "password_secret"):
                if k in b:
                    d["source"][k] = b.pop(k) or None
            if "reach" in b:
                b["reach"] = _reach_of(b["reach"])
            d.update(b)
            d["idle_after_s"] = _idle_after_shown(d, idle_after)
            if "schedule" in b:
                d["schedule"] = b["schedule"] or None
            if size is not None:
                d.update(_sized_at(size))
                if d.get("live_run"):
                    self._begin_run(d, "restart", "unpack")
            return 200, d, {}
        if action is None and method == "DELETE":
            if d.get("disk") and q.get("confirm", [""])[0] != d["name"]:
                raise Problem(400, "invalid_request", "It has a disk: deleting it deletes every file on its disk. To delete it, say its name in confirm.")
            self.deployments.remove(d)
            self.deploy_changes = [c for c in self.deploy_changes if c["service"] != d["id"]]
            self.deploy_vars.pop(d["id"], None)
            return 204, None, {}
        if (method, action) == ("POST", "redeploy"):
            b = _only(body or {}, ("commit",))
            if d["state"] == "waiting_for_deploy":
                raise Problem(409, "conflict", "it is added with the next Deploy: press Deploy")
            if d["run"] and d["run"]["ended_at"] is None:
                raise Problem(409, "conflict", "a deploy of it is under way: wait for it to end")
            commit = None
            if "commit" in b:
                asked = str(b["commit"]).lower()
                commit = next((r["commit"] for r in self.deploy_runs.get(d["id"], []) if len(asked) >= 7 and (r["commit"] or "").startswith(asked)), None)
                if commit is None:
                    raise Problem(400, "invalid_request", "commit {} is not one this deployment has deployed: its runs show those it has".format(asked))
            self._begin_run(d, "redeploy", "fetch")
            d["run"]["commit"] = commit
            return 202, d, {}
        if method == "POST" and action in ("pause", "resume"):
            # (a pause, said until it is resumed; asked again, the same)
            if action == "pause" and d["state"] != "paused":
                self.paused_from[d["id"]], d["state"] = d["state"], "paused"
            elif action == "resume" and d["state"] == "paused":
                d["state"] = self.paused_from.pop(d["id"], "live")
            return 200, d, {}
        if (method, action) == ("POST", "rollback"):
            b = _only(body or {}, ("run",))
            if d["run"] and d["run"]["ended_at"] is None:
                raise Problem(409, "conflict", "a deploy of it is under way: wait for it to end")
            kept = [r for r in self.deploy_runs.get(d["id"], []) if r["state"] == "live"][:3]
            to = next((r["id"] for r in kept[1:] if "run" not in b or r["id"] == b["run"]), None)
            if to is None:
                raise Problem(409, "conflict", "that version is no longer kept: it keeps the live version and the two before it")
            self._begin_run(d, "rollback", "unpack")
            d["run"]["rollback_to"] = to
            return 202, d, {}
        if (method, action) == ("POST", "restart"):
            # (the live version started again as it is: its run's version the live one's release, its commit the live one's)
            _only(body or {}, ())
            if d["run"] and d["run"]["ended_at"] is None:
                raise Problem(409, "conflict", "a deploy of it is under way: wait for it to end")
            if d.get("runs_as") == "job":
                raise Problem(409, "conflict", "a scheduled job has nothing running to restart: it runs on its schedule, or when it is run now")
            live = next((r for r in self.deploy_runs.get(d["id"], []) if r["id"] == d.get("live_run")), None)
            if live is None:
                raise Problem(409, "conflict", "it has no version live to restart: deploy it first")
            self._begin_run(d, "restart", "unpack")
            d["run"].update(rollback_to=live["rollback_to"] or live["id"], commit=live["commit"])
            return 202, d, {}
        if (method, action) == ("PUT", "files"):
            if d["state"] == "waiting_for_deploy":
                raise Problem(409, "conflict", "it is added with the next Deploy: press Deploy, then send its files")
            if d["run"] and d["run"]["ended_at"] is None and d["run"]["step"] == "machine":
                raise Problem(409, "conflict", "it is not ready for its files yet: send them again in a moment")
            with tarfile.open(fileobj=io.BytesIO(raw)) as archive:
                self.deploy_sent[d["id"]] = {m.name: (archive.extractfile(m).read().decode() if m.isfile() else None, m.mode) for m in archive.getmembers()}  # type: ignore[union-attr]
            if d["state"] == "waiting_for_code":
                # (an empty block's code, come at last: its first run)
                d["state"], d["needs"] = "building", None
            if d["state"] == "waiting_for_files":
                d["state"], d["run"]["step"] = "building", "fetch"
            else:
                self._begin_run(d, "files", "fetch")
            return 202, d, {}
        if (method, action) == ("GET", "wait"):
            if self.deploy_stuck:
                raise Problem(408, "timeout", "it is still deploying")
            if d["run"] and d["run"]["ended_at"] is None:
                for r in self.deploy_runs.get(d["id"], []):
                    r["live"] = False
                # (built in 12 s here; a rollback builds nothing)
                d["run"].update(state="live", ended_at="2026-10-23T07:05:00Z", live=True, build_s=None if d["run"]["rollback_to"] else 12, took_ms=300000)
                # (a repository's fetched with its commit's title, in three steps; files' with none)
                fetched = d["source"]["kind"] != "upload"
                d["run"].update(message="Fix the cart total" if fetched else None,
                                steps=[{"step": "fetch", "state": "done", "started_at": "2026-10-23T07:00:00.000Z", "ended_at": "2026-10-23T07:00:02.000Z", "took_ms": 2000},
                                       {"step": "build", "state": "done", "started_at": "2026-10-23T07:00:02.000Z", "ended_at": "2026-10-23T07:04:59.500Z", "took_ms": 297500},
                                       {"step": "open", "state": "done", "started_at": "2026-10-23T07:04:59.500Z", "ended_at": "2026-10-23T07:05:00.000Z", "took_ms": 500}])
                # (the address of its project's name, for the first service of its project; every other's, its own name and its
                # project's)
                d.update(state="live", live_at="2026-10-23T07:05:00Z", url=self._service_address(d), live_run=d["run"]["id"], runtime="node" if fetched else None)
                # (the changes its run deployed, applied: a variable to its variables, or its list of secrets; a service added,
                # added once its first run is done)
                for c in [c for c in self.deploy_changes if c["run"] == d["run"]["id"]]:
                    if c["kind"] == "var":
                        self._var_applied(d, c["field"], c["after"])
                    elif c["field"] == "size":
                        d.update(_sized_at(c["after"]))
                    elif c["field"] == "keep_awake" and c["after"] != d.get("keep_awake"):
                        # (let sleep, it waits half an hour, as the API has it; kept awake, none - its time kept while it sleeps on)
                        d["keep_awake"] = c["after"]
                        d["idle_after_s"] = _idle_after_shown(d, None)
                    elif c["kind"] != "add":
                        d[c["field"]] = c["after"]
                    self.deploy_changes.remove(c)
            return 200, self._read_alone(d), {}
        if (method, action) == ("GET", "runs"):
            live = [r["id"] for r in self.deploy_runs.get(d["id"], []) if r["state"] == "live"][:3]
            for r in self.deploy_runs.get(d["id"], []):
                r["kept"] = r["id"] in live
            runs = self.deploy_runs.get(d["id"], [])
            if self.deploy_restarts is not None:
                runs = [dict(r, restarts=self.deploy_restarts if r["id"] == d.get("live_run") else None) for r in runs]
            return 200, {"object": "list", "data": runs, "next": None}, {}
        if (method, action) == ("GET", "metrics"):
            return 200, self._deploy_metrics([d], q), {}
        if (method, action) == ("GET", "logs") and q.get("kind") == ["requests"]:
            at = int(q.get("since", ["0"])[0] or 0)
            lines = [{"at": "2026-11-22T10:00:3%d.123Z" % i, "method": "GET", "path": "/cart/%d" % i, "status": (200, 502)[i % 2],
                      "ms": 12.4 + i, "bytes_in": 412, "bytes_out": 5120, "request_id": "req_%d" % i, "instance": (1, None)[i % 2]}
                     for i in range(at, 3)]
            want = q.get("status", [""])[0]
            lines = [x for x in lines if not want or "%dxx" % (x["status"] // 100) in want]
            not_kept = [{"at": "2026-11-22T10:00:30Z", "count": 50}] if not q.get("since") else []
            return 200, {"object": "deploy_request_lines", "kind": "requests", "lines": lines, "not_kept": not_kept, "next": "3",
                         "more": False}, {}
        if (method, action) == ("GET", "logs") and "since" in q:
            at = int(q["since"][0][2:] or 0) if q["since"][0] else 0
            lines = [{"at": "2026-10-23T07:05:0%d.000Z" % i, "stream": ("stdout", "stderr")[i % 2], "instance": 1, "text": "line %d" % i}
                     for i in range(at, 3)]
            want = q.get("stream", ["all"])[0]
            lines = [x for x in lines if want in ("all", x["stream"])]
            return 200, {"object": "deploy_log_lines", "kind": "app", "run": d["run"]["id"], "lines": lines, "next": "c_3",
                         "more": False, "missed": False, "done": False}, {}
        if (method, action) == ("GET", "logs"):
            kind = q.get("kind", ["build"])[0]
            run = q.get("run", [d["run"]["id"]])[0]
            return 200, {"object": "deploy_log", "kind": kind, "run": run, "text": "built", "done": True}, {}
        if (method, action) == ("POST", "image"):
            # (a version pushed as an image, begun: one at a time, of a version it keeps)
            b = _only(body or {}, ("to", "username", "password_secret", "run"))
            to = b.get("to")
            if not isinstance(to, str) or not to or "@" in to or " " in to:
                raise Problem(400, "invalid_request", "to is where it is pushed, as a registry names an image, such as ghcr.io/acme/web:1: a tag, never a digest, which the registry gives it")
            if ("username" in b) != ("password_secret" in b):
                raise Problem(400, "invalid_request", 'a registry is signed in to with both: {"username": "acme", "password_secret": "REGISTRY_TOKEN"}')
            if not d.get("live_run"):
                raise Problem(409, "conflict", "it has no version live to push: deploy it first")
            was = self.deploy_images.get(d["id"])
            if was and was["state"] == "pushing":
                raise Problem(409, "conflict", "a push of it is under way: wait for it to end")
            kept = [r["id"] for r in self.deploy_runs.get(d["id"], []) if r["state"] == "live"][:3]
            run = b.get("run", d["live_run"])
            if run not in kept:
                raise Problem(409, "conflict", "that version is no longer kept: it keeps the live version and the two before it")
            name, _, tag = to.rpartition(":") if to.rfind(":") > to.rfind("/") else (to, "", "latest")
            parts = name.split("/")
            if len(parts) == 1 or ("." not in parts[0] and ":" not in parts[0] and parts[0] != "localhost"):
                parts = ["docker.io"] + (["library"] if len(parts) == 1 else []) + parts
            push = {"object": "deploy_image", "id": "dpi_%026d" % self._next(), "state": "pushing", "to": "/".join(parts) + ":" + tag,
                    "run": run, "digest": None, "size_bytes": None, "base": None, "failure": None, "started_at": "2026-11-27T07:00:00Z",
                    "ended_at": None}
            self.deploy_images[d["id"]] = push
            self.deploy_pushes.append(b)
            return 202, push, {}
        if (method, action) == ("GET", "image"):
            # (its newest push, ended at the first look)
            push = self.deploy_images.get(d["id"])
            if push is None:
                raise Problem(404, "not_found", "it has not been pushed as an image: push it first (POST /v1/deployments/{}/image)".format(d["id"]))
            if push["state"] == "pushing":
                push["ended_at"] = "2026-11-27T07:02:00Z"
                if self.deploy_push_fails:
                    push.update(state="failed", failure=self.deploy_push_fails)
                else:
                    image = d["source"]["kind"] == "image" or d.get("dockerfile")
                    push.update(state="pushed", digest="sha256:" + hashlib.sha256((push["id"] + " " + push["to"]).encode()).hexdigest(),
                                size_bytes=48 << 20, base=None if image else "node:22-trixie-slim")
            return 200, push, {}
        if action == "push-hook" and method in ("GET", "POST"):
            if d["source"]["kind"] != "repo":
                raise Problem(404, "not_found", "it has no webhook: only a deployment of a repository on GitLab takes its pushes through one")
            if method == "POST":
                self.deploy_hooks[d["id"]] = self.deploy_hooks.get(d["id"], 0) + 1
            return 200, {"object": "deploy_push_hook", "url": "https://api.wheelmachine.ai/v1/webhooks/gitlab/" + d["id"],
                         "token": "hook-%s-%d" % (d["id"], self.deploy_hooks.get(d["id"], 0))}, {}
        raise Problem(404, "not_found", "no such route")

    def _template_of(self, tid: Any, whole: bool = False) -> Dict[str, Any]:
        """A template as the API takes one: one of the list that can be deployed now - and, for one deployment, of one service:
        one of several makes a project (``whole``)."""
        template = next((t for t in self.deploy_templates if t["id"] == tid), None)
        if template is None:
            raise Problem(400, "invalid_request", "there is no template {}: GET /v1/deploy/templates lists them".format(tid))
        if not template["available"]:
            why = template["opens_later"] or ""
            raise Problem(400, "invalid_request", "{} opens later: it {}.".format(template["name"], why[:1].lower() + why[1:]))
        if template["services"] and not whole:
            raise Problem(400, "invalid_request",
                          "{} is a project of several services: make a project from it (POST /v1/deploy/projects)".format(template["name"]))
        return template

    def _deployment_from(self, b: Dict[str, Any]) -> Dict[str, Any]:
        """A deployment as the API makes one from what it is asked (``b``, its fields checked): a project of its own around it,
        called as it is, and no run yet - not kept."""
        src = _only(b.get("source"), ("connection", "repo", "url", "upload", "image", "username", "password_secret"))
        template = None
        if "template" in b:
            # (a template, as the API takes one: its own files, and what it says where nothing is said)
            if src or "branch" in b:
                raise Problem(400, "invalid_request", "a template brings its own files: leave source and branch out")
            template = self._template_of(b["template"])
            src = {"upload": True}
            for k in ("build", "start", "port"):
                b.setdefault(k, template[k])
            b.setdefault("name", template["default_name"])
        if bool(src.get("connection")) != bool(src.get("repo")) or sum(map(bool, (src.get("repo"), src.get("url"), src.get("upload"), src.get("image")))) != 1:
            raise Problem(400, "invalid_request", "say which code")
        runs_as = b.get("runs_as") or (template or {}).get("runs_as") or "app"
        if runs_as not in ("app", "worker", "job"):
            raise Problem(400, "invalid_request", "runs_as is app, worker or job")
        if runs_as != "app" and b.get("port"):
            raise Problem(400, "invalid_request", "a {} has no web address: leave port out".format({"worker": "worker", "job": "scheduled job"}[runs_as]))
        if runs_as != "job" and ("schedule" in b or "time_limit_s" in b):
            raise Problem(400, "invalid_request", "schedule is for a scheduled job")
        timeout = _health_timeout(b, runs_as) if "health_timeout_s" in b else None
        _idle_after_checked(b.get("idle_after_s"), runs_as, bool(b.get("type")), b.get("keep_awake"), b.get("keep_awake") is False)
        before_start = _before_start_of(b.get("before_start"))
        # (one that runs an image - of an image, or built from its Dockerfile - runs its image's own command on the port its
        # image says, where none is given)
        images = bool(src.get("image")) or "dockerfile" in b
        if bool(src.get("username")) != bool(src.get("password_secret")):
            raise Problem(400, "invalid_request", "a private image is signed in to with both: username and password_secret")
        if not images and (not b.get("start") or runs_as == "app" and not b.get("port")):
            raise Problem(400, "invalid_request", "say how the app starts, and on which port")
        size, cpus = _deploy_size_of(b, _deploy_fits((template or {}).get("framework"), src.get("image"), b.get("dockerfile"), b.get("build")))
        n = self._next()
        kind = "upload" if src.get("upload") else "url" if src.get("url") else "image" if src.get("image") else "repo"
        d = {
            "object": "deployment", "id": "dep_%026d" % n, "name": b.get("name", "app"), "project": b.get("project", self.first_project),
            "held_by": None, "deploy_project": "dpj_%026d" % n, "environment": "den_%026d" % n, "kind": "production",
            "source": {"kind": kind, "provider": None, "connection": src.get("connection"), "host": None, "repo": src.get("repo"), "url": src.get("url"),
                       "image": src.get("image"), "username": src.get("username"), "password_secret": src.get("password_secret")},
            "dockerfile": b.get("dockerfile"), "port_from_image": images and runs_as == "app" and not b.get("port"), "digest": None,
            "branch": b.get("branch"), "commit": None, "build": b.get("build", ""), "start": b.get("start", ""),
            "port": b.get("port", 0 if images and runs_as == "app" else None), "cpus": cpus,
            "plan": {"kind": size.split("-")[0], "size": size}, "estimate": _estimate_of(size),
            "type": None, "region": b.get("region"), "keep_awake": b.get("keep_awake", runs_as != "job"), "secrets": b.get("secrets", []),
            "url": None, "state": "waiting_for_files" if kind == "upload" and not template else "building", "last_status": None,
            "run": None, "created_at": "2026-10-23T07:00:00Z", "updated_at": "2026-10-23T07:00:00Z", "live_at": None,
            "live_run": None, "asleep": False, "restarts_24h": 0, "restarted_at": None, "runtime": None,
            "template": template["id"] if template else None, "framework": template["framework"] if template else None, "root": None,
            "runs_as": runs_as, "schedule": None, "next_run_at": None, "time_limit_s": None, "last_job_run": None,
            "health_timeout_s": timeout, "before_start": before_start, "reach": _reach_of(b.get("reach")), "needs": None,
            "watch": _watch_of(b.get("watch"), kind),
            "disk": self._disk_made(None, b["disk"]) if b.get("disk") is not None else None,
            "upload_limit_mb": _upload_limit_of(b.get("upload_limit_mb", 0), runs_as),
        }
        if runs_as == "worker":
            d["keep_awake"] = True
        if runs_as == "job":
            d.update(schedule=b.get("schedule") or None, time_limit_s=b.get("time_limit_s", 3600))
        d["idle_after_s"] = _idle_after_shown(d, b.get("idle_after_s"))
        d["scaling"] = self._scaling_at_first(d)
        return d

    def _begin_first_run(self, d: Dict[str, Any]) -> None:
        """A deployment's first run begun: one of files waits for them (a template's are sent by the API itself: nothing waits
        for them)."""
        files = d["source"]["kind"] == "upload" and not d["template"]
        d["state"] = "waiting_for_files" if files else "building"
        self._begin_run(d, "first", "files" if files and not self.deploy_files_after else "machine")

    def _disk_made(self, was: Optional[Dict[str, Any]], asked: Any) -> Dict[str, Any]:
        """A disk as the API keeps one: at /data, of 5 GB, but for what is asked - a size a whole number from 1 to 10."""
        b = _only(asked, ("path", "size_gb"))
        size = b.get("size_gb")
        if size is not None and (not isinstance(size, int) or isinstance(size, bool) or not 1 <= size <= 10):
            raise Problem(400, "invalid_request", "A disk's size_gb is a whole number of GB from 1 to 10: it is kept within the space of its service.")
        k = dict(was or {"object": "deploy_disk", "path": "/data", "size_gb": 5, "used_bytes": None, "measured_at": None, "full": False,
                         "applied": True, "created_at": "2026-10-23T07:00:00Z"})
        k.update(b)
        return k

    def _disk(self, method: str, project: str, service: str, q: Dict[str, List[str]], body: Any) -> Tuple[int, Any, Dict[str, str]]:
        """A service's disk, as the API answers it: none to another project, one instance with it, and its removal only with its
        service's name."""
        d = next((x for x in self.deployments if x["id"] == service and x["deploy_project"] == project), None)
        if d is None:
            raise Problem(404, "not_found", "no such deployment")
        was = d.get("disk")
        if method == "PUT":
            d["disk"] = self._disk_made(was, body or {})
            return (200 if was else 201), d["disk"], {}
        if was is None:
            raise Problem(404, "not_found", "It has no disk.")
        if method == "GET":
            # (measured as it is asked)
            d["disk"] = dict(was, used_bytes=4096, measured_at="2026-10-23T07:10:00Z")
            return 200, d["disk"], {}
        if method == "DELETE":
            if q.get("confirm", [""])[0] != d["name"]:
                raise Problem(400, "invalid_request", "Removing its disk deletes every file on it. To remove it, say the service's name in confirm.")
            d["disk"] = None
            return 200, was, {}
        raise Problem(405, "method_not_allowed", "no such route")

    def _linked(self, b: Dict[str, Any], variables: Dict[str, Dict[str, Any]]) -> Dict[str, Dict[str, Any]]:
        """The variables a database of the account gives a deployment linked to it as it is made (taken out of ``b``), by its id or
        its name: each name its own variables and secrets do not give. Another, or none, is no such database, nothing made."""
        asked = b.pop("database", None)
        if not asked:
            return {}
        found = next(((i, n) for i, n in self.databases.items() if asked in (i, n)), None)
        if found is None:
            raise Problem(404, "not_found", "no such database")
        return {name: {"from_database": {"database": found[0], "name": found[1], "value": value}} for name, value in _DATABASE_NAMES
                if name not in variables and name not in (b.get("secrets") or [])}

    def _add_service(self, project: str, alone: Optional[Dict[str, Any]], ds: List[Dict[str, Any]], body: Any) -> Tuple[int, Any, Dict[str, str]]:
        """A service added to a project, as the API adds one: in its Production, its team and its place - deployed at once where
        Production has none, else waiting for Deploy, with a change of kind add."""
        b = dict(_only(body, ("name", "kind", "source", "template", "root", "branch", "build", "dockerfile", "start", "port", "cpus", "plan", "type",
                              "region", "secrets", "keep_awake", "idle_after_s", "health_path", "health_timeout_s", "push_deploys", "previews",
                              "previews_get_secrets", "schedule", "time_limit_s", "environment", "reach", "disk", "upload_limit_mb", "watch", "before_start",
                              "variables", "database")))
        variables = _made_variables(b)
        variables.update(self._linked(b, variables))
        if "kind" in b:
            # (the kind of service, how it runs: an app unless it says a worker or a job - a template says its own)
            kind = b.pop("kind")
            if kind not in ("app", "worker", "job"):
                raise Problem(400, "invalid_request", "kind is app, worker or job")
            template = next((t for t in self.deploy_templates if t["id"] == b.get("template")), None)
            if template is not None and (template.get("runs_as") or "app") != kind:
                raise Problem(400, "invalid_request", "a template says how it runs: leave kind out")
            b["runs_as"] = kind
        first = ds[0] if ds else None
        env = first["environment"] if first else alone["environments"][0]["id"]  # type: ignore[index]
        place = first["region"] if first else alone["place"]  # type: ignore[index]
        if b.pop("environment", env) != env:
            raise Problem(400, "invalid_request", "a service is added to Production: leave environment out")
        if b.pop("region", None) not in (None, "", place):
            raise Problem(400, "invalid_request", "a service runs where its project runs: leave region out")
        root = str(b.pop("root", "") or "").strip()
        root = "" if root == "." else root
        if root and (len(root) > 200 or root[0] == "/" or root[-1] == "/"
                     or any(part in (".", "..") or not re.fullmatch(r"[A-Za-z0-9._-]+", part) for part in root.split("/"))):
            raise Problem(400, "invalid_request", "root is a folder of the repository, such as apps/web")
        if root and ("template" in b or (b.get("source") or {}).get("upload")):
            raise Problem(400, "invalid_request", "root is a folder of a repository: files and templates have none")
        if root and (b.get("source") or {}).get("image"):
            raise Problem(400, "invalid_request", "root is a folder of a repository: an image has none")
        d = self._deployment_from(b)
        others = [x for x in ds if x["environment"] == env]
        if any(x["name"] == d["name"] for x in others):
            raise Problem(409, "conflict", "This project has a service called {} already: give it another name.".format(d["name"]))
        d.update(project=first["project"] if first else alone["project"], deploy_project=project, environment=env, region=place,  # type: ignore[index]
                 root=root or None, health_path=b.get("health_path"), push_deploys=b.get("push_deploys", d["source"]["kind"] == "repo"),
                 previews=b.get("previews", False), previews_get_secrets=b.get("previews_get_secrets", False))
        if others:
            # (nothing of it runs until Deploy: the change that adds it waits, and Deploy begins its first run)
            d["state"] = "waiting_for_deploy"
            self.deployments.append(d)
            self.deploy_changes.append({"object": "deploy_change", "id": "chg_%026d" % self._next(), "project": project, "environment": env,
                                        "service": d["id"], "kind": "add", "field": None, "before": None, "after": None,
                                        "words": d["name"] + " is added", "state": "waiting", "run": None, "failure": None, "replaced": None,
                                        "by": {"kind": "person", "id": "acc_first", "name": "Ada", "handle": "ada", "logo": None},
                                        "created_at": "2026-10-23T07:00:00Z"})
        else:
            self._begin_first_run(d)
            self.deployments.append(d)
        if variables:
            # (its own variables at once, not changes that wait)
            self.deploy_vars[d["id"]] = variables
        return 201, d, {"Location": "/v1/deployments/" + d["id"]}

    def _deploy_rules(self, method: str) -> Tuple[int, Any, Dict[str, str]]:
        """The account's rules for agents on Deploy: read with a key; set signed in to the dashboard alone."""
        if self.deploy_closed:
            raise Problem(501, "not_open", "Deploy is not open yet")
        if method == "PUT":
            raise Problem(403, "forbidden", "this is done signed in to the dashboard, not with a key")
        if method != "GET":
            raise Problem(404, "not_found", "no such route")
        return 200, {"object": "deploy_rules", "rules": dict(self.deploy_rules)}, {}

    def _job_runs(self, method: str, project: str, service: str, body: Any) -> Tuple[int, Any, Dict[str, str]]:
        """A scheduled job's runs, as the API answers them, and Run now: begun at once, and ended - succeeded, exit 0 - the next
        time its runs are read. Another account's job, or one of another project, is no such deployment."""
        d = next((x for x in self.deployments if x["deploy_project"] == project and x["id"] == service), None)
        if d is None:
            raise Problem(404, "not_found", "no such deployment")
        kept = self.job_runs.setdefault(service, [])
        if method == "GET":
            for x in kept:
                if x["state"] == "running":
                    x.update(state="succeeded", ended_at="2026-10-23T07:00:14Z", exit_code=0, took_ms=14000, tail="Sent 12 reports.\n")
            return 200, {"object": "list", "data": kept, "next": None}, {}
        if method != "POST":
            raise Problem(404, "not_found", "no such route")
        if body:
            raise Problem(400, "invalid_request", "Run now takes no body")
        if d.get("runs_as") != "job":
            raise Problem(409, "conflict", "Run now is for a scheduled job: this one runs as {}".format(
                {"worker": "a worker"}.get(d.get("runs_as") or "", "an app")))
        if any(x["state"] in ("starting", "running") for x in kept):
            raise Problem(409, "conflict", "a run of it is going now: one runs at a time")
        run = {"object": "deploy_job_run", "id": "djr_%026d" % self._next(), "deployment": service, "why": "hand",
               "by": {"kind": "person", "id": "acc_you", "name": "You", "handle": "you", "logo": None}, "state": "running", "due_at": None,
               "late_s": 0, "started_at": "2026-10-23T07:00:00Z", "ended_at": None, "exit_code": None, "took_ms": None,
               "time_limit_s": d.get("time_limit_s") or 3600, "words": None, "tail": "", "version": d.get("live_run"),
               "created_at": "2026-10-23T07:00:00Z"}
        kept.insert(0, run)
        return 202, run, {}

    @staticmethod
    def _scaling_at_first(d: Dict[str, Any]) -> Optional[Dict[str, Any]]:
        """How a service scales as it is made: one instance - its Most 3 more than its Fewest at most - and 10 of the account's
        currency a month for those added when busy; None for a worker and a scheduled job, which run as one instance."""
        if d.get("runs_as") in ("worker", "job"):
            return None
        s = {"min": 1, "max": 1, "most": 4, "budget": 10, "spent": 0, "currency": "USD", "state": "", "words": ""}
        FakeAPI._scaling_says(s, bool(d.get("keep_awake")))
        return s

    @staticmethod
    def _scaling_says(s: Dict[str, Any], awake: bool) -> None:
        """Its state and words, as the API says them: one that pauses when idle scales as any other, and says that it sleeps only
        while it runs one instance."""
        if s["min"] == s["max"]:
            s.update(state="fixed", words="Runs {}, as Fewest and Most are the same.".format("1 instance" if s["min"] == 1 else "{} instances".format(s["min"])))
        else:
            s.update(state="on", words="Scales by itself from {} to {} instances.".format(s["min"], s["max"]))
        if not awake and s["max"] > 1:
            s["words"] += " It pauses when idle only while it runs one instance."

    def _autoscaling(self, method: str, path: str, project: str, body: Any) -> Tuple[int, Any, Dict[str, str]]:
        """A project's autoscaling switch, as the API has it: read - what it does to each service, and what that costs - and
        turned, {"on": true|false}. On takes the code its person is e-mailed (step autoscale_on, to the project) where codes are
        asked (``confirm_code``), an agent's call meeting its person's rules on scaling and limits, the stricter, first; off takes
        none. Each service that scales says it while it is on."""
        if self.deploy_closed:
            raise Problem(501, "not_open", "Deploy is not open yet")
        ds = [x for x in self.deployments if x["deploy_project"] == project]
        if not ds:
            raise Problem(404, "not_found", "no such deploy project")
        if method == "PUT":
            b = _only(body, ("on",))
            on = b.get("on")
            if not isinstance(on, bool):
                raise Problem(400, "invalid_request", 'say on: {"on": true} or {"on": false}')
            was = self.deploy_autoscale.get(project, False)
            if on and not was:
                held = self._deploy_ruled(method, path, body)
                if held is not None:
                    return held
                if self.confirm_code:
                    ask = {"step": "autoscale_on", "account": "acc_01jb2xk3n4p5q6r7s8t9v0w1x2", "to": project}
                    said = self._headers.get("x-confirm-code")
                    if not said:
                        raise Problem(403, "confirm_required", "this needs a code we e-mail you", confirm=ask)
                    if said != self.confirm_code:
                        raise Problem(403, "confirm_wrong", "that code is not right: 4 tries left", confirm=ask)
            if on != was:
                self.deploy_autoscale[project] = on
                self.deploy_autoscale_at[project] = "2026-11-29T10:00:00Z"
                for d in ds:
                    sc = d.get("scaling")
                    if not sc or not self._autoscales(d):
                        continue
                    sc["autoscaling"] = on
                    FakeAPI._scaling_says(sc, bool(d.get("keep_awake")))
                    most = self._autoscale_ceiling(d)
                    if on and most > sc["min"]:
                        sc.update(state="auto", words="Autoscaling is on: from {} to {} instances, as busy as it is.".format(sc["min"], most))
                    elif on:
                        sc["words"] = "Autoscaling is on, but it runs {} instance{}, as its Fewest and Most are the same.".format(
                            sc["min"], "" if sc["min"] == 1 else "s")
        elif method != "GET":
            raise Problem(405, "method_not_allowed", "GET or PUT")
        return 200, self._autoscaling_of(project, ds), {}

    @staticmethod
    def _autoscales(d: Dict[str, Any]) -> bool:
        """Whether a service scales with its project's switch on: not a worker nor a scheduled job, which run as one instance, nor
        one with a disk, which its one instance holds."""
        return d.get("runs_as") not in ("worker", "job") and not d.get("disk")

    def _autoscale_ceiling(self, d: Dict[str, Any]) -> int:
        """The most instances a service runs with its project's switch on: its own Most where its scaling was set, never more
        than 100; 100 where it never was."""
        if d["id"] in self.deploy_scaling_set and d.get("scaling"):
            return min(d["scaling"]["max"], 100)
        return 100

    def _autoscaling_of(self, project: str, ds: List[Dict[str, Any]]) -> Dict[str, Any]:
        """The switch as the API shows it: each service - its size, an hour of one of its instances at its size's price and the
        most instances it runs, where it scales; why it stays at one where not - the most of any of them (100 where none
        scales), and what they come to an hour, each at its most."""
        prices = {size: (cpus, memory, hour) for size, cpus, memory, hour, _, _ in DEPLOY_SIZES}
        services, scales, stays, kept, most, top = [], [], [], [], 0.0, 0
        for d in ds:
            ceiling = self._autoscale_ceiling(d)
            v: Dict[str, Any] = {"id": d["id"], "name": d["name"], "scales": self._autoscales(d) and ceiling > 1}
            if v["scales"]:
                size = ((d.get("plan") or {}).get("size")) or "ultra-2x-4gb"
                cpus, memory, hour = prices.get(size, (2, 4, 0.05))
                v.update(size="{} · CPU {}X · {}".format(size.split("-")[0].title(), cpus, "%g GB" % memory if memory >= 1 else "%d MB" % round(memory * 1024)),
                         hour=hour, most=ceiling)
                fewest = (d.get("scaling") or {}).get("min", 1)
                if ceiling <= fewest:
                    kept.append("{} stays at {}.".format(d["name"], fewest))
                else:
                    scales.append(d["name"])
                most += hour * ceiling
                top = max(top, ceiling)
            else:
                v["stays"] = "a worker" if d.get("runs_as") == "worker" else "a scheduled job" if d.get("runs_as") == "job" else \
                    "it has a disk" if d.get("disk") else "its Most is 1"
                stays.append(d["name"])
            services.append(v)

        def listed(names: List[str]) -> str:
            return names[0] if len(names) == 1 else ", ".join(names[:-1]) + " and " + names[-1]

        words = "None of its services scales now." if not scales else listed(scales) + (" gets" if len(scales) == 1 else " get") + \
            " more instances when busy, and fewer when quiet."
        for k in kept:
            words += " " + k
        if stays:
            words += " " + listed(stays) + (" stays" if len(stays) == 1 else " stay") + " at one."
        return {"object": "deploy_autoscaling", "deploy_project": project, "on": self.deploy_autoscale.get(project, False), "most": top or 100,
                "currency": "USD", "services": services, "hour_most": round(most, 2), "words": words,
                "changed_at": self.deploy_autoscale_at.get(project)}

    def _scaling(self, method: str, path: str, project: str, service: str, body: Any) -> Tuple[int, Any, Dict[str, str]]:
        """How a service scales, set at once as the API sets it: its fewest and most instances - Most from Fewest to 3 more, and
        10 at most, refused in the API's words - and the month's budget for those added when it is busy, 5 to 200 - what is left
        out stays. A worker or a scheduled job runs as one instance (400); one that pauses when idle scales as any other."""
        if self.deploy_closed:
            raise Problem(501, "not_open", "Deploy is not open yet")
        d = next((x for x in self.deployments if x["deploy_project"] == project and x["id"] == service), None)
        if d is None or method != "PUT":
            raise Problem(404, "not_found", "no such deployment")
        held = self._deploy_ruled(method, path, body)
        if held is not None:
            return held
        b = body if isinstance(body, dict) else {}
        if not b or set(b) - {"min", "max", "budget"}:
            raise Problem(400, "invalid_request", "say what to change: min, max or budget")
        if d.get("runs_as") in ("worker", "job"):
            raise Problem(400, "invalid_request", "It is a {}, which runs as one instance.".format({"worker": "worker", "job": "scheduled job"}[d["runs_as"]]))
        s = dict(d.get("scaling") or {})
        for k in ("min", "max"):
            if k in b:
                if isinstance(b[k], bool) or not isinstance(b[k], int):
                    raise Problem(400, "invalid_request", "{} is a whole number of instances".format(k))
                s[k] = b[k]
        if "budget" in b:
            if isinstance(b["budget"], bool) or not isinstance(b["budget"], (int, float)) or not 5 <= b["budget"] <= 200:
                raise Problem(400, "invalid_request", "A budget is from 5 to 200 a month.")
            s["budget"] = round(b["budget"], 2)
        lo, hi = s["min"], s["max"]
        if "min" in b and lo < 1:
            raise Problem(400, "invalid_request", "min is 1 at least")
        if "max" in b and hi < 1:
            raise Problem(400, "invalid_request", "max is 1 at least")
        if hi > 10:
            raise Problem(400, "invalid_request", "a service runs at most 10 instances: max is 10 at most")
        if lo > hi:
            raise Problem(400, "invalid_request", "max is at least min ({})".format(lo) if "max" in b else "min is at most max ({})".format(hi))
        if hi > lo + 3:
            raise Problem(400, "invalid_request", "max is at most 3 more than min ({})".format(lo + 3) if "max" in b
                          else "min is at least 3 fewer than max ({})".format(hi - 3))
        s["most"] = min(lo + 3, 10)
        self._scaling_says(s, bool(d.get("keep_awake")))
        d["scaling"] = s
        self.deploy_scaling_set.add(d["id"])
        return 200, d, {}

    def _deploy_ruled(self, method: str, path: str, body: Any) -> Optional[Tuple[int, Any, Dict[str, str]]]:
        """An agent's write meets its rule, as the API has it: a service added, or the change that adds one discarded, the rule
        for adding services; a deletion, delete. Alone goes on (None); Never refuses; Ask me holds it, nothing done, and answers
        202 with its request."""
        if not self.as_agent or method == "GET" or path == "/v1/deployments/detect" or path.endswith("/check"):
            return None
        # (a version pushed as an image asks no rule: it changes nothing of the deployment)
        if re.match(r"^/v1/deployments/[^/]+/image$", path):
            return None
        found = re.match(r"^/v1/deployments/([^/]+)(?:/([a-z-]+))?", path)
        d = next((x for x in self.deployments if found and x["id"] == found.group(1)), None)
        action = found.group(2) if found else None
        rule = "services" if path == "/v1/deployments" else "rollback" if action == "rollback" else "delete" if (method, action) == ("DELETE", None) \
            else "prod"
        # (a project's changes: each staged, discarded or deployed as a change of its service; a removal staged as a service added,
        # as it deletes nothing until Deploy is pressed)
        staged = re.match(r"^/v1/deploy/projects/([^/]+)/(changes|services|deploy)(?:/([^/]+))?$", path)
        if staged:
            action = {"changes": "discard", "services": "stage", "deploy": "deploy"}[staged.group(2)]
            d = next((x for x in self.deployments if x["deploy_project"] == staged.group(1) and (staged.group(2) != "services" or staged.group(3) == x["id"])), None)
            rule = "services" if action == "stage" and (body or {}).get("remove") is True else "prod"
            # (a service added, and the change that adds it discarded: the rule for adding services)
            change = next((c for c in self.deploy_changes if action == "discard" and c["id"] == staged.group(3)), None)
            if (method, staged.group(2), staged.group(3)) == ("POST", "services", None):
                action, rule = "add", "services"
            elif change is not None and change["kind"] == "add":
                d, rule = next((x for x in self.deployments if x["id"] == change["service"]), d), "services"
        # (a project made, as a service added; its settings, its alerts and its variables, as a change of its service; deleted
        # whole, delete)
        whole = re.match(r"^/v1/deploy/projects(?:/([^/]+)(/vars(?:/[^/]+)?|/alerts)?)?$", path)
        if whole:
            action = "project" if whole.group(2) is None else "alerts" if whole.group(2) == "/alerts" else "vars"
            rule = "services" if whole.group(1) is None else "delete" if (method, action) == ("DELETE", "project") else "prod"
        # (how a service scales: scale; raising its budget, the stricter of scale and limit)
        scaled = re.match(r"^/v1/deploy/projects/([^/]+)/services/([^/]+)/scaling$", path)
        if scaled:
            action, rule = "scaling", "scale"
            d = next((x for x in self.deployments if x["deploy_project"] == scaled.group(1) and x["id"] == scaled.group(2)), None)
            budget = (body or {}).get("budget") if isinstance(body, dict) else None
            if isinstance(budget, (int, float)) and d and budget > ((d.get("scaling") or {}).get("budget") or 0):
                order = ["alone", "ask", "never"]
                rule = max(("scale", "limit"), key=lambda r: order.index(self.deploy_rules[r]))
        # (a project's autoscaling turned on: the stricter of scale and limit, as it adds instances no budget covers - a call on the
        # project as a whole, by its name)
        switched = re.match(r"^/v1/deploy/projects/([^/]+)/autoscaling$", path)
        if switched:
            action = "autoscale"
            d = next((x for x in self.deployments if x["deploy_project"] == switched.group(1)), None)
            order = ["alone", "ask", "never"]
            rule = max(("scale", "limit"), key=lambda r: order.index(self.deploy_rules[r]))
        # (a project's chats, each a change of its alerts: prod - and one connected is refused where it would wait, as a call that
        # waits never keeps a secret)
        chats = re.match(r"^/v1/deploy/projects/([^/]+)/chats(?:/[^/]+(/test)?)?$", path)
        if chats:
            d = next((x for x in self.deployments if x["deploy_project"] == chats.group(1)), None)
            action, rule = "chat_add" if path.endswith("/chats") else "chat", "prod"
        value = self.deploy_rules[rule]
        if value == "alone":
            return None
        if value == "never":
            raise Problem(403, "forbidden", {"services": "Your rules don't let agents add a service, or change a copy.",
                                             "rollback": "Your rules don't let agents roll back.",
                                             "delete": "Your rules don't let agents delete a service, a disk, an environment or a project.",
                                             "limit": "Your rules don't let agents raise a service's limits.",
                                             "scale": "Your rules don't let agents scale a service."}.get(
                                                 rule, "Your rules don't let agents deploy to Production."))
        if action == "files":
            raise Problem(403, "forbidden", "Your rules make agents ask first here, and files sent can't wait for an OK.")
        if action == "chat_add":
            raise Problem(403, "forbidden", "Your rules make agents ask first here, and a chat's webhook or bot token can't wait for an OK: a call "
                                            "that waits never keeps a secret. Your person can connect it.")
        name = d["name"] if d else (body or {}).get("name", "a service")
        what = {"redeploy": "Redeploy ", "rollback": "Roll back ", "restart": "Restart ", "domains": "Add a domain to " if method == "POST" else "Take a domain off ",
                "tcp-ports": "Add a TCP port to " if method == "POST" else "Take a TCP port off ",
                "stage": "Change ", "discard": "Discard a change of ", "deploy": "Deploy the changes that wait in ", "add": "Add the service ",
                "project": {"POST": "Make the project ", "PATCH": "Change the settings of ", "DELETE": "Delete the project "}.get(method, ""),
                "vars": "Change the variables of ", "alerts": "Change the alerts of "}.get(action or "", "")
        what = (what or {"POST": "Deploy ", "PATCH": "Change ", "DELETE": "Delete "}.get(method, "Change ")) + name
        if action == "scaling":
            what = "Change how " + name + " scales"
        if action == "autoscale":
            what = "Turn on autoscaling for " + (self._project_name(d) if d else "a project")
        if action == "chat":
            what = {"PATCH": "Change a chat", "DELETE": "Take away a chat"}.get(method, "Send a test to a chat") + " the alerts of " + name + " go to"
        me = {"id": "acc_00000000000000000000000you", "name": "You", "handle": None}
        n = self._next()
        q = {"id": "rq_%026d" % n, "object": "request", "kind": "deploy", "way": "agent", "machine": None, "holder": me, "receiver": me,
             "asked_by": me, "from_team": d["project"] if d else self.first_project, "to_team": None, "why": "", "state": "waiting",
             "waiting_on": {"who": "person", "name": None}, "decided_by": None, "decision_why": "", "result": None, "backup": None, "cpus": None,
             "failure": None, "restarted": False, "keys_revoked": 0, "created_at": "2026-11-14T07:00:00Z", "expires_at": "2026-11-15T07:00:00Z",
             "done_at": None, "rule": rule, "what": what, "call": {"method": method, "path": path, "body": body, "status": None},
             "agent": {"name": "Build Helper", "kind": "registered", "logo": None}, "deployment": d["id"] if d and action != "autoscale" else None,
             "deploy_project": d["deploy_project"] if d else None}
        self.deploy_requests[q["id"]] = q
        return 202, q, {"Location": "/v1/requests/" + q["id"]}

    def decline(self, request_id: str) -> Dict[str, Any]:
        """A person's No to an agent's held call, signed in to the dashboard: nothing is done."""
        q = self.deploy_requests[request_id]
        assert q["state"] == "waiting", q
        q.update(state="declined", waiting_on=None, decided_by=dict(q["asked_by"]), done_at="2026-11-14T07:05:00Z")
        return q

    def _deploy_projects(self, method: str, path: str, q: Dict[str, List[str]], body: Any) -> Tuple[int, Any, Dict[str, str]]:
        """Deploy's projects, as the API answers them: each deployment made alone the service of a project of its own, in its
        Production, with one instance - and those made empty, alone, or from a template, with the services added to them; and
        their changes that wait for Deploy, a change a setting. Deleting one deletes its deployments."""
        if self.deploy_closed:
            raise Problem(501, "not_open", "Deploy is not open yet")
        if (method, path) == ("POST", "/v1/deploy/projects"):
            held = self._deploy_ruled(method, path, body)
            if held is not None:
                return held
            return self._make_deploy_project(body or {})
        if (method, path) == ("GET", "/v1/deploy/projects"):
            alone = [p["id"] for p in reversed(self.deploy_alone)]
            own = list(dict.fromkeys(d["deploy_project"] for d in self.deployments if d["deploy_project"] not in alone))
            listed = [self._deploy_project_of(i, False) for i in alone + own[::-1]]
            return 200, {"object": "list", "data": listed, "next": None}, {}
        runs = re.match(r"^/v1/deploy/projects/([^/]+)/services/([^/]+)/runs$", path)
        if runs:
            return self._job_runs(method, runs.group(1), runs.group(2), body)
        disk = re.match(r"^/v1/deploy/projects/([^/]+)/services/([^/]+)/disk$", path)
        if disk:
            return self._disk(method, disk.group(1), disk.group(2), q, body)
        scaling = re.match(r"^/v1/deploy/projects/([^/]+)/services/([^/]+)/scaling$", path)
        if scaling:
            return self._scaling(method, path, scaling.group(1), scaling.group(2), body)
        autoscaling = re.match(r"^/v1/deploy/projects/([^/]+)/autoscaling$", path)
        if autoscaling:
            return self._autoscaling(method, path, autoscaling.group(1), body)
        found = re.match(r"^/v1/deploy/projects/([^/]+)(?:/(changes|services|deploy|metrics|vars|environments|github)(?:/([^/]+))?)?$", path)
        alone = next((p for p in self.deploy_alone if found and p["id"] == found.group(1)), None)
        ds = [x for x in self.deployments if found and x["deploy_project"] == found.group(1)]
        if not found or (alone is None and not ds):
            raise Problem(404, "not_found", "no such deploy project")
        project, what, which = found.group(1), found.group(2), found.group(3)
        held = self._deploy_ruled(method, path, body)
        if held is not None:
            return held
        if (method, what) == ("GET", None):
            return 200, self._deploy_project_of(project, True), {}
        if what == "environments":
            return self._deploy_envs(method, project, which, body)
        if (method, what, which) == ("POST", "services", None):
            return self._add_service(project, alone, ds, body)
        if (method, what, which) == ("POST", "github", None):
            return self._put_on_github(project, ds, body or {})
        if (method, what) == ("DELETE", None):
            self.deploy_alone = [p for p in self.deploy_alone if p["id"] != project]
            self.deploy_envs.pop(project, None)
            self.deployments = [x for x in self.deployments if x["deploy_project"] != project]
            self.deploy_changes = [c for c in self.deploy_changes if c["project"] != project]
            return 204, None, {}
        if (method, what, which) == ("GET", "metrics", None):
            service = q.get("service", [None])[0]
            seen = [x for x in ds if service in (None, "all", x["id"])]
            if not seen:
                raise Problem(404, "not_found", "no such deployment")
            return 200, self._deploy_metrics(seen, q), {}
        if (method, what, which) == ("GET", "changes", None):
            env = q.get("environment", [None])[0]
            kept = [c for c in self.deploy_changes if c["project"] == project and env in (None, c["environment"])]
            return 200, {"object": "list", "data": kept, "next": None}, {}
        if (method, what) == ("DELETE", "changes") and which:
            c = next((x for x in self.deploy_changes if x["project"] == project and x["id"] == which), None)
            if c is None:
                raise Problem(404, "not_found", "no such change")
            if c["run"] is not None:
                raise Problem(409, "conflict", "it is being deployed: once its run ends it is applied, or waits again")
            self.deploy_changes.remove(c)
            d = next((x for x in ds if x["id"] == c["service"]), None)
            if c["kind"] == "add" and d is not None and d["live_run"] is None:
                # (a service never deployed goes with the change that was to add it)
                self.deployments.remove(d)
                self.deploy_changes = [x for x in self.deploy_changes if x["service"] != d["id"]]
                self.deploy_vars.pop(d["id"], None)
            return 204, None, {}
        if (method, what) == ("PATCH", "services") and which:
            d = next((x for x in ds if x["id"] == which), None)
            if d is None:
                raise Problem(404, "not_found", "no such deployment")
            fields = ("name", "branch", "build", "start", "port", "health_timeout_s", "keep_awake", "health_path", "push_deploys", "previews",
                      "previews_get_secrets", "schedule", "time_limit_s", "reach", "upload_limit_mb", "watch", "before_start")
            b = dict(_only(body, fields + ("remove", "plan")))
            size = _size_change_of(d, b.pop("plan")) if "plan" in b else None
            if "reach" in b:
                b["reach"] = _reach_of(b["reach"])
            if "health_timeout_s" in b:
                b["health_timeout_s"] = _health_timeout(b, d.get("runs_as") or "app")
            if "upload_limit_mb" in b:
                _upload_limit_of(b["upload_limit_mb"], d.get("runs_as") or "app")
            if "watch" in b:
                b["watch"] = _watch_of(b["watch"], d["source"]["kind"])
            if "before_start" in b:
                b["before_start"] = _before_start_of(b["before_start"])
            remove = b.pop("remove", None)
            if remove is not None and (b or size is not None):
                raise Problem(400, "invalid_request", "remove goes alone: a deployment to be removed takes no other change")
            if remove is None and not b and size is None:
                raise Problem(400, "invalid_request", "say what to change")
            if remove is not None:
                self._keep_change(d, "remove", None, remove, d["name"] + " is removed")
            for f in fields:
                if f in b:
                    words = "{}: {} → {}".format(f, d.get(f), b[f])
                    if f == "health_timeout_s":
                        words = _health_timeout_words(d.get(f), b[f])
                    elif f == "watch":
                        words = "Watch paths: {} → {}".format(_watch_words(d.get("watch") or []), _watch_words(b[f]))
                    elif f == "before_start":
                        words = _before_start_words(d.get(f), b[f])
                    self._keep_change(d, "settings", f, b[f], words)
            if size is not None:
                now = (d.get("plan") or {}).get("size")
                self._keep_change(d, "settings", "size", size, "Size: {} → {}".format(_size_words(now), _size_words(size)), before=now)
            return 200, {"object": "list", "data": [c for c in self.deploy_changes if c["service"] == d["id"]], "next": None}, {}
        if (method, what, which) == ("POST", "deploy", None):
            env = _only(body, ("environment",)).get("environment") or (ds[0]["environment"] if ds else alone["environments"][0]["id"])
            services = []
            for d in ds:
                waiting = [c for c in self.deploy_changes if c["service"] == d["id"] and c["environment"] == env and c["run"] is None]
                if not waiting:
                    continue
                one = {"service": d["id"], "state": "waiting", "run": None, "changes": [c["id"] for c in waiting], "words": ""}
                if any(c["kind"] == "remove" for c in waiting):
                    self.deployments.remove(d)
                    self.deploy_changes = [c for c in self.deploy_changes if c["service"] != d["id"]]
                    one.update(state="removed", words="Removed")
                elif d["run"] and d["run"]["ended_at"] is None:
                    one["words"] = "A deploy of it is under way: its changes wait. Deploy again once it ends."
                else:
                    if any(c["kind"] == "add" for c in waiting):
                        # (a service added: its first run, which waits for its files as any first run does)
                        self._begin_first_run(d)
                    else:
                        self._begin_run(d, "changes", "fetch")
                    for c in waiting:
                        c.update(state="deploying", run=d["run"]["id"], failure=None)
                    one.update(state="deploying", run=d["run"]["id"], words="Deploying {} changes".format(len(waiting)))
                services.append(one)
            if not services:
                raise Problem(409, "conflict", "Nothing waits for Deploy.")
            if all(one["state"] == "waiting" for one in services):
                raise Problem(409, "conflict", services[0]["words"])
            return 202, {"object": "deploy_changes", "project": project, "environment": env, "services": services}, {}
        if what == "vars":
            return self._deploy_vars(method, project, ds, which, q, body)
        raise Problem(404, "not_found", "no such route")

    def _deploy_vars(self, method: str, project: str, ds: List[Dict[str, Any]], name: Optional[str], q: Dict[str, List[str]],
                     body: Any) -> Tuple[int, Any, Dict[str, str]]:
        """A project's variables, as the API answers them: as its deployments will get them once what waits is deployed, one row
        a name and what it is; and each added, changed or removed as a change that waits for Deploy, one a deployment."""
        b = _only(body, ("name", "value", "from_secrets", "secret", "set_by", "used_by", "environment")) if method in ("POST", "PATCH") else {}
        if not ds:
            # (a project made empty: no service to get one)
            if method == "GET" and name is None:
                return 200, {"object": "list", "data": [], "next": None}, {}
            raise Problem(404, "not_found", "no such service in this environment")
        env = b.get("environment") or q.get("environment", [ds[0]["environment"]])[0]
        ds = [d for d in ds if d["environment"] == env]
        if method == "GET" and name is None:
            return 200, {"object": "list", "data": self._var_rows(ds), "next": None}, {}
        if method == "POST" and name is None:
            name = b.get("name")
        if not isinstance(name, str) or not re.fullmatch(r"[A-Z_][A-Z0-9_]{0,63}", name) or name in ("PORT", "HOST", "PATH", "HOME"):
            raise Problem(400, "invalid_request", "a variable's name is capitals, digits and _, not beginning with a digit, at most 64: API_URL")
        if b.get("secret") is True and "value" in b:
            raise Problem(400, "invalid_request", "a secret's value goes in Secrets, never here: set it there, then add it with from_secrets")
        src: Optional[Dict[str, Any]] = None
        given = [k for k in ("value", "from_secrets", "set_by") if b.get(k) not in (None, False)] + (["from_secrets"] if b.get("secret") is True else [])
        if len(set(given)) > 1:
            raise Problem(400, "invalid_request", "give one of value, from_secrets or set_by")
        if given:
            src = {given[0]: True if given[0] == "from_secrets" else b[given[0]]}
        if src and src.get("from_secrets") and name not in self.secrets:
            raise Problem(400, "invalid_request", "there is no secret {} in Secrets: set it there first, then add it here".format(name))
        used_by = b.get("used_by")
        if used_by is not None and (not isinstance(used_by, list) or not used_by):
            raise Problem(400, "invalid_request", "used_by names the services that get it, by their ids: at least one")
        for i in used_by or []:
            if not any(d["id"] == i for d in ds):
                raise Problem(404, "not_found", "no such service in this environment: {}".format(i))
        nexts = {d["id"]: self._var_next(d, name) for d in ds}
        holders = [i for i, n in nexts.items() if n is not None]
        wanted: Dict[str, Optional[Dict[str, Any]]] = {}
        if method == "POST":
            if src is None or not used_by:
                raise Problem(400, "invalid_request", "give its value, or from_secrets, or set_by, and used_by")
            wanted = {i: src for i in used_by}
        elif method == "PATCH":
            if not holders:
                raise Problem(404, "not_found", "no such variable: add it first")
            if src is None and used_by is None:
                raise Problem(400, "invalid_request", "say what changes: value, from_secrets, set_by or used_by")
            if src is None:
                if len({json.dumps(nexts[i], sort_keys=True) for i in holders}) > 1:
                    raise Problem(400, "invalid_request", "its services get it otherwise, one from another: say what it is")
                src = nexts[holders[0]]
            targets = used_by if used_by is not None else holders
            wanted = {i: src for i in targets}
            wanted.update({i: None for i in holders if i not in targets})
        elif method == "DELETE":
            only = q.get("service", [None])[0]
            wanted = {i: None for i in holders if only in (None, i)}
            if not wanted:
                raise Problem(404, "not_found", "no such variable")
        else:
            raise Problem(404, "not_found", "no such route")
        # (a plain value that names other services, checked for each service that is to get it, before anything is kept)
        for d in ds:
            after = wanted.get(d["id"])
            if after is not None and isinstance(after.get("value"), str):
                self._refs_checked(d, name, after["value"])
        for d in ds:
            if d["id"] in wanted:
                self._keep_var_change(d, name, wanted[d["id"]])
        kept = [c for c in self.deploy_changes if c["project"] == project and c["kind"] == "var" and c["field"] == name]
        return 200, {"object": "list", "data": kept, "next": None}, {}

    def _var_live(self, d: Dict[str, Any], name: str) -> Optional[Dict[str, Any]]:
        """What a deployment gets of a variable live: a plain value or an address, or a secret of its list; None for none."""
        if name in self.deploy_vars.get(d["id"], {}):
            return dict(self.deploy_vars[d["id"]][name])
        return {"from_secrets": True} if name in d["secrets"] else None

    def _var_pending(self, d: Dict[str, Any]) -> Dict[str, Dict[str, Any]]:
        """Its variables' changes not applied yet, by name: the one that waits, else the one being deployed."""
        out: Dict[str, Dict[str, Any]] = {}
        for c in self.deploy_changes:
            if c["service"] == d["id"] and c["kind"] == "var" and (c["run"] is None or c["field"] not in out):
                out[c["field"]] = c
        return out

    def _var_next(self, d: Dict[str, Any], name: str) -> Optional[Dict[str, Any]]:
        """What it will get of a variable once every change of it is deployed."""
        c = self._var_pending(d).get(name)
        return c["after"] if c is not None else self._var_live(d, name)

    def _var_rows(self, ds: List[Dict[str, Any]]) -> List[Dict[str, Any]]:
        rows: Dict[Tuple[str, str, Any, Any], Dict[str, Any]] = {}
        for d in ds:
            pending = self._var_pending(d)
            live = {n: self._var_live(d, n) for n in set(self.deploy_vars.get(d["id"], {})) | set(d["secrets"])}
            for name in sorted(set(live) | set(pending)):
                c, src, kind = pending.get(name), live.get(name), None
                if c is not None and c["after"] is None:
                    if src is None:
                        continue
                    kind = "remove"
                elif c is not None:
                    kind, src = "change" if src is not None else "add", c["after"]
                assert src is not None
                key = (name, json.dumps(src, sort_keys=True), kind, c["state"] if c else None)
                row = rows.get(key)
                if row is None:
                    secret = bool(src.get("from_secrets"))
                    you = {"kind": "person", "id": "acc_first", "name": "Ada", "handle": "ada", "logo": None, "you": True}
                    row = rows[key] = {"object": "deploy_var", "name": name, "environment": d["environment"], "value": src.get("value"),
                                       "secret": secret, "from_secrets": secret, "set_by": src.get("set_by"), "used_by": [],
                                       "from_database": src.get("from_database"),
                                       "references": [], "resolved": None,
                                       "change": None if c is None else {"kind": kind, "state": c["state"], "changes": []},
                                       "changed_at": None if secret and c is None else "2026-10-23T07:00:00Z",
                                       "changed_by": None if secret and c is None else you}
                    # (a plain value that names other services: what it names, and what it would be deployed as now)
                    refs = self._refs_said(src.get("value"))
                    if refs:
                        row.update(references=["{}.{}".format(s, v) for _, _, s, v in refs], resolved=self._resolved(d, src["value"], [(d["id"], name)]))
                row["used_by"].append(d["id"])
                if c is not None:
                    row["change"]["changes"].append(c["id"])
        return sorted(rows.values(), key=lambda r: r["name"])

    @staticmethod
    def _refs_of(value: str) -> List[Tuple[int, int, str, str]]:
        """The references in a plain value, in order, as the API reads them - ``${{api.ADDRESS}}``: where each is, the service it
        names and the variable. Refused where one is not written as one is."""
        out: List[Tuple[int, int, str, str]] = []
        i = 0
        while True:
            at = value.find("${{", i)
            if at < 0:
                return out
            end = value.find("}}", at + 3)
            if end < 0:
                raise Problem(400, "invalid_request", "a reference ends with }}, such as ${{api.ADDRESS}}")
            end += 2
            raw = value[at:end]
            inner = raw[3:-2].strip()
            service, var = inner, ""
            if "." in inner:
                dot = inner.rindex(".")
                service, var = inner[:dot].strip(), inner[dot + 1:].strip()
            if not service or not re.fullmatch(r"[A-Z_][A-Z0-9_]{0,63}", var):
                raise Problem(400, "invalid_request", raw + " names a service and one of its variables, such as ${{" + (service or "api") + ".ADDRESS}}")
            out.append((at, end, service, var))
            i = end

    def _refs_said(self, value: Any) -> List[Tuple[int, int, str, str]]:
        """The references of a value as a list shows them: none for one with none, or one not written as they are."""
        try:
            return self._refs_of(value) if isinstance(value, str) else []
        except Problem:
            return []

    def _env_services(self, d: Dict[str, Any]) -> List[Dict[str, Any]]:
        return [x for x in self.deployments if x["deploy_project"] == d["deploy_project"] and x["environment"] == d["environment"]]

    def _resolved(self, d: Dict[str, Any], value: str, path: List[Tuple[str, str]]) -> Optional[str]:
        """A plain value of a service (``d``) with each service it names resolved, as it would be deployed now - an address, a
        port, or a variable, itself resolved so; None where one cannot be (a service that is not there, a variable it has not,
        a secret, a value that leads back to itself)."""
        out, last = [], 0
        for at, end, service, var in self._refs_said(value):
            out.append(value[last:at])
            last = end
            to = next((x for x in self._env_services(d) if x["name"] == service), None)
            if to is None or var == "PRIVATE_ADDRESS":
                return None
            if var == "ADDRESS":
                out.append(self._service_address(to))
                continue
            if var == "PORT":
                out.append(str(to["port"]))
                continue
            if (to["id"], var) in path or len(path) > 8:
                return None
            src = self._var_next(to, var)
            if src is None or src.get("from_secrets"):
                return None
            if src.get("set_by"):
                setter = next((x for x in self.deployments if x["id"] == src["set_by"]), None)
                if setter is None:
                    return None
                out.append(self._service_address(setter))
                continue
            got = self._resolved(to, src.get("value") or "", path + [(to["id"], var)])
            if got is None:
                return None
            out.append(got)
        out.append(value[last:])
        return "".join(out)

    def _refs_checked(self, d: Dict[str, Any], name: str, value: str) -> None:
        """Whether variable ``name`` of service ``d`` may be the plain value ``value``, for the services it names, as the API
        checks it as it is staged: each a service of its environment, and its address, its port or a variable of its - never a
        secret, and with no way back to this one."""
        services = self._env_services(d)
        for _, _, service, var in self._refs_of(value):
            if var == "PRIVATE_ADDRESS":
                raise Problem(400, "invalid_request", "a service's private address is not given: use ${{" + service + ".ADDRESS}}")
            to = next((x for x in services if x["name"] == service), None)
            if to is None:
                raise Problem(400, "invalid_request", "no service of this environment is called " + service)
            if var in ("ADDRESS", "PORT"):
                continue
            src = self._var_next(to, var)
            if src is None:
                raise Problem(400, "invalid_request", "{} has no variable {}".format(to["name"], var))
            if src.get("from_secrets"):
                raise Problem(400, "invalid_request",
                              "{} of {} is a secret, and a secret is never passed on: give it to this service from Secrets".format(var, to["name"]))
        start = (d["id"], name)

        def back(value: str, path: List[Tuple[str, str]]) -> Optional[List[Tuple[str, str]]]:
            for _, _, service, var in self._refs_said(value):
                to = next((x for x in services if x["name"] == service), None)
                if to is None or var in ("ADDRESS", "PORT", "PRIVATE_ADDRESS"):
                    continue
                at = (to["id"], var)
                if at == start:
                    return path + [at]
                if at in path or len(path) > 8:
                    continue
                src = self._var_next(to, var)
                if src is None or src.get("from_secrets") or src.get("set_by") or src.get("value") is None:
                    continue
                found = back(src["value"], path + [at])
                if found:
                    return found
            return None

        loop = back(value, [start])
        if loop:
            names = {x["id"]: x["name"] for x in services}
            raise Problem(400, "invalid_request", "{} would refer back to itself: {}".format(name, " → ".join(names[i] + "." + v for i, v in loop)))

    def _keep_var_change(self, d: Dict[str, Any], name: str, after: Optional[Dict[str, Any]]) -> None:
        """A change of a deployment's variable kept to wait, in place of one that waits for it - or, where it makes it what it
        will be once the deploy under way ends (what is live, where none is), that one let go."""
        before = self._var_live(d, name)
        was = next((c for c in self.deploy_changes if c["service"] == d["id"] and c["run"] is None and c["kind"] == "var" and c["field"] == name), None)
        if was is not None:
            self.deploy_changes.remove(was)
        deploying = next((c for c in self.deploy_changes if c["service"] == d["id"] and c["run"] is not None and c["kind"] == "var" and c["field"] == name), None)
        if after == (deploying["after"] if deploying else before):
            return
        words = "Variable {} is removed".format(name) if after is None else "Variable {} changes".format(name) if before else "Variable {} is added".format(name)
        c = {"object": "deploy_change", "id": "chg_%026d" % self._next(), "project": d["deploy_project"], "environment": d["environment"],
             "service": d["id"], "kind": "var", "field": name, "before": before, "after": after, "words": words, "state": "waiting", "run": None,
             "failure": None, "replaced": None, "by": {"kind": "person", "id": "acc_first", "name": "Ada", "handle": "ada", "logo": None},
             "created_at": "2026-10-23T07:00:00Z"}
        if was is not None:
            c["replaced"] = {"after": was["after"], "by": was["by"], "created_at": was["created_at"]}
        self.deploy_changes.append(c)

    def _var_applied(self, d: Dict[str, Any], name: str, after: Optional[Dict[str, Any]]) -> None:
        """A variable's change, gone live: a name is one thing - a secret on its list, or a plain value or an address."""
        kept = self.deploy_vars.setdefault(d["id"], {})
        kept.pop(name, None)
        d["secrets"] = [n for n in d["secrets"] if n != name]
        if after is not None and after.get("from_secrets"):
            d["secrets"] = sorted(d["secrets"] + [name])
        elif after is not None:
            kept[name] = dict(after)

    _DEPLOY_NAME = re.compile(r"^[a-z0-9]+(-[a-z0-9]+)*$")

    def _deploy_project_named(self, name: str) -> bool:
        return any(p["name"] == name for p in self.deploy_alone) or any(self._project_name(d).lower() == name for d in self.deployments)

    _BLOCK_KINDS = ("frontend", "backend", "worker", "job", "database")
    _BLOCK_NAMES = {"frontend": "web", "backend": "api", "worker": "worker", "job": "job", "database": "db"}

    def _blocks_checked(self, asked: Any) -> List[Dict[str, Any]]:
        """The blocks asked for, checked as the API checks them, in the order they are made."""
        if not isinstance(asked, list) or not 1 <= len(asked) <= len(self._BLOCK_KINDS):
            raise Problem(400, "invalid_request", 'blocks is one to five blocks, such as [{"kind": "frontend", "template": "nextjs"}]')
        out: List[Dict[str, Any]] = []
        for a in asked:
            a = _only(a, ("kind", "template", "name", "instances"))
            kind = a.get("kind")
            if kind not in self._BLOCK_KINDS:
                raise Problem(400, "invalid_request", "kind is frontend, backend, worker, job or database")
            if any(b["kind"] == kind for b in out):
                raise Problem(400, "invalid_request", "One block of each kind: {} is given twice.".format(kind))
            b: Dict[str, Any] = {"kind": kind, "name": a.get("name") or self._BLOCK_NAMES[kind], "template": None, "instances": 1}
            if "template" in a:
                t = self._template_of(a["template"], whole=True)
                if t["services"] or t["block"] is None:
                    raise Problem(400, "invalid_request", "{} is a whole project, not a block: give it as template, without blocks.".format(t["name"]))
                if t["block"] != kind:
                    raise Problem(400, "invalid_request", "{} is a {} template: choose a {} one, or leave template out for an empty {}.".format(
                        t["name"], t["block"], kind, kind))
                b["template"] = t
            if kind == "database":
                raise Problem(400, "invalid_request", "Database blocks open later: they need a private network between services.")
            if "instances" in a:
                if b["template"] is None:
                    raise Problem(400, "invalid_request", "An empty block runs one instance until its code is live: leave instances out.")
                if not isinstance(a["instances"], int) or not 1 <= a["instances"] <= 10:
                    raise Problem(400, "invalid_request", "instances is 1 to 10")
                b["instances"] = a["instances"]
            if any(x["name"] == b["name"] for x in out):
                raise Problem(400, "invalid_request", "Two blocks are called {}: give each a name of its own.".format(b["name"]))
            out.append(b)
        return sorted(out, key=lambda b: self._BLOCK_KINDS.index(b["kind"]))

    def _blocks_project(self, p: Dict[str, Any], blocks: List[Dict[str, Any]]) -> None:
        """A project's blocks made, as the API makes them: one from a template deployed at once, an empty one waiting for its code
        with nothing to run - each wired to the others by their addresses."""
        names = {b["kind"]: b["name"] for b in blocks}
        made = []
        for b in blocks:
            t, runs_as = b["template"], {"worker": "worker", "job": "job"}.get(b["kind"], "app")
            if t is not None:
                d = self._deployment_from({"name": b["name"], "source": {"upload": True}, "build": t["build"] or "", "start": t["start"], "port": t["port"]})
                d.update(template=t["id"], framework=t["framework"])
            else:
                # (asked as one of files with a start, which it has not yet: none until its code says)
                asked = {"name": b["name"], "source": {"upload": True}, "runs_as": runs_as, "start": "-"}
                if runs_as == "app":
                    asked["port"] = 1
                d = self._deployment_from(asked)
                d.update(start="", port=None, state="waiting_for_code", needs="Send its files and it deploys them.")
            d.update(project=p["project"], deploy_project=p["id"], environment=p["environments"][0]["id"], region=p["place"])
            wiring = {}
            if b["kind"] in ("frontend", "worker", "job") and "backend" in names:
                wiring["API_URL"] = "${{%s.ADDRESS}}" % names["backend"]
            if b["kind"] == "backend" and "frontend" in names:
                wiring["WEB_ORIGIN"] = "${{%s.ADDRESS}}" % names["frontend"]
            self.deployments.append(d)
            self.deploy_vars[d["id"]] = {k: {"value": v} for k, v in wiring.items()}
            if t is not None:
                made.append(d)
        for d in made:
            self._begin_first_run(d)

    def _make_deploy_project(self, body: Dict[str, Any]) -> Tuple[int, Any, Dict[str, str]]:
        body = _only(body, ("name", "place", "project", "template", "blocks"))
        name, place = body.get("name"), body.get("place")
        if not isinstance(name, str) or len(name) > 40 or not self._DEPLOY_NAME.match(name):
            raise Problem(400, "invalid_request", "Small letters, digits and single dashes, at most 40.")
        if place not in (None, "", "helsinki"):
            raise Problem(400, "invalid_request", "That place is not open: choose one of the places listed.")
        if "template" in body and "blocks" in body:
            raise Problem(400, "invalid_request", "Give blocks or a template, not both.")
        template = self._template_of(body["template"], whole=True) if "template" in body else None
        blocks = self._blocks_checked(body["blocks"]) if "blocks" in body else None
        if self._deploy_project_named(name):
            raise Problem(409, "conflict", "You have a project called {} already.".format(name))
        n = self._next()
        p = {"object": "deploy_project", "id": "dpj_%026d" % n, "name": name, "project": body.get("project") or "prj_default", "place": place or None,
             "state": None, "url": None, "address": "https://{}.run.wheelmachine.ai".format(name), "last_deploy": None, "month_usd": 0,
             "created_at": "2026-11-14T09:00:00Z",
             "environments": [{"object": "deploy_environment", "id": "den_%026d" % n, "name": "production", "kind": "production",
                               "pull_request": None, "created_at": "2026-11-14T09:00:00Z"}],
             "services": [], "instances": []}
        self.deploy_alone.append(p)
        if template is not None:
            # (made with each of its services, in its order, each given the variables that wire it to the others - then each
            # one's first run begun; a template of one makes a project of one)
            parts = template["services"] or [dict(template, name=template["default_name"], variables={})]
            made = []
            for s in parts:
                d = self._deployment_from({"name": s["name"], "source": {"upload": True}, "build": s["build"] or "", "start": s["start"], "port": s["port"]})
                d.update(project=p["project"], deploy_project=p["id"], environment=p["environments"][0]["id"], region=p["place"], framework=s["framework"],
                         template=template["id"] + "/" + s["name"] if template["services"] else template["id"])
                self.deployments.append(d)
                self.deploy_vars[d["id"]] = {k: {"value": v} for k, v in s["variables"].items()}
                made.append(d)
            for d in made:
                self._begin_first_run(d)
            return 201, self._deploy_project_of(p["id"], True), {"Location": "/v1/deploy/projects/" + p["id"]}
        if blocks is not None:
            self._blocks_project(p, blocks)
            return 201, self._deploy_project_of(p["id"], True), {"Location": "/v1/deploy/projects/" + p["id"]}
        return 201, p, {"Location": "/v1/deploy/projects/" + p["id"]}

    def _deploy_name(self, method: str, path: str) -> Tuple[int, Any, Dict[str, str]]:
        """Whether a name is free: not a name's shape, Wheelmachine's own, a project's here already, or free."""
        if self.deploy_closed:
            raise Problem(501, "not_open", "Deploy is not open yet")
        label = unquote(path[len("/v1/deploy/names/"):])
        if method != "GET" or not label or "/" in label:
            raise Problem(404, "not_found", "no such route")
        out: Dict[str, Any] = {"object": "deploy_name", "label": label, "free": False, "why": None, "address": None}
        if len(label) > 40 or not self._DEPLOY_NAME.match(label):
            out["why"] = "Small letters, digits and single dashes, at most 40."
        elif label in ("api", "app", "www", "admin", "docs") or "wheelmachine" in label:
            out["why"] = "That name is reserved."
        elif self._deploy_project_named(label):
            out["why"] = "That name is taken."
        else:
            out["free"], out["address"] = True, "https://{}.run.wheelmachine.ai".format(label)
        return 200, out, {}

    def _keep_change(self, d: Dict[str, Any], kind: str, field: Optional[str], after: Any, words: str, before: Any = ...) -> None:
        """A change of the deployment kept to wait, in place of one that waits for the same setting - or, given what is live
        now (a removal: False), that one let go. What is live now is its field's, unless ``before`` says it."""
        if before is ...:
            before = None if field is None else d.get(field)
        was = next((c for c in self.deploy_changes if c["service"] == d["id"] and c["run"] is None and c["kind"] == kind and c["field"] == field), None)
        if was is not None:
            self.deploy_changes.remove(was)
        if after == before or (kind == "remove" and after is False):
            return
        c = {"object": "deploy_change", "id": "chg_%026d" % self._next(), "project": d["deploy_project"], "environment": d["environment"],
             "service": d["id"], "kind": kind, "field": field, "before": before, "after": None if kind == "remove" else after, "words": words,
             "state": "waiting", "run": None, "failure": None, "replaced": None,
             "by": {"kind": "person", "id": "acc_first", "name": "Ada", "handle": "ada", "logo": None}, "created_at": "2026-10-23T07:00:00Z"}
        if was is not None:
            c["replaced"] = {"after": was["after"], "by": was["by"], "created_at": was["created_at"]}
        self.deploy_changes.append(c)

    def _deploy_metrics(self, ds: List[Dict[str, Any]], q: Dict[str, List[str]]) -> Dict[str, Any]:
        """A deployment's metrics, as the API answers them: its range's points, the last one's 12 requests - one an error, one
        refused - with its CPU at 34.5%, 610 MB held and its files at 120.5 MB, the one before with none, and nothing counted
        before that; its size's 4,096 MB a deployment, and no disk."""
        rng = q.get("range", ["1h"])[0]
        steps = {"1h": (60, 60), "6h": (300, 72), "24h": (900, 96), "7d": (3600, 168)}
        if rng not in steps:
            raise Problem(400, "invalid_request", "range is 1h, 6h, 24h or 7d")
        step, n = steps[rng]
        points = []
        for i in range(n):
            at = "2026-11-14T{:02d}:{:02d}:00Z".format(i * step // 3600 % 24, i * step // 60 % 60)
            p: Dict[str, Any] = {"at": at, "requests": None, "errors": None, "refused": None, "p50_ms": None, "p90_ms": None, "p95_ms": None,
                                 "p99_ms": None, "bytes_out": None, "bytes_in": None, "cpu_percent": None, "memory_mb": None, "disk_mb": None}
            if i == n - 2:
                p.update(requests=0, errors=0, refused=0, bytes_out=0, bytes_in=0)
            if i == n - 1:
                p.update(requests=12, errors=1, refused=1, p50_ms=13.5, p90_ms=27.0, p95_ms=39.0, p99_ms=88.0, bytes_out=5300, bytes_in=2100,
                         cpu_percent=34.5, memory_mb=610.0, disk_mb=120.5)
            points.append(p)
        return {"object": "deploy_metrics", "range": rng, "step_s": step, "services": [d["id"] for d in ds], "kept_since": points[-2]["at"],
                "points": points, "memory_limit_mb": 4096 * len(ds), "disk_size_gb": None, "busy_above_percent": 85}

    def _deploy_who(self) -> Dict[str, Any]:
        return {"kind": "person", "id": "you@example.com", "name": "You", "handle": None, "logo": None}

    def _deploy_activity(self, method: str, q: Dict[str, List[str]]) -> Tuple[int, Any, Dict[str, str]]:
        """Deploy's activity, as the API answers it: each deployment's first deploy, by you, the newest first, a page at a
        time - of one project, of people or agents alone, and those whose words hold a search."""
        if self.deploy_closed:
            raise Problem(501, "not_open", "Deploy is not open yet")
        if method != "GET":
            raise Problem(404, "not_found", "no such route")
        who, search, project = (q.get("who") or ["everyone"])[0], (q.get("search") or [""])[0].lower(), (q.get("project") or [""])[0]
        if who not in ("everyone", "people", "agents"):
            raise Problem(400, "invalid_request", "who is everyone, people or agents")
        events = []
        for n, d in enumerate(self.deployments, 1):
            run = d["run"]
            what = "Deployed " + d["name"]
            if who == "agents" or search not in what.lower() or project and d["deploy_project"] != project:
                continue
            events.append({"object": "deploy_event", "id": str(n), "at": d["created_at"], "action": "deploy.create", "what": what,
                           "who": self._deploy_who(), "project": {"id": d["deploy_project"], "name": d["name"]},
                           "service": {"id": d["id"], "name": d["name"]}, "run": run["id"] if run else None,
                           "result": {"state": "deploying", "progress": 0, "words": "Deploying 0%"}, "detail": run.get("message") if run else None,
                           "rule": None, "approval": None, "request": None})
        # (an agent's held call a person declined: said by the agent, with the rule it met and who said no)
        for n, r in enumerate(sorted(self.deploy_requests.values(), key=lambda r: r["id"]), len(self.deployments) + 1):
            if r["state"] != "declined" or who == "people" or search not in r["what"].lower() or project and r["deploy_project"] != project:
                continue
            events.append({"object": "deploy_event", "id": str(n), "at": r["done_at"], "action": "request.decline", "what": r["what"],
                           "who": {"kind": "agent", "id": None, "name": r["agent"]["name"], "handle": None, "logo": None},
                           "project": {"id": r["deploy_project"], "name": None} if r["deploy_project"] else None,
                           "service": {"id": r["deployment"] or "", "name": None}, "run": None, "result": {"state": "not_done", "progress": None, "words": "Not done"},
                           "detail": None, "rule": r["rule"], "approval": {"state": "declined", "words": "Declined by you"}, "request": r["id"]})
        events.reverse()
        after = (q.get("after") or [""])[0]
        if after:
            events = [e for e in events if int(e["id"]) < int(after)]
        limit = int((q.get("limit") or ["50"])[0])
        nxt = events[limit - 1]["id"] if len(events) > limit else None
        # what waits for the reader to decide, on the first page: as it is said to a person signed in (a key is told none)
        waiting = [r for r in sorted(self.deploy_requests.values(), key=lambda r: r["id"], reverse=True) if r["state"] == "waiting"] if not after else []
        return 200, {"object": "list", "data": events[:limit], "next": nxt, "waiting": waiting}, {}

    def _project_name(self, d: Dict[str, Any]) -> str:
        """The name of a deployment's project: as it was made, for one made alone; else as its first deployment is called."""
        alone = next((p for p in self.deploy_alone if p["id"] == d["deploy_project"]), None)
        if alone is not None:
            return alone["name"]
        return next((x for x in self.deployments if x["deploy_project"] == d["deploy_project"]), d)["name"]

    def _name_address(self, d: Dict[str, Any]) -> str:
        """The address of a deployment's project's name, as the API gives it."""
        return "https://{}.run.wheelmachine.ai".format(self._project_name(d).lower())

    def _service_address(self, d: Dict[str, Any]) -> str:
        """The address a service is reached at: the first of its project's Production at its project's name, every other at its
        own name and its project's."""
        first = next((x for x in self.deployments if x["deploy_project"] == d["deploy_project"] and x["environment"] == d["environment"]), d)
        if first["id"] == d["id"]:
            return self._name_address(d)
        return "https://{}-{}.run.wheelmachine.ai".format(d["name"].lower(), self._project_name(d).lower())

    def _deploy_envs(self, method: str, project: str, which: Optional[str], body: Any) -> Tuple[int, Any, Dict[str, str]]:
        """A deploy project's environments, as the API answers them: its Production with the services of it, then each copy made
        of it - here with no service of its own: this stand-in copies none - its first app at an
        address of its own, its name's and its project's."""
        view = self._deploy_project_of(project, True)
        envs = [dict(e, **{"from": None, "address": view["address"], "ready_ms": None,
                           "services": [x["id"] for x in view["services"] if x["kind"] == "production" and x["environment"] == e["id"]]})
                for e in view["environments"]]
        envs += [dict(e) for e in self.deploy_envs.get(project, [])]
        at = next((e for e in envs if e["id"] == which), None)
        if which is not None and at is None:
            raise Problem(404, "not_found", "no such environment in this project")
        if (method, which) == ("GET", None):
            return 200, {"object": "list", "data": envs, "next": None}, {}
        if method == "GET":
            return 200, at, {}
        if method == "DELETE" and at is not None:
            if at["kind"] == "production":
                raise Problem(409, "conflict", "Production can't be deleted: delete the project instead.")
            self.deploy_envs[project] = [e for e in self.deploy_envs[project] if e["id"] != which]
            return 204, None, {}
        if (method, which) != ("POST", None):
            raise Problem(405, "invalid_request", "not a route")
        b = _only(body, ("name", "from"))
        name = (b.get("name") or "").strip() if isinstance(b.get("name"), str) else ""
        if not re.fullmatch(r"[a-z0-9]+(-[a-z0-9]+)*", name) or len(name) > 20:
            raise Problem(400, "invalid_request", "Name it: small letters, digits and single dashes, at most 20, such as staging.")
        if re.fullmatch(r"pr-[0-9]+", name):
            raise Problem(400, "invalid_request", "Names such as {} are for pull requests' previews: give it another.".format(name))
        if "from" in b and not (isinstance(b["from"], str) and b["from"].startswith("den_")):
            raise Problem(400, "invalid_request", "from is an environment of the project, by its id (den_...)")
        src = next((e for e in envs if e["id"] == b["from"]), None) if "from" in b else envs[0]
        if src is None:
            raise Problem(404, "not_found", "no such environment in this project")
        if src["kind"] == "preview":
            raise Problem(409, "conflict", "A preview follows its pull request and isn't copied: copy Production or another environment.")
        if any(e["name"] == name for e in envs):
            raise Problem(409, "conflict", "This project has an environment called {} already.".format(name))
        if not src["services"] and src["kind"] == "production":
            raise Problem(409, "conflict", "Production has no services yet: add one, then copy it.")
        e = {"object": "deploy_environment", "id": "den_%026d" % self._next(), "name": name, "kind": "copy", "from": src["id"], "pull_request": None,
             "address": "https://{}-{}.run.wheelmachine.ai".format(name, view["name"]), "services": [], "ready_ms": None,
             "created_at": "2026-11-14T09:00:00Z"}
        self.deploy_envs.setdefault(project, []).append(e)
        return 201, e, {"Location": "/v1/deploy/projects/{}/environments/{}".format(project, e["id"])}

    def _put_on_github(self, project: str, ds: List[Dict[str, Any]], body: Dict[str, Any]) -> Tuple[int, Any, Dict[str, str]]:
        """A project put on GitHub, as the API puts one: a repository of its name (or the name asked) in acme's GitHub, each of its
        services deploying from its folder there - or refused, as the API refuses it."""
        self.github_asked.append(dict(body))
        if self.github_later:
            raise Problem(409, "conflict", "Putting a project on GitHub opens later: until then its services take their code as files.")
        for d in ds:
            if d["source"]["kind"] in ("repo", "url"):
                raise Problem(409, "conflict", d["name"] + " deploys from a repository already: a project goes on GitHub from its files and templates.")
        name = body.get("name") or self._deploy_project_of(project, False)["name"]
        repo = "acme/" + name
        for d in ds:
            d["source"] = {"kind": "repo", "provider": "github", "connection": "code_1", "host": "github.com", "repo": repo, "url": None,
                           "image": None, "username": None, "password_secret": None}
            d.update(root=d["name"], push_deploys=True)
            if d["state"] == "waiting_for_code":
                d["needs"] = "Push its code to {}/ of {} and it deploys it.".format(d["name"], repo)
        return 200, self._deploy_project_of(project, True), {}

    def _deploy_project_of(self, project: str, whole: bool) -> Dict[str, Any]:
        """A deploy project as the API shows it: one with no service as it was made, alone; else by its first service."""
        ds = [x for x in self.deployments if x["deploy_project"] == project]
        if ds:
            return self._deploy_project(ds[0], whole)
        alone = next(p for p in self.deploy_alone if p["id"] == project)
        return dict(alone) if whole else {k: v for k, v in alone.items() if k not in ("environments", "instances")}

    def _deploy_project(self, d: Dict[str, Any], whole: bool) -> Dict[str, Any]:
        """A deploy project as the API shows it, by its first service (``d``): its state and address that one's, its last deploy
        the newest of any of its services', with every service it has; one made alone as it was made, its name, team, place and
        Production."""
        ds = [x for x in self.deployments if x["deploy_project"] == d["deploy_project"]] or [d]
        alone = next((p for p in self.deploy_alone if p["id"] == d["deploy_project"]), None)
        newest = max((x for x in ds if x["run"] is not None), key=lambda x: x["run"]["id"], default=None)
        run = newest["run"] if newest is not None else None
        last = None if run is None else {"run": run["id"], "service": newest["id"], "why": run["why"], "state": run["state"], "by": None,  # type: ignore[index]
                                         "pushed_by": None, "who": self._deploy_who(), "at": run["created_at"],
                                         "progress": run["progress"] if run["ended_at"] is None else None}
        p = {"object": "deploy_project", "id": d["deploy_project"], "name": self._project_name(d), "project": d["project"], "place": d["region"], "state": d["state"],
             "url": d["url"], "address": self._name_address(d), "last_deploy": last, "month_usd": 0, "created_at": d["created_at"]}
        if alone is not None:
            p.update(project=alone["project"], place=alone["place"], created_at=alone["created_at"])
        if whole:
            p["environments"] = alone["environments"] if alone is not None else [
                {"object": "deploy_environment", "id": d["environment"], "name": "production", "kind": "production", "pull_request": None,
                 "created_at": d["created_at"]}]
            p["services"] = ds
            # (a service that waits to be added, or for its code, runs nothing yet)
            p["instances"] = [{"object": "deploy_instance", "service": x["id"], "number": 1, "kind": "first", "created_at": x["created_at"]}
                              for x in ds if x["state"] not in ("waiting_for_deploy", "waiting_for_code")]
            p["protection"] = dict(self.deploy_protection.get(d["deploy_project"], {"on": True, "per_minute": 600, "under_attack": False,
                                                                                    "slowed_today": 0, "addresses_today": 0}))
            p["pushes"] = {"deploy_on_push": d.get("push_deploys", False), "previews": d.get("previews", False)}
        else:
            p["services"] = [{"object": "deploy_service", "id": x["id"], "name": x["name"], "kind": x["kind"], "state": x["state"], "asleep": x["asleep"]}
                             for x in ds]
        return p

    def _deploy_settings(self, project: str, body: Any) -> Tuple[int, Any, Dict[str, str]]:
        """A deploy project's settings changed, as the API changes them: its protection kept here, and pushes and previews
        its deployment's own, of a repository alone."""
        if self.deploy_closed:
            raise Problem(501, "not_open", "Deploy is not open yet")
        d = next((x for x in self.deployments if x["deploy_project"] == project), None)
        if d is None:
            raise Problem(404, "not_found", "no such deploy project")
        guard, pushes = (body or {}).get("protection"), (body or {}).get("pushes")
        if guard is None and pushes is None:
            raise Problem(400, "invalid_request", "say what to change: protection, pushes or both")
        n = (guard or {}).get("per_minute")
        if n is not None and not (100 <= n <= 10000 and n % 100 == 0):
            raise Problem(400, "invalid_request", "per_minute is how many requests a minute one address may make: 100 to 10,000, in steps of 100")
        if d["source"]["kind"] != "repo" and any((pushes or {}).get(k) for k in ("deploy_on_push", "previews")):
            raise Problem(400, "invalid_request", "deploy_on_push is for a service deployed from a repository on GitHub, GitLab or Bitbucket: this project has none")
        p = self._deploy_project(d, True)
        if guard:
            p["protection"].update({k: guard[k] for k in ("on", "per_minute", "under_attack") if k in guard})
            self.deploy_protection[project] = p["protection"]
        if pushes and d["source"]["kind"] == "repo":
            d.update({k: pushes[v] for k, v in (("push_deploys", "deploy_on_push"), ("previews", "previews")) if v in pushes})
        return 200, self._deploy_project(d, True), {}

    def _deploy_alerts(self, method: str, project: str, body: Any) -> Tuple[int, Any, Dict[str, str]]:
        """A deploy project's alerts, as the API answers and sets them: all on, sent to the person behind the key until
        they are set - and only ever to that address here; an empty project's set once something is deployed in it."""
        if self.deploy_closed:
            raise Problem(501, "not_open", "Deploy is not open yet")
        served = any(x["deploy_project"] == project for x in self.deployments)
        if not served and not any(p["id"] == project for p in self.deploy_alone):
            raise Problem(404, "not_found", "no such deploy project")
        a = json.loads(json.dumps(self.deploy_alerts.get(project) or {
            "object": "deploy_alerts", "alerts": {**{k: True for k in ("crash", "deploy_fails", "busy", "errors", "agent_asks")}, "job_fails": False,
                                                  "scaling_held": False},
            "send_to": [{"kind": "email", "to": self.you_email, "name": "You · @you", "person": "acc_you", "on": True}]}))
        if method == "GET":
            return 200, a, {}
        if not served:
            raise Problem(409, "conflict", "this project has no service yet: its settings can be changed once something is deployed in it")
        switches, to = (body or {}).get("alerts"), (body or {}).get("send_to")
        if switches is None and to is None:
            raise Problem(400, "invalid_request", "say what to change: alerts, send_to or both")
        for k, v in (switches or {}).items():
            if k not in a["alerts"] or not isinstance(v, bool):
                raise Problem(400, "invalid_request", "no alert %r: they are crash, deploy_fails, busy, errors, agent_asks, job_fails and scaling_held" % k)
            a["alerts"][k] = v
        if to is not None:
            if len(to) > 20:
                raise Problem(400, "invalid_request", "send_to holds at most 20 addresses")
            sent: List[Dict[str, Any]] = []
            for x in to:
                address = str(x.get("to") or "").strip().lower()
                person = x.get("person")
                if x.get("kind") != "email":
                    raise Problem(400, "invalid_request", "alerts go by e-mail alone for now: kind is email")
                # (by the address, by the person as GET shows them, or by both, the same person)
                if address and address != self.you_email or person is not None and person != "acc_you" or not address and person is None:
                    raise Problem(400, "invalid_request", (address or str(person)) + " is not the e-mail of someone here who sees this project: "
                                  "alerts go only to the people of this account, at the address they sign in with")
                if sent:
                    raise Problem(400, "invalid_request", (address or str(person)) + " is in send_to twice")
                sent.append({"kind": "email", "to": self.you_email, "name": "You · @you", "person": "acc_you", "on": x.get("on", True)})
            a["send_to"] = sent
        self.deploy_alerts[project] = a
        return 200, json.loads(json.dumps(a)), {}

    def _deploy_chats(self, method: str, path: str, project: str, chat: Optional[str], test: bool, body: Any) -> Tuple[int, Any, Dict[str, str]]:
        """The chats a deploy project's alerts go to, as the API keeps them: each connected by a Slack or a Discord webhook's
        address, or a Telegram bot's token and its chat - kept here as it came (``chat_secrets``), never in an answer, which
        says its last 4 characters - changed, taken away and tested: a test goes unless ``chats_refuse`` says why not, one a
        chat in 10 seconds. An agent's call meets the prod rule once the API's other checks are made, as the API has it."""
        if self.deploy_closed:
            raise Problem(501, "not_open", "Deploy is not open yet")
        served = any(x["deploy_project"] == project for x in self.deployments)
        if not served and not any(p["id"] == project for p in self.deploy_alone):
            raise Problem(404, "not_found", "no such deploy project")
        chats = self.deploy_chats.setdefault(project, [])
        if (method, chat) == ("GET", None):
            return 200, {"object": "list", "data": json.loads(json.dumps(chats))}, {}
        found = next((c for c in chats if c["id"] == chat), None)
        if chat is not None and found is None:
            raise Problem(404, "not_found", "no such chat")
        if not served:
            raise Problem(409, "conflict", "this project has no service yet: its settings can be changed once something is deployed in it")
        if (method, chat) == ("POST", None):
            b = _only(body, ("kind", "name", "webhook_url", "bot_token", "chat_id", "alerts", "news", "on"))
            kind = b.get("kind")
            if kind not in ("slack", "discord", "telegram"):
                raise Problem(400, "invalid_request", "kind is slack, discord or telegram")
            if "on" in b:
                raise Problem(400, "invalid_request", "a chat is on as it is connected: turn it off with PATCH")
            telegram: Optional[str] = None
            if kind == "telegram":
                if "webhook_url" in b:
                    raise Problem(400, "invalid_request", "a Telegram chat takes bot_token and chat_id, with no webhook_url")
                secret, telegram = str(b.get("bot_token") or "").strip(), str(b.get("chat_id") or "").strip()
                if not CHAT_SHAPES["bot_token"].match(secret):
                    raise Problem(400, "invalid_request", "bot_token is your Telegram bot's token, as @BotFather gives it: digits, a colon, then letters and digits")
                if not CHAT_SHAPES["chat_id"].match(telegram):
                    raise Problem(400, "invalid_request", "chat_id is the Telegram chat's id - digits, a group's with - before them - or its @name")
            else:
                if "bot_token" in b or "chat_id" in b:
                    raise Problem(400, "invalid_request", "a %s chat takes webhook_url alone, with no bot_token or chat_id" % kind.title())
                secret = str(b.get("webhook_url") or "").strip()
                if not CHAT_SHAPES[kind].match(secret):
                    raise Problem(400, "invalid_request", "webhook_url is a Slack incoming webhook's address, as Slack shows it: https://hooks.slack.com/services/..."
                                  if kind == "slack" else "webhook_url is a Discord webhook's address, as Discord shows it: https://discord.com/api/webhooks/..., or the same at discordapp.com, canary.discord.com or ptb.discord.com")
                secret = re.sub(r"^https://(?:discordapp|canary\.discord|ptb\.discord)\.com/", "https://discord.com/", secret)
            row: Dict[str, Any] = {"object": "deploy_chat", "id": "", "kind": kind, "name": "", "ends": secret[-4:], "chat_id": telegram, "alerts": True,
                                   "news": [], "on": True, "state": "on", "paused_at": None, "why": None, "last_sent_at": None, "added_by": "acc_you",
                                   "created_at": "2026-11-21T09:58:00Z"}
            _chat_settings(row, b)
            if len(chats) >= 10:
                raise Problem(409, "conflict", "a project's alerts go to at most 10 chats: take one away first")
            held = self._deploy_ruled(method, path, body)
            if held is not None:
                return held
            row["id"] = "dch_%026d" % self._next()
            self.chat_secrets[row["id"]] = secret
            chats.append(row)
            return 201, dict(row), {}
        if found is None:
            raise Problem(404, "not_found", "no such route")
        if (method, test) == ("PATCH", False):
            b = _only(body, ("name", "alerts", "news", "on", "kind", "webhook_url", "bot_token", "chat_id"))
            if any(k in b for k in ("kind", "webhook_url", "bot_token", "chat_id")):
                raise Problem(400, "invalid_request", "a chat's kind and address stay as they were connected: take it away and connect it again")
            if not any(k in b for k in ("name", "alerts", "news", "on")):
                raise Problem(400, "invalid_request", "say what to change: name, alerts, news or on")
            after = dict(found)
            _chat_settings(after, b)
            held = self._deploy_ruled(method, path, body)
            if held is not None:
                return held
            if b.get("on") is True:
                after["paused_at"] = None  # (turned on, a chat paused takes what comes from then on)
            after["state"] = "off" if not after["on"] else "paused" if after["paused_at"] else "on"
            found.update(after)
            return 200, json.loads(json.dumps(found)), {}
        if (method, test) == ("DELETE", False):
            held = self._deploy_ruled(method, path, body)
            if held is not None:
                return held
            chats.remove(found)
            self.chat_secrets.pop(found["id"], None)
            return 204, None, {}
        if (method, test) == ("POST", True):
            held = self._deploy_ruled(method, path, body)
            if held is not None:
                return held
            now, last = time.monotonic(), self.chat_tested.get(found["id"])
            if last is not None and now - last < 10:
                raise Problem(429, "rate_limited", "one test a chat in 10 seconds: try again in a moment", retry_after=10)
            self.chat_tested[found["id"]] = now
            return 200, {"object": "deploy_chat_test", "sent": self.chats_refuse is None, "why": self.chats_refuse}, {}
        raise Problem(404, "not_found", "no such route")

    def pause_chat(self, chat_id: str, why: str) -> None:
        """A chat paused as the API pauses one after 5 failed tries in a row, saying why: on, and sent nothing more."""
        with self.lock:
            for chats in self.deploy_chats.values():
                for c in chats:
                    if c["id"] == chat_id and c["on"]:
                        c.update(state="paused", paused_at="2026-11-21T10:10:00Z", why=why)

    def _read_alone(self, d: Dict[str, Any]) -> Dict[str, Any]:
        """A deployment as it is read alone (GET, and its wait): with the note ``deploy_size_note`` says, where it is set."""
        return d if self.deploy_size_note is None else dict(d, size_note=self.deploy_size_note)

    def _begin_run(self, d: Dict[str, Any], why: str, step: str) -> None:
        run = {"object": "deploy_run", "id": "dpr_%026d" % self._next(), "why": why, "state": "working", "step": step, "kept": False, "rollback_to": None,
               "progress": 0, "note": None, "failure": None, "commit": None, "branch": None, "files": None, "created_at": "2026-10-23T07:00:00Z",
               "started_at": None, "ended_at": None, "pushed_by": None, "live": False, "who": self._deploy_who(), "build_s": None,
               "took_ms": None, "message": None, "steps": None}
        d["run"] = run
        self.deploy_runs.setdefault(d["id"], []).insert(0, run)

    def _domains(self, method: str, path: str, body: Any) -> Tuple[int, Any, Dict[str, str]]:
        """A deployment's own domains: added with the two records to make, found at a check while ``domains_found``, and
        taken off."""
        found = re.match(r"^/v1/deployments/([^/]+)/domains(?:/([^/]+)(?:/(check))?)?$", path)
        if not found:
            raise Problem(404, "not_found", "no such route")
        d = next((x for x in self.deployments if x["id"] == found.group(1)), None)
        if d is None:
            raise Problem(404, "not_found", "no such deployment")
        mine = self.domains.setdefault(d["id"], [])
        name, check = found.group(2), found.group(3)
        if name is None and method == "GET":
            return 200, {"object": "list", "data": mine, "next": None}, {}
        if name is None and method == "POST":
            asked = str(_only(body, ("name",)).get("name", "")).strip().lower().rstrip(".")
            if "." not in asked:
                raise Problem(400, "invalid_request", "a domain is a name such as shop.example.com")
            if any(x["name"] == asked for kept in self.domains.values() for x in kept):
                raise Problem(409, "conflict", "this account has {} on a deployment already: take it off there first".format(asked))
            x = {"object": "deployment_domain", "name": asked, "deployment": d["id"], "state": "waiting", "url": "https://" + asked,
                 "records": [{"type": "CNAME", "name": asked, "value": "domains.run.wheelmachine.ai", "found": False},
                             {"type": "TXT", "name": "_wheelmachine." + asked, "value": "wheelmachine-verify=abc", "found": False}],
                 "note": None, "checked_at": None, "verified_at": None, "created_at": "2026-10-23T07:00:00Z"}
            mine.append(x)
            return 201, x, {}
        x = next((y for y in mine if y["name"] == name), None)
        if x is None:
            raise Problem(404, "not_found", "no such domain on this deployment")
        if check and method == "POST":
            x["checked_at"] = "2026-10-23T07:01:00Z"
            if self.domains_found:
                x.update(state="active", verified_at="2026-10-23T07:01:00Z")
                for r in x["records"]:
                    r["found"] = True
            return 200, x, {}
        if not check and method == "DELETE":
            mine.remove(x)
            return 204, None, {}
        raise Problem(404, "not_found", "no such route")

    def _tcp_ports(self, method: str, path: str, body: Any) -> Tuple[int, Any, Dict[str, str]]:
        """A deployment's TCP ports: refused in the API's words until ``tcp_open``, then added at a public port from 20000 on, or
        the one asked for, listed by the port inside, and taken off."""
        found = re.match(r"^/v1/deployments/([^/]+)/tcp-ports(?:/([^/]+))?$", path)
        if not found:
            raise Problem(404, "not_found", "no such route")
        d = next((x for x in self.deployments if x["id"] == found.group(1)), None)
        if d is None:
            raise Problem(404, "not_found", "no such deployment")
        mine = self.tcp_ports.setdefault(d["id"], [])
        given = found.group(2)
        if given is None and method == "GET":
            return 200, {"object": "list", "data": sorted(mine, key=lambda x: x["port"]), "next": None, "open": self.tcp_open,
                         "opens_later": None if self.tcp_open else "Opens later"}, {}
        if given is None and method == "POST":
            asked = _only(body, ("port", "public_port"))
            if not self.tcp_open:
                raise Problem(400, "invalid_request", "TCP ports open later.")
            port = asked.get("port")
            if not isinstance(port, int) or isinstance(port, bool) or not 1 <= port <= 65535:
                raise Problem(400, "invalid_request", "port is the port its app listens on: a number from 1 to 65535")
            if any(x["port"] == port for x in mine):
                raise Problem(409, "conflict", "port {} has a TCP port already".format(port))
            taken = {x["public_port"] for kept in self.tcp_ports.values() for x in kept}
            public = asked.get("public_port")
            if public is not None and public in taken:
                raise Problem(409, "conflict", "public port {} is taken: pick another, or leave public_port out".format(public))
            if public is None:
                public = next(n for n in range(20000, 30000) if n not in taken)
            x = {"object": "tcp_port", "deployment": d["id"], "port": port, "public_port": public, "host": "shop.run.wheelmachine.ai",
                 "address": "shop.run.wheelmachine.ai:{}".format(public), "open": True, "connections": 0, "taken": 0, "woke": 0,
                 "last_woke_at": None, "refused": 0, "last_refused": None, "created_at": "2026-11-21T07:00:00Z"}
            mine.append(x)
            return 201, x, {}
        x = next((y for y in mine if str(y["port"]) == given), None)
        if x is None or method != "DELETE":
            raise Problem(404, "not_found", "no such TCP port on this deployment")
        mine.remove(x)
        return 204, None, {}

    def _ports(self, method: str, mach: Dict[str, Any], given: Optional[str], link: bool,
               body: Any) -> Tuple[int, Any, Dict[str, str]]:
        """A machine's ports: opened (201; 200 when open already, made public or private as asked), listed lowest
        first, closed (204, open or not), and a new one-time link made for one on every call. A deleted machine has
        none to list or close, and none can be opened or linked."""
        mid = mach["id"]
        gone = mach["state"] == "deleted"
        held: Dict[int, Dict[str, Any]] = {} if gone else self.ports.setdefault(mid, {})
        if given is None:
            if method == "GET":
                return 200, {"object": "list", "data": [held[n] for n in sorted(held)]}, {}
            if method == "POST":
                if gone:
                    raise Problem(404, "not_found", "no such machine")
                b = _only(body, ("port", "public"))
                n = _port_number(b.get("port"))
                if n in RESERVED_PORTS:
                    raise Problem(400, "invalid_request", "port {} is the machine's own; open another".format(n))
                public = b.get("public", False)
                if not isinstance(public, bool):
                    raise Problem(400, "invalid_request", "public is true or false")
                self.app_ports.get(mid, {}).pop(n, None)
                if n in held:
                    held[n]["public"] = public
                    return 200, held[n], {}
                if len(held) >= MOST_PORTS:
                    raise Problem(429, "limit_reached", "at most {} ports are open at once".format(MOST_PORTS))
                held[n] = {"object": "port", "machine": mid, "port": n, "public": public,
                           "url": "https://{}-{}.run.wheelmachine.ai".format(n, mid[2:]),
                           "created_at": "2026-10-23T07:00:00Z"}
                return 201, held[n], {}
            raise Problem(404, "not_found", "no such route")
        # a plain number, as the API reads it: no sign, no leading zero
        n = _port_number(int(given) if re.fullmatch(r"[1-9][0-9]{0,4}", given) else None)
        if method == "DELETE" and not link:
            held.pop(n, None)
            self.app_ports.get(mid, {}).pop(n, None)
            return 204, None, {}
        if method == "POST" and link:
            if gone:
                raise Problem(404, "not_found", "no such machine")
            b = _only(body, ("access_s", "path"))
            access_s = b.get("access_s", 1800)
            if isinstance(access_s, bool) or not isinstance(access_s, int) or not 60 <= access_s <= 3600:
                raise Problem(400, "invalid_request", "access_s is from 60 to 3600 seconds")
            where = b.get("path", "/")
            if not isinstance(where, str) or not where.startswith("/") or len(where) > 2048:
                raise Problem(400, "invalid_request", "path begins with /")
            if n not in held:
                raise Problem(404, "not_found", "the port is not open")
            made = {"object": "port_link", "machine": mid, "port": n,
                    "url": held[n]["url"] + "/.wheelmachine/link/" + secrets.token_urlsafe(32),
                    "expires_at": "2026-10-23T07:05:00Z", "access_s": access_s}
            self.links.append(made)
            return 201, made, {}
        raise Problem(404, "not_found", "no such route")

    def _picture(self, scale: float, form: str) -> Dict[str, Any]:
        """A picture of a desktop: a few bytes, whatever is asked, said to be of the size a scale would give."""
        return {"width": int(2880 * scale), "height": int(1800 * scale), "scale": scale, "format": form,
                "data_base64": base64.b64encode(b"the picture's file").decode()}

    def _account_apps(self, method: str, name: Optional[str], verb: Optional[str], body: Any) -> Tuple[int, Any, Dict[str, str]]:
        """The apps new machines come with: listed, and the AI apps and Ollama turned on and off for the machines made
        from now on."""
        turned = self.__dict__.setdefault("new_apps", set())

        def shown(app: Tuple[str, str, str, bool]) -> Dict[str, Any]:
            return {"object": "account_app", "name": app[0], "title": app[1], "kind": app[2],
                    "logo": "https://app.wheelmachine.ai/assets/apps/{}.png".format(app[0]), "on": app[3] or app[0] in turned,
                    "default": app[3]}

        if name is None:
            if method != "GET":
                raise Problem(404, "not_found", "no such route")
            return 200, {"object": "list", "data": [shown(a) for a in ACCOUNT_APPS]}, {}
        if method != "POST":
            raise Problem(404, "not_found", "no such route")
        app = next((a for a in ACCOUNT_APPS if a[0] == name), None)
        if app is None:
            raise Problem(404, "not_found", "no such app")
        if app[3]:
            raise Problem(409, "conflict", "{} comes with every new machine: it is not turned on or off here".format(app[1]))
        if verb == "on":
            turned.add(name)
        else:
            turned.discard(name)
        return 200, shown(app), {}

    def _apps(self, method: str, mach: Dict[str, Any], name: Optional[str], verb: Optional[str],
              body: Any) -> Tuple[int, Any, Dict[str, str]]:
        """A machine's apps: listed, turned on (a web app's port opened private when it is not, and a new link into
        it; openclaw's token, once) and off (the port closed when it was opened for the app), and a new link into a web
        app that is on (its port opened private first when it is not). A machine with no apps answers (409
        no_apps)."""
        mid = mach["id"]
        if mach["state"] == "deleted":
            raise Problem(404, "not_found", "no such machine")
        if mid in self.old_machines:
            raise Problem(409, "no_apps", "this machine has no apps; make a new machine to have them")
        held = self.apps.setdefault(mid, {a["name"]: dict(a, object="app", machine=mid,
                                         logo="https://app.wheelmachine.ai/assets/apps/{}.png".format(a["name"])) for a in APPS})
        for a in held.values():
            a["url"] = "https://{}-{}.run.wheelmachine.ai".format(a["port"], mid[2:]) if a["kind"] == "web" else None
        if name is None:
            if method != "GET":
                raise Problem(404, "not_found", "no such route")
            return 200, {"object": "list", "data": list(held.values())}, {}
        if method != "POST":
            raise Problem(404, "not_found", "no such route")
        app = held.get(name)
        if app is None:
            raise Problem(404, "not_found", "no such app in this machine")
        b = _only(body, ("access_s",) if verb not in ("off", "show") else ())
        access_s = b.get("access_s", 1800)
        if isinstance(access_s, bool) or not isinstance(access_s, int) or not 60 <= access_s <= 3600:
            raise Problem(400, "invalid_request", "access_s is between 60 and 3600")
        answer = dict(app)
        if verb == "show":
            # shown on the machine's screen when it is on: nothing opened, linked or given
            if app["on"] is False:
                raise Problem(409, "conflict", "{} could not be shown on the machine's screen: {} is off: turn it on first".format(name, app["title"]))
            return 200, answer, {}
        ports = self.ports.setdefault(mid, {})
        if verb == "link":
            if app["kind"] != "web":
                raise Problem(400, "invalid_request", "{} has no web address".format(app["title"]))
            if not app["on"]:
                raise Problem(409, "conflict", "{} is off: turn it on first".format(app["title"]))
        if verb in ("on", "off") and app["kind"] != "terminal":
            app["on"] = app["running"] = verb == "on"
            answer = dict(app)
        if verb in ("on", "off") and "bytes" in app:
            # an AI app the machine adds when it is wanted, which says its size: added as it is turned on, taken out as
            # it is turned off
            app["added"] = verb == "on"
            answer = dict(app)
        if app["kind"] == "web" and verb in ("on", "link"):
            n = app["port"]
            if n not in ports:
                ports[n] = {"object": "port", "machine": mid, "port": n, "public": False, "url": app["url"],
                            "created_at": "2026-10-23T07:00:00Z"}
                self.app_ports.setdefault(mid, {})[n] = name
            made = {"link": app["url"] + "/.wheelmachine/link/" + secrets.token_urlsafe(32), "expires_at": "2026-10-23T07:05:00Z",
                    "access_s": access_s}
            self.links.append(made)
            answer.update(made)
        if verb == "off" and app["kind"] == "web":
            n = app["port"]
            if n in ports and self.app_ports.get(mid, {}).get(n) == name and not ports[n]["public"]:
                del ports[n]
                del self.app_ports[mid][n]
        if verb == "on" and name == "openclaw":
            answer["token"] = APP_TOKEN
        return (201 if verb == "link" else 200), answer, {}

    def _permissions(self, method: str, mach: Dict[str, Any], holder: Optional[str], body: Any) -> Tuple[int, Any, Dict[str, str]]:
        """Who may add and remove a machine's AI apps: listed, given to a key of the account's or a connected agent (any
        ags_ id here, named Codex) - again, the same - and taken away."""
        mid = mach["id"]
        if mach["state"] == "deleted":
            raise Problem(404, "not_found", "no such machine")
        held = self.permissions.setdefault(mid, [])
        if holder is None:
            if method != "GET":
                raise Problem(404, "not_found", "no such route")
            return 200, {"object": "list", "data": held}, {}
        i = next((n for n, p in enumerate(held) if p["holder"]["id"] == holder), None)
        if method == "DELETE":
            if i is None:
                raise Problem(404, "not_found", "no such permission on this machine")
            del held[i]
            return 204, None, {}
        if method != "PUT":
            raise Problem(404, "not_found", "no such route")
        if _only(body, ("permission",)).get("permission") != "apps":
            raise Problem(400, "invalid_request", "permission is \"apps\": add and remove the machine's AI apps")
        key = self.keys.get(holder)
        if key is None and not holder.startswith("ags_"):
            raise Problem(404, "not_found", "no such key or connected agent")
        if i is not None:
            return 200, held[i], {}
        p = {"object": "machine_permission", "machine": mid,
             "holder": {"id": holder, "kind": "key" if key else "connected_agent", "name": key["name"] if key else "Codex", "logo": None},
             "permission": "apps", "given_by": None, "given_at": "2026-10-23T09:30:00Z"}
        held.append(p)
        return 200, p, {}

    def _app_changes(self, method: str, mach: Dict[str, Any], change: Optional[str], body: Any) -> Tuple[int, Any, Dict[str, str]]:
        """What agents added to a machine and removed from it, newest first, and an undo of one while it can be: an app
        added is taken out again, one removed added back."""
        mid = mach["id"]
        if mach["state"] == "deleted":
            raise Problem(404, "not_found", "no such machine")
        changes = self.app_changes.get(mid, [])
        if change is None:
            if method != "GET":
                raise Problem(404, "not_found", "no such route")
            return 200, {"object": "list", "data": changes}, {}
        if method != "POST":
            raise Problem(404, "not_found", "no such route")
        _only(body, ())
        x = next((c for c in changes if c["id"] == change), None)
        if x is None:
            raise Problem(404, "not_found", "no such change")
        if x["undone_at"] is not None:
            raise Problem(409, "conflict", "this change is undone already")
        if not x["can_undo"]:
            raise Problem(409, "conflict", "this change can no longer be undone: an agent's change can be undone for 24 hours")
        app = self.apps.get(mid, {}).get(x["app"])
        if app is not None:
            app["added"] = app["on"] = app["running"] = x["change"] == "removed"
        x.update(can_undo=False, undone_at="2026-10-23T12:00:00Z")
        return 200, dict(x), {}

    def _policy(self, network: Any) -> Optional[Dict[str, Any]]:
        if network is None:
            return None
        _only(network, ("internet", "allow"))
        internet = network.get("internet")
        if internet not in ("open", "closed", "allowed"):
            raise Problem(400, "invalid_request", 'network.internet is "open", "closed" or "allowed"')
        allow = network.get("allow") or []
        if internet != "allowed" and allow:
            raise Problem(400, "invalid_request", 'network.allow is only for "allowed"')
        return {"internet": internet, "allow": list(allow)}

    def _audit(self, export: bool, q: Dict[str, List[str]]) -> Tuple[int, Any, Dict[str, str]]:
        """The audit, as the API reads it: with a key of every scope, and in an organisation by its owners and admins
        alone; a page of it, the newest first, or the whole of a year at most as a file - CSV quoted as the API quotes
        it, or JSON."""
        if self.org and self.org["role"] not in ("owner", "admin"):
            raise Problem(403, "forbidden", "your role in this organisation does not allow this")
        fmt = (q.get("format") or [""])[0]
        if export and fmt not in ("csv", "json"):
            raise Problem(400, "invalid_request", "say format=csv or format=json")
        when: Dict[str, Optional[datetime]] = {}
        for name in ("since", "until"):
            given = (q.get(name) or [""])[0]
            when[name] = None
            if given:
                try:
                    when[name] = datetime.fromisoformat(given.replace("Z", "+00:00"))
                except ValueError:
                    raise Problem(400, "invalid_request", "{} is a time like 2026-10-01T00:00:00Z".format(name)) from None
                if when[name].tzinfo is None:  # type: ignore[union-attr]
                    raise Problem(400, "invalid_request", "{} is a time like 2026-10-01T00:00:00Z".format(name))
        if export:
            span = timedelta(days=366)
            until = when["until"] or datetime(2026, 10, 23, 12, 0, tzinfo=timezone.utc)
            since = when["since"] or until - span
            if not since < until or until - since > span:
                raise Problem(400, "invalid_request", "an export covers a year at most, from since to until")
            when = {"since": since, "until": until}
        person, action = (q.get("person") or [""])[0], (q.get("action") or [""])[0]

        def at(e: Dict[str, Any]) -> datetime:
            return datetime.fromisoformat(e["at"].replace("Z", "+00:00"))

        rows = [e for e in self.audit
                if (not person or (e.get("person") or {}).get("id") == person) and e["action"].startswith(action)
                and (when["since"] is None or at(e) >= when["since"]) and (when["until"] is None or at(e) < when["until"])]
        if not export:
            limit, after = self._page(q)
            if after is not None:
                ids = [e["id"] for e in rows]
                if after not in ids:
                    raise Problem(400, "invalid_request", "after is the `next` of the page before")
                rows = rows[ids.index(after) + 1:]
            nxt = rows[limit - 1]["id"] if len(rows) > limit else None
            return 200, {"object": "list", "data": rows[:limit], "next": nxt}, {}
        named = {"Content-Disposition": 'attachment; filename="audit-acct_test.{}"'.format(fmt)}
        if fmt == "json":
            return 200, rows, named
        out = io.StringIO()
        _csv(out, "id", "at", "action", "target", "person", "person_name", "by", "address", "request_id", "detail")
        for e in rows:
            who = e.get("person") or {}
            detail = "; ".join("{}={}".format(k, v) for k, v in sorted(e["detail"].items()))
            _csv(out, e["id"], e["at"], e["action"], e["target"], who.get("id", ""), who.get("name", ""), e["by"], e["address"],
                 e["request_id"], detail)
        return 200, out.getvalue().encode(), dict(named, **{"Content-Type": "text/csv; charset=utf-8"})

    def _notices(self, q: Dict[str, List[str]]) -> Tuple[int, Any, Dict[str, str]]:
        """Your notices, as the API answers them: the newest first, a page at a time, the unread alone with unread=true."""
        unread = (q.get("unread") or ["false"])[0]
        if unread not in ("true", "false"):
            raise Problem(400, "invalid_request", "unread is true or false")
        limit, after = self._page(q)
        rows = self.notices
        if after is not None:
            ids = [n["id"] for n in rows]
            if after not in ids:
                raise Problem(400, "invalid_request", "after is the `next` of the page before")
            rows = rows[ids.index(after) + 1:]
        rows = [n for n in rows if unread == "false" or n["read_at"] is None]
        nxt = rows[limit - 1]["id"] if len(rows) > limit else None
        return 200, {"object": "list", "data": rows[:limit], "next": nxt}, {}

    def _read_notice(self, notice_id: str, body: Any) -> Tuple[int, Any, Dict[str, str]]:
        """One of your notices marked read, the time it was first kept; one the fake does not hold is no such notice."""
        _only(body, ())
        for n in self.notices:
            if n["id"] == notice_id:
                if n["read_at"] is None:
                    n["read_at"] = "2026-10-23T12:00:00Z"
                return 200, n, {}
        raise Problem(404, "not_found", "no such notice")

    def _page(self, q: Dict[str, List[str]]) -> Tuple[int, Optional[str]]:
        limit = int((q.get("limit") or ["50"])[0])
        if not 1 <= limit <= 200:
            raise Problem(400, "invalid_request", "limit is between 1 and 200")
        after = q.get("after")
        return limit, after[0] if after else None

    def _backups(self, q: Dict[str, List[str]], machine: Optional[str] = None) -> List[Dict[str, Any]]:
        """Backups as the API lists them, the newest first and as many as `limit` (100 when left out): one machine's, or
        every machine's; a deleted machine's go with it."""
        limit = int((q.get("limit") or ["100"])[0])
        if not 1 <= limit <= 200:
            raise Problem(400, "invalid_request", "limit is between 1 and 200")
        rows = [b for b in reversed(self.backups) if machine in (None, b["machine"]) and self.machines[b["machine"]]["state"] != "deleted"]
        return rows[:limit]


def _csv(out: "io.StringIO", *fields: str) -> None:
    """A line of CSV as the API writes it: every field quoted, and one a spreadsheet would run as a formula - beginning
    with =, +, -, @, a tab or a carriage return - begun with ', so that it is shown as it is, never run."""
    cells = []
    for f in fields:
        if f and f[0] in "=+-@\t\r":
            f = "'" + f
        cells.append('"' + f.replace('"', '""') + '"')
    out.write(",".join(cells) + "\r\n")


class _Server(ThreadingHTTPServer):
    daemon_threads = True

    def handle_error(self, request: Any, client_address: Any) -> None:
        pass  # a client that went away mid-answer is what some tests are about


class _Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def setup(self) -> None:
        super().setup()
        # as the API's own server does: an answer's headers and body are not held back waiting for an ACK
        self.connection.setsockopt(socket.IPPROTO_TCP, socket.TCP_NODELAY, 1)
        api: FakeAPI = self.server.api  # type: ignore[attr-defined]
        with api.lock:
            api.connections += 1

    def log_message(self, format: str, *args: Any) -> None:  # quiet
        pass

    def _any(self) -> None:
        self.server.api.handle(self)  # type: ignore[attr-defined]

    do_GET = do_POST = do_PUT = do_PATCH = do_DELETE = _any


class ConnectProxy:
    """A proxy that takes CONNECT, says who asked, and pipes the bytes through."""

    def __init__(self) -> None:
        self.seen: List[Tuple[str, str, Dict[str, str]]] = []
        self.sock = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
        self.sock.bind(("127.0.0.1", 0))
        self.sock.listen(8)
        self.port = self.sock.getsockname()[1]
        threading.Thread(target=self._accept, daemon=True).start()

    def close(self) -> None:
        self.sock.close()

    def _accept(self) -> None:
        while True:
            try:
                client, _ = self.sock.accept()
            except OSError:
                return
            threading.Thread(target=self._serve, args=(client,), daemon=True).start()

    def _serve(self, client: socket.socket) -> None:
        head = b""
        while b"\r\n\r\n" not in head:
            piece = client.recv(1)
            if not piece:
                client.close()
                return
            head += piece
        lines = head.decode("latin-1").split("\r\n")
        method, target, _ = lines[0].split(" ", 2)
        headers = {}
        for line in lines[1:]:
            if ":" in line:
                k, v = line.split(":", 1)
                headers[k.strip().lower()] = v.strip()
        self.seen.append((method, target, headers))
        host, port = target.rsplit(":", 1)
        upstream = socket.create_connection((host, int(port)))
        client.sendall(b"HTTP/1.1 200 Connection established\r\n\r\n")
        there = threading.Thread(target=_pump, args=(client, upstream), daemon=True)
        there.start()
        _pump(upstream, client)
        there.join(5)
        upstream.close()
        client.close()


def _pump(src: socket.socket, dst: socket.socket) -> None:
    try:
        while True:
            data = src.recv(65536)
            if not data:
                break
            dst.sendall(data)
    except OSError:
        pass
    finally:
        try:
            dst.shutdown(socket.SHUT_WR)
        except OSError:
            pass
