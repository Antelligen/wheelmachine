"""The API's resources: machines, their ports, projects, keys, secrets, organisations, requests, the audit and your notices."""

from __future__ import annotations

import io
import json
import math
import os
import re
import stat
import tarfile
import tempfile
import time
import uuid
import warnings
from datetime import datetime, timedelta, timezone
from typing import TYPE_CHECKING, Any, BinaryIO, Callable, Dict, Iterator, List, Literal, Mapping, Optional, Sequence, Tuple, Union, overload
from urllib.parse import quote

from ._errors import WaitingForApproval, WaitTimeoutError
from ._http import Answer, Body, BytesBody, PathBody, StreamBody
from ._models import (DeployAutoscaling, DeployBranches, DeployDisk, DeployGuess, DeployImage, DeployJobRun, DeployLog, DeployLogLines, DeployRequestLines, DeployPushHook, DeployRepo, DeployRun, Deployment, FolderFiles, ConfirmCodeSent, Agent, ScreenActionsDone, ScreenPicture,
    DeployProject,
    DeployReach,
    DeployAlerts,
    DeployAlertTo,
    DeployChat,
    DeployChatNews,
    DeployChatTest,
    DeployChange,
    DeployChangesDeploy,
    DeployEnvironment,
    DeployName,
    DeployTemplate,
    DeployVar,
    DeployEvent,
    DeployMetrics,
    DeployRules,
    Domain,
    TCPPort,
    TCPPortList,
    AgentList,
    AllowedModels,
    AccountApp,
    App,
    AppChange,
    AuditEvent,
    Backup,
    CreditBalance,
    CreditEntry,
    CreditPurchase,
    Plan,
    PlanInvoice,
    ExecResult,
    Key,
    KeyCreated,
    Machine,
    MachineMetrics,
    MachinePermission,
    MachineRepositories,
    MachineRequest,
    MachineState,
    ModelList,
    NetworkPolicy,
    Notice,
    Org,
    Port,
    PortLink,
    Project,
    PullRequest,
    Scope,
    Secret,
    SecretPreset,
    ResponseInfo,
    TeamRules,
    _answered,
)
from ._pagination import PageIterator

if TYPE_CHECKING:  # pragma: no cover
    from ._client import Wheelmachine

__all__ = [
    "Machines",
    "Ports",
    "Deployments",
    "Apps",
    "Projects",
    "Keys",
    "Secrets",
    "Models",
    "Agents",
    "Orgs",
    "Requests",
    "Audit",
    "Notices",
    "DeployActivityPages",
    "FileData",
    "LONGEST_WAIT_S",
    "SECRET_VALUE_MAX",
]


#: What ``write_file`` sends: bytes, a file object opened in binary mode, or a path (``pathlib.Path``).
FileData = Union[bytes, bytearray, memoryview, BinaryIO, "os.PathLike[str]"]

#: The longest the API waits in one call for a machine to reach a state.
LONGEST_WAIT_S = 600.0
#: How long the API may hold each kind of call before it answers, past which the answer is not coming.
_HOLDS_READY = 30.0  # create, start, fork: wait_s and this
_HOLDS_EXEC = 600.0
_HOLDS_SCREEN = 150.0  # a desktop's picture or its actions: a first start of it, and half a minute with it
_HOLDS_ACT = 120.0  # pause, stop, delete
_HOLDS_KEEP = 1800.0  # archive, backup
_HOLDS_APP_ON = 180.0  # turning an app on: an AI app not in the machine is added first, then it starts, and is waited for
_HOLDS_APP_SHOW = 120.0  # showing one on the machine's screen: its desktop may start first, then its window
_HOLDS_EXPORT = 120.0  # an export of the audit: up to a year of it, which takes a while to begin
_HOLDS_GIVE = 60.0  # a fork for a teammate, or a hand-off: carried out in the call for a minute, then behind it


def _id(value: str, what: str) -> str:
    if not isinstance(value, str) or not value:
        raise ValueError("{} must be a non-empty string".format(what))
    return quote(value, safe="")


def _port(value: int) -> int:
    """A port number, checked before it goes in a path or a body: a whole number from 1 to 65535 (True is not one)."""
    if isinstance(value, bool) or not isinstance(value, int):
        raise TypeError("port is a whole number from 1 to 65535, such as 8080")
    if not 1 <= value <= 65535:
        raise ValueError("port is from 1 to 65535, not {}".format(value))
    return int(value)


def _image_port(value: int, images: bool) -> int:
    """A deployment's port as a body takes it: 1 to 65535, or 0 - the port its image says - for one that runs an image."""
    if images and isinstance(value, int) and not isinstance(value, bool) and value == 0:
        return 0
    return _port(value)


def _plan_of(size: Optional[str], cpus: Optional[int], type: Optional[str]) -> Optional[Dict[str, str]]:
    """A deployment's size by its ID, as a body takes it - its plan, ``{"size": "standard-2x-512mb"}`` - checked before it is
    sent: a string, and said once, as the API says it (not with ``cpus`` or ``type``). None where no size is said, so that
    no plan is sent, as 0.1.4 sent none."""
    if size is None:
        return None
    if not isinstance(size, str) or not size:
        raise TypeError("size is a size's ID, as client.sizes().deploy lists them, such as standard-2x-512mb")
    if cpus is not None or type is not None:
        raise ValueError("say its size once: size, cpus or type")
    return {"size": size}


_UPLOAD_RULE = "upload_limit_mb is a whole number of MB from 1 to 512, or 0 for none but the 512 MB every request has"


def _upload_limit(value: int) -> int:
    """A deployment's upload limit as a body takes it, checked before it is sent, in the API's own words: a whole number of MB
    from 1 to 512, or 0 to turn it off (True and 1.5 are not one)."""
    if isinstance(value, bool) or not isinstance(value, int) or not 0 <= value <= 512:
        raise ValueError(_UPLOAD_RULE)
    return int(value)


_IDLE_AFTER_RULE = "idle_after_s is from 300 (5 minutes) to 86400 (a day)"


def _idle_after(value: int) -> int:
    """How long a deployment that sleeps when idle waits with no visit before it sleeps, as a body takes it, checked before it
    is sent, in the API's own words: a whole number of seconds from 300 to 86400 (True and 600.5 are not one)."""
    if isinstance(value, bool) or not isinstance(value, int) or not 300 <= value <= 86400:
        raise ValueError(_IDLE_AFTER_RULE)
    return int(value)


_APP_NAME = re.compile(r"^[a-z0-9-]{1,32}$")


def _app(value: str) -> str:
    """An app's name, checked before it goes in a path: as the machine's list of apps gives it, such as ``desktop``."""
    if not isinstance(value, str) or not _APP_NAME.match(value):
        raise ValueError("app is an app's name, such as desktop: lower-case letters, digits and -, at most 32")
    return value


def _given(**fields: Any) -> Dict[str, Any]:
    """The fields that were given: None means left out."""
    return {k: v for k, v in fields.items() if v is not None}


def _key(given: Optional[str]) -> str:
    """The Idempotency-Key for one create call: made once, and sent again with every retry of it."""
    return given if given else str(uuid.uuid4())


def _seconds(value: float) -> str:
    return "{:g}".format(value)


def _items(data: Any) -> List[Dict[str, Any]]:
    got = data.get("data") if isinstance(data, dict) else None
    return [item for item in got if isinstance(item, dict)] if isinstance(got, list) else []


def _held(data: Any, info: ResponseInfo) -> None:
    """Raises WaitingForApproval for an agent's call on Deploy its account's rules hold: answered 202 with a request."""
    if info.status == 202 and isinstance(data, dict) and data.get("object") == "request":
        raise WaitingForApproval(_answered(MachineRequest.from_dict(data), info), request_id=info.request_id)


def _next(data: Any) -> Optional[str]:
    got = data.get("next") if isinstance(data, dict) else None
    return got if isinstance(got, str) and got else None


def _backup(given: Union[str, Backup, None]) -> Optional[str]:
    """A backup as a fork names it: its id, or ``latest``; a ``Backup`` by its id."""
    return given.id if isinstance(given, Backup) else given


def _file_body(data: Any, content_length: Optional[int]) -> Body:
    if isinstance(data, str):
        raise TypeError(
            "write_file takes bytes, a file object opened in binary mode, or a path such as pathlib.Path('notes.txt'); "
            "for text, give text.encode()"
        )
    if isinstance(data, (bytes, bytearray, memoryview)):
        raw = bytes(data)
        if content_length is not None and content_length != len(raw):
            raise ValueError("content_length says {} bytes, the data holds {}".format(content_length, len(raw)))
        return BytesBody(raw)
    if isinstance(data, os.PathLike):
        if content_length is not None:
            raise ValueError("content_length is for a file object; a path's length is the file's own")
        return PathBody(os.fspath(data))
    if isinstance(data, io.TextIOBase):
        raise TypeError("the file is open as text: open it in binary mode ('rb')")
    if hasattr(data, "read"):
        return StreamBody(data, content_length)
    raise TypeError("write_file takes bytes, a file object opened in binary mode, or a pathlib.Path")


#: The most a secret's value holds, in bytes of UTF-8.
SECRET_VALUE_MAX = 32 << 10

_SECRET_NAME = re.compile(r"[A-Z_][A-Z0-9_]{0,63}")


def _secret_name(name: str) -> str:
    """A secret's name: an environment variable's, which is what a machine's commands get it as."""
    if not isinstance(name, str) or not _SECRET_NAME.fullmatch(name):
        raise ValueError("a secret's name is capitals, digits and _, not beginning with a digit, such as DATABASE_URL")
    return name


def _var_name(name: str) -> str:
    """A variable's name, as an app gets it in its environment: a secret's is written so too."""
    if not isinstance(name, str) or not _SECRET_NAME.fullmatch(name):
        raise ValueError("a variable's name is capitals, digits and _, not beginning with a digit, such as API_URL")
    return name


def _variables(variables: Mapping[str, str]) -> Dict[str, str]:
    """A deployment's own variables as it is made: each a plain value, as text, by its name - the names checked by the API, in
    its words. A value is never said back."""
    if not isinstance(variables, Mapping):
        raise TypeError("variables maps names to values, such as {'LOG_LEVEL': 'debug'}")
    out: Dict[str, str] = {}
    for name, value in variables.items():
        if not isinstance(value, str):
            raise TypeError("the value of variable {} is text: give it as a string".format(name))
        out[str(name)] = value
    return out


def _deployment_ids(ids: Sequence[str]) -> List[str]:
    if isinstance(ids, str):
        raise TypeError("used_by is a list of deployment ids, such as [deployment.id]")
    return [str(i) for i in ids]


def _names(names: Sequence[str]) -> List[str]:
    if isinstance(names, str):
        raise TypeError("secrets is a list of names, such as ['DATABASE_URL']")
    return [_secret_name(n) for n in names]


def _watch(patterns: Sequence[str]) -> List[str]:
    """Watch paths as the API takes them: a list of patterns, empty for every push. One pattern alone is no list, and is
    refused; the API checks each."""
    if isinstance(patterns, (str, bytes)) or not isinstance(patterns, Sequence) or not all(isinstance(p, str) for p in patterns):
        raise TypeError("watch is a list of file patterns, such as ['api/**', '!**/*.md']")
    return list(patterns)


def _chat_news(news: Optional[Sequence[str]]) -> Optional[List[str]]:
    """The deploy news a chat takes, as a list of their names: one name alone is no list, and is refused."""
    if news is None:
        return None
    if isinstance(news, (str, bytes)) or not isinstance(news, Sequence) or not all(isinstance(n, str) and n for n in news):
        raise ValueError("news is a list of deploy news, such as ['deploy_live', 'deploy_fails']")
    return list(news)


def _reach(value: Union[str, Sequence[str], DeployReach]) -> Dict[str, Any]:
    """What a deployment can reach as the API takes it: ``"everything"``, ``"nothing"`` outside, a list of names - or a
    ``DeployReach``. The API checks each name."""
    if isinstance(value, DeployReach):
        value = list(value.names) if value.to == "names" else value.to
    if isinstance(value, str):
        if value in ("everything", "nothing"):
            return {"to": value}
        raise ValueError('reach is "everything", "nothing" or a list of names, such as ["api.example.com"]')
    names = list(value)
    if not names:
        raise ValueError('reach needs at least one name; "nothing" reaches nothing outside')
    if not all(isinstance(n, str) for n in names):
        raise TypeError('reach is a list of names, such as ["api.example.com"]')
    return {"to": "names", "names": names}


def _disk(value: Union[bool, Mapping[str, Any]]) -> Optional[Dict[str, Any]]:
    """A disk asked for as the API takes it: True for one at /data of 5 GB, or ``{"path": ..., "size_gb": ...}``, what is
    left out as that; False for none. The API checks the path and the size."""
    if value is True:
        return {}
    if value is False:
        return None
    if not isinstance(value, Mapping):
        raise TypeError('disk is True, or {"path": "/data", "size_gb": 5}')
    other = sorted(set(value) - {"path", "size_gb"})
    if other:
        raise ValueError("a disk takes path and size_gb, not " + ", ".join(other))
    return _given(path=value.get("path"), size_gb=value.get("size_gb"))


def _network(network: Union[Mapping[str, Any], NetworkPolicy, None]) -> Optional[Dict[str, Any]]:
    """A machine's internet policy as the API takes it: ``{"internet": ..., "allow": [...]}``. Accepts a
    ``NetworkPolicy`` or a mapping; the API checks it fully."""
    if network is None:
        return None
    if isinstance(network, NetworkPolicy):
        return {"internet": network.internet, "allow": list(network.allow)}
    if isinstance(network, Mapping):
        internet = network.get("internet")
        if internet not in ("open", "closed", "allowed"):
            raise ValueError("network['internet'] is 'open', 'closed' or 'allowed'")
        out: Dict[str, Any] = {"internet": internet}
        allow = network.get("allow")
        if allow is not None:
            if isinstance(allow, str):
                raise TypeError("network['allow'] is a list of names and ranges")
            out["allow"] = [str(a) for a in allow]
        return out
    raise TypeError("network is a NetworkPolicy or {'internet': ..., 'allow': [...]}")


def _secret_value(value: str) -> None:
    """Checks a value before it is sent, saying nothing of it: never a word of the value in an error."""
    if not isinstance(value, str):
        raise TypeError("a secret's value is a str")
    if not value:
        raise ValueError("a secret's value cannot be empty")
    if any("\ud800" <= c <= "\udfff" for c in value):
        raise ValueError("a secret's value is text that UTF-8 can carry: it holds a lone surrogate")
    if "\x00" in value:
        raise ValueError("a secret's value cannot hold a NUL: an environment variable cannot carry one")
    if len(value.encode("utf-8")) > SECRET_VALUE_MAX:
        raise ValueError("a secret's value is at most 32 KiB")


def _when(value: Union[str, datetime]) -> str:
    if isinstance(value, datetime):
        if value.tzinfo is None:
            raise ValueError("give a time with its zone, such as datetime(2026, 12, 31, tzinfo=timezone.utc)")
        return value.astimezone(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
    return value


class _Resource:
    def __init__(self, client: "Wheelmachine") -> None:
        self._client = client


class Machines(_Resource):
    """``client.machines``: make, follow, run commands in, fork and delete machines."""

    def create(
        self,
        *,
        name: Optional[str] = None,
        project: Optional[str] = None,
        region: Optional[str] = None,
        cpus: Optional[int] = None,
        size: Optional[str] = None,
        labels: Optional[Mapping[str, str]] = None,
        secrets: Optional[Sequence[str]] = None,
        network: Union[Mapping[str, Any], NetworkPolicy, None] = None,
        sleep_when_idle: Optional[bool] = None,
        idle_after_s: Optional[int] = None,
        desktop: Optional[bool] = None,
        root: Optional[bool] = None,
        wait_s: Optional[float] = None,
        idempotency_key: Optional[str] = None,
        timeout: Optional[float] = None,
    ) -> Machine:
        """Makes a machine. It comes back ``running`` (usually in about a second), or ``starting`` when it
        is not ready after ``wait_s`` (60 by default): then ``wait()`` follows it.

        ``region`` is an id from ``client.regions()``; ``cpus`` is 1, 2, 4 or 8 (2 by
        default; 16 is not offered yet), Ultra with 2 GB of memory each - or ``size`` names any size of ``client.sizes()``
        by its ID, such as ``"standard-8x-2gb"``. It
        pauses by itself once it is idle - nothing has reached it for ``idle_after_s`` seconds (1800 by default, half an
        hour, and never less; up to 86400) and its
        programs have been quiet as long, so a job left running keeps it going; with ``sleep_when_idle=False`` it never
        pauses by itself, and runs (and is charged) until it is paused or stopped. ``secrets`` names the account's
        secrets every command run in it gets as environment variables (``client.secrets``); giving them needs a key
        with the ``cloud:secrets:write`` scope, of the whole account. ``desktop=True`` turns its desktop on behind the
        answer, so that a first ``screenshot()`` finds it ready. ``root=True`` runs its commands and terminals as root,
        unless one asks for its user (``exec(..., user="user")``); its user has ``sudo`` either way. A retry after a lost
        connection never makes two: the call carries an Idempotency-Key (``idempotency_key``, or one made for it).
        """
        payload = _given(
            name=name,
            project=project,
            region=region,
            cpus=cpus,
            size=size,
            labels=dict(labels) if labels is not None else None,
            secrets=_names(secrets) if secrets is not None else None,
            network=_network(network),
            sleep_when_idle=sleep_when_idle,
            idle_after_s=idle_after_s,
            desktop=desktop,
            root=root,
            wait_s=wait_s,
        )
        data, info = self._client._json(
            "POST",
            "/v1/machines",
            payload=payload or None,
            idempotency_key=_key(idempotency_key),
            timeout=self._ready_timeout(wait_s, timeout),
        )
        return _answered(Machine.from_dict(data or {}), info)

    def get(self, machine_id: str) -> Machine:
        data, info = self._client._json("GET", "/v1/machines/" + _id(machine_id, "machine_id"))
        return _answered(Machine.from_dict(data or {}), info)

    def list(
        self,
        *,
        project: Optional[str] = None,
        state: Optional[MachineState] = None,
        labels: Optional[Mapping[str, str]] = None,
        limit: Optional[int] = None,
    ) -> PageIterator[Machine]:
        """Every machine, newest first, page after page as it is iterated. ``labels`` asks for machines holding
        every one of them; ``limit`` is how many come in each page (1 to 200)."""
        base: List[Tuple[str, str]] = []
        if project is not None:
            base.append(("project", project))
        if state is not None:
            base.append(("state", state))
        for name, value in (labels or {}).items():
            base.append(("label", "{}={}".format(name, value)))
        if limit is not None:
            base.append(("limit", str(limit)))

        def page(after: Optional[str]) -> Tuple[List[Machine], Optional[str]]:
            query = base + ([("after", after)] if after else [])
            data, _ = self._client._json("GET", "/v1/machines", query=query)
            return [Machine.from_dict(m) for m in _items(data)], _next(data)

        return PageIterator(page)

    def update(
        self,
        machine_id: str,
        *,
        name: Optional[str] = None,
        labels: Optional[Mapping[str, Optional[str]]] = None,
        secrets: Optional[Sequence[str]] = None,
        network: Union[Mapping[str, Any], NetworkPolicy, None] = None,
    ) -> Machine:
        """Renames it, changes its labels, says which secrets it gets, or sets its internet policy. Labels merge: a
        label given None is taken off. ``secrets`` is every secret it is to get: the names take the place of the ones
        it had, and ``[]`` takes them all away. ``network`` sets what it may reach on the internet (a ``NetworkPolicy``
        or ``{"internet": "open"|"closed"|"allowed", "allow": [...]}``); a running machine's policy changes at once,
        without a restart."""
        payload = _given(
            name=name,
            labels=dict(labels) if labels is not None else None,
            secrets=_names(secrets) if secrets is not None else None,
            network=_network(network),
        )
        data, info = self._client._json("PATCH", "/v1/machines/" + _id(machine_id, "machine_id"), payload=payload)
        return _answered(Machine.from_dict(data or {}), info)

    def delete(self, machine_id: str) -> None:
        """Deletes it and its files. Deleting a machine already deleted is not an error."""
        self._client._json(
            "DELETE", "/v1/machines/" + _id(machine_id, "machine_id"), timeout=self._client._held(_HOLDS_ACT)
        )

    def start(self, machine_id: str, *, wait_s: Optional[float] = None, timeout: Optional[float] = None) -> Machine:
        """Runs it again, from paused, stopped or archived; ``starting`` when it is not ready after ``wait_s``."""
        data, info = self._client._json(
            "POST",
            "/v1/machines/{}/start".format(_id(machine_id, "machine_id")),
            payload=_given(wait_s=wait_s) or None,
            timeout=self._ready_timeout(wait_s, timeout),
        )
        return _answered(Machine.from_dict(data or {}), info)

    def pause(self, machine_id: str) -> Machine:
        """Pauses it with its memory kept: nothing runs and no running time is charged."""
        return self._act(machine_id, "pause", _HOLDS_ACT)

    def stop(self, machine_id: str) -> Machine:
        """Stops it; its files stay."""
        return self._act(machine_id, "stop", _HOLDS_ACT)

    def archive(self, machine_id: str, *, timeout: Optional[float] = None) -> Machine:
        """Archives its files; ``start`` brings it back."""
        return self._act(machine_id, "archive", _HOLDS_KEEP, timeout)

    def fork(
        self,
        machine_id: str,
        *,
        name: Optional[str] = None,
        labels: Optional[Mapping[str, str]] = None,
        backup: Union[str, Backup, None] = None,
        cpus: Optional[int] = None,
        size: Optional[str] = None,
        wait_s: Optional[float] = None,
        idempotency_key: Optional[str] = None,
        timeout: Optional[float] = None,
    ) -> Union[Machine, MachineRequest]:
        """Forks it: a new machine of its own, made from it as it is now and at its size - ``running``, or
        ``starting`` as ``create`` says. With ``backup`` - a ``Backup``, its id, or ``"latest"`` for its newest - the
        fork is made from that backup's files instead, starting afresh, at the size ``size`` (an ID of ``client.sizes()``)
        or ``cpus`` asks (1, 2, 4 or 8, Ultra with 2 GB of memory each) or the machine's own.
        ``"latest"`` of a machine with no backup yet
        is refused (ConflictError).

        In an organisation, a member's fork is not made at once: it waits for the OK of a full manager of the machine's
        team, an owner or an admin, and the answer is the request - a ``MachineRequest`` in place of a ``Machine``, its
        ``holder`` and ``receiver`` both the key's person, its ``backup`` and ``cpus`` as asked. Made with a key, as
        every call of this library is, it waits first for the OK of the person who made the key, signed in to the dashboard
        (``waiting_on.who`` ``asker``). Asked again while it waits, it is the one there is. Once it is approved the
        fork is made, named, labelled and sized as asked, and its id is the request's ``result``: ``requests.get``
        follows it. A team whose Forks rule is Off refuses every member's fork (PermissionDeniedError); a full manager's
        own fork, an owner's and an admin's are made at once. Like ``create``, a retry never makes two."""
        payload = _given(
            name=name,
            labels=dict(labels) if labels is not None else None,
            backup=_backup(backup),
            cpus=cpus,
            size=size,
            wait_s=wait_s,
        )
        data, info = self._client._json(
            "POST",
            "/v1/machines/{}/fork".format(_id(machine_id, "machine_id")),
            payload=payload or None,
            idempotency_key=_key(idempotency_key),
            timeout=self._ready_timeout(wait_s, timeout),
        )
        if (data or {}).get("object") == "request":
            return _answered(MachineRequest.from_dict(data), info)
        return _answered(Machine.from_dict(data or {}), info)

    def copy(
        self,
        machine_id: str,
        *,
        name: Optional[str] = None,
        labels: Optional[Mapping[str, str]] = None,
        backup: Union[str, Backup, None] = None,
        cpus: Optional[int] = None,
        wait_s: Optional[float] = None,
        idempotency_key: Optional[str] = None,
        timeout: Optional[float] = None,
    ) -> Union[Machine, MachineRequest]:
        """Deprecated: ``fork``, by the name it had before. The same call, word for word."""
        warnings.warn("machines.copy is machines.fork now", DeprecationWarning, stacklevel=2)
        return self.fork(machine_id, name=name, labels=labels, backup=backup, cpus=cpus, wait_s=wait_s,
                         idempotency_key=idempotency_key, timeout=timeout)

    def fork_for(
        self,
        machine_id: str,
        to: str,
        *,
        team: Optional[str] = None,
        why: Optional[str] = None,
        idempotency_key: Optional[str] = None,
        timeout: Optional[float] = None,
    ) -> MachineRequest:
        """In an organisation, forks it for a teammate - ``to`` is their id, e-mail address or GitHub login - by its
        holder, or an owner or admin of the organisation. The fork is live - its memory, its programs and its screen -
        and cleared before it is theirs: the browser's tabs stay and open again signed out, while its cookies, saved
        passwords and sites' data, the apps' and agents' own sign-ins and what signs a person in from a terminal go;
        the machine itself is untouched. ``team`` is the team of theirs it goes into, when it is another
        than the machine's.

        Made with a key, as every call of this library is, it decides nothing by itself: the answer is the request,
        ``waiting`` on the OK of the person who made the key (``waiting_on.who`` ``asker``), which they give signed in to the dashboard.
        From then their right counts as it would have, had they given it there - one from an owner or an admin is
        carried out then, and so is a full manager's - and what else it needs follows: the OK of a full manager of the
        team, an owner or an admin, as every member's fork needs; an admin's for another team. Done, the fork is in
        ``result``; ``failed``, ``failure`` says why; ``requests.get`` follows it. A rule of the machine's team that is
        Off refuses it (PermissionDeniedError), into another team too, unless the key's person is an owner or an admin.
        Like ``create``, a retry never makes two. The fork is then handed to them as a machine is: the person who forked it takes it
        back (``take_back``), and they give it back (``give_back``) and never delete it."""
        return self._give(machine_id, "fork-for", to, team, why, idempotency_key, timeout)

    def hand_off(
        self,
        machine_id: str,
        to: str,
        *,
        team: Optional[str] = None,
        why: Optional[str] = None,
        idempotency_key: Optional[str] = None,
        timeout: Optional[float] = None,
    ) -> MachineRequest:
        """In an organisation, hands off a machine you made to a teammate (``to``) - or, as an owner or admin, one whose
        holder has left - decided as ``fork_for`` is. A machine handed to you is given back (``give_back``), never
        handed off again. It goes exactly as it is: its programs, terminals, files and every sign-in in it, its browsers'
        too - so whoever holds it can sign in to Wheelmachine as you through GitHub or Google there: sign out of them
        first if that is not what you want. Your Wheelmachine keys found in it are revoked once it is theirs
        (``keys_revoked``), and your sign-ins to the dashboard in it end. What is open into it ends, and every port of it
        is opened anew so no pass or link from before opens anything. It arrives paused, its memory kept, so nothing
        runs on the receiver's month until they start it; you watch it, and take it back whenever you choose
        (``take_back``). What it came to this month so far stays the giver's. While the machines cannot be read for it,
        it comes back ``failed``: ``Machines cannot sign out yet``, which starting the machine again does not change.
        One hand-off of a machine waits at a time (ConflictError for another)."""
        return self._give(machine_id, "hand-off", to, team, why, idempotency_key, timeout)

    def take_back(
        self,
        machine_id: str,
        *,
        team: Optional[str] = None,
        idempotency_key: Optional[str] = None,
        timeout: Optional[float] = None,
    ) -> MachineRequest:
        """In an organisation, takes back a machine you handed off (its ``given_by``), whenever you choose, with nobody's
        OK: it comes back exactly as it is - what its holder put in it, their sign-ins included - but for their
        Wheelmachine keys found in it, revoked, and their sign-ins to the dashboard in it, ended; paused, its memory
        kept. ``team`` is the team of yours it goes into, when it should be another than the one it is in or was handed
        off from. Made with a key, as every call of this library is, the request waits on the OK of the person who made the key
        (``waiting_on.who`` ``asker``), which they give signed in to the dashboard. Like ``create``, a retry never makes
        two."""
        return self._back(machine_id, "take-back", team, idempotency_key, timeout)

    def give_back(
        self,
        machine_id: str,
        *,
        team: Optional[str] = None,
        idempotency_key: Optional[str] = None,
        timeout: Optional[float] = None,
    ) -> MachineRequest:
        """In an organisation, gives a machine handed to you back to the person who handed it off, as ``take_back``
        takes one back - with what you put in it, but for your Wheelmachine keys found in it, revoked, and your sign-ins
        to the dashboard in it, ended. A machine handed to you is given back, never handed off again, and not deleted
        while they may still take it back."""
        return self._back(machine_id, "give-back", team, idempotency_key, timeout)

    def _back(self, machine_id: str, route: str, team: Optional[str], idempotency_key: Optional[str],
              timeout: Optional[float]) -> MachineRequest:
        data, info = self._client._json(
            "POST",
            "/v1/machines/{}/{}".format(_id(machine_id, "machine_id"), route),
            payload={"team": team} if team else {},
            idempotency_key=_key(idempotency_key),
            timeout=timeout if timeout is not None else self._client._held(_HOLDS_GIVE),
        )
        return _answered(MachineRequest.from_dict(data or {}), info)

    def _give(self, machine_id: str, route: str, to: str, team: Optional[str], why: Optional[str],
              idempotency_key: Optional[str], timeout: Optional[float]) -> MachineRequest:
        if not isinstance(to, str) or not to:
            raise ValueError("to is the teammate: their id, e-mail address or GitHub login")
        data, info = self._client._json(
            "POST",
            "/v1/machines/{}/{}".format(_id(machine_id, "machine_id"), route),
            payload=_given(to=to, team=team, why=why),
            idempotency_key=_key(idempotency_key),
            timeout=timeout if timeout is not None else self._client._held(_HOLDS_GIVE),
        )
        return _answered(MachineRequest.from_dict(data or {}), info)

    def backup(
        self,
        machine_id: str,
        *,
        note: Optional[str] = None,
        idempotency_key: Optional[str] = None,
        timeout: Optional[float] = None,
    ) -> Backup:
        """Backs it up: keeps its files as they are now, not what runs in it, with ``note`` (200 characters at most).
        ``fork(machine_id, backup=...)`` makes a new machine from the backup, at the machine's size or another. The
        person who holds the machine backs it up, and in an organisation its owners and admins. Like ``create``, a retry
        never makes two."""
        data, info = self._client._json(
            "POST",
            "/v1/machines/{}/backups".format(_id(machine_id, "machine_id")),
            payload=_given(note=note) or None,
            idempotency_key=_key(idempotency_key),
            timeout=timeout if timeout is not None else self._client._held(_HOLDS_KEEP),
        )
        return _answered(Backup.from_dict(data or {}), info)

    def backups(self, machine_id: Optional[str] = None, *, limit: Optional[int] = None) -> List[Backup]:
        """A machine's backups, the newest first - or, with no machine, every backup the key reaches, of the machines
        that are not deleted. In an organisation, those taken before a machine was last handed off are its owners' and
        admins' alone. ``limit`` is how many at most (1 to 200, 100 by default)."""
        path = "/v1/backups" if machine_id is None else "/v1/machines/{}/backups".format(_id(machine_id, "machine_id"))
        data, _ = self._client._json("GET", path, query=[("limit", str(limit))] if limit is not None else [])
        return [Backup.from_dict(b) for b in _items(data)]

    def repositories(self, machine_id: str) -> MachineRepositories:
        """The GitHub, GitLab and Bitbucket repositories a machine reaches now, each to read or to push too, and whether a
        push will go: its holder's own account linked there, or on a company's own GitLab none needed. Those in its team who
        reach it may ask, and its organisation's owners and admins."""
        data, info = self._client._json("GET", "/v1/machines/{}/repositories".format(_id(machine_id, "machine_id")))
        return _answered(MachineRepositories.from_dict(data or {}), info)

    def open_pull_request(
        self,
        machine_id: str,
        repository: str,
        *,
        head: str,
        base: str,
        title: str,
        body: Optional[str] = None,
        draft: bool = False,
        host: Optional[str] = None,
        idempotency_key: Optional[str] = None,
    ) -> PullRequest:
        """Opens a pull request from a branch of a repository the machine may push to. Only the person who holds the machine
        may ask. This does not merge, approve or close anything: people do. ``head`` is a branch of the same repository that
        the team's machines may push to; ``base`` may be a protected one; ``host`` says which, only where the same path is on
        two hosts. On GitHub it is open now, under the holder's own linked account. On GitLab ``opened`` is False, and ``run`` is
        the line of git to run in the clone in the machine, which opens a merge request as it pushes; a body with a line
        beginning with ``/`` is refused there, as GitLab would run that line as a command. Like ``create``, a retry never
        makes two."""
        data, info = self._client._json(
            "POST",
            "/v1/machines/{}/pull-requests".format(_id(machine_id, "machine_id")),
            payload=_given(repository=repository, host=host, head=head, base=base, title=title, body=body, draft=draft or None),
            idempotency_key=_key(idempotency_key),
        )
        return _answered(PullRequest.from_dict(data or {}), info)

    def wait(self, machine_id: str, state: MachineState = "running", *, timeout_s: float = 60.0) -> Machine:
        """Answers when the machine is in ``state`` (at once when it already is). Raises WaitTimeoutError when it
        is not there after ``timeout_s`` seconds. Waits longer than the API's 600 seconds are asked for again."""
        if timeout_s < 0:
            raise ValueError("timeout_s cannot be negative")
        path = "/v1/machines/{}/wait".format(_id(machine_id, "machine_id"))
        deadline = time.monotonic() + timeout_s
        while True:
            left = max(0.0, deadline - time.monotonic())
            this = min(left, LONGEST_WAIT_S)
            began = time.monotonic()
            try:
                data, info = self._client._json(
                    "GET",
                    path,
                    query=[("state", state), ("timeout_s", _seconds(this))],
                    timeout=self._client._held(this),
                )
            except WaitTimeoutError:
                # the API waited its longest and there is time left: ask again. An early answer (the machine was
                # deleted, say) is the answer.
                if left <= LONGEST_WAIT_S or time.monotonic() - began < this - 1:
                    raise
                continue
            return _answered(Machine.from_dict(data or {}), info)

    def exec(
        self,
        machine_id: str,
        command: Optional[Sequence[str]] = None,
        *,
        shell: Optional[str] = None,
        env: Optional[Mapping[str, str]] = None,
        cwd: Optional[str] = None,
        user: Optional[Literal["user", "root"]] = None,
        binary_output: bool = False,
        timeout: Optional[float] = None,
    ) -> ExecResult:
        """Runs a command and gives what it wrote. ``command`` is the words, run with no shell
        (``["python3", "-c", "print(2+2)"]``); ``shell`` is a line for ``sh -lc`` (``"ls -la | wc -l"``). It runs
        in the work folder unless ``cwd`` says otherwise, as ``user`` asks - ``"user"`` the machine's user, ``"root"``
        root - and, left out, as the machine runs its commands: as root on one made with ``root=True``, else as its
        user. A paused machine is woken for it. It runs at most 10 minutes; a call that loses its connection is not
        sent again, since the command may have run, and nor is one answered 503 unless the answer says it never
        reached its machine."""
        if isinstance(command, (str, bytes)):
            raise TypeError("command is a list of words, such as ['ls', '-la']; a line for the shell goes in shell=")
        if (command is None) == (shell is None):
            raise ValueError("give command (a list of words) or shell (a line for sh), one of the two")
        payload = _given(
            command=[str(word) for word in command] if command is not None else None,
            shell=shell,
            env=dict(env) if env is not None else None,
            cwd=cwd,
            user=user,
        )
        if binary_output:
            payload["binary_output"] = True
        data, info = self._client._json(
            "POST",
            "/v1/machines/{}/exec".format(_id(machine_id, "machine_id")),
            payload=payload,
            command=True,
            timeout=timeout if timeout is not None else self._client._held(_HOLDS_EXEC),
        )
        return _answered(ExecResult.from_dict(data or {}), info)

    def screenshot(
        self,
        machine_id: str,
        *,
        scale: Optional[float] = None,
        format: Optional[Literal["png", "jpeg"]] = None,
        region: Optional[Mapping[str, int]] = None,
        timeout: Optional[float] = None,
    ) -> ScreenPicture:
        """Sees the machine's desktop as a picture: ``.to_bytes()`` is its file. ``scale`` is 1, or one over a whole
        number up to 8 (0.5 when left out: 1440 x 900), and ``region`` a part of the screen, ``{"x", "y", "w", "h"}``,
        in pixels of a picture at this scale. A paused machine is woken for it, and its desktop turned on, which can take
        up to a minute the first time. It shows whatever is on the screen, and goes wherever your program sends it: an
        agent passes it on to whichever model provider it uses."""
        query: List[Tuple[str, str]] = []
        if scale is not None:
            query.append(("scale", repr(float(scale))))
        if format is not None:
            query.append(("format", format))
        for name in ("x", "y", "w", "h"):
            if region is not None and name in region:
                query.append((name, str(int(region[name]))))
        data, info = self._client._json(
            "GET",
            "/v1/machines/{}/screen/picture".format(_id(machine_id, "machine_id")),
            query=query,
            timeout=timeout if timeout is not None else self._client._held(_HOLDS_SCREEN),
        )
        return _answered(ScreenPicture.from_dict(data or {}), info)

    def use_screen(
        self,
        machine_id: str,
        actions: Sequence[Mapping[str, Any]],
        *,
        scale: Optional[float] = None,
        picture: bool = False,
        settle_ms: Optional[int] = None,
        timeout: Optional[float] = None,
    ) -> ScreenActionsDone:
        """Works the machine's desktop, in order: 1 to 64 actions, each ``{"type": ...}`` - ``click`` and ``move`` with ``x``
        and ``y``, ``drag`` with ``x``, ``y``, ``to_x`` and ``to_y``, ``scroll`` with ``x``, ``y`` and ``dx`` or ``dy``, ``keys``
        with ``keys``, ``type`` with ``text``, ``wait`` with ``ms``. ``x`` and ``y`` are pixels of a picture of the whole screen
        at this ``scale``. With ``picture=True``, a picture comes back after ``settle_ms``. What is typed is never kept or
        logged. A call that may have reached the API is never sent again, not even when refused for a moment, since a click
        or a word must not happen twice: look at the screen before you send it again."""
        if isinstance(actions, Mapping):
            raise TypeError("actions is a list of actions, such as [{'type': 'wait', 'ms': 100}]")
        payload = _given(actions=[dict(a) for a in actions], scale=scale, settle_ms=settle_ms)
        if picture:
            payload["picture"] = True
        data, info = self._client._json(
            "POST",
            "/v1/machines/{}/screen/actions".format(_id(machine_id, "machine_id")),
            payload=payload,
            once=True,
            timeout=timeout if timeout is not None else self._client._held(_HOLDS_SCREEN),
        )
        return _answered(ScreenActionsDone.from_dict(data or {}), info)

    def click(
        self,
        machine_id: str,
        x: int,
        y: int,
        *,
        button: Optional[Literal["left", "middle", "right"]] = None,
        count: Optional[int] = None,
        scale: Optional[float] = None,
        timeout: Optional[float] = None,
    ) -> ScreenActionsDone:
        """Clicks on the machine's desktop, at a place in pixels of a picture of the whole screen at this ``scale``."""
        return self.use_screen(machine_id, [_given(type="click", x=x, y=y, button=button, count=count)], scale=scale, timeout=timeout)

    def type(self, machine_id: str, text: str, *, timeout: Optional[float] = None) -> ScreenActionsDone:
        """Types on the machine's desktop, wherever it is taking keys: at most 4096 characters, never kept or logged. Letters
        of every language and emoji can be typed, but characters that aren't on an English keyboard, such as accents, Russian,
        Chinese or emoji, can come out wrong. Take a picture after typing them to check; a password box can't be checked this
        way."""
        return self.use_screen(machine_id, [{"type": "type", "text": text}], timeout=timeout)

    def keys(self, machine_id: str, *keys: str, timeout: Optional[float] = None) -> ScreenActionsDone:
        """Presses keys together on the machine's desktop, such as ``keys(id, "ctrl", "c")``. A key is a character, or one of
        enter, tab, escape, backspace, delete, insert, home, end, pageup, pagedown, up, down, left, right, space, ctrl,
        shift, alt, super, menu, capslock, printscreen, f1 to f12."""
        return self.use_screen(machine_id, [{"type": "keys", "keys": list(keys)}], timeout=timeout)

    def scroll(
        self,
        machine_id: str,
        x: int,
        y: int,
        *,
        dx: Optional[int] = None,
        dy: Optional[int] = None,
        scale: Optional[float] = None,
        timeout: Optional[float] = None,
    ) -> ScreenActionsDone:
        """Scrolls on the machine's desktop at a place: ``dy`` notches down, or up below 0, and ``dx`` to the right, or to the
        left below 0."""
        return self.use_screen(machine_id, [_given(type="scroll", x=x, y=y, dx=dx, dy=dy)], scale=scale, timeout=timeout)

    def metrics(
        self,
        machine_id: str,
        *,
        since: Union[str, datetime, timedelta, None] = None,
        step: Union[int, timedelta, None] = None,
    ) -> MachineMetrics:
        """What it used - its CPUs (a share of its own size), memory, disk and network - a point a ``step`` from
        ``since`` on. ``since`` is a time (an aware ``datetime`` or RFC 3339), a ``timedelta`` back, or how long ago as
        the API writes it (``"6h"``): the last hour when left out, a day back at most. ``step`` is seconds (or a
        ``timedelta``), whole minutes from 60 to 3600: a minute when left out. A machine is read while it runs."""
        query: List[Tuple[str, str]] = []
        if since is not None:
            if isinstance(since, timedelta):
                since = "{}s".format(int(since.total_seconds()))
            query.append(("since", _when(since)))
        if step is not None:
            seconds = int(step.total_seconds()) if isinstance(step, timedelta) else int(step)
            query.append(("step", str(seconds)))
        data, info = self._client._json(
            "GET", "/v1/machines/{}/metrics".format(_id(machine_id, "machine_id")), query=query
        )
        return _answered(MachineMetrics.from_dict(data or {}), info)

    @overload
    def read_file(self, machine_id: str, path: str, *, timeout: Optional[float] = None) -> bytes: ...

    @overload
    def read_file(
        self,
        machine_id: str,
        path: str,
        *,
        to: Union[str, "os.PathLike[str]", BinaryIO],
        timeout: Optional[float] = None,
    ) -> int: ...

    def read_file(
        self,
        machine_id: str,
        path: str,
        *,
        to: Union[str, "os.PathLike[str]", BinaryIO, None] = None,
        timeout: Optional[float] = None,
    ) -> Union[bytes, int]:
        """Reads a file in the machine: ``home/...`` (its home) or ``work/...`` (where commands start). Gives its
        bytes, or with ``to`` streams it into that local path or binary file object and gives how many bytes came.
        A path is written whole or not at all: the bytes go to a file beside it that takes its name at the end."""
        answer = self._client._send(
            "GET",
            "/v1/machines/{}/files".format(_id(machine_id, "machine_id")),
            query=[("path", path)],
            accept="application/octet-stream",
            timeout=timeout,
            buffer=to is None,
        )
        if to is None:
            return answer.content
        if hasattr(to, "write"):
            return self._client._drain(answer, to)  # type: ignore[arg-type]
        return _save(self._client, answer, os.fspath(to))

    def write_file(
        self,
        machine_id: str,
        path: str,
        data: FileData,
        *,
        content_length: Optional[int] = None,
        timeout: Optional[float] = None,
    ) -> None:
        """Writes a file in the machine (``home/...`` or ``work/...``), making the folders on the way, streamed
        with its length: ``data`` is bytes, a ``pathlib.Path`` to a file here, or a file object opened in binary
        mode (one that cannot seek needs ``content_length``). At most 5 GiB a call."""
        body = _file_body(data, content_length)
        self._client._send(
            "PUT",
            "/v1/machines/{}/files".format(_id(machine_id, "machine_id")),
            query=[("path", path)],
            body=body,
            timeout=timeout,
            buffer=True,
        )

    def _act(self, machine_id: str, action: str, holds: float, timeout: Optional[float] = None) -> Machine:
        data, info = self._client._json(
            "POST",
            "/v1/machines/{}/{}".format(_id(machine_id, "machine_id"), action),
            timeout=timeout if timeout is not None else self._client._held(holds),
        )
        return _answered(Machine.from_dict(data or {}), info)

    def _ready_timeout(self, wait_s: Optional[float], timeout: Optional[float]) -> float:
        if timeout is not None:
            return timeout
        return self._client._held((60.0 if wait_s is None else wait_s) + _HOLDS_READY)


def _save(client: "Wheelmachine", answer: Answer, dest: str, mode: int = 0o666) -> int:
    """Streams an answer into a file beside `dest`, which takes `dest`'s name once the whole file is in. A new file is
    made with `mode` (as the umask leaves it): readable by everyone by default, as a copy usually is."""
    folder = os.path.dirname(os.path.abspath(dest))
    part = os.path.join(folder, ".{}.{}.part".format(os.path.basename(dest), uuid.uuid4().hex[:12]))
    try:
        fd = os.open(part, os.O_WRONLY | os.O_CREAT | os.O_EXCL | getattr(os, "O_BINARY", 0), mode)
    except BaseException:
        answer.close()
        raise
    try:
        with os.fdopen(fd, "wb") as f:
            n = client._drain(answer, f)
        os.replace(part, dest)
        return n
    except BaseException:
        try:
            os.unlink(part)
        except OSError:
            pass
        raise


class Ports(_Resource):
    """``client.ports``: a machine's ports, each at a web address of its own, private unless opened public."""

    def open(self, machine_id: str, port: int, *, public: bool = False) -> Port:
        """Opens a port at a web address of its own (``url``), for the program listening on it in the machine.
        Private unless ``public``: only a call carrying a key that can see the machine (``Authorization: Bearer
        ...``, which never reaches the program) and a browser that opened a ``link()`` get in; anyone else is
        answered 401. A port open already is made public or private as asked (``last_response.status`` 200, not
        201), so a call that lost its connection is sent again. The few ports the machine itself uses cannot be
        opened, and a machine has at most 20 open."""
        if not isinstance(public, bool):
            raise TypeError("public is True or False")
        payload: Dict[str, Any] = {"port": _port(port)}
        if public:
            payload["public"] = True
        data, info = self._client._json(
            "POST", "/v1/machines/{}/ports".format(_id(machine_id, "machine_id")), payload=payload, repeatable=True
        )
        return _answered(Port.from_dict(data or {}), info)

    def list(self, machine_id: str) -> List[Port]:
        """The machine's open ports, lowest first."""
        data, _ = self._client._json("GET", "/v1/machines/{}/ports".format(_id(machine_id, "machine_id")))
        return [Port.from_dict(p) for p in _items(data)]

    def close(self, machine_id: str, port: int) -> None:
        """Closes a port's web address: it answers 404 from then on, and links made for it no longer open it.
        Closing a port that is not open is not an error."""
        self._client._json("DELETE", "/v1/machines/{}/ports/{}".format(_id(machine_id, "machine_id"), _port(port)))

    def link(
        self,
        machine_id: str,
        port: int,
        *,
        access_s: Optional[int] = None,
        path: Optional[str] = None,
    ) -> PortLink:
        """A link that lets one browser into a private address. It opens once, within five minutes; the browser
        that opens it may reach the address for ``access_s`` seconds (60 to 3600, 1800 by default) and lands on
        ``path`` (``/`` by default; a query may follow it). Its ``url`` is in this answer only: give it to the one
        who should open it, at once. Each call makes a new link, so a call that may have reached the API is never
        sent again, not even one refused for a moment; only one that could not go out at all is."""
        data, info = self._client._json(
            "POST",
            "/v1/machines/{}/ports/{}/link".format(_id(machine_id, "machine_id"), _port(port)),
            payload=_given(access_s=access_s, path=path) or None,
            once=True,
        )
        return _answered(PortLink.from_dict(data or {}), info)


#: What stays on this computer, wherever it is in the folder and in any case: a file or a folder of one of these names, or
#: a name beginning or ending so. Another copy of the code's history and what its build makes again, and keys, tokens and
#: a person's settings: a deployment's secrets are given by name. ``wm`` and the dashboard's packer hold the same lists.
_DEPLOY_LEFT_OUT_NAMES = frozenset({
    ".aws", ".azure", ".bash_history", ".boto", ".cache", ".config", ".docker", ".dockercfg", ".gcloud", ".git",
    ".git-credentials", ".gitconfig", ".gnupg", ".hg", ".htpasswd", ".kube", ".local", ".my.cnf", ".mysql_history", ".netrc",
    ".node_repl_history", ".npmrc", ".pgpass", ".psql_history", ".pypirc", ".python_history", ".s3cfg", ".ssh", ".svn", ".terraform",
    ".vault-token", ".venv", ".wheelmachine", ".zsh_history", "__pycache__", "_netrc", "credentials.json", "credentials.toml",
    "node_modules", "secrets.json", "secrets.toml", "secrets.yaml", "secrets.yml", "service-account.json", "serviceaccountkey.json", "terraform.tfvars", "venv",
})
_DEPLOY_LEFT_OUT_PREFIXES = (".env", "id_dsa", "id_ecdsa", "id_ed25519", "id_rsa")
_DEPLOY_LEFT_OUT_SUFFIXES = (".env", ".jks", ".kdbx", ".key", ".keystore", ".p12", ".pem", ".pfx", ".ppk", ".tfstate", ".tfstate.backup", ".tfvars")
#: As much as the API takes of a deployment's files: a folder over them is told so before anything is sent.
_DEPLOY_FILES_MOST = 20_000
_DEPLOY_FILE_MOST = 100_000_000
_DEPLOY_ALL_MOST = 500_000_000
_DEPLOY_PATH_MOST = 255
_DEPLOY_DEPTH_MOST = 32
#: The most of a .gitignore read: one longer is no list of paths a person wrote.
_DEPLOY_IGNORE_MOST = 1 << 20
#: How often a run getting ready to run the app is looked at, before its files are sent.
_DEPLOY_FILES_POLL_S = 2.0
#: The files at a folder's top that say how it builds and starts, as the API reads them by name - an app of one file's
#: program, and Bun's and Deno's names, among them; those whose contents it reads (Deno's config among them), up to 64 KiB
#: each, in the order of their names while they still fit within _DEPLOY_DETECT_WORDS_MOST as JSON writes them: under what
#: the API takes of the call, with room for the rest. The rest it needs only to know are there. The API reads by the same
#: lists, and tests hold the two alike.
_DEPLOY_DETECT_NAMES = (
    "package.json",
    "package-lock.json",
    "pnpm-lock.yaml",
    "yarn.lock",
    "requirements.txt",
    "pyproject.toml",
    "uv.lock",
    "Pipfile",
    "manage.py",
    "main.py",
    "app.py",
    "Procfile",
    "go.mod",
    "Cargo.toml",
    "index.html",
    "Dockerfile",
    "start.sh",
    "run.sh",
    "next.config.js",
    "next.config.mjs",
    "next.config.ts",
    "server.ts",
    "server.js",
    "server.mjs",
    "index.ts",
    "index.js",
    "index.mjs",
    "main.ts",
    "main.js",
    "main.mjs",
    "app.ts",
    "app.js",
    "app.mjs",
    "bun.lock",
    "bun.lockb",
    "bunfig.toml",
    "deno.json",
    "deno.jsonc",
    "deno.lock",
)
_DEPLOY_DETECT_READ = frozenset(
    {
        "package.json",
        "requirements.txt",
        "pyproject.toml",
        "Pipfile",
        "manage.py",
        "main.py",
        "app.py",
        "Procfile",
        "go.mod",
        "Cargo.toml",
        "Dockerfile",
        "start.sh",
        "run.sh",
        "next.config.js",
        "next.config.mjs",
        "next.config.ts",
        "server.ts",
        "server.js",
        "server.mjs",
        "index.ts",
        "index.js",
        "index.mjs",
        "main.ts",
        "main.js",
        "main.mjs",
        "app.ts",
        "app.js",
        "app.mjs",
        "deno.json",
        "deno.jsonc",
    }
)
_DEPLOY_DETECT_MOST = 64 << 10
_DEPLOY_DETECT_WORDS_MOST = 768 << 10


def _name_left_out(name: str) -> bool:
    """Whether a file or a folder of this name stays here, whatever else is said."""
    low = name.lower()
    return low in _DEPLOY_LEFT_OUT_NAMES or low.startswith(_DEPLOY_LEFT_OUT_PREFIXES) or low.endswith(_DEPLOY_LEFT_OUT_SUFFIXES)


class _IgnoreRule:
    """One line of a .gitignore."""

    __slots__ = ("base", "segments", "anchored", "negate", "dir_only")

    def __init__(self, base: str, segments: List[str], anchored: bool, negate: bool, dir_only: bool) -> None:
        self.base = base
        self.segments = segments
        self.anchored = anchored
        self.negate = negate
        self.dir_only = dir_only


def _parse_ignore(base: str, text: str) -> List[_IgnoreRule]:
    """The lines of a .gitignore read in the folder ``base`` ("", or ending in a slash), as git reads them: the last line
    that matches a path says whether it stays, so that a folder's own .gitignore, read after those above it, has the last
    word; a line beginning ! takes a path back. A path in a folder that stays is never looked at, so nothing in it can be
    taken back, as in git. ``wm`` and the dashboard read them the same way, and the three share their test's cases."""
    rules: List[_IgnoreRule] = []
    for line in text.split("\n"):
        if line.endswith("\r"):
            line = line[:-1]
        while line.endswith(" ") and not line.endswith("\\ "):
            line = line[:-1]
        if not line or line[0] == "#":
            continue
        negate = line[0] == "!"
        if negate:
            line = line[1:]
        elif line.startswith(("\\!", "\\#")):
            line = line[1:]
        dir_only = line.endswith("/")
        line = line.rstrip("/")
        if not line:
            continue
        segments: List[str] = []
        for part in line.lstrip("/").split("/"):
            # (a run of ** is one)
            if part != "**" or not segments or segments[-1] != "**":
                segments.append(part)
        rules.append(_IgnoreRule(base, segments, "/" in line, negate, dir_only))
    return rules


def _ignored_by(rules: Sequence[_IgnoreRule], path: str, is_dir: bool) -> bool:
    """Whether the rules leave out a path in the folder (with slashes, and no slash at its end)."""
    out = False
    for r in rules:
        if (r.dir_only and not is_dir) or not path.startswith(r.base):
            continue
        rest = path[len(r.base):]
        found = _ignore_segments(r.segments, rest.split("/")) if r.anchored else _ignore_name(r.segments[0], rest[rest.rfind("/") + 1:])
        if found:
            out = not r.negate
    return out


def _ignore_segments(pattern: Sequence[str], path: Sequence[str]) -> bool:
    """Whether a pattern's segments match a path's: ** stands for any number of folders, and at the end for all that is
    inside (one thing at least). Worked a segment at a time, so that no .gitignore can make it take long."""
    can = [False] * (len(path) + 1)
    can[0] = True
    for i, p in enumerate(pattern):
        following = [False] * (len(path) + 1)
        if p == "**":
            seen = False
            for j in range(len(following)):
                following[j] = seen or (can[j] and i < len(pattern) - 1)
                seen = seen or can[j]
        else:
            for j in range(1, len(following)):
                following[j] = can[j - 1] and _ignore_name(p, path[j - 1])
        can = following
    return can[len(path)]


def _ignore_name(pattern: str, name: str) -> bool:
    """Whether one name matches a pattern's segment: * for any characters, ? for one, [a-z] for one of those, \\ for the
    character after it as it is. Never goes back further than the last *, so that no pattern can make it take long."""
    pi = ni = mark = 0
    star = -1
    while ni < len(name):
        if pi < len(pattern) and pattern[pi] == "*":
            star, mark = pi, ni
            pi += 1
            continue
        if pi < len(pattern):
            ok, following = _ignore_char(pattern, pi, name[ni])
            if ok:
                pi, ni = following, ni + 1
                continue
        if star < 0:
            return False
        mark += 1
        pi, ni = star + 1, mark
    while pi < len(pattern) and pattern[pi] == "*":
        pi += 1
    return pi == len(pattern)


def _ignore_char(p: str, at: int, c: str) -> Tuple[bool, int]:
    """Whether a character matches what the pattern holds at this place, and the place after that."""
    if p[at] == "?":
        return True, at + 1
    if p[at] == "\\" and at + 1 < len(p):
        return p[at + 1] == c, at + 2
    if p[at] == "[":
        i = at + 1
        negate = i < len(p) and p[i] in "!^"
        if negate:
            i += 1
        found = False
        first = True
        while i < len(p) and (first or p[i] != "]"):
            first = False
            lo = p[i]
            if lo == "\\" and i + 1 < len(p):
                i += 1
                lo = p[i]
            hi = lo
            if i + 2 < len(p) and p[i + 1] == "-" and p[i + 2] != "]":
                i += 2
                hi = p[i]
                if hi == "\\" and i + 1 < len(p):
                    i += 1
                    hi = p[i]
            found = found or lo <= c <= hi
            i += 1
        if i < len(p):
            return found != negate, i + 1
        # (no end to it: the [ is itself)
    return p[at] == c, at + 1


class _FolderRules:
    """What of a folder stays here, as its rules are read on the way in."""

    def __init__(self, root: str, exclude: Optional[Sequence[str]], gitignore: bool) -> None:
        self.root = root
        self.gitignore = gitignore
        self.ignore: List[_IgnoreRule] = []
        self.exclude: List[_IgnoreRule] = []
        for pattern in exclude or ():
            self.exclude.extend(_parse_ignore("", pattern[2:] if pattern.startswith("./") else pattern))

    def enter(self, name: str) -> None:
        """Reads a folder's .gitignore, as it is gone into: ``name`` is its path in the folder sent, "" for its top. One
        that is a link is not read: it could be anything."""
        if not self.gitignore:
            return
        base = name + "/" if name else ""
        path = os.path.join(self.root, base.replace("/", os.sep), ".gitignore")
        try:
            found = os.lstat(path)
            if stat.S_ISREG(found.st_mode) and found.st_size <= _DEPLOY_IGNORE_MOST:
                self.ignore.extend(_parse_ignore(base, _read_regular(path, found, _DEPLOY_IGNORE_MOST)))
        except OSError:
            pass

    def left_out(self, name: str, is_dir: bool) -> bool:
        """Whether a file or a folder stays here, by its path in the folder sent."""
        return _name_left_out(name[name.rfind("/") + 1:]) or _ignored_by(self.exclude, name, is_dir) or _ignored_by(self.ignore, name, is_dir)


def _read_regular(path: str, seen: os.stat_result, most: int) -> str:
    """A file read whole, up to ``most`` bytes, if it is still the regular file that was looked at: not one put in its
    place, or a link to somewhere else."""
    with _open_regular(path, seen) as f:
        return f.read(most).decode("utf-8", "replace")


def _open_regular(path: str, seen: os.stat_result) -> BinaryIO:
    f = open(path, "rb")
    now = os.fstat(f.fileno())
    if not stat.S_ISREG(now.st_mode) or not os.path.samestat(seen, now):
        f.close()
        raise OSError("{} changed while it was being read".format(path))
    return f


def _is_inside(folder: str, path: str) -> bool:
    """Whether ``path`` is ``folder``, or inside it."""
    try:
        rel = os.path.relpath(path, folder)
    except ValueError:  # (another drive)
        return False
    return rel != ".." and not rel.startswith(".." + os.sep)


def _settings_folder() -> str:
    """The folder ``wm`` keeps its settings in, with its API key: $XDG_CONFIG_HOME/wheelmachine, else ~/.config/wheelmachine."""
    config = os.environ.get("XDG_CONFIG_HOME", "")
    if not config or not os.path.isabs(config):
        config = os.path.join(os.path.expanduser("~"), ".config")
    return os.path.join(config, "wheelmachine")


def _folder_to_send(folder: "os.PathLike[str] | str") -> str:
    """The folder, as it really is, or an error saying why it must not be sent whole: the home folder and anything above it,
    which hold everything a person has, and a folder that is, or is inside, one of the names that stay here, or that holds
    ``wm``'s settings."""
    root = os.path.realpath(os.fspath(folder))
    if not os.path.isdir(root):
        raise ValueError("{} is not a folder".format(os.fspath(folder)))
    home = os.path.realpath(os.path.expanduser("~"))
    if _is_inside(root, home):
        raise ValueError("{} holds your home folder, with all you keep there: say which folder of it to send".format(root))
    for step in root.replace(os.sep, "/").split("/"):
        if step and _name_left_out(step):
            raise ValueError("{} is in {}, which stays on this computer".format(root, step))
    settings = os.path.realpath(_settings_folder())
    if _is_inside(root, settings) or _is_inside(settings, root):
        raise ValueError("{} holds wm's settings, with its API key: say another folder".format(root))
    return root


def _walk_folder(root: str, rules: _FolderRules) -> Iterator[Tuple[str, str, bool, os.stat_result]]:
    """What goes of a folder and what stays, a path at a time, the way down sorted: (kind, path in the folder, whether it
    is a folder, what it is). ``kind`` is "goes" or "stays". What cannot be read is an error, not something left behind."""
    rules.enter("")
    stack = [""]
    while stack:
        at = stack.pop()
        with os.scandir(os.path.join(root, at.replace("/", os.sep))) as listing:
            entries = sorted(listing, key=lambda e: e.name)
        below: List[str] = []
        for entry in entries:
            name = at + entry.name
            found = entry.stat(follow_symlinks=False)
            is_dir = stat.S_ISDIR(found.st_mode)
            if rules.left_out(name, is_dir):
                yield "stays", name + "/" if is_dir else name, is_dir, found
                continue
            if not is_dir and not stat.S_ISREG(found.st_mode):
                yield "stays", name, False, found
                continue
            if is_dir:
                rules.enter(name)
                below.append(name + "/")
            yield "goes", name, is_dir, found
        stack.extend(reversed(below))


class _PackedFolder:
    """What goes of a folder and what stays."""

    __slots__ = ("files", "bytes", "paths", "left_out")

    def __init__(self) -> None:
        self.files = 0
        self.bytes = 0
        self.paths: List[str] = []
        self.left_out: List[str] = []


def _checked_path(name: str) -> None:
    """A path the API takes: told here, before anything is sent."""
    if any(ord(c) < 0x20 or ord(c) == 0x7f or c == "\\" for c in name):
        raise ValueError("{!r}: a path has no control characters and no backslashes".format(name))
    if len(os.fsencode(name)) > _DEPLOY_PATH_MOST:
        raise ValueError("{}: a path is at most {} bytes".format(name, _DEPLOY_PATH_MOST))
    if name.count("/") >= _DEPLOY_DEPTH_MOST:
        raise ValueError("{}: at most {} folders deep".format(name, _DEPLOY_DEPTH_MOST))


def _pack_folder(folder: "os.PathLike[str] | str", into: Optional[BinaryIO], exclude: Optional[Sequence[str]] = None, gitignore: bool = True) -> _PackedFolder:
    """A folder as a gzipped tar archive, written to ``into`` (None: only what would go is found out)."""
    root = _folder_to_send(folder)
    out = _PackedFolder()
    rules = _FolderRules(root, exclude, gitignore)
    archive = tarfile.open(fileobj=into, mode="w:gz", format=tarfile.PAX_FORMAT) if into is not None else None
    try:
        for kind, name, is_dir, found in _walk_folder(root, rules):
            if kind == "stays":
                out.left_out.append(name)
                continue
            _checked_path(name)
            if is_dir:
                if archive is not None:
                    archive.addfile(_tar_entry(name + "/", found, tarfile.DIRTYPE))
                continue
            out.files += 1
            if out.files > _DEPLOY_FILES_MOST:
                raise ValueError("at most {} files can be sent: use a repository, or send less".format(_DEPLOY_FILES_MOST))
            if found.st_size > _DEPLOY_FILE_MOST:
                raise ValueError("{}: a file is at most 100 MB".format(name))
            out.bytes += found.st_size
            if out.bytes > _DEPLOY_ALL_MOST:
                raise ValueError("at most 500 MB can be sent: use a repository, or send less")
            out.paths.append(name)
            if archive is not None:
                with _open_regular(os.path.join(root, name.replace("/", os.sep)), found) as f:
                    archive.addfile(_tar_entry(name, found, tarfile.REGTYPE), f)
    finally:
        if archive is not None:
            archive.close()
    if out.files == 0:
        raise ValueError("{} has no files to send".format(root))
    out.paths.sort()
    out.left_out.sort()
    return out


def _tar_entry(name: str, found: os.stat_result, kind: bytes) -> tarfile.TarInfo:
    entry = tarfile.TarInfo(name)
    entry.type = kind
    entry.mtime = int(found.st_mtime)
    entry.mode = 0o755 if kind == tarfile.DIRTYPE or found.st_mode & 0o111 else 0o644
    entry.size = found.st_size if kind == tarfile.REGTYPE else 0
    return entry


class DeployActivityPages(PageIterator[DeployEvent]):
    """Deploy's activity, page after page as it is iterated, and ``waiting``: the agents' calls waiting that you may
    decide, as its first page says them."""

    def __init__(self, fetch: Callable[[Optional[str]], Tuple[List[DeployEvent], Optional[str], List[MachineRequest]]]) -> None:
        def page(after: Optional[str]) -> Tuple[List[DeployEvent], Optional[str]]:
            items, nxt, waiting = fetch(after)
            if after is None:
                self._waiting = waiting
            return items, nxt

        super().__init__(page)
        self._waiting: Optional[List[MachineRequest]] = None

    @property
    def waiting(self) -> List[MachineRequest]:
        """The agents' calls on Deploy waiting that you may decide, signed in to the dashboard, the newest first: at most
        20, and none to a key. The first page is asked for here when it is not yet."""
        if self._waiting is None:
            items, after = self._fetch(None)
            self._done, self._after = after is None, after
            self._items.extend(items)
        return list(self._waiting or [])


class Deployments(_Resource):
    """``client.deployments``: apps put on the internet from a repository on GitHub, GitLab or Bitbucket, the https
    address of a public one, or files, each at a public address. A call that changes something raises WaitingForApproval
    where an agent's call waits for a person's OK under its account's rules (``rules()``)."""

    def create(
        self,
        *,
        start: Optional[str] = None,
        port: Optional[int] = None,
        repo: Optional[str] = None,
        connection: Optional[str] = None,
        url: Optional[str] = None,
        upload: bool = False,
        template: Optional[str] = None,
        name: Optional[str] = None,
        project: Optional[str] = None,
        branch: Optional[str] = None,
        build: Optional[str] = None,
        before_start: Optional[str] = None,
        cpus: Optional[int] = None,
        size: Optional[str] = None,
        type: Optional[str] = None,
        region: Optional[str] = None,
        secrets: Optional[Sequence[str]] = None,
        variables: Optional[Mapping[str, str]] = None,
        database: Optional[str] = None,
        keep_awake: Optional[bool] = None,
        idle_after_s: Optional[int] = None,
        push_deploys: Optional[bool] = None,
        watch: Optional[Sequence[str]] = None,
        previews: Optional[bool] = None,
        previews_get_secrets: Optional[bool] = None,
        runs_as: Optional[str] = None,
        schedule: Optional[str] = None,
        time_limit_s: Optional[int] = None,
        health_timeout_s: Optional[int] = None,
        reach: Optional[Union[str, Sequence[str], DeployReach]] = None,
        disk: Optional[Union[bool, Mapping[str, Any]]] = None,
        idempotency_key: Optional[str] = None,
        image: Optional[str] = None,
        username: Optional[str] = None,
        password_secret: Optional[str] = None,
        dockerfile: Optional[str] = None,
        upload_limit_mb: Optional[int] = None,
    ) -> Deployment:
        """Makes a deployment and begins its first run, which goes on after this answer: ``wait()`` follows it. Its code
        comes from a repository of one of your connections (``connection`` and ``repo``), a public repository's https
        address (``url``), files (``upload=True``, then ``send_folder()`` or ``send_files()``), or a template of one service
        (``template``, an id from ``templates()``), whose files are sent for you - one of several services makes a project:
        ``create_project(template=...)`` - or it is an image ready in a registry (``image``, such as ``ghcr.io/acme/api:1.4``;
        a private one with ``username`` and ``password_secret``, the secret that holds its token, by name). ``dockerfile``
        builds code from the Dockerfile at that path in it. Both are refused while ``deploy_images`` in
        ``client.sizes()`` is not open. ``start`` is what starts it, with its port in ``$PORT`` and
        ``HOST`` as 0.0.0.0, and ``port`` the port it listens on: both are needed but for a template, which says them - and
        its build and its name - where they are left out, and for an image or code built from its Dockerfile, which runs its
        image's own command on the port its image says; ``detect()`` suggests them. ``before_start`` is a command run once
        before each new version starts, such as a migration: in that version's folder, with its variables and secrets, while
        the live one goes on serving; one that fails, or runs past 30 minutes, starts nothing of that version. A rollback, a
        restart and a preview never run it. ``secrets`` names the account's secrets it gets; ``variables`` gives it variables of
        its own, each a plain value by its name, such as ``{"LOG_LEVEL": "debug"}``: its first build and its first start have
        them. A name goes in one of the two. ``database`` links it to a database of the account, by its name or its id: its
        build and every start have the database's address as ``SUPABASE_URL`` and its public key as ``SUPABASE_ANON_KEY`` and
        ``SUPABASE_PUBLISHABLE_KEY``, each also with ``NEXT_PUBLIC_`` and ``VITE_`` in front, for an app with supabase-js - a
        name given in ``variables`` or ``secrets`` keeping its own. A repository of a
        connection is deployed again on each push to its branch unless ``push_deploys=False`` - with ``watch``, only on a push
        that changes a file one of those patterns matches, such as ``["api/**", "!**/*.md"]`` (``Deployment.watch``);
        ``previews=True`` gives each pull request into its branch on GitHub or Bitbucket a preview of its own. ``size`` is its
        size by its ID, one ``client.sizes().deploy`` says is ``available``, such as ``standard-2x-512mb`` or
        ``ultra-6x-12gb``; or ``cpus`` says one of Ultra's, 1, 2, 4, 6 or 8 with 2 GB of memory each; or ``type``, one of its
        team's types, sets it. Say one of the three, or none for the smallest size that fits what it is - Standard CPU 2X · 512 MB
        for most; ``detect()`` says it as ``size``. It is charged
        by the second while it runs, as its size is priced: an app runs all the time unless ``keep_awake=False``, when it sleeps
        once nobody has visited for 30 minutes - or for ``idle_after_s`` seconds, from 300 (5 minutes) to 86400 (a day) - and its
        app is quiet, and its next visit wakes it. Its builds are free until the
        first version is live, up to 3 hours a day for the account; after that, new versions build beside the live one.
        ``runs_as`` is chosen now for good: ``app`` (None too) listens on ``port``;
        ``worker`` runs ``start`` all the time, with no address or port; ``job`` runs it on ``schedule`` - five fields as
        cron reads them, in UTC, at least 5 minutes apart; None for by hand alone (``run_job()``) - each run stopped at
        ``time_limit_s`` seconds (60 to 86400; an hour when left out), sleeping between its runs. A worker or a job of an
        image, or of code built from its Dockerfile, runs its image's own command unless ``start`` says another.
        ``health_timeout_s``, from 10 to 900, is how many seconds a new version of an app has to answer its health check with a
        2xx or 3xx before it goes live; a run whose version does not fails, and the live one goes on. None or 0 for none,
        which takes any answer within two minutes. ``reach``
        is what it can reach of the internet: ``"everything"`` (None too), ``"nothing"`` outside, or a list of names -
        ``api.example.com``, ``*.stripe.com`` for every name under one, or a public IPv4 address or range for other ports
        than 80 and 443; its builds still fetch their packages. One run from an image, or built from its Dockerfile,
        reaches everything for now. ``disk`` gives it a disk that keeps its files through every deploy, as ``set_disk()``
        does: True for one at /data of 5 GB, or ``{"path": "/var/lib/mysql", "size_gb": 2}``. ``upload_limit_mb`` is the most
        a request to its address may carry, from 1 to 512 MB: a larger one is answered 413, and one that says its size never
        reaches its app; left out, or 0, any request up to 512 MB is passed on. A retry after a lost connection never makes
        two."""
        if runs_as is not None and runs_as not in ("app", "worker", "job"):
            raise ValueError("runs_as is app, worker or job")
        plan = _plan_of(size, cpus, type)
        source = _given(
            connection=connection,
            repo=repo,
            url=url,
            upload=True if upload else None,
            image=image,
            username=username,
            password_secret=password_secret,
        )
        payload = _given(
            name=name,
            project=project,
            source=source or None,
            template=template,
            branch=branch,
            build=build,
            dockerfile=dockerfile,
            start=start,
            before_start=before_start,
            port=_image_port(port, image is not None or dockerfile is not None) if port is not None else None,
            cpus=cpus,
            plan=plan,
            type=type,
            region=region,
            secrets=_names(secrets) if secrets is not None else None,
            variables=(_variables(variables) or None) if variables is not None else None,
            database=database,
            keep_awake=keep_awake,
            idle_after_s=_idle_after(idle_after_s) if idle_after_s is not None else None,
            push_deploys=push_deploys,
            watch=_watch(watch) if watch is not None else None,
            previews=previews,
            previews_get_secrets=previews_get_secrets,
            runs_as=runs_as,
            schedule=schedule,
            time_limit_s=time_limit_s,
            health_timeout_s=health_timeout_s or None,
            reach=_reach(reach) if reach is not None else None,
            disk=_disk(disk) if disk is not None else None,
            upload_limit_mb=_upload_limit(upload_limit_mb) if upload_limit_mb is not None else None,
        )
        data, info = self._client._json("POST", "/v1/deployments", payload=payload, idempotency_key=_key(idempotency_key))
        _held(data, info)
        return _answered(Deployment.from_dict(data or {}), info)

    def list(self, *, project: Optional[str] = None) -> List[Deployment]:
        """The deployments you see, the newest first, each with its current or last run."""
        data, _ = self._client._json("GET", "/v1/deployments", query=[("project", project)] if project else None)
        return [Deployment.from_dict(d) for d in _items(data)]

    def get(self, deployment_id: str) -> Deployment:
        data, info = self._client._json("GET", "/v1/deployments/" + _id(deployment_id, "deployment_id"))
        return _answered(Deployment.from_dict(data or {}), info)

    def projects(self) -> List[DeployProject]:
        """Your deploy projects, the newest first: each app you deploy, its deployments its services - with its Production's
        state and address, its last deploy and what it came to this month."""
        data, _ = self._client._json("GET", "/v1/deploy/projects")
        return [DeployProject.from_dict(p) for p in _items(data)]

    def project(self, project_id: str) -> DeployProject:
        """One deploy project, with its environments, its deployments, the instances they have now and its settings."""
        data, info = self._client._json("GET", "/v1/deploy/projects/" + _id(project_id, "project_id"))
        return _answered(DeployProject.from_dict(data or {}), info)

    def create_project(
        self,
        name: str,
        *,
        place: Optional[str] = None,
        project: Optional[str] = None,
        template: Optional[str] = None,
        blocks: Optional[Sequence[Mapping[str, Any]]] = None,
        idempotency_key: Optional[str] = None,
    ) -> DeployProject:
        """Makes a deploy project, in its Production environment, and gives it its name's address at once:
        ``https://<name>.run.wheelmachine.ai`` where that is free, else the name with four letters or digits after it
        (``check_name()`` says which beforehand). ``name`` is small letters, digits and single dashes, at most 40; ``place``
        is where its deployments run (``client.regions()`` lists the places), set once; ``project`` is its team. Without
        ``template`` it is empty, and stays so until ``add_service()`` or ``delete_project()``. With ``template``, an id from
        ``templates()``, it is made with the template's services, each deployed at once, each counted as one of your
        deployments, and each given the variables that wire it to the others, such as ``API_URL`` as ``${{api.ADDRESS}}``:
        the one way to deploy a template of several services. With ``blocks`` instead, it is made of up to five blocks, one of
        each kind, each ``{"kind": "frontend", "template": "nextjs"}`` - ``kind`` ``frontend``, ``backend``, ``worker``, ``job``
        or ``database`` (which opens later), ``template`` one whose ``block`` is that kind, or left out for an empty block that
        waits for its code (``state`` ``waiting_for_code``, then ``send_folder()``), ``name`` its service's (``web``, ``api``,
        ``worker`` or ``job`` by its kind), and for an app from a template ``instances``, 1 to 10, the others added once its
        first version is live. Each is wired to the others by their addresses: ``API_URL`` as ``${{api.ADDRESS}}`` for the
        frontend, the worker and the job, ``WEB_ORIGIN`` as ``${{web.ADDRESS}}`` for the backend. A retry after a lost
        connection never makes two."""
        payload = _given(name=name, place=place, project=project, template=template)
        if blocks is not None:
            payload["blocks"] = [dict(b) for b in blocks]
        data, info = self._client._json("POST", "/v1/deploy/projects", payload=payload, idempotency_key=_key(idempotency_key))
        _held(data, info)
        return _answered(DeployProject.from_dict(data or {}), info)

    def put_on_github(
        self,
        project_id: str,
        *,
        connection: Optional[str] = None,
        name: Optional[str] = None,
        private: Optional[bool] = None,
        idempotency_key: Optional[str] = None,
    ) -> DeployProject:
        """Puts a deploy project on GitHub: a repository made for it in the GitHub account its connection is installed on -
        ``connection``, one of ``client.code()``'s, where the account has several - named ``name`` (the project's when left
        out), private unless ``private`` is false, with a folder for each of its services (``web/``, ``api/``, ...): a service
        from a template gets the template's files there, any other a ``README.md`` saying its code goes there. Each service then
        deploys from its folder, and a push to it deploys it; one waiting for its code says so in ``needs``. Where the app on
        GitHub sees only the repositories chosen for it, and not the new one, it is refused saying to add it there: called again
        once it is, it carries on in the repository it made. A repository of that name that is there already is never used.
        Only the person who deployed the project's services does it, and in an organisation only as an owner, an admin or a
        full manager of its team. The key needs ``cloud:projects:write`` as well; a full manager does it signed in to the dashboard instead.
        Refused until it opens (``deploy_github`` in ``client.sizes()``)."""
        payload = _given(connection=connection, name=name, private=private)
        data, info = self._client._json(
            "POST", "/v1/deploy/projects/{}/github".format(_id(project_id, "project_id")), payload=payload, idempotency_key=_key(idempotency_key)
        )
        _held(data, info)
        return _answered(DeployProject.from_dict(data or {}), info)

    def add_service(
        self,
        project_id: str,
        *,
        start: Optional[str] = None,
        port: Optional[int] = None,
        repo: Optional[str] = None,
        connection: Optional[str] = None,
        url: Optional[str] = None,
        upload: bool = False,
        template: Optional[str] = None,
        name: Optional[str] = None,
        kind: Optional[str] = None,
        image: Optional[str] = None,
        username: Optional[str] = None,
        password_secret: Optional[str] = None,
        root: Optional[str] = None,
        branch: Optional[str] = None,
        build: Optional[str] = None,
        dockerfile: Optional[str] = None,
        before_start: Optional[str] = None,
        cpus: Optional[int] = None,
        size: Optional[str] = None,
        type: Optional[str] = None,
        region: Optional[str] = None,
        secrets: Optional[Sequence[str]] = None,
        variables: Optional[Mapping[str, str]] = None,
        database: Optional[str] = None,
        keep_awake: Optional[bool] = None,
        idle_after_s: Optional[int] = None,
        health_path: Optional[str] = None,
        health_timeout_s: Optional[int] = None,
        push_deploys: Optional[bool] = None,
        watch: Optional[Sequence[str]] = None,
        previews: Optional[bool] = None,
        previews_get_secrets: Optional[bool] = None,
        schedule: Optional[str] = None,
        time_limit_s: Optional[int] = None,
        environment: Optional[str] = None,
        reach: Optional[Union[str, Sequence[str], DeployReach]] = None,
        disk: Optional[Union[bool, Mapping[str, Any]]] = None,
        idempotency_key: Optional[str] = None,
        upload_limit_mb: Optional[int] = None,
    ) -> Deployment:
        """Adds a service to a deploy project: it takes what ``create()`` takes but ``project``, and it runs in its project's
        team and place. Its code comes from a repository and its branch - with ``root``, one folder of it, such as
        ``apps/web``, for a repository of several apps - from files (``upload=True``), or from a template of one
        service; or it is an image ready in a registry (``image``, a private one with ``username`` and ``password_secret``), or
        code built from its Dockerfile (``dockerfile``), as ``create()`` takes them: it runs its image's own command on the port
        its image says, where ``start`` and ``port`` are left out. It joins the project's Production. Where Production has no
        service yet, it is deployed at once, as ``create()`` deploys one. Where it has, the service waits for Deploy: its
        ``state`` is ``waiting_for_deploy``, and a change of kind ``add`` waits in ``changes()``. Nothing of it runs, and
        nothing is charged, until ``apply()``; ``discard()`` of that change deletes it. A service of files gets its files once
        Deploy has begun its first run. No two services of a project have the same name, since a variable names another service
        by it (``${{api.ADDRESS}}``). ``kind`` says how it runs, as ``create()``'s ``runs_as`` does: ``app`` (the default),
        ``worker`` or ``job``, a job with its ``schedule`` and ``time_limit_s``; a template says its own. The first app of
        Production is reached at its project's address, every other app at its own name and its project's,
        ``https://api-shop.run.wheelmachine.ai``; a worker or a job has no address. ``reach`` is what it can reach of the
        internet, as ``create()`` takes it: its own, whatever the project's other services reach - everything, for now, for one
        run from an image. ``disk`` is a disk of its own, and ``upload_limit_mb`` the most a request to it may carry, as
        ``create()`` takes them, ``watch`` its watch paths, from its folder (``root``), ``before_start`` its command
        before each new version starts, its ``variables`` and ``database``, its size - ``size``, ``cpus`` or ``type`` - and how
        long one that sleeps when idle waits before it sleeps (``idle_after_s``), as ``create()`` takes them: its variables are its
        own at once, not a change that waits. A retry after a lost connection never makes two."""
        plan = _plan_of(size, cpus, type)
        source = _given(
            connection=connection,
            repo=repo,
            url=url,
            upload=True if upload else None,
            image=image,
            username=username,
            password_secret=password_secret,
        )
        payload = _given(
            name=name,
            kind=kind,
            source=source or None,
            template=template,
            root=root,
            branch=branch,
            build=build,
            dockerfile=dockerfile,
            start=start,
            before_start=before_start,
            port=_image_port(port, image is not None or dockerfile is not None) if port is not None else None,
            cpus=cpus,
            plan=plan,
            type=type,
            region=region,
            secrets=_names(secrets) if secrets is not None else None,
            variables=(_variables(variables) or None) if variables is not None else None,
            database=database,
            keep_awake=keep_awake,
            idle_after_s=_idle_after(idle_after_s) if idle_after_s is not None else None,
            health_path=health_path,
            health_timeout_s=health_timeout_s or None,
            push_deploys=push_deploys,
            watch=_watch(watch) if watch is not None else None,
            previews=previews,
            previews_get_secrets=previews_get_secrets,
            schedule=schedule,
            time_limit_s=time_limit_s,
            environment=environment,
            reach=_reach(reach) if reach is not None else None,
            disk=_disk(disk) if disk is not None else None,
            upload_limit_mb=_upload_limit(upload_limit_mb) if upload_limit_mb is not None else None,
        )
        path = "/v1/deploy/projects/{}/services".format(_id(project_id, "project_id"))
        data, info = self._client._json("POST", path, payload=payload, idempotency_key=_key(idempotency_key))
        _held(data, info)
        return _answered(Deployment.from_dict(data or {}), info)

    def delete_project(self, project_id: str, *, confirm: Optional[str] = None) -> None:
        """Deletes a deploy project and everything in it: each of its deployments, as ``delete()`` deletes one - with all
        its files - its previews too, and its environments. It cannot be undone. Refused, and nothing deleted, unless you
        may delete each of its deployments - and, where one has a disk, unless ``confirm`` is the project's name."""
        _held(*self._client._json("DELETE", "/v1/deploy/projects/" + _id(project_id, "project_id"),
                                  query=[("confirm", confirm)] if confirm else None))

    def environments(self, project_id: str) -> List[DeployEnvironment]:
        """A deploy project's environments you see, Production first: each copy of it and each pull request's preview, with
        the services of it you see and the address its first app answers at."""
        data, _ = self._client._json("GET", "/v1/deploy/projects/{}/environments".format(_id(project_id, "project_id")))
        return [DeployEnvironment.from_dict(e) for e in _items(data)]

    def environment(self, project_id: str, environment_id: str) -> DeployEnvironment:
        """One environment of a deploy project (``den_...``)."""
        path = "/v1/deploy/projects/{}/environments/{}".format(_id(project_id, "project_id"), _id(environment_id, "environment_id"))
        data, info = self._client._json("GET", path)
        return _answered(DeployEnvironment.from_dict(data or {}), info)

    def create_environment(
        self, project_id: str, name: str, *, from_: Optional[str] = None, idempotency_key: Optional[str] = None
    ) -> DeployEnvironment:
        """Copies a deploy project's Production - or the environment ``from_`` names (``den_...``) - into a new environment,
        made whole: every service of it, with its settings, its plain variables and its secrets by name, deployed at once from
        the version live in the service it copies, nothing fetched or built; ``wait()`` follows each of its ``services``, and
        one with nothing live waits for Deploy. ``name`` is small letters, digits and single dashes, at most 20, such as
        ``staging``. Its first app answers at an address of its own, ``https://staging-shop.run.wheelmachine.ai``; it has no
        domain, and the environment it copies is left as it is. Each service of it is charged as every service is, and it
        counts as one of the copies and previews you have at once. A retry after a lost connection never makes two."""
        path = "/v1/deploy/projects/{}/environments".format(_id(project_id, "project_id"))
        payload = _given(name=name, **{"from": from_})
        data, info = self._client._json("POST", path, payload=payload, idempotency_key=_key(idempotency_key))
        _held(data, info)
        return _answered(DeployEnvironment.from_dict(data or {}), info)

    def delete_environment(self, project_id: str, environment_id: str) -> None:
        """Deletes an environment of a deploy project but its Production - which goes only with ``delete_project()`` - with
        every service of it and all their files: its addresses answer nothing from then on. It cannot be undone. Refused, and
        nothing deleted, unless you may delete each of its services."""
        path = "/v1/deploy/projects/{}/environments/{}".format(_id(project_id, "project_id"), _id(environment_id, "environment_id"))
        _held(*self._client._json("DELETE", path))

    def templates(self) -> List[DeployTemplate]:
        """Every template, in the order to show them: those you can deploy now (``create(template=...)``), each with how it
        builds and starts; those of several services, each with its ``services``, which make a project
        (``create_project(name, template=...)``); and those that open later, each with why."""
        data, _ = self._client._json("GET", "/v1/deploy/templates")
        return [DeployTemplate.from_dict(t) for t in _items(data)]

    def check_name(self, name: str) -> DeployName:
        """Whether a deploy project made now with this name would be reached at it, and if not, why, in words to show as
        they are. It never says whose project has a name."""
        data, info = self._client._json("GET", "/v1/deploy/names/" + _id(name, "name"))
        return _answered(DeployName.from_dict(data or {}), info)

    def changes(self, project_id: str, environment: Optional[str] = None) -> List[DeployChange]:
        """The changes that wait for Deploy in a deploy project, and those being deployed, the oldest first: of one
        environment (``den_...``) alone, if one is given. A command's value shows only to whoever reads the deployment's
        commands."""
        path = "/v1/deploy/projects/{}/changes".format(_id(project_id, "project_id"))
        data, _ = self._client._json("GET", path, query=[("environment", environment)] if environment else None)
        return [DeployChange.from_dict(x) for x in _items(data)]

    def stage(
        self,
        project_id: str,
        deployment_id: str,
        *,
        name: Optional[str] = None,
        branch: Optional[str] = None,
        build: Optional[str] = None,
        start: Optional[str] = None,
        before_start: Optional[str] = None,
        port: Optional[int] = None,
        keep_awake: Optional[bool] = None,
        health_path: Optional[str] = None,
        health_timeout_s: Optional[int] = None,
        push_deploys: Optional[bool] = None,
        watch: Optional[Sequence[str]] = None,
        previews: Optional[bool] = None,
        previews_get_secrets: Optional[bool] = None,
        schedule: Optional[str] = None,
        time_limit_s: Optional[int] = None,
        reach: Optional[Union[str, Sequence[str], DeployReach]] = None,
        remove: Optional[bool] = None,
        confirm: Optional[str] = None,
        upload_limit_mb: Optional[int] = None,
        size: Optional[str] = None,
    ) -> List[DeployChange]:
        """Keeps changes of a deployment of the project to wait for Deploy (``apply()``), rather than make them at once as
        ``update()`` does: the same checks, and the same refusals. Each setting given is a change of its own; one given
        what is live now takes back its change that waits. ``remove=True``, given alone, deletes the deployment at
        Deploy; ``remove=False`` takes that back - for one with a disk, whose files go with it, with its name in ``confirm``.
        ``auto_roll`` and ``idle_after_s`` are not ones: ``update()`` changes them at once. ``health_timeout_s`` is as
        ``update()`` takes it: 0 turns it off; so is ``before_start``: ``""`` for none; and ``size``, which the run Deploy
        starts moves it to. Answers the deployment's changes."""
        payload = _given(
            name=name,
            branch=branch,
            build=build,
            start=start,
            before_start=before_start,
            port=_port(port) if port is not None else None,
            keep_awake=keep_awake,
            health_path=health_path,
            push_deploys=push_deploys,
            watch=_watch(watch) if watch is not None else None,
            previews=previews,
            previews_get_secrets=previews_get_secrets,
            schedule=schedule,
            time_limit_s=time_limit_s,
            reach=_reach(reach) if reach is not None else None,
            remove=remove,
            upload_limit_mb=_upload_limit(upload_limit_mb) if upload_limit_mb is not None else None,
            plan=_plan_of(size, None, None),
        )
        if health_timeout_s is not None:
            # (0 turns it off: null, as the API takes it)
            payload["health_timeout_s"] = health_timeout_s or None
        path = "/v1/deploy/projects/{}/services/{}".format(_id(project_id, "project_id"), _id(deployment_id, "deployment_id"))
        data, info = self._client._json("PATCH", path, payload=payload, query=[("confirm", confirm)] if confirm else None)
        _held(data, info)
        return [DeployChange.from_dict(x) for x in _items(data)]

    def add_instance(self, project_id: str, deployment_id: str) -> Deployment:
        """Adds an instance to a deployment of the project, at once: another copy of its live version at its address, built
        from the same commit with the same variables and secrets, which takes requests once it answers. A deployment runs at
        most 10, and sleeps only while it runs one; each is charged as the first is. Refused (``ConflictError``) with no live
        version yet, at 10, or when another cannot be added just now. Answers the deployment: ``instances`` says how many answer."""
        path = "/v1/deploy/projects/{}/services/{}/instances".format(_id(project_id, "project_id"), _id(deployment_id, "deployment_id"))
        data, _ = self._client._json("POST", path, payload={"add": 1}, once=True)
        return Deployment.from_dict(data or {})

    def remove_instance(self, project_id: str, deployment_id: str) -> Deployment:
        """Takes the newest instance away from a deployment of the project, at once: what it was answering finishes first.
        Refused (``ConflictError``) where it runs one alone. Answers the deployment."""
        path = "/v1/deploy/projects/{}/services/{}/instances".format(_id(project_id, "project_id"), _id(deployment_id, "deployment_id"))
        data, _ = self._client._json("POST", path, payload={"remove": 1}, once=True)
        return Deployment.from_dict(data or {})

    def disk(self, project_id: str, deployment_id: str) -> DeployDisk:
        """A deployment's disk: where its code finds it, its size, and how much is on it - measured as it is asked, while it
        runs, with a key that runs commands. Refused (``NotFoundError``) where it has none."""
        data, info = self._client._json("GET", self._disk_path(project_id, deployment_id))
        return _answered(DeployDisk.from_dict(data or {}), info)

    def set_disk(
        self, project_id: str, deployment_id: str, *, path: Optional[str] = None, size_gb: Optional[int] = None
    ) -> DeployDisk:
        """Gives a deployment of the project a disk, or changes its path or its size: what is left out stays as it is - for a
        new one, /data and 5 GB (1 to 10). Its code finds it at ``path`` and in ``$DATA_DIR``, and its files are kept through
        every deploy, rollback, restart and crash, and while it sleeps; its size comes out of the deployment's own space, at
        no other price. It applies at once: its app is started again with it where it runs - while its app is paused, as it next
        starts, ``applied`` False until then. A deployment with a disk runs one
        instance, so one with more, or whose scaling's ``max`` is over 1, is refused (``ConflictError``); each new version
        of it starts in place of the live one, whose address answers nothing for that moment. A preview gets an empty disk
        of its own."""
        data, info = self._client._json("PUT", self._disk_path(project_id, deployment_id),
                                        payload=_given(path=path, size_gb=size_gb), repeatable=True)
        _held(data, info)
        return _answered(DeployDisk.from_dict(data or {}), info)

    def remove_disk(self, project_id: str, deployment_id: str, *, confirm: str) -> DeployDisk:
        """Deletes a deployment's disk with every file on it, which cannot be undone: ``confirm`` is the deployment's name.
        Where its app runs, it is started again without it at once; while its app is paused, its files are deleted as it next
        starts. Answers the disk removed: ``applied`` says which."""
        if not confirm:
            raise ValueError("confirm is the deployment's name: every file on its disk is deleted")
        data, info = self._client._json("DELETE", self._disk_path(project_id, deployment_id), query=[("confirm", confirm)])
        _held(data, info)
        return _answered(DeployDisk.from_dict(data or {}), info)

    @staticmethod
    def _disk_path(project_id: str, deployment_id: str) -> str:
        return "/v1/deploy/projects/{}/services/{}/disk".format(_id(project_id, "project_id"), _id(deployment_id, "deployment_id"))

    def set_scaling(
        self,
        project_id: str,
        deployment_id: str,
        *,
        min: Optional[int] = None,
        max: Optional[int] = None,
        budget: Optional[float] = None,
    ) -> Deployment:
        """Sets how a deployment of the project scales by itself, at once - those left out stay as they are: ``min`` and
        ``max``, its fewest and most instances (``min`` from 1, ``max`` from ``min`` to 3 more than it - up to 3 extra
        instances, the most for now - and 10 at most), and ``budget``, what the instances added when it is busy may come to
        in a calendar month (UTC), 5 to 200 in the account's currency, to the cent. Between the two it adds instances by
        itself within seconds of its growing busy, as many at once as carry it - 16 requests or more on their way to each
        over the last 10 seconds, looked at every 2 seconds, or its instances' average CPU at 70% or more in each of the last
        2 whole minutes - and gives back what it no longer needs when it is quiet for 5 minutes; once those it added would
        pass the budget, those stop until the next month or a higher budget. With its project's autoscaling switch on
        (``set_autoscaling()``), it runs from ``min`` up to ``max`` once its scaling is set here - up to 100 instances where it
        never was - and ``budget`` does not apply while it is on. One that sleeps when idle scales the same way: it sleeps only
        while it runs one instance, and may sleep again once it is back at one. Only the person who deployed it can. Refused
        (``BadRequestError``) for a worker or a scheduled job, which run as one instance; and (``ConflictError``) where
        ``min`` or ``max`` over 1 would have one with a disk run more, as it runs one instance. Answers the deployment:
        ``scaling`` says how it scales."""
        payload = _given(min=min, max=max, budget=budget)
        if not payload:
            raise ValueError("give min, max, budget, or more than one")
        for name in ("min", "max"):
            if name in payload and (isinstance(payload[name], bool) or not isinstance(payload[name], int) or payload[name] < 1):
                raise ValueError("{} is a number of instances, from 1".format(name))
        if "budget" in payload:
            amount = payload["budget"]
            if isinstance(amount, bool) or not isinstance(amount, (int, float)) or not 5 <= amount <= 200:
                raise ValueError("budget is an amount from 5 to 200 in the account's currency")
            payload["budget"] = round(amount, 2)
        path = "/v1/deploy/projects/{}/services/{}/scaling".format(_id(project_id, "project_id"), _id(deployment_id, "deployment_id"))
        data, info = self._client._json("PUT", path, payload=payload)
        _held(data, info)
        return _answered(Deployment.from_dict(data or {}), info)

    def autoscaling(self, project_id: str) -> DeployAutoscaling:
        """Reads a deploy project's autoscaling switch: whether it is on, what it does to each of its services, and what they
        cost an hour - each instance, and all of them at their most."""
        path = "/v1/deploy/projects/{}/autoscaling".format(_id(project_id, "project_id"))
        data, info = self._client._json("GET", path)
        return _answered(DeployAutoscaling.from_dict(data or {}), info)

    def set_autoscaling(self, project_id: str, on: bool, *, confirm_code: Optional[str] = None) -> DeployAutoscaling:
        """Turns a deploy project's autoscaling switch on or off, and answers it as it is then. On, each of its web services
        gets more instances when busy, within seconds, and fewer when quiet, up to 100 - up to its own most, where its scaling
        was set (``set_scaling()``) - each charged by the second while it runs, at its size's price - and one is added only
        while the account's credit covers an hour of it; a worker, a scheduled job and a service with a disk stay at one. On takes the code we e-mail its person, as ``confirm_code``:
        without one it raises the error of ``confirm_required``, whose ``confirm`` ``client.confirm_codes.send`` is given
        to have one sent. Off takes none, and gives back at once what the switch added. Only the person who deployed it can."""
        if not isinstance(on, bool):
            raise ValueError("on is True or False")
        path = "/v1/deploy/projects/{}/autoscaling".format(_id(project_id, "project_id"))
        data, info = self._client._json("PUT", path, payload={"on": on}, confirm_code=confirm_code)
        _held(data, info)
        return _answered(DeployAutoscaling.from_dict(data or {}), info)

    def run_job(self, project_id: str, deployment_id: str, *, idempotency_key: Optional[str] = None) -> DeployJobRun:
        """Runs a scheduled job of the project now, once: its live version's start command, whatever its schedule says. It
        answers as the run begins; ``job_runs()`` says how it goes. One run goes at a time: while one goes, it is refused
        (``ConflictError``), as it is for what is not a scheduled job and before it has a live version. A run still going at
        its time limit is stopped. Only the person who deployed it can. A retry after a lost connection never runs it
        twice."""
        path = "/v1/deploy/projects/{}/services/{}/runs".format(_id(project_id, "project_id"), _id(deployment_id, "deployment_id"))
        data, info = self._client._json("POST", path, idempotency_key=_key(idempotency_key))
        _held(data, info)
        return _answered(DeployJobRun.from_dict(data or {}), info)

    def job_runs(self, project_id: str, deployment_id: str) -> List[DeployJobRun]:
        """A scheduled job's last 50 runs, the newest first: why each ran, when it began and ended, its exit code, how long it
        took, and the end of what it printed (to whoever may run its commands). Empty for what is not a scheduled job."""
        path = "/v1/deploy/projects/{}/services/{}/runs".format(_id(project_id, "project_id"), _id(deployment_id, "deployment_id"))
        data, _ = self._client._json("GET", path)
        return [DeployJobRun.from_dict(x) for x in _items(data)]

    def discard(self, project_id: str, change_id: str) -> None:
        """Discards a change that waits for Deploy: that of a service added (``add``) deletes the service, which never ran.
        One being deployed is not discarded (``ConflictError``)."""
        path = "/v1/deploy/projects/{}/changes/{}".format(_id(project_id, "project_id"), _id(change_id, "change_id"))
        _held(*self._client._json("DELETE", path))

    def apply(self, project_id: str, environment: Optional[str] = None) -> DeployChangesDeploy:
        """Presses Deploy: every change that waits in the environment (``den_...``; Production when none is given) is
        applied. Each deployment with changes is deployed once, with all of them, its new version starting beside the
        live one; a service added begins its first run; one to be removed is deleted. Where a run fails, the live version
        stays as it was and its changes wait again. ``wait()`` follows each run. A call that may have reached the API is not
        sent again."""
        path = "/v1/deploy/projects/{}/deploy".format(_id(project_id, "project_id"))
        data, info = self._client._json("POST", path, payload={"environment": environment} if environment else None, once=True)
        _held(data, info)
        return _answered(DeployChangesDeploy.from_dict(data or {}), info)

    def variables(self, project_id: str, environment: Optional[str] = None) -> List[DeployVar]:
        """The variables a deploy project's deployments get as their apps start, in one environment (``den_...``; Production
        when none is given): one a name and what it is, with the deployments that get it so. A plain value shows as it is -
        one that names another service, such as ``${{api.ADDRESS}}``, with what it names (``references``) and what it would
        be deployed as now (``resolved``); a secret by its name alone, from Secrets, never its value. One a change waits for
        shows as it will be (``change``)."""
        path = "/v1/deploy/projects/{}/vars".format(_id(project_id, "project_id"))
        data, _ = self._client._json("GET", path, query=[("environment", environment)] if environment else None)
        return [DeployVar.from_dict(x) for x in _items(data)]

    def add_variable(
        self,
        project_id: str,
        name: str,
        *,
        used_by: Sequence[str],
        value: Optional[str] = None,
        from_secrets: Optional[bool] = None,
        set_by: Optional[str] = None,
        environment: Optional[str] = None,
    ) -> List[DeployChange]:
        """Gives a variable to the deployments ``used_by`` names - added, or changed where one gets it otherwise - each a change
        that waits for Deploy (``apply()``). Give one of ``value``, a plain value; ``from_secrets=True``, the secret of the same
        name from Secrets, whose value is never sent here; or ``set_by``, a deployment of the same environment whose address it
        is. A plain value may name another service of the environment, by its name, and its address, its port, its name
        inside the project, or one of its variables - ``${{api.ADDRESS}}``, ``${{api.PORT}}``,
        ``${{api.PRIVATE_ADDRESS}}`` (``api.internal``) or ``${{api.LOG_LEVEL}}`` - resolved at each deploy; a service
        that is not one of the environment's, a variable it has not, a secret, and a value that would lead back to itself are
        refused (``BadRequestError``). Answers the variable's changes."""
        payload = _given(name=_var_name(name), value=value, from_secrets=from_secrets, set_by=set_by, used_by=_deployment_ids(used_by),
                         environment=environment)
        path = "/v1/deploy/projects/{}/vars".format(_id(project_id, "project_id"))
        data, info = self._client._json("POST", path, payload=payload, repeatable=True)
        _held(data, info)
        return [DeployChange.from_dict(x) for x in _items(data)]

    def change_variable(
        self,
        project_id: str,
        name: str,
        *,
        value: Optional[str] = None,
        from_secrets: Optional[bool] = None,
        set_by: Optional[str] = None,
        used_by: Optional[Sequence[str]] = None,
        environment: Optional[str] = None,
    ) -> List[DeployChange]:
        """Changes a variable, each change waiting for Deploy: what it is - ``value``, ``from_secrets`` or ``set_by`` - for every
        deployment that gets it; and, given, which deployments get it (``used_by``): those named get it, the others that do no
        longer. One given what is live takes its change back. A plain value may name another service, as ``add_variable()``
        says. Answers the variable's changes."""
        payload = _given(value=value, from_secrets=from_secrets, set_by=set_by, used_by=None if used_by is None else _deployment_ids(used_by),
                         environment=environment)
        path = "/v1/deploy/projects/{}/vars/{}".format(_id(project_id, "project_id"), _var_name(name))
        data, info = self._client._json("PATCH", path, payload=payload)
        _held(data, info)
        return [DeployChange.from_dict(x) for x in _items(data)]

    def remove_variable(
        self, project_id: str, name: str, *, deployment_id: Optional[str] = None, environment: Optional[str] = None
    ) -> List[DeployChange]:
        """Takes a variable from every deployment that gets it - or from the one ``deployment_id`` names - as a change that waits
        for Deploy: its app keeps it until then. One that only waited to be added is let go at once. Answers the variable's
        changes."""
        query = [(k, v) for k, v in (("environment", environment), ("service", deployment_id)) if v]
        path = "/v1/deploy/projects/{}/vars/{}".format(_id(project_id, "project_id"), _var_name(name))
        data, info = self._client._json("DELETE", path, query=query or None)
        _held(data, info)
        return [DeployChange.from_dict(x) for x in _items(data)]

    def activity(
        self,
        *,
        project: Optional[str] = None,
        who: Optional[Literal["everyone", "people", "agents"]] = None,
        search: Optional[str] = None,
        limit: Optional[int] = None,
    ) -> "DeployActivityPages":
        """What was done to your deploy projects - each deploy, roll back, change, delete, push, preview and domain - the
        newest first, page after page as it is iterated: who did it (a person, an agent you connected by its name, or
        Wheelmachine), what, and how it went - for an agent's, the rule it met and who approved it. ``project`` is one
        project's id; ``who`` is ``"people"`` or ``"agents"`` for theirs alone; ``search`` keeps the events whose words hold
        it; ``limit`` is how many come in each page (1 to 100). Its ``waiting`` is the agents' calls waiting that you may
        decide, signed in to the dashboard: none to a key."""
        base: List[Tuple[str, str]] = []
        for k, v in (("project", project), ("who", who), ("search", search)):
            if v is not None:
                base.append((k, v))
        if limit is not None:
            base.append(("limit", str(limit)))

        def page(after: Optional[str]) -> Tuple[List[DeployEvent], Optional[str], List[MachineRequest]]:
            query = base + ([("after", after)] if after else [])
            data, _ = self._client._json("GET", "/v1/deploy/activity", query=query)
            waiting = data.get("waiting") if isinstance(data, dict) else None
            return ([DeployEvent.from_dict(e) for e in _items(data)], _next(data),
                    [MachineRequest.from_dict(q) for q in waiting if isinstance(q, dict)] if isinstance(waiting, list) else [])

        return DeployActivityPages(page)

    def rules(self) -> DeployRules:
        """What agents may do on Deploy by themselves in your account, rule by rule - ``alone``, ``ask`` (each call waits
        for a person's OK) or ``never`` - as it was set, else the default. A person sets them signed in to the dashboard;
        a key used as wm, wm-mcp and the libraries use one acts as its person, and meets none: only calls made through the hosted
        MCP server (api.wheelmachine.ai/mcp) do."""
        data, info = self._client._json("GET", "/v1/deploy/rules")
        return _answered(DeployRules.from_dict(data or {}), info)

    def update_project(
        self,
        project_id: str,
        *,
        protection: Optional[bool] = None,
        per_minute: Optional[int] = None,
        deploy_on_push: Optional[bool] = None,
        previews: Optional[bool] = None,
        under_attack: Optional[bool] = None,
    ) -> DeployProject:
        """Changes a deploy project's settings, at once: ``protection`` slows down floods of requests (off until turned on; False: no
        address is slowed, the server's own limits staying on) past ``per_minute`` requests a minute from one address - 100 to 10,000, in steps of 100;
        ``under_attack=True`` has visitors' browsers pass a short check before its apps, and programs calling them told to
        wait, until ``under_attack=False``; ``deploy_on_push`` and ``previews`` are set on each of its deployments that can
        take them, and ``previews=False`` deletes its previews. Only the person who deployed it can."""
        if per_minute is not None and (isinstance(per_minute, bool) or not isinstance(per_minute, int) or not 100 <= per_minute <= 10000
                                       or per_minute % 100):
            raise ValueError("per_minute is 100 to 10,000, in steps of 100")
        if under_attack is not None and not isinstance(under_attack, bool):
            raise ValueError("under_attack is True or False")
        payload: Dict[str, Any] = {}
        guard = _given(on=protection, per_minute=per_minute, under_attack=under_attack)
        if guard:
            payload["protection"] = guard
        pushes = _given(deploy_on_push=deploy_on_push, previews=previews)
        if pushes:
            payload["pushes"] = pushes
        if not payload:
            raise ValueError("say what to change: protection, per_minute, under_attack, deploy_on_push or previews")
        data, info = self._client._json("PATCH", "/v1/deploy/projects/" + _id(project_id, "project_id"), payload=payload)
        _held(data, info)
        return _answered(DeployProject.from_dict(data or {}), info)

    def alerts(self, project_id: str) -> DeployAlerts:
        """A deploy project's alerts, each on or off, and the e-mail addresses they go to: the address of the person who
        deployed it until they are set."""
        data, info = self._client._json("GET", "/v1/deploy/projects/{}/alerts".format(_id(project_id, "project_id")))
        return _answered(DeployAlerts.from_dict(data or {}), info)

    def set_alerts(
        self,
        project_id: str,
        *,
        crash: Optional[bool] = None,
        deploy_fails: Optional[bool] = None,
        busy: Optional[bool] = None,
        errors: Optional[bool] = None,
        agent_asks: Optional[bool] = None,
        job_fails: Optional[bool] = None,
        scaling_held: Optional[bool] = None,
        send_to: Optional[Sequence[Union[str, Mapping[str, Any], DeployAlertTo]]] = None,
    ) -> DeployAlerts:
        """Turns a deploy project's alerts on or off, at once - those left out stay as they are - and with ``send_to`` sets
        where they go, in place of where they went: each the e-mail address someone in the account who sees the project signs
        in with, as a string (on) or ``{"to": address, "on": False}`` - or that person by ``{"person": id}``, as ``alerts()``
        shows them, an entry of it given back as it is - at most 20; an empty list sends them nowhere. Only the person who
        deployed it can."""
        switches = _given(crash=crash, deploy_fails=deploy_fails, busy=busy, errors=errors, agent_asks=agent_asks, job_fails=job_fails,
                          scaling_held=scaling_held)
        for name, on in switches.items():
            if not isinstance(on, bool):
                raise ValueError("{} is True or False".format(name))
        payload: Dict[str, Any] = {}
        if switches:
            payload["alerts"] = switches
        if send_to is not None:
            if isinstance(send_to, (str, bytes)) or isinstance(send_to, Mapping):
                raise ValueError("send_to is a list of addresses")
            to: List[Dict[str, Any]] = []
            for x in send_to:
                if isinstance(x, DeployAlertTo):
                    x = {"to": x.to, "person": x.person, "on": x.on}
                if isinstance(x, str) and x:
                    to.append({"kind": "email", "to": x, "on": True})
                    continue
                address = x.get("to") if isinstance(x, Mapping) else None
                person = x.get("person") if isinstance(x, Mapping) else None
                if (isinstance(x, Mapping) and isinstance(x.get("on", True), bool) and (isinstance(address, str) and address or
                                                                                        isinstance(person, str) and person)):
                    entry: Dict[str, Any] = {"kind": "email"}
                    if isinstance(address, str) and address:
                        entry["to"] = address
                    if isinstance(person, str) and person:
                        entry["person"] = person
                    entry["on"] = x.get("on", True)
                    to.append(entry)
                else:
                    raise ValueError('each of send_to is an address, {"to": an address, "on": True or False}, or {"person": an id}')
            if len(to) > 20:
                raise ValueError("send_to holds at most 20 addresses")
            payload["send_to"] = to
        if not payload:
            raise ValueError("say what to change: crash, deploy_fails, busy, errors, agent_asks or send_to")
        data, info = self._client._json("PUT", "/v1/deploy/projects/{}/alerts".format(_id(project_id, "project_id")), payload=payload)
        _held(data, info)
        return _answered(DeployAlerts.from_dict(data or {}), info)

    def chats(self, project_id: str) -> List[DeployChat]:
        """The Slack and Discord channels and Telegram chats a deploy project's alerts go to, in the order they were
        connected, each with what it takes. A webhook's address or a bot's token is never shown again: ``ends`` is its last
        4 characters."""
        data, _ = self._client._json("GET", "/v1/deploy/projects/{}/chats".format(_id(project_id, "project_id")))
        return [DeployChat.from_dict(x) for x in _items(data)]

    def add_chat(
        self,
        project_id: str,
        kind: Literal["slack", "discord", "telegram"],
        *,
        webhook_url: Optional[str] = None,
        bot_token: Optional[str] = None,
        chat_id: Optional[str] = None,
        name: Optional[str] = None,
        alerts: Optional[bool] = None,
        news: Optional[Sequence[DeployChatNews]] = None,
    ) -> DeployChat:
        """Sends a deploy project's alerts to a chat too: a Slack or Discord channel by the address of a webhook made in it
        (``webhook_url``), or a Telegram chat by your own bot's token (``bot_token``) and the chat's id or a channel's @name
        (``chat_id``; a group's id begins with -). It takes the project's alerts as their switches say, unless
        ``alerts=False``, and the deploy news in ``news`` whatever they say. The address or token is kept as your secrets are
        and never shown again. Nothing is sent until something happens, or ``test_chat()``. Only the person who deployed the
        project's services can; a project has at most 10."""
        if kind in ("slack", "discord"):
            if bot_token is not None or chat_id is not None:
                raise ValueError("a {} chat takes webhook_url alone, with no bot_token or chat_id".format(kind.title()))
            if not isinstance(webhook_url, str) or not webhook_url:
                raise ValueError("a {} chat takes webhook_url: the address of a webhook made in the channel".format(kind.title()))
        elif kind == "telegram":
            if webhook_url is not None:
                raise ValueError("a Telegram chat takes bot_token and chat_id, with no webhook_url")
            if not (isinstance(bot_token, str) and bot_token and isinstance(chat_id, str) and chat_id):
                raise ValueError("a Telegram chat takes bot_token, your bot's token, and chat_id, the chat's id or a channel's @name")
        else:
            raise ValueError("kind is slack, discord or telegram")
        if alerts is not None and not isinstance(alerts, bool):
            raise ValueError("alerts is True or False")
        if name is not None and not isinstance(name, str):
            raise ValueError("name is a string")
        payload = _given(kind=kind, name=name, webhook_url=webhook_url, bot_token=bot_token, chat_id=chat_id, alerts=alerts, news=_chat_news(news))
        data, info = self._client._json("POST", "/v1/deploy/projects/{}/chats".format(_id(project_id, "project_id")), payload=payload)
        _held(data, info)
        return _answered(DeployChat.from_dict(data or {}), info)

    def change_chat(
        self,
        project_id: str,
        chat_id: str,
        *,
        name: Optional[str] = None,
        alerts: Optional[bool] = None,
        news: Optional[Sequence[DeployChatNews]] = None,
        on: Optional[bool] = None,
    ) -> DeployChat:
        """Changes a chat a deploy project's alerts go to (``dch_...``, as ``chats()`` lists it), at once - what is left out
        stays as it is: its ``name`` (``""`` for none), whether it takes the project's alerts (``alerts``), the deploy news it
        takes (``news``, in place of those it took; ``[]`` for none), and whether it is ``on``. Turned on, a chat that was
        paused takes what happens from then on. Its kind and address stay as they were connected: take it away
        (``remove_chat()``) and connect it again to change them."""
        for k, v in (("alerts", alerts), ("on", on)):
            if v is not None and not isinstance(v, bool):
                raise ValueError("{} is True or False".format(k))
        if name is not None and not isinstance(name, str):
            raise ValueError("name is a string")
        payload = _given(name=name, alerts=alerts, news=_chat_news(news), on=on)
        if not payload:
            raise ValueError("say what to change: name, alerts, news or on")
        path = "/v1/deploy/projects/{}/chats/{}".format(_id(project_id, "project_id"), _id(chat_id, "chat_id"))
        data, info = self._client._json("PATCH", path, payload=payload)
        _held(data, info)
        return _answered(DeployChat.from_dict(data or {}), info)

    def remove_chat(self, project_id: str, chat_id: str) -> None:
        """Stops sending a deploy project's alerts to a chat: it is taken away with its address or token, and nothing that
        waits for it is sent."""
        path = "/v1/deploy/projects/{}/chats/{}".format(_id(project_id, "project_id"), _id(chat_id, "chat_id"))
        _held(*self._client._json("DELETE", path))

    def test_chat(self, project_id: str, chat_id: str) -> DeployChatTest:
        """Sends a short test message to a chat now, whether it is on or off, and answers whether it went and, if not, why -
        as the chat answered, or that it did not answer within 5 seconds. A failed test pauses nothing. One test a chat every
        10 seconds."""
        path = "/v1/deploy/projects/{}/chats/{}/test".format(_id(project_id, "project_id"), _id(chat_id, "chat_id"))
        data, info = self._client._json("POST", path)
        _held(data, info)
        return _answered(DeployChatTest.from_dict(data or {}), info)

    def update(
        self,
        deployment_id: str,
        *,
        name: Optional[str] = None,
        branch: Optional[str] = None,
        build: Optional[str] = None,
        start: Optional[str] = None,
        before_start: Optional[str] = None,
        port: Optional[int] = None,
        keep_awake: Optional[bool] = None,
        idle_after_s: Optional[int] = None,
        push_deploys: Optional[bool] = None,
        watch: Optional[Sequence[str]] = None,
        previews: Optional[bool] = None,
        previews_get_secrets: Optional[bool] = None,
        auto_roll: Optional[bool] = None,
        image: Optional[str] = None,
        username: Optional[str] = None,
        password_secret: Optional[str] = None,
        dockerfile: Optional[str] = None,
        schedule: Optional[str] = None,
        time_limit_s: Optional[int] = None,
        health_timeout_s: Optional[int] = None,
        reach: Optional[Union[str, Sequence[str], DeployReach]] = None,
        upload_limit_mb: Optional[int] = None,
        size: Optional[str] = None,
    ) -> Deployment:
        """Changes its settings. Its name changes at once, as do ``keep_awake``, ``idle_after_s`` - how long one that sleeps when
        idle waits with no visit before it sleeps, from 300 to 86400 seconds, its app not started again; with
        ``keep_awake=False``, one kept awake is let sleep after it - ``auto_roll`` and ``watch`` - its watch paths, in place of
        those it has, ``[]`` for every push; its branch, commands, port and ``health_timeout_s`` - an app's health
        check timeout, from 10 to 900 seconds, as ``create()`` takes it, or 0 to turn it off - apply from its next run, as
        does ``before_start``, its command before each new version starts (``""`` for none). ``previews=False`` deletes its
        previews. ``auto_roll=True`` rolls it back by itself to
        the version before that ran well when its app crashes 3 times in 10 minutes. A scheduled job's ``schedule`` (``""``
        for by hand alone) applies from its next minute, its ``time_limit_s`` from its next run. For one that runs an image,
        ``start=""`` is its image's own command and ``port=0`` the port its image says; one of an image takes a new
        ``image`` and, both or both empty, ``username`` and ``password_secret``; one built from its Dockerfile, a new
        ``dockerfile`` path. They apply from its next run. What it can reach (``reach``, as ``create()`` takes it) changes at
        once - or, while a deploy of it goes, as that ends; one run from an image reaches everything for now. Its
        ``upload_limit_mb``, the most a request to its address may carry (1 to 512 MB: a larger one is answered 413, and one
        that says its size never reaches its app), changes at once too; 0 turns it off, leaving the 512 MB every request
        has. Its ``size``, by its ID (``client.sizes().deploy``), changes by a run that starts at once: it moves there while its
        live version serves on - a worker, and an app with a disk, stop first - and it is charged at the new size by the second
        from then; never a preview's, nor one made from a type. Only the person who deployed it can."""
        payload = _given(
            name=name,
            branch=branch,
            build=build,
            start=start,
            before_start=before_start,
            port=_image_port(port, True) if port is not None else None,
            image=image,
            username=username,
            password_secret=password_secret,
            dockerfile=dockerfile,
            keep_awake=keep_awake,
            idle_after_s=_idle_after(idle_after_s) if idle_after_s is not None else None,
            push_deploys=push_deploys,
            watch=_watch(watch) if watch is not None else None,
            previews=previews,
            previews_get_secrets=previews_get_secrets,
            auto_roll=auto_roll,
            schedule=schedule,
            time_limit_s=time_limit_s,
            reach=_reach(reach) if reach is not None else None,
            upload_limit_mb=_upload_limit(upload_limit_mb) if upload_limit_mb is not None else None,
            plan=_plan_of(size, None, None),
        )
        if health_timeout_s is not None:
            # (0 turns it off: null, as the API takes it)
            payload["health_timeout_s"] = health_timeout_s or None
        data, info = self._client._json("PATCH", "/v1/deployments/" + _id(deployment_id, "deployment_id"), payload=payload)
        _held(data, info)
        return _answered(Deployment.from_dict(data or {}), info)

    def delete(self, deployment_id: str, *, confirm: Optional[str] = None) -> None:
        """Deletes it and everything of it: its files and its versions. Its address answers nothing from then on. One with
        a disk, whose files go with it, is deleted only with its name in ``confirm``."""
        _held(*self._client._json("DELETE", "/v1/deployments/" + _id(deployment_id, "deployment_id"),
                                  query=[("confirm", confirm)] if confirm else None))

    def redeploy(self, deployment_id: str, *, commit: Optional[str] = None) -> Deployment:
        """Fetches its branch as it is now - or ``commit``, one its runs show, or its first 7 characters or more, as it
        was, wherever its branch is now: a failed version's too - or uses its files again, and builds it. A build that
        fails leaves the live version running. Once built, the new version starts beside the live one, which goes on
        answering at its address until the new one answers there; one that does not answer within two minutes - or, with
        ``health_timeout_s``, with a 2xx or 3xx within that time - is stopped, and the live one goes on. ``wait()`` follows it. A service added that waits for Deploy is refused
        (``ConflictError``): ``apply()`` deploys it. A call that may have reached the API is not sent again: a deployment
        has one run at a time."""
        path = "/v1/deployments/{}/redeploy".format(_id(deployment_id, "deployment_id"))
        if commit is not None and (not isinstance(commit, str) or not commit):
            raise ValueError("commit must be a non-empty string")
        data, info = self._client._json("POST", path, payload={"commit": commit} if commit is not None else None, once=True)
        _held(data, info)
        return _answered(Deployment.from_dict(data or {}), info)

    def rollback(self, deployment_id: str, run: Optional[str] = None) -> Deployment:
        """Makes an earlier version it keeps live again - the live version and the two before it, whose runs say
        ``kept``: the one ``run`` made (``dpr_...``), else the one live before the live one. Nothing is fetched or
        built: it starts beside the live version, with the deployment's settings and secrets as they are now. Only the
        person who deployed it can. ``wait()`` follows it. A call that may have reached the API is not sent again."""
        path = "/v1/deployments/{}/rollback".format(_id(deployment_id, "deployment_id"))
        if run is not None and (not isinstance(run, str) or not run):
            raise ValueError("run must be a non-empty string")
        data, info = self._client._json("POST", path, payload={"run": run} if run is not None else None, once=True)
        _held(data, info)
        return _answered(Deployment.from_dict(data or {}), info)

    def restart(self, deployment_id: str) -> Deployment:
        """Starts its live version again, as it is, with new instances: nothing is fetched or built. The new one starts
        beside the live one, which answers every visit until the new one is checked and takes them; its run says
        ``why`` ``restart``, and in ``rollback_to`` the run whose version it starts again. Only the person who deployed
        it can. ``wait()`` follows it. A call that may have reached the API is not sent again."""
        path = "/v1/deployments/{}/restart".format(_id(deployment_id, "deployment_id"))
        data, info = self._client._json("POST", path, payload=None, once=True)
        _held(data, info)
        return _answered(Deployment.from_dict(data or {}), info)

    def push_image(
        self,
        deployment_id: str,
        to: str,
        *,
        username: Optional[str] = None,
        password_secret: Optional[str] = None,
        run: Optional[str] = None,
    ) -> DeployImage:
        """Pushes a version of it to a registry - GitHub's, Docker Hub, your own - as a standard container image, to run
        wherever containers run: ``docker run -p 3000:3000 -e PORT=3000 ghcr.io/acme/web:1``. ``to`` names it with a tag, never
        a digest: the registry gives that. The live version, or ``run``'s: one it keeps, the live version and the two before
        it. A version of an image is pushed as that image, and one built from a Dockerfile as the image its build made; code is
        put on a public base that matches what it runs on, with its start command and its port, and none of its variables or
        secrets: give them where it runs (``docker run -e``). A system library its app needs beyond its base may need adding.
        A private registry is signed in to with ``username`` and ``password_secret``, the account's secret that holds its
        token, by name - both, or neither. The live version goes on answering throughout. Answers once it is begun,
        ``pushing``: ``image()`` says how it goes. Only the person who deployed it can. A call that may have reached the API
        is not sent again."""
        path = "/v1/deployments/{}/image".format(_id(deployment_id, "deployment_id"))
        if not isinstance(to, str) or not to:
            raise ValueError("to must be a non-empty string, such as ghcr.io/acme/web:1")
        if (username is None) != (password_secret is None):
            raise ValueError("a registry is signed in to with both username and password_secret")
        payload: Dict[str, Any] = {"to": to}
        if username is not None:
            payload.update(username=username, password_secret=password_secret)
        if run is not None:
            if not isinstance(run, str) or not run:
                raise ValueError("run must be a non-empty string")
            payload["run"] = run
        data, info = self._client._json("POST", path, payload=payload, once=True)
        return _answered(DeployImage.from_dict(data or {}), info)

    def image(self, deployment_id: str) -> DeployImage:
        """Its newest push as an image of the last 7 days, as it stands: ``pushing``, ``pushed`` - with ``digest``, what the
        registry keeps it as - or ``failed``, saying why. ``NotFoundError`` where it has none."""
        data, info = self._client._json("GET", "/v1/deployments/{}/image".format(_id(deployment_id, "deployment_id")))
        return _answered(DeployImage.from_dict(data or {}), info)

    def pause(self, deployment_id: str) -> Deployment:
        """Stops its app, every instance of it, until ``resume()`` starts it again. Paused, its ``state`` is ``paused``,
        no visit wakes it - its address answers that it is paused, and its TCP ports refuse - and nothing of its compute is
        charged. A deploy, a push or a rollback meanwhile waits, and goes live once it is resumed. Only the person who
        deployed it can. Asked again, it answers the same."""
        path = "/v1/deployments/{}/pause".format(_id(deployment_id, "deployment_id"))
        data, info = self._client._json("POST", path, once=True)
        _held(data, info)
        return _answered(Deployment.from_dict(data or {}), info)

    def resume(self, deployment_id: str) -> Deployment:
        """Starts a paused deployment again, with as many instances as it had, and answers once its app does. Refused
        (``PaymentRequiredError``) while the account is out of credit, as a deploy is. Only the person who deployed it can."""
        path = "/v1/deployments/{}/resume".format(_id(deployment_id, "deployment_id"))
        data, info = self._client._json("POST", path, once=True)
        _held(data, info)
        return _answered(Deployment.from_dict(data or {}), info)

    def send_files(
        self,
        deployment_id: str,
        data: FileData,
        *,
        content_length: Optional[int] = None,
        timeout: Optional[float] = None,
    ) -> Deployment:
        """Sends a tar archive, or a gzipped one, as its files: its first, or new ones in place of its last. It is then
        built and started. ``data`` is bytes, a ``pathlib.Path`` to the archive, or a file object opened in binary mode
        (one that cannot seek needs ``content_length``). At most 20,000 files, 100 MB a file and 500 MB in all; a folder
        goes through ``send_folder()``. A service added that waits for Deploy is refused (``ConflictError``) until
        ``apply()`` has begun its first run."""
        answer = self._client._send(
            "PUT",
            "/v1/deployments/{}/files".format(_id(deployment_id, "deployment_id")),
            body=_file_body(data, content_length),
            timeout=timeout,
            buffer=True,
        )
        data, info = json.loads(answer.content.decode("utf-8")), self._client._info(answer)
        _held(data, info)
        return _answered(Deployment.from_dict(data), info)

    def send_folder(
        self,
        deployment_id: str,
        folder: "os.PathLike[str] | str",
        *,
        exclude: Optional[Sequence[str]] = None,
        gitignore: bool = True,
        ready_timeout_s: float = 600.0,
        timeout: Optional[float] = None,
    ) -> Deployment:
        """Packs a folder here and sends it as ``send_files()`` does, once the deployment is ready for it, waiting at most
        ``ready_timeout_s`` seconds. Left out, wherever they are and in any case, are keys, tokens and settings (``.env`` and
        the like, ``.git``, ``.npmrc``, ``.ssh``, ``*.pem``), what its ``.gitignore`` files name (unless ``gitignore=False``),
        what ``exclude`` names, written as in a ``.gitignore``, ``node_modules`` and the like, and links, which the API does
        not take: the answer's ``left_out`` names them, and ``folder_files()`` says it all without sending. A home folder
        and a folder of settings are refused. At most 20,000 files, 100 MB a file and 500 MB in all, told here before
        anything is sent. Give its secrets by name."""
        with tempfile.TemporaryFile() as packed:
            found = _pack_folder(folder, packed, exclude, gitignore)
            size = packed.tell()
            packed.seek(0)
            self._until_files_wanted(deployment_id, ready_timeout_s)
            sent = self.send_files(deployment_id, packed, content_length=size, timeout=timeout)
        sent.left_out = found.left_out
        return sent

    def folder_files(self, folder: "os.PathLike[str] | str", *, exclude: Optional[Sequence[str]] = None, gitignore: bool = True) -> FolderFiles:
        """What ``send_folder()`` would send of a folder, and what it would leave out: nothing is sent, and nothing asked of
        the API."""
        found = _pack_folder(folder, None, exclude, gitignore)
        return FolderFiles(files=found.paths, bytes=found.bytes, left_out=found.left_out)

    def _until_files_wanted(self, deployment_id: str, timeout_s: float) -> None:
        """Waits while its run gets ready to run the app: the API holds a call only a minute for that, getting ready may
        take longer, and it is better not to send it all to be refused."""
        deadline = time.monotonic() + timeout_s
        while True:
            now = self.get(deployment_id)
            if now.run is None or now.run.ended_at is not None or now.run.step != "machine":
                return
            if time.monotonic() >= deadline:
                raise WaitTimeoutError("it is not ready for its files yet, so they were not sent: {} is made, and send_folder() can be called again".format(now.id),
                                       status=408, code="timeout")
            time.sleep(min(_DEPLOY_FILES_POLL_S, max(0.0, deadline - time.monotonic())))

    def wait(self, deployment_id: str, *, timeout_s: float = 300.0) -> Deployment:
        """Answers once its current run has ended (at once when it has none going): its ``state`` and its ``run`` say how
        it ended. Raises WaitTimeoutError when it is still deploying after ``timeout_s`` seconds. Waits longer than the
        API's 600 seconds are asked for again."""
        if timeout_s < 0:
            raise ValueError("timeout_s cannot be negative")
        path = "/v1/deployments/{}/wait".format(_id(deployment_id, "deployment_id"))
        deadline = time.monotonic() + timeout_s
        while True:
            left = max(0.0, deadline - time.monotonic())
            this = min(left, LONGEST_WAIT_S)
            began = time.monotonic()
            try:
                data, info = self._client._json("GET", path, query=[("timeout_s", str(math.ceil(this)))], timeout=self._client._held(this))
            except WaitTimeoutError:
                if left <= LONGEST_WAIT_S or time.monotonic() - began < this - 1:
                    raise
                continue
            return _answered(Deployment.from_dict(data or {}), info)

    def runs(self, deployment_id: str) -> List[DeployRun]:
        """Its last 20 runs, the newest first. The live one says how many times its app was started again once it ended by
        itself, when it last was and how it had ended (``restarts``)."""
        data, _ = self._client._json("GET", "/v1/deployments/{}/runs".format(_id(deployment_id, "deployment_id")))
        return [DeployRun.from_dict(r) for r in _items(data)]

    def logs(self, deployment_id: str, *, kind: Optional[Literal["build", "app"]] = None, run: Optional[str] = None) -> DeployLog:
        """Its log: ``build``, a run's own, its last 256 KB (``run``, or its last run's); or ``app``, the end of what the
        app itself writes, which wakes it. Only the person who deployed it can."""
        query = [(k, v) for k, v in (("kind", kind), ("run", run)) if v]
        data, info = self._client._json("GET", "/v1/deployments/{}/logs".format(_id(deployment_id, "deployment_id")), query=query or None)
        return _answered(DeployLog.from_dict(data or {}), info)

    def lines(self, deployment_id: str, *, since: str = "", stream: Optional[Literal["stdout", "stderr", "all"]] = None,
              limit: Optional[int] = None) -> DeployLogLines:
        """Its app's lines, each with its time and stream, after ``since`` - the ``next`` of the answer before, or empty for
        its last lines - at most ``limit`` of them (200 if not given). Asked with ``since`` empty, it wakes the app; with a
        ``next`` it does not, and while the app sleeps it gives no lines, ``done``, and the same ``next``. Only the person
        who deployed it can."""
        query = [("kind", "app"), ("since", since)]
        if stream:
            query.append(("stream", stream))
        if limit is not None:
            query.append(("limit", str(limit)))
        data, info = self._client._json("GET", "/v1/deployments/{}/logs".format(_id(deployment_id, "deployment_id")), query=query)
        return _answered(DeployLogLines.from_dict(data or {}), info)

    def request_lines(self, deployment_id: str, *, since: str = "", limit: Optional[int] = None, status: Optional[str] = None,
                      path: Optional[str] = None) -> DeployRequestLines:
        """Its request log: each request its address answered, one line - when it came, its method, its path (never its query
        string), its status, how long it took, its bytes in and out, its id and the instance that answered - its last lines
        (``since`` empty), or those kept after ``since``: the ``next`` of the answer before, ``"0"`` for its first kept. At
        most ``limit`` of them (200 if not given), of the ``status`` classes asked (``"4xx,5xx"``), whose path holds
        ``path``. At most 200 a second are kept: ``not_kept`` says when more came. It wakes nothing. Only the person who
        deployed it can."""
        query = [("kind", "requests")]
        for k, v in (("since", since), ("limit", None if limit is None else str(limit)), ("status", status), ("path", path)):
            if v:
                query.append((k, v))
        data, info = self._client._json("GET", "/v1/deployments/{}/logs".format(_id(deployment_id, "deployment_id")), query=query)
        return _answered(DeployRequestLines.from_dict(data or {}), info)

    def metrics(self, deployment_id: str, *, range: Optional[Literal["1h", "6h", "24h", "7d"]] = None) -> DeployMetrics:
        """What its address was asked, and how it answered, a point a step over the last hour, 6 hours, day or 7 days
        (``range``; an hour when left out): its requests, its app's errors (500 or more), those Wheelmachine answered in its
        app's place, how long its app took to begin answering (p50, p90, p95 and p99, within 12.5%), the bytes it sent and
        those its visitors sent it (``bytes_in``). A minute shows about 20 seconds after it ends, and is kept 7 days and an
        hour; the last point of a step longer than a minute may hold only part of it. Each point says its CPU use, its memory
        and what its files take too (``cpu_percent``, ``memory_mb``, ``disk_mb``: its disk's, of ``disk_size_gb``, else its
        app's own folder, measured every 5 minutes)."""
        query = [("range", range)] if range else None
        data, info = self._client._json("GET", "/v1/deployments/{}/metrics".format(_id(deployment_id, "deployment_id")), query=query)
        return _answered(DeployMetrics.from_dict(data or {}), info)

    def project_metrics(
        self, project_id: str, *, range: Optional[Literal["1h", "6h", "24h", "7d"]] = None, service: Optional[str] = None
    ) -> DeployMetrics:
        """As ``metrics()``, added up over a deploy project's deployments you can see - or of one of them, by its id
        (``service``)."""
        query = [(k, v) for k, v in (("range", range), ("service", service)) if v]
        data, info = self._client._json(
            "GET", "/v1/deploy/projects/{}/metrics".format(_id(project_id, "project_id")), query=query or None
        )
        return _answered(DeployMetrics.from_dict(data or {}), info)

    def push_hook(self, deployment_id: str) -> DeployPushHook:
        """For a repository on GitLab: where GitLab sends its pushes, and the token it sends with them. Add both to the
        project on GitLab, under Settings, Webhooks, with Push events. Only the person who deployed it can."""
        data, info = self._client._json("GET", "/v1/deployments/{}/push-hook".format(_id(deployment_id, "deployment_id")))
        return _answered(DeployPushHook.from_dict(data or {}), info)

    def new_push_hook(self, deployment_id: str) -> DeployPushHook:
        """Gives its GitLab webhook a new token: the one before stops working at once, so put the new one on GitLab.
        Only the person who deployed it can."""
        data, info = self._client._json("POST", "/v1/deployments/{}/push-hook".format(_id(deployment_id, "deployment_id")))
        _held(data, info)
        return _answered(DeployPushHook.from_dict(data or {}), info)

    def detect(
        self,
        *,
        connection: Optional[str] = None,
        repo: Optional[str] = None,
        url: Optional[str] = None,
        branch: Optional[str] = None,
        folder: "os.PathLike[str] | str | None" = None,
        exclude: Optional[Sequence[str]] = None,
        gitignore: bool = True,
        reach: Optional[Union[str, Sequence[str], DeployReach]] = None,
        as_code: bool = False,
        image: Optional[str] = None,
    ) -> DeployGuess:
        """How code most likely builds and starts, a suggestion to change: a repository's, or that of a ``folder`` here, by
        the few files at its top that say so, of those ``send_folder()`` would send with the same ``exclude`` and
        ``gitignore``, with the smallest size that fits it (``size``). A link is not followed: it could lead anywhere. Code
        with a Dockerfile in its top folder is suggested built from it (``dockerfile``), whatever code is beside it; with
        ``as_code``, as when you give its build or start, code beside its Dockerfile is suggested as code. ``reach``, what it
        is to reach as ``create()`` takes it: code with a Dockerfile is read as code where that is less than everything, as
        one run from an image reaches everything for now. Or, of an ``image`` by its name as ``create()`` takes it, given alone,
        the size ``create()`` makes it at where it names none: ``ultra-2x-4gb`` for MySQL's, nothing being read of the image."""
        if image is not None:
            # (an image is asked alone: nothing of code goes beside it, so a call that gives both is refused here, unsent)
            if folder is not None or any(v is not None for v in (connection, repo, url, branch, reach)) or as_code:
                raise ValueError("give an image alone, such as detect(image='mysql:8.4')")
            data, info = self._client._json("POST", "/v1/deployments/detect", payload={"image": image}, repeatable=True)
            return _answered(DeployGuess.from_dict(data or {}), info)
        if folder is not None:
            payload: Dict[str, Any] = {"files": _detect_files(folder, exclude, gitignore)}
        else:
            payload = _given(source=_given(connection=connection, repo=repo, url=url), branch=branch)
        if reach is not None:
            payload["reach"] = _reach(reach)
        if as_code:
            payload["as_code"] = True
        data, info = self._client._json("POST", "/v1/deployments/detect", payload=payload, repeatable=True)
        return _answered(DeployGuess.from_dict(data or {}), info)

    def repos(self, *, project: Optional[str] = None, connection: Optional[str] = None) -> List[DeployRepo]:
        """The repositories you may deploy into a team (your first when left out), the most recently pushed to first."""
        query = [(k, v) for k, v in (("project", project), ("connection", connection)) if v]
        data, _ = self._client._json("GET", "/v1/deployments/repos", query=query or None)
        return [DeployRepo.from_dict(r) for r in _items(data)]

    def branches(self, *, connection: Optional[str] = None, repo: Optional[str] = None, url: Optional[str] = None) -> DeployBranches:
        """A repository's branches, and which is its default: of one of your connections (``connection`` and ``repo``), or
        a public one (``url``)."""
        query = [(k, v) for k, v in (("connection", connection), ("repo", repo), ("url", url)) if v]
        data, info = self._client._json("GET", "/v1/deployments/branches", query=query or None)
        return _answered(DeployBranches.from_dict(data or {}), info)

    def domains(self, deployment_id: str) -> List[Domain]:
        """Its own domains, the first added first: how each stands, and the two records to make in its DNS."""
        data, _ = self._client._json("GET", "/v1/deployments/{}/domains".format(_id(deployment_id, "deployment_id")))
        return [Domain.from_dict(d) for d in _items(data)]

    def add_domain(self, deployment_id: str, name: str, *, idempotency_key: Optional[str] = None) -> Domain:
        """Adds your own domain, such as shop.example.com, and answers the two records to make in its DNS, and keep: a CNAME
        that points it here, and a TXT record that proves it is yours. Once both are found it gets a certificate of its own,
        and then is ``active``: it shows what the deployment's address shows. At the top of a domain
        (example.com), where most DNS hosts take no CNAME, use an ALIAS or ANAME record, or www.example.com. Only the person
        who deployed it can. A deployment has at most 5, an account 20."""
        data, info = self._client._json(
            "POST",
            "/v1/deployments/{}/domains".format(_id(deployment_id, "deployment_id")),
            payload={"name": name},
            idempotency_key=_key(idempotency_key),
        )
        _held(data, info)
        return _answered(Domain.from_dict(data or {}), info)

    def check_domain(self, deployment_id: str, name: str) -> Domain:
        """Checks a domain's records now, from its own name servers, so that one made a moment ago is found."""
        data, info = self._client._json(
            "POST", "/v1/deployments/{}/domains/{}/check".format(_id(deployment_id, "deployment_id"), _id(name, "name")), repeatable=True
        )
        return _answered(Domain.from_dict(data or {}), info)

    def remove_domain(self, deployment_id: str, name: str) -> None:
        """Takes a domain off: from then on it shows nothing. Take its records out of your DNS too."""
        _held(*self._client._json("DELETE", "/v1/deployments/{}/domains/{}".format(_id(deployment_id, "deployment_id"), _id(name, "name"))))

    def tcp_ports(self, deployment_id: str) -> TCPPortList:
        """Its TCP ports, by the port its app listens on: the address that reaches each, the connections open at it, and those
        refused with the last one's words. Until TCP ports open, ``open`` is false and ``opens_later`` says so."""
        data, info = self._client._json("GET", "/v1/deployments/{}/tcp-ports".format(_id(deployment_id, "deployment_id")))
        return _answered(TCPPortList.from_dict(data or {}), info)

    def add_tcp_port(
        self, deployment_id: str, port: int, *, public_port: Optional[int] = None, idempotency_key: Optional[str] = None
    ) -> TCPPort:
        """Reaches the port its app listens on from anywhere - for an app that speaks something other than HTTP, such as a
        database, a message broker or a game's server - at a public port of its own, every byte both ways as it is sent, no
        TLS added: ``address``. Its public port is picked from 20000 to 29999, or is ``public_port`` where no other service
        has it. At the port it is given as ``PORT`` it follows each new version, which is then checked by whether it listens
        there unless it has a health path. A Production app only; at most 5 a deployment, and 20 an account. Only the person
        who deployed it can. Until TCP ports open, refused."""
        payload: Dict[str, Any] = {"port": port}
        if public_port is not None:
            payload["public_port"] = public_port
        data, info = self._client._json(
            "POST",
            "/v1/deployments/{}/tcp-ports".format(_id(deployment_id, "deployment_id")),
            payload=payload,
            idempotency_key=_key(idempotency_key),
        )
        _held(data, info)
        return _answered(TCPPort.from_dict(data or {}), info)

    def remove_tcp_port(self, deployment_id: str, port: int) -> None:
        """Takes the TCP port at that port off: what is open at it is closed. Its public port is kept for the deployment 30
        days: adding the same port again then gets it back."""
        _held(*self._client._json("DELETE", "/v1/deployments/{}/tcp-ports/{}".format(_id(deployment_id, "deployment_id"), int(port))))


def _detect_files(folder: "os.PathLike[str] | str", exclude: Optional[Sequence[str]] = None, gitignore: bool = True) -> Dict[str, Optional[str]]:
    """The files at a folder's top that say how it builds and starts."""
    root = _folder_to_send(folder)
    rules = _FolderRules(root, exclude, gitignore)
    rules.enter("")
    out: Dict[str, Optional[str]] = {}
    sent = 0
    for name in _DEPLOY_DETECT_NAMES:
        path = os.path.join(root, name)
        try:
            found = os.lstat(path)
        except OSError:
            continue
        if not stat.S_ISREG(found.st_mode) or rules.left_out(name, False):
            continue
        out[name] = None
        if name in _DEPLOY_DETECT_READ and found.st_size <= _DEPLOY_DETECT_MOST:
            text = _read_regular(path, found, _DEPLOY_DETECT_MOST)
            # (as the client writes it: JSON, UTF-8, nothing escaped that need not be)
            size = len(json.dumps(text, ensure_ascii=False).encode("utf-8"))
            if sent + size <= _DEPLOY_DETECT_WORDS_MOST:
                sent += size
                out[name] = text
    return out


class Apps(_Resource):
    """``client.apps``: the apps a machine carries, turned on and off - a desktop and a code editor in the browser, an
    agent's own page, a model server inside the machine, and agents run in its terminal. Each call asks the machine,
    so a paused one is woken for it. A machine with no apps answers ConflictError with the code ``no_apps``."""

    def list(self, machine_id: str) -> List[App]:
        """The machine's apps, whether each is on, and whether each AI app is in the machine (``added``) and its size
        (``bytes``)."""
        data, _ = self._client._json("GET", "/v1/machines/{}/apps".format(_id(machine_id, "machine_id")))
        return [App.from_dict(a) for a in _items(data)]

    def list_for_new_machines(self) -> List[AccountApp]:
        """Every app, and whether it is on in the machines the account makes from now on. A new machine comes with the
        agent tools, the local cloud, the screen, the code editor and Docker, and with the AI apps and Ollama off."""
        data, _ = self._client._json("GET", "/v1/apps")
        return [AccountApp.from_dict(a) for a in _items(data)]

    def turn_on_for_new_machines(self, app: str) -> AccountApp:
        """Turns an AI app, or Ollama, on in the machines the account makes from now on; machines already made keep
        their apps. Turning on one that is on is not an error. An app every new machine comes with is refused with
        ConflictError."""
        data, info = self._client._json("POST", "/v1/apps/{}/on".format(_app(app)), repeatable=True)
        return _answered(AccountApp.from_dict(data or {}), info)

    def turn_off_for_new_machines(self, app: str) -> AccountApp:
        """Turns an AI app, or Ollama, off in the machines the account makes from now on; machines already made keep
        their apps. Turning off one that is off is not an error."""
        data, info = self._client._json("POST", "/v1/apps/{}/off".format(_app(app)), repeatable=True)
        return _answered(AccountApp.from_dict(data or {}), info)

    def turn_on(self, machine_id: str, app: str, *, access_s: Optional[int] = None) -> App:
        """Turns an app on. An AI app that is not in the machine (``added`` false) is added first: it may take up to three
        minutes in all. A web app's port is opened private when it is not open, and the answer carries a one-time ``link``
        that lands on its page: the browser that opens it may reach the address for ``access_s`` seconds (60 to
        3600, 1800 by default). An app with a token of its own answers it once, in ``token``. The answer is shown
        once, so a call that may have reached the API is never sent again; only one that could not go out is."""
        data, info = self._client._json(
            "POST",
            "/v1/machines/{}/apps/{}/on".format(_id(machine_id, "machine_id"), _app(app)),
            payload=_given(access_s=access_s) or None,
            once=True,
            timeout=self._client._held(_HOLDS_APP_ON),
        )
        return _answered(App.from_dict(data or {}), info)

    def turn_off(self, machine_id: str, app: str) -> App:
        """Turns an app off. An AI app is taken out of the machine (``added`` false), its own settings kept for when it is
        added again. A web app's port is closed with it when turning it on opened it and it is still private;
        a port you opened yourself, or made public, stays open. Turning off an app that is off is not an error. The
        code editor is always on: turning it off is refused with ConflictError."""
        data, info = self._client._json(
            "POST", "/v1/machines/{}/apps/{}/off".format(_id(machine_id, "machine_id"), _app(app)), repeatable=True
        )
        return _answered(App.from_dict(data or {}), info)

    def show(self, machine_id: str, app: str) -> App:
        """Shows an app on the machine's own screen: its window opened on the desktop, signed in where it signs in,
        for a person who watches that screen in the dashboard. It may take up to two minutes. Showing an app that is
        shown already does no harm, so a call that lost its connection is sent again."""
        data, info = self._client._json(
            "POST",
            "/v1/machines/{}/apps/{}/show".format(_id(machine_id, "machine_id"), _app(app)),
            repeatable=True,
            timeout=self._client._held(_HOLDS_APP_SHOW),
        )
        return _answered(App.from_dict(data or {}), info)

    def link(self, machine_id: str, app: str, *, access_s: Optional[int] = None) -> App:
        """A fresh one-time ``link`` into a web app that is on, made as a port's link is: it opens once, within five
        minutes, and lands on the app's page. Each call makes a new link, so a call that may have reached the API is
        never sent again."""
        data, info = self._client._json(
            "POST",
            "/v1/machines/{}/apps/{}/link".format(_id(machine_id, "machine_id"), _app(app)),
            payload=_given(access_s=access_s) or None,
            once=True,
        )
        return _answered(App.from_dict(data or {}), info)

    def list_permissions(self, machine_id: str) -> List[MachinePermission]:
        """The keys and connected agents that may add and remove the machine's AI apps. A person's call: an agent's is
        refused with PermissionDeniedError."""
        data, _ = self._client._json("GET", "/v1/machines/{}/permissions".format(_id(machine_id, "machine_id")))
        return [MachinePermission.from_dict(p) for p in _items(data)]

    def give_permission(self, machine_id: str, holder_id: str) -> MachinePermission:
        """Lets a key (``key_...``) or a connected agent (``ags_...``) add and remove the machine's AI apps, and nothing else
        of the machine's; each app it adds or removes is listed by ``list_changes()``, for you to undo for 24 hours. A
        person's call. Giving it again is not an error."""
        data, info = self._client._json(
            "PUT",
            "/v1/machines/{}/permissions/{}".format(_id(machine_id, "machine_id"), _id(holder_id, "holder_id")),
            payload={"permission": "apps"},
            repeatable=True,
        )
        return _answered(MachinePermission.from_dict(data or {}), info)

    def take_permission(self, machine_id: str, holder_id: str) -> None:
        """Takes a key's or a connected agent's leave on the machine away, at once."""
        self._client._json(
            "DELETE", "/v1/machines/{}/permissions/{}".format(_id(machine_id, "machine_id"), _id(holder_id, "holder_id"))
        )

    def list_changes(self, machine_id: str) -> List[AppChange]:
        """The AI apps agents added to the machine and removed from it, newest first, and whether each can still be
        undone."""
        data, _ = self._client._json("GET", "/v1/machines/{}/app-changes".format(_id(machine_id, "machine_id")))
        return [AppChange.from_dict(x) for x in _items(data)]

    def undo_change(self, machine_id: str, change_id: str) -> AppChange:
        """Undoes an agent's change, for 24 hours after it: an app it added is taken out again, and one it removed is added
        back. A person's call. It may take up to three minutes, as turning the app on does, and is sent once."""
        data, info = self._client._json(
            "POST",
            "/v1/machines/{}/app-changes/{}/undo".format(_id(machine_id, "machine_id"), _id(change_id, "change_id")),
            payload={},
            once=True,
            timeout=self._client._held(_HOLDS_APP_ON),
        )
        return _answered(AppChange.from_dict(data or {}), info)


class Projects(_Resource):
    """``client.projects``: the account's projects, which hold its machines."""

    def create(self, name: str, *, idempotency_key: Optional[str] = None) -> Project:
        data, info = self._client._json(
            "POST", "/v1/projects", payload={"name": name}, idempotency_key=_key(idempotency_key)
        )
        return _answered(Project.from_dict(data or {}), info)

    def get(self, project_id: str) -> Project:
        data, info = self._client._json("GET", "/v1/projects/" + _id(project_id, "project_id"))
        return _answered(Project.from_dict(data or {}), info)

    def list(self, *, limit: Optional[int] = None) -> PageIterator[Project]:
        """Every project, oldest first, page after page as it is iterated."""

        def page(after: Optional[str]) -> Tuple[List[Project], Optional[str]]:
            query: List[Tuple[str, str]] = []
            if limit is not None:
                query.append(("limit", str(limit)))
            if after:
                query.append(("after", after))
            data, _ = self._client._json("GET", "/v1/projects", query=query)
            return [Project.from_dict(p) for p in _items(data)], _next(data)

        return PageIterator(page)

    def update(self, project_id: str, *, name: str) -> Project:
        """Renames it."""
        data, info = self._client._json("PATCH", "/v1/projects/" + _id(project_id, "project_id"), payload={"name": name})
        return _answered(Project.from_dict(data or {}), info)

    def delete(self, project_id: str) -> None:
        """Deletes an empty project; one that still holds machines is refused (ConflictError, project_not_empty)."""
        self._client._json("DELETE", "/v1/projects/" + _id(project_id, "project_id"))

    def rules(self, project_id: str) -> TeamRules:
        """In an organisation, a team's rules: whether its machines are handed off freely, with a manager's OK or not at
        all; whether its members fork them, every fork waiting for the OK of a full manager of the team, an owner or an
        admin, or not at all; whether open internet is allowed in it; its budget for the month and what its
        machines came to so far. Those set, else the defaults. Setting them is its full managers', owners' and admins',
        signed in to the dashboard."""
        data, info = self._client._json("GET", "/v1/projects/{}/rules".format(_id(project_id, "project_id")))
        return _answered(TeamRules.from_dict(data or {}), info)


class Keys(_Resource):
    """``client.keys``: the account's API keys. A key makes only keys no stronger than itself."""

    def list(self) -> List[Key]:
        data, _ = self._client._json("GET", "/v1/keys")
        return [Key.from_dict(k) for k in _items(data)]

    def create(
        self,
        *,
        name: str,
        scopes: Sequence[Scope],
        projects: Optional[Sequence[str]] = None,
        expires_at: Union[str, datetime, None] = None,
        rate_per_minute: Optional[int] = None,
        idempotency_key: Optional[str] = None,
        confirm_code: Optional[str] = None,
    ) -> KeyCreated:
        """Makes a key. Its ``secret`` is in this answer only: keep it somewhere safe at once.

        A key with full access (``cloud:*``), or that makes keys or gives secrets (``cloud:keys:write``,
        ``cloud:secrets:write``), needs the code we e-mail the key's person: refused without it
        (PermissionDeniedError, ``code`` ``confirm_required``, its ``confirm`` saying what for), it is sent with
        ``client.confirm_codes.send(**error.confirm)`` and given here as ``confirm_code``."""
        payload = _given(
            name=name,
            scopes=list(scopes),
            projects=list(projects) if projects is not None else None,
            expires_at=_when(expires_at) if expires_at is not None else None,
            rate_per_minute=rate_per_minute,
        )
        data, info = self._client._json("POST", "/v1/keys", payload=payload, idempotency_key=_key(idempotency_key),
                                        confirm_code=confirm_code)
        return _answered(KeyCreated.from_dict(data or {}), info)

    def revoke(self, key_id: str) -> None:
        """Revokes a key: it stops working within seconds, everywhere. A key can revoke itself."""
        self._client._json("DELETE", "/v1/keys/" + _id(key_id, "key_id"))


class ConfirmCodes(_Resource):
    """``client.confirm_codes``: the codes we e-mail for a risky step - here, making a key with full access."""

    def send(self, step: str, *, org: Optional[str] = None, to: Optional[str] = None, account: Optional[str] = None) -> ConfirmCodeSent:
        """E-mails the key's person a 6-digit code for the step, as an error's ``confirm`` says it: it works once, for
        10 minutes, for that alone. At most 5 are sent in 15 minutes."""
        payload = _given(step=step, org=org, to=to, account=account)
        data, info = self._client._json("POST", "/v1/confirm-codes", payload=payload)
        return _answered(ConfirmCodeSent.from_dict(data or {}), info)


class Secrets(_Resource):
    """``client.secrets``: values every command run in a machine given them gets as environment variables - a token,
    a database's address - set once for the account and named by each machine that gets them. A value is never shown
    again: not by these calls, not by any other."""

    def set(self, name: str, value: str, *, outside: Union[bool, Mapping[str, Any], None] = None,
            every_machine: Optional[bool] = None) -> Secret:
        """Sets a secret, or sets it anew; the machines that get it get the new value from their next command. The
        value goes in the call's body alone, and the answer is the secret without it. Setting needs a key with the
        ``cloud:secrets:write`` scope, of the whole account; an account keeps at most 200.

        An AI key - a name ``presets()`` lists, such as ``ANTHROPIC_API_KEY`` - is kept outside the machines by its
        preset and is on every machine, unless ``outside=False`` (an ordinary secret, its value in the machines given
        it) or ``every_machine=False`` (only on the machines given it). ``outside`` may also be a policy of its own:
        ``{"hosts": [...], "header": "Authorization", "format": "Bearer {value}"}``. Said whole: what is left out is
        the API's default for the name, whatever the secret was before."""
        _secret_value(value)
        payload: Dict[str, Any] = {"value": value}
        if outside is not None:
            if not isinstance(outside, (bool, Mapping)):
                raise TypeError("outside is True, False, or a policy of hosts, header and format")
            payload["outside"] = outside if isinstance(outside, bool) else dict(outside)
        if every_machine is not None:
            if not isinstance(every_machine, bool):
                raise TypeError("every_machine is True or False")
            payload["every_machine"] = every_machine
        data, info = self._client._json("PUT", "/v1/secrets/" + _secret_name(name), payload=payload)
        return _answered(Secret.from_dict(data or {}), info)

    def presets(self) -> List[SecretPreset]:
        """The AI keys the API knows by their names, in the order agents choose between them: for each, the names it
        is set under and the hosts its key is sent to."""
        data, _ = self._client._json("GET", "/v1/secrets/presets")
        return [SecretPreset.from_dict(p) for p in _items(data)]

    def list(self) -> List[Secret]:
        """The account's secrets by name, each with the machines and the deployments given it."""
        data, _ = self._client._json("GET", "/v1/secrets")
        return [Secret.from_dict(s) for s in _items(data)]

    def delete(self, name: str) -> None:
        """Deletes it, and takes it off every machine given it: set again later, it goes to none of them until it is
        given anew."""
        self._client._json("DELETE", "/v1/secrets/" + _secret_name(name))


def _team(project: Optional[str]) -> List[Tuple[str, str]]:
    """The team a choice is for, in an organisation: its project's id, as the call's query names it."""
    if project is None:
        return []
    return [("project", _id(project, "project"))]


def _model(value: str) -> str:
    """A model as a choice names it, checked before it is sent: its provider and the provider's own id for it."""
    if not isinstance(value, str) or "/" not in value:
        raise ValueError("model is its provider and the provider's own id for it, such as openai/gpt-6.1-sol")
    return value


def _allowed_path(organisation: bool, team: Optional[str], role: Optional[str], person: Optional[str]) -> str:
    """The route of a list of allowed models: the organisation's, a team's, a role's or a person's - one of the four."""
    named = [p for p in (organisation or None, team, role, person) if p is not None]
    if len(named) != 1:
        raise ValueError("name one list: organisation=True, team=, role= or person=")
    if organisation:
        return "/v1/models/allowed/organisation"
    if team is not None:
        return "/v1/models/allowed/teams/" + _id(team, "team")
    if role is not None:
        return "/v1/models/allowed/roles/" + _id(role, "role")
    return "/v1/models/allowed/people/" + _id(person or "", "person")


class Models(_Resource):
    """``client.models``: the models the account's AI keys can use, as each model's provider lists them for the key. The
    lists are read from each provider with your key, and kept for an hour; only the models an agent codes with are
    listed."""

    def list(self, *, agent: Optional[str] = None, refresh: bool = False, project: Optional[str] = None) -> ModelList:
        """The models, grouped by provider in the order agents choose between keys (``data``), and how each provider's list
        stands (``suppliers``). ``agent`` keeps the models of the providers that agent can use; ``refresh=True`` reads each
        list again when it was read more than a minute ago. Limited to a list of the models you may use in an organisation,
        its models alone, and the list (``allowed``): the one of the team ``project`` names (left out, your one team)."""
        query: List[Tuple[str, str]] = []
        if agent is not None:
            query.append(("agent", _app(agent)))
        if refresh:
            query.append(("refresh", "true"))
        query += _team(project)
        data, info = self._client._json("GET", "/v1/models", query=query)
        return _answered(ModelList.from_dict(data or {}), info)

    def allowed(self) -> List[AllowedModels]:
        """Every list of the models the organisation's people may use, the widest first: for its owners and admins."""
        data, info = self._client._json("GET", "/v1/models/allowed")
        return [_answered(AllowedModels.from_dict(x), info) for x in _items(data)]

    def allow(self, models: Sequence[str], *, organisation: bool = False, team: Optional[str] = None, role: Optional[str] = None,
              person: Optional[str] = None) -> AllowedModels:
        """Sets the models people may use - one to ten, as ``list()`` gives their ids, in order: the first is the one an
        agent starts on where its person chose none of them - for the whole organisation (``organisation=True``), a team
        (``team``, its project's id), a role (``role``: ``member``, ``approver``, ``manager`` or ``full``) or one person
        (``person``, their id); one of the four. A choice a person made that is not on the list is set aside: their
        agent starts on the list's first model it can use. For owners and admins, to whom no list applies."""
        if isinstance(models, str) or not 1 <= len(models) <= 10:
            raise ValueError("models is a list of one to ten models, such as ['openai/gpt-6.1-sol']")
        data, info = self._client._json("PUT", _allowed_path(organisation, team, role, person), payload={"models": [_model(m) for m in models]})
        return _answered(AllowedModels.from_dict(data or {}), info)

    def allow_any(self, *, organisation: bool = False, team: Optional[str] = None, role: Optional[str] = None,
                  person: Optional[str] = None) -> None:
        """Takes a list away: those it applied to may use every model again, unless another list applies to them."""
        self._client._json("DELETE", _allowed_path(organisation, team, role, person))


class Agents(_Resource):
    """``client.agents``: the agents of the account's machines, and the model each starts on - chosen for one agent, or
    one for every agent. A choice reaches running machines at once, and the others when they next start;
    an agent already running uses it from its next start. In an organisation the choices are the caller's own, in the
    team ``project`` names (left out, their one team)."""

    def list(self, *, project: Optional[str] = None) -> AgentList:
        """The agents, each with the providers it can use, the model chosen for it and what it starts on."""
        data, info = self._client._json("GET", "/v1/agents", query=_team(project))
        return _answered(AgentList.from_dict(data or {}), info)

    def choose(self, agent: str, model: str, *, project: Optional[str] = None) -> Agent:
        """Chooses the model an agent starts on, as ``client.models.list()`` gives its id (``openai/gpt-6.1-sol``). The
        model is checked with its provider as it is chosen."""
        data, info = self._client._json("PUT", "/v1/agents/{}/model".format(_app(agent)), query=_team(project),
                                        payload={"model": _model(model)})
        return _answered(Agent.from_dict(data or {}), info)

    def choose_for_every(self, model: str, *, project: Optional[str] = None) -> AgentList:
        """Chooses one model for every agent: each that can use its provider starts on it, and each agent's own choice is
        taken away."""
        data, info = self._client._json("PUT", "/v1/agents/model", query=_team(project), payload={"model": _model(model)})
        return _answered(AgentList.from_dict(data or {}), info)

    def reset(self, agent: str, *, project: Optional[str] = None) -> None:
        """Takes an agent's choice away: it starts on the model for every agent where it can, else on its default."""
        self._client._json("DELETE", "/v1/agents/{}/model".format(_app(agent)), query=_team(project))

    def reset_every(self, *, project: Optional[str] = None) -> None:
        """Takes the one model for every agent away."""
        self._client._json("DELETE", "/v1/agents/model", query=_team(project))


class Orgs(_Resource):
    """``client.orgs``: the organisations the key's person is in. Their people, invitations and teams are managed in
    the dashboard, signed in."""

    def list(self) -> List[Org]:
        """The organisations the person who made this key is in, the newest first, with their role in each. A key made
        in an organisation lists none - what else the person who made it is in is theirs - and is refused (PermissionDeniedError);
        a key of the person's own account lists them."""
        data, _ = self._client._json("GET", "/v1/orgs")
        return [Org.from_dict(o) for o in _items(data)]


class Requests(_Resource):
    """``client.requests``: in an organisation, the requests to fork a machine for someone or to hand it off to them -
    given with ``machines.fork_for`` and ``machines.hand_off``, or asked for here - a member's own forks, which
    ``machines.fork`` answers while they wait, and the repositories asked for teams; agents' calls on Deploy held under
    their account's rules (``kind="deploy"``); and agents' steps of databases their person decides (``kind="database"``).
    Approving and declining are a person's, signed in to the dashboard."""

    def list(
        self,
        *,
        open: Optional[bool] = None,
        machine: Optional[str] = None,
        limit: Optional[int] = None,
        kind: Optional[Literal["deploy", "database", "runner"]] = None,
        database: Optional[str] = None,
    ) -> PageIterator[MachineRequest]:
        """The newest first, page after page as it is iterated: those the key's person asked, those of machines they
        hold, those that would give them a machine - and to a manager of a team its machines' requests, to owners and
        admins every one. ``open=True`` gives those still waiting or being carried out alone; ``machine`` those of one
        machine, its own and the forks made of it; ``limit`` is how many come in each page (1 to 200). ``kind="deploy"``
        gives agents' calls on Deploy held under their account's rules instead, in any account; ``kind="database"``
        agents' steps of databases their person decides - with ``database``, those of one; ``kind="runner"`` runners
        asked for CI repositories (``ci.runners.ask``), in any account."""
        if kind is not None and kind not in ("deploy", "database", "runner"):
            raise ValueError("kind is 'deploy', 'database' or 'runner', or left out for forks, hand-offs and repositories")
        if database is not None and kind != "database":
            raise ValueError("database is given with kind='database'")
        base: List[Tuple[str, str]] = []
        if kind is not None:
            base.append(("kind", kind))
        if database is not None:
            base.append(("database", database))
        if open:
            base.append(("open", "true"))
        if machine is not None:
            base.append(("machine", machine))
        if limit is not None:
            base.append(("limit", str(limit)))

        def page(after: Optional[str]) -> Tuple[List[MachineRequest], Optional[str]]:
            query = base + ([("after", after)] if after else [])
            data, _ = self._client._json("GET", "/v1/requests", query=query)
            return [MachineRequest.from_dict(q) for q in _items(data)], _next(data)

        return PageIterator(page)

    def get(self, request_id: str) -> MachineRequest:
        """A request as it is now: how one answered ``approved``, and going on behind, is followed. One the key does not
        see is not found (NotFoundError)."""
        data, info = self._client._json("GET", "/v1/requests/" + _id(request_id, "request_id"))
        return _answered(MachineRequest.from_dict(data or {}), info)

    def ask(
        self,
        kind: Literal["fork", "hand_off"],
        of: str,
        *,
        team: Optional[str] = None,
        why: Optional[str] = None,
        idempotency_key: Optional[str] = None,
    ) -> MachineRequest:
        """Asks a teammate - ``of`` is their id, e-mail address or GitHub login - for a fork of one of their machines
        (``"fork"``), or for one of them (``"hand_off"``). Made with a key, it waits first for the OK of the person who made the key,
        signed in to the dashboard (``waiting_on.who`` ``asker``); then they pick which as they approve, and what the
        team's rules need of it follows. ``team`` is the team of the key's person it goes into, when it is another than
        the machine's. The same ask while it waits answers the one there is; it runs out after a day."""
        if kind not in ("fork", "hand_off"):
            raise ValueError("kind is 'fork' or 'hand_off'")
        if not isinstance(of, str) or not of:
            raise ValueError("of is the teammate: their id, e-mail address or GitHub login")
        data, info = self._client._json(
            "POST",
            "/v1/requests",
            payload=_given(kind=kind, of=of, team=team, why=why),
            idempotency_key=_key(idempotency_key),
        )
        return _answered(MachineRequest.from_dict(data or {}), info)

    def ask_for_repository(
        self,
        team: str,
        repo: str,
        *,
        access: Literal["read", "write"] = "read",
        connection: Optional[str] = None,
        why: Optional[str] = None,
        idempotency_key: Optional[str] = None,
    ) -> MachineRequest:
        """In an organisation, asks that a team of the key's person - ``team``, by its id - be given a repository of the
        organisation's code: ``repo`` is its path on its host, such as ``acme/api``, and ``access`` is ``"read"``, or
        ``"write"`` to push to it too. Made with a key, it waits first for the OK of the person who made the key, signed in
        to the dashboard (``waiting_on.who`` ``asker``); then for a full manager of the team, an owner or an admin. Once
        approved, the team is given it (``state`` ``done``, ``result`` the team's grant of it), or it fails with
        ``failure`` saying why - such as no connection reaching it. ``connection`` names the connection it is given from,
        where more than one reaches the same path. The same ask while it waits answers the one there is; a team that is
        not the person's is not found (NotFoundError), as one that does not exist is."""
        if access not in ("read", "write"):
            raise ValueError("access is 'read' or 'write'")
        if not isinstance(team, str) or not team:
            raise ValueError("team is the team it is for, by its id")
        if not isinstance(repo, str) or not repo:
            raise ValueError("repo is the repository's path on its host, such as acme/api")
        data, info = self._client._json(
            "POST",
            "/v1/requests",
            payload=_given(kind="repo", team=team, repo=repo, access=access, connection=connection, why=why),
            idempotency_key=_key(idempotency_key),
        )
        return _answered(MachineRequest.from_dict(data or {}), info)

    def take_back(self, request_id: str) -> MachineRequest:
        """Withdraws a request the key's person asked, while it waits (ConflictError once it is decided or expired)."""
        data, info = self._client._json("DELETE", "/v1/requests/" + _id(request_id, "request_id"))
        return _answered(MachineRequest.from_dict(data or {}), info)


class Audit(_Resource):
    """``client.audit``: what was done in the account, by whom - the person, and the key or sign-in they did it with -
    to which thing, and from where. Read with a key that holds every scope (``cloud:*``), and in an organisation by its
    owners and admins alone (PermissionDeniedError for anyone else)."""

    def list(
        self,
        *,
        person: Optional[str] = None,
        action: Optional[str] = None,
        since: Union[str, datetime, None] = None,
        until: Union[str, datetime, None] = None,
        limit: Optional[int] = None,
    ) -> PageIterator[AuditEvent]:
        """Every event, the newest first, page after page as it is iterated. ``person`` is one person's id;
        ``action`` what the actions begin with (``"machine."``, ``"member."``); ``since`` and ``until`` are times (an
        aware ``datetime``, or RFC 3339), ``until`` itself left out; ``limit`` is how many come in each page (1 to
        200)."""
        base = _audit_query(person, action, since, until)
        if limit is not None:
            base.append(("limit", str(limit)))

        def page(after: Optional[str]) -> Tuple[List[AuditEvent], Optional[str]]:
            query = base + ([("after", after)] if after else [])
            data, _ = self._client._json("GET", "/v1/audit", query=query)
            return [AuditEvent.from_dict(e) for e in _items(data)], _next(data)

        return PageIterator(page)

    @overload
    def export(
        self,
        format: Literal["csv", "json"] = "csv",
        *,
        person: Optional[str] = None,
        action: Optional[str] = None,
        since: Union[str, datetime, None] = None,
        until: Union[str, datetime, None] = None,
        timeout: Optional[float] = None,
    ) -> bytes: ...

    @overload
    def export(
        self,
        format: Literal["csv", "json"] = "csv",
        *,
        to: Union[str, "os.PathLike[str]", BinaryIO],
        person: Optional[str] = None,
        action: Optional[str] = None,
        since: Union[str, datetime, None] = None,
        until: Union[str, datetime, None] = None,
        timeout: Optional[float] = None,
    ) -> int: ...

    def export(
        self,
        format: Literal["csv", "json"] = "csv",
        *,
        to: Union[str, "os.PathLike[str]", BinaryIO, None] = None,
        person: Optional[str] = None,
        action: Optional[str] = None,
        since: Union[str, datetime, None] = None,
        until: Union[str, datetime, None] = None,
        timeout: Optional[float] = None,
    ) -> Union[bytes, int]:
        """The audit as a file, whole: ``"csv"`` (every field quoted, and one a spreadsheet would run begun with
        ``'``, so that it is shown and never run) or ``"json"`` (an array of events, the newest first). It covers a
        year at most - the last one when ``since`` is left out - and 100,000 events at most; asking for more is refused
        (BadRequestError) in the API's own words. Gives the file's bytes, or with ``to`` streams it into that local path
        (written whole or not at all; a new one readable by you only, as it names people and where they were) or binary
        file object and gives how many bytes came."""
        if format not in ("csv", "json"):
            raise ValueError("format is 'csv' or 'json'")
        answer = self._client._send(
            "GET",
            "/v1/audit/export",
            query=[("format", format)] + _audit_query(person, action, since, until),
            accept="text/csv" if format == "csv" else "application/json",
            timeout=timeout if timeout is not None else self._client._held(_HOLDS_EXPORT),
            buffer=to is None,
        )
        if to is None:
            return answer.content
        if hasattr(to, "write"):
            return self._client._drain(answer, to)  # type: ignore[arg-type]
        return _save(self._client, answer, os.fspath(to), 0o600)


def _audit_query(
    person: Optional[str], action: Optional[str], since: Union[str, datetime, None], until: Union[str, datetime, None]
) -> List[Tuple[str, str]]:
    """What the audit is narrowed by, as the API takes it: times in RFC 3339."""
    query: List[Tuple[str, str]] = []
    if person is not None:
        query.append(("person", person))
    if action is not None:
        query.append(("action", action))
    if since is not None:
        query.append(("since", _when(since)))
    if until is not None:
        query.append(("until", _when(until)))
    return query


class Notices(_Resource):
    """``client.notices``: the notices for your account - the one the key acts in - each with what to do. Yours are
    those about what you hold there and, to its owners, admins and billing, all of the account's; in your own account,
    all of them."""

    def list(self, *, unread: Optional[bool] = None, limit: Optional[int] = None) -> PageIterator[Notice]:
        """The newest first, page after page as it is iterated. ``unread=True`` gives those you have not read alone;
        ``limit`` is how many come in each page (1 to 200)."""
        base: List[Tuple[str, str]] = []
        if unread:
            base.append(("unread", "true"))
        if limit is not None:
            base.append(("limit", str(limit)))

        def page(after: Optional[str]) -> Tuple[List[Notice], Optional[str]]:
            query = base + ([("after", after)] if after else [])
            data, _ = self._client._json("GET", "/v1/notices", query=query)
            return [Notice.from_dict(n) for n in _items(data)], _next(data)

        return PageIterator(page)

    def read(self, notice_id: str) -> Notice:
        """Marks one of your notices read, for you alone - another person it is for still sees it unread - and gives it
        back with ``read_at`` set: the time you first did, kept however often it is marked again. One that is not yours
        is not found (NotFoundError), whether it is there or not."""
        data, info = self._client._json("POST", "/v1/notices/{}/read".format(_id(notice_id, "notice_id")), repeatable=True)
        return _answered(Notice.from_dict(data or {}), info)


class Billing(_Resource):
    """``client.billing``: the account's plan - a month's price that includes the same in usage, spent on anything.
    Running time is drawn from the plan's included usage first, then from the account's credit (``client.credit``),
    then as extra usage up to the spending limit. In an organisation the plan is the organisation's, read by its
    owners, admins and billing (PermissionDeniedError for anyone else, and for a key limited to some projects).

    Not open yet: until it is, each call's error has the ``code`` ``not_open``."""

    def plan(self) -> Plan:
        """The plan: which it is and where it is at, its period, the usage it includes with what is used and left, what
        it has drawn from the credit, and its extra usage against its spending limit. ``plan`` is None for an account
        with no plan, which runs on its credit."""
        data, info = self._client._json("GET", "/v1/billing/plan")
        return _answered(Plan.from_dict(data or {}), info)

    def set_plan_limit(self, limit: Optional[float]) -> Plan:
        """The spending limit, set: the most extra usage a period of the plan may come to, in the account's currency -
        0 for never, None for the plan's own again, its price. In your own account, you set it; in an organisation,
        its owners, and billing signed in to the dashboard. A free trial never bills extra usage and has none to set
        (ConflictError). The plan, as it is then."""
        data, info = self._client._json("PUT", "/v1/billing/plan/limit", payload={"limit": limit})
        return _answered(Plan.from_dict(data or {}), info)

    def invoices(self) -> List[PlanInvoice]:
        """The bills of an account that pays for its plan by invoice, the newest first - none for one that does not. Each
        period is billed once as it ends: the plan's month, an organisation's people beyond its plan, and the period's
        extra usage, due 30 days on."""
        data, _ = self._client._json("GET", "/v1/billing/invoices")
        return [PlanInvoice.from_dict(b) for b in _items(data)]


class Credit(_Resource):
    """``client.credit``: the account's credit - prepaid usage credit for Wheelmachine alone, counted in the account's
    currency (``currency``: US dollars, pounds sterling or euros). Your own account gets 5 of its currency in free credit
    once, and a new organisation none; machines' and deployments' running time is taken from it once a minute, one
    entry each a day; at zero or below the account cannot spend, and its machines are paused until the balance is
    above zero (``buy``). The currency can be changed until your first purchase, or until we change it for you
    (``set_currency``). In an organisation the credit is the organisation's, read by its owners, admins and billing and
    bought by its owners and billing (PermissionDeniedError for anyone else, and for a key limited to some projects)."""

    def get(self, *, limit: Optional[int] = None) -> CreditBalance:
        """The credit: what is left, whether it has run out, whether credit can be bought here yet, and its latest
        ``limit`` entries (1 to 200; 50 when left out), the newest first."""
        query = [("limit", str(limit))] if limit is not None else []
        data, info = self._client._json("GET", "/v1/credit", query=query)
        return _answered(CreditBalance.from_dict(data or {}), info)

    def entries(self, *, limit: Optional[int] = None) -> PageIterator[CreditEntry]:
        """Every entry of the credit, the newest first, page after page as it is iterated; ``limit`` is how many come
        in each page (1 to 200)."""
        base = [("limit", str(limit))] if limit is not None else []

        def page(after: Optional[str]) -> Tuple[List[CreditEntry], Optional[str]]:
            query = base + ([("after", after)] if after else [])
            data, _ = self._client._json("GET", "/v1/credit", query=query)
            return [CreditEntry.from_dict(e) for e in _items(data)], _next(data)

        return PageIterator(page)

    def buy(self, amount: int, *, idempotency_key: Optional[str] = None) -> CreditPurchase:
        """A checkout for ``amount`` of the account's currency in credit - 10, 25, 50 or 100, or, where ``buy_other``
        says so, any whole amount from its ``min`` to its ``max`` - started. Nothing is charged until it is paid in
        Paddle's checkout: open ``checkout.url`` in a browser signed in to the dashboard, in the same account. Paddle adds any sales tax or VAT and e-mails the receipt and tax invoice; the credit is there
        once Paddle says the payment is complete. Where buying credit is not set up, the error's ``code`` is
        ``not_open``."""
        data, info = self._client._json(
            "POST", "/v1/credit/purchases", payload={"amount": amount}, idempotency_key=_key(idempotency_key)
        )
        return _answered(CreditPurchase.from_dict(data or {}), info)

    def set_currency(self, currency: str) -> CreditBalance:
        """The currency the credit is counted in, changed - ``"USD"``, ``"GBP"`` or ``"EUR"`` - until your first purchase, or until we change it for you
        (ConflictError then). The credit keeps its value at Wheelmachine's rates but the
        free credit, which becomes 5 of the new currency; limits, budgets and the spend alert are turned too. In your
        own account, you change it; in an organisation, its owners and billing. The credit, as it is then."""
        data, info = self._client._json("PUT", "/v1/credit/currency", payload={"currency": currency})
        return _answered(CreditBalance.from_dict(data or {}), info)

