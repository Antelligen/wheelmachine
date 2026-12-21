"""``client.sandboxes``, ``client.jobs``, ``client.files``, ``client.ci``, ``client.cd`` and ``client.code_mode``: what an agent
works with - copies of a machine, commands left running, links that move files, a repository's checks, where its commits are live -
and Code Mode, one short program run beside the API. The names are the TypeScript library's, in snake_case."""

import os
import re
import time
from typing import Any, Dict, Iterator, List, Literal, Mapping, Optional, Sequence, Union

from ._errors import WheelmachineError
from ._models import APIObject, MachineRequest, _answered, _stamp
from ._pagination import PageIterator
from ._resources import FileData, _Resource, _given, _id, _items, _key, _next

_MACHINE_ID_LEN = 2 + 26
_LONGEST_HOLD_S = 240
# a computer's own secret a runner's claim is paired with, and the name it gives itself, as the API takes them
_CLAIM_PAIR = re.compile(r"[A-Za-z0-9_-]{32,128}")
_COMPUTER_NAME = re.compile(r"[A-Za-z0-9._-]{1,64}")


class Record(APIObject):
    """An answer of the API, read by the names it has: ``sandbox.state``, ``run.steps["passed"]``. A field that is an object
    reads as a ``Record`` too, a list of objects as a list of them; ``raw`` is the JSON, and ``last_response`` says how it came."""

    def __init__(self, raw: Mapping[str, Any]) -> None:
        _stamp(self, raw)

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "Record":
        return cls(d)

    def __getattr__(self, name: str) -> Any:
        if name.startswith("_"):
            raise AttributeError(name)
        raw = self.raw
        if name not in raw:
            raise AttributeError("{} has no field {!r}".format(raw.get("object", "this answer"), name))
        return _wrap(raw[name])

    def __getitem__(self, name: str) -> Any:
        return _wrap(self.raw[name])

    def __contains__(self, name: object) -> bool:
        return name in self.raw

    def get(self, name: str, default: Any = None) -> Any:
        return _wrap(self.raw[name]) if name in self.raw else default

    def to_dict(self) -> Dict[str, Any]:
        return dict(self.raw)

    def __repr__(self) -> str:
        return "{}({})".format(self.raw.get("object", "Record"), ", ".join("{}={!r}".format(k, v) for k, v in list(self.raw.items())[:6]))


def _wrap(value: Any) -> Any:
    if isinstance(value, dict):
        return Record(value)
    if isinstance(value, list):
        return [_wrap(v) for v in value]
    return value


def _rec(data: Any, info: Any) -> Record:
    return _answered(Record(data if isinstance(data, dict) else {}), info)


def _all(data: Any) -> List[Record]:
    return [Record(item) for item in _items(data)]


class Sandboxes(_Resource):
    """``client.sandboxes``: copies of a machine for an agent to work in. A sandbox is a machine too: its commands and files go
    through the machine routes with its id."""

    def create(
        self,
        from_: Optional[str] = None,
        *,
        task: Optional[str] = None,
        name: Optional[str] = None,
        agent: Optional[str] = None,
        secrets: Optional[bool] = None,
        network: Optional[Mapping[str, Any]] = None,
        wait_s: Optional[float] = None,
        copy: Optional[Literal["auto", "files", "live"]] = None,
        root: Optional[bool] = None,
        disk_gb: Optional[int] = None,
        idempotency_key: Optional[str] = None,
    ) -> Record:
        """Makes a sandbox: a copy of a machine - ``from_`` is its id or its name - with its files and, where ``copy`` says so,
        its programs as they are now. ``task`` says what it is for, in a few words. It gets none of the machine's secrets unless
        ``secrets`` is true. A retry after a lost connection never makes two.

        ``copy`` says how it is made: ``"auto"`` (the default) copies the machine's memory too, so its programs run on in the
        sandbox, when that is quick, and only its files when that would hold a large or busy machine still for long; ``"live"``
        always copies the memory, however long that takes; ``"files"`` copies only its files. The answer says which it was
        (``copy``: ``"live"`` or ``"files"``) and how, in one short line (``how``).

        Its commands and terminals run as the machine's do - as root on a machine made with ``root=True`` - unless ``root``
        says otherwise. ``disk_gb`` gives it a bigger disk than its machine's, in GB: at least the machine's (20) and at most
        100; the answer that made it says its size (``disk_gb``).

        ``wait_s`` is how long to wait for it to be running: 60 seconds when left out, 240 at most. Still being made then, it is
        answered, not refused: its ``state`` is ``"starting"``, and it goes on being made, is listed, and runs once it is ready.
        A refusal says why in its ``detail``.

        With no ``from_``, it is made from the template: a new machine, in one call, with nothing of any machine in it and nothing
        to apply its changes to (``secrets`` and ``copy`` are of a machine's sandbox, and are left out). It runs as its user
        unless ``root`` is true."""
        sent = None if wait_s is None else min(wait_s, _LONGEST_HOLD_S)
        if from_ is None:
            if secrets is not None or copy is not None:
                raise ValueError("secrets and copy are of a machine's sandbox: give from_, or leave them out")
            data, info = self._client._json(
                "POST",
                "/v1/sandboxes",
                payload=_given(name=name, agent=agent, doing=task, network=dict(network) if network is not None else None, wait_s=sent,
                               root=root, disk_gb=disk_gb) or {},
                idempotency_key=_key(idempotency_key),
                timeout=self._client._held((sent if sent is not None else 60.0)),
            )
            return _rec(data, info)
        if not isinstance(from_, str) or not from_:
            raise ValueError("from_ is a machine's id or name")
        machine = self._machine_id(from_)
        data, info = self._client._json(
            "POST",
            "/v1/machines/{}/sandboxes".format(_id(machine, "from_")),
            payload=_given(name=name, agent=agent, doing=task, secrets=secrets, network=dict(network) if network is not None else None, wait_s=sent,
                           copy=copy, root=root, disk_gb=disk_gb) or {},
            idempotency_key=_key(idempotency_key),
            timeout=self._client._held((sent if sent is not None else 60.0)),
        )
        return _rec(data, info)

    def list(self, from_: Optional[str] = None) -> List[Record]:
        """The sandboxes of one machine (its id or name) not yet applied or deleted, newest first; with none, those made from
        the template."""
        if from_ is None:
            data, _ = self._client._json("GET", "/v1/sandboxes")
            return _all(data)
        machine = self._machine_id(from_)
        data, _ = self._client._json("GET", "/v1/machines/{}/sandboxes".format(_id(machine, "from_")))
        return _all(data)

    def get(self, sandbox_id: str) -> Record:
        data, info = self._client._json("GET", "/v1/sandboxes/" + _id(sandbox_id, "sandbox_id"))
        return _rec(data, info)

    def run(self, sandbox_id: str, command: Union[str, Sequence[str], None] = None, *, shell: Optional[str] = None,
            env: Optional[Mapping[str, str]] = None, cwd: Optional[str] = None, user: Optional[str] = None) -> Record:
        """Runs a command in the sandbox and gives what it wrote: the words as a list (no shell), or a line for ``sh -lc`` as a
        string. It runs as the sandbox runs its commands - as root where it was made so - unless ``user`` says otherwise. At most
        10 minutes."""
        if isinstance(command, str):
            shell, command = command, None
        if (command is None) == (shell is None):
            raise ValueError("give the command (a list of words, or a line for the shell), one of the two")
        payload = _given(command=[str(w) for w in command] if command is not None else None, shell=shell,
                         env=dict(env) if env is not None else None, cwd=cwd, user=user)
        data, info = self._client._json("POST", "/v1/machines/{}/exec".format(_id(sandbox_id, "sandbox_id")), payload=payload,
                                        command=True, timeout=self._client._held(600.0))
        return _rec(data, info)

    def read_file(self, sandbox_id: str, path: str) -> str:
        """Reads a file of the sandbox (``work/...`` or ``home/...``) as text."""
        answer = self._client._send("GET", "/v1/machines/{}/files".format(_id(sandbox_id, "sandbox_id")), query=[("path", path)],
                                    accept="application/octet-stream", buffer=True)
        return answer.content.decode("utf-8", "replace")

    def write_file(self, sandbox_id: str, path: str, data: Union[str, FileData]) -> None:
        """Writes a file in the sandbox (``work/...`` or ``home/...``), making the folders on the way."""
        from ._resources import Machines

        Machines(self._client).write_file(sandbox_id, path, data.encode("utf-8") if isinstance(data, str) else data)

    def changes(self, sandbox_id: str, *, diff: Optional[bool] = None) -> Record:
        """What changed in the sandbox since it was made: each repository's files, commits and lines, and the files outside any.
        ``diff=False`` leaves the lines out."""
        query = [] if diff is None else [("diff", "true" if diff else "false")]
        data, info = self._client._json("GET", "/v1/sandboxes/{}/changes".format(_id(sandbox_id, "sandbox_id")), query=query)
        return _rec(data, info)

    def save(self, sandbox_id: str) -> Record:
        """Saves the sandbox as it is now, memory and files: a point to ``rewind`` to."""
        data, info = self._client._json("POST", "/v1/sandboxes/{}/saves".format(_id(sandbox_id, "sandbox_id")), once=True)
        return _rec(data, info)

    def saves(self, sandbox_id: str) -> List[Record]:
        """The sandbox's saves, oldest first."""
        data, _ = self._client._json("GET", "/v1/sandboxes/{}/saves".format(_id(sandbox_id, "sandbox_id")))
        return _all(data)

    def rewind(self, sandbox_id: str, save: str) -> Record:
        """Rewinds the sandbox to one of its saves; it is saved first as it stands (``before``), to undo the rewind."""
        _id(save, "save")
        data, info = self._client._json("POST", "/v1/sandboxes/{}/rewind".format(_id(sandbox_id, "sandbox_id")), payload={"save": save}, once=True)
        return _rec(data, info)

    def apply(
        self,
        sandbox_id: str,
        *,
        on_conflict: Optional[str] = None,
        choose: Optional[Mapping[str, str]] = None,
        dry_run: Optional[bool] = None,
        keep: Optional[bool] = None,
    ) -> Record:
        """Copies the sandbox's changes into the machine it was made from, at once and all of it or none: text changed in different
        places is merged, and where the same lines clash, or a file that is not text was changed on both sides, nothing lands and the
        sandbox is brought up to date at once, as ``update`` does: the answer's ``clash`` gives each clashing file with its regions (lines in
        the file as it now stands, the sandbox's and the machine's) and the machine's own change as a diff, the files that came in, and the
        next step - fix the marked lines, then apply again. The answer's
        ``message`` says in one line what happened; ``apply`` and ``undo_until`` name the apply the machine's person may undo for
        24 hours; ``commits`` says where the sandbox's commits went (as commits: on the branch ``sandbox/<name>`` in the machine,
        and the machine's own branch taken up to them when it had not moved). ``on_conflict`` and ``choose`` settle clashes by path
        for callers of before. ``dry_run`` writes nothing and says what would be done. The sandbox is deleted once applied, unless
        ``keep``."""
        data, info = self._client._json(
            "POST",
            "/v1/sandboxes/{}/apply".format(_id(sandbox_id, "sandbox_id")),
            payload=_given(on_conflict=on_conflict, choose=dict(choose) if choose is not None else None, dry_run=dry_run, keep=keep) or {},
            once=True,
            timeout=self._client._held(240.0),
        )
        return _rec(data, info)

    def update(self, sandbox_id: str) -> Record:
        """Brings the machine's latest files into the sandbox, merged with the sandbox's own changes (the clashing lines marked as git
        marks them), and sets the sandbox's start to that point: fix the files in ``clashes`` there, then apply again. ``clean``
        says there was no clash."""
        data, info = self._client._json("POST", "/v1/sandboxes/{}/update".format(_id(sandbox_id, "sandbox_id")), payload={}, once=True,
                                        timeout=self._client._held(240.0))
        return _rec(data, info)

    def applies(self, machine_id: str) -> List[Record]:
        """What sandboxes applied to a machine, newest first: each apply's files and commits, and whether it can still be undone."""
        data, _ = self._client._json("GET", "/v1/machines/{}/applies".format(_id(machine_id, "machine_id")))
        return _all(data)

    def undo(self, machine_id: str, apply_id: str, *, put_back: Optional[Sequence[str]] = None) -> Record:
        """Puts back what an apply wrote into a machine, for 24 hours after it: a person's call - a key that reaches sandboxes alone
        is refused. A file changed in the machine since is left as it is and listed in ``left``, unless ``put_back`` names its path
        (``work/...``)."""
        data, info = self._client._json("POST", "/v1/machines/{}/applies/{}/undo".format(_id(machine_id, "machine_id"), _id(apply_id, "apply_id")),
                                        payload=_given(put_back=[str(p) for p in put_back] if put_back is not None else None) or {}, once=True,
                                        timeout=self._client._held(240.0))
        return _rec(data, info)

    def keep(self, sandbox_id: str, *, on_conflict: Optional[str] = None, choose: Optional[Mapping[str, str]] = None) -> Record:
        """Applies the changes and keeps the sandbox (``apply`` with ``keep=True``)."""
        return self.apply(sandbox_id, on_conflict=on_conflict, choose=choose, keep=True)

    def delete(self, sandbox_id: str) -> None:
        """Deletes the sandbox, its files and its saves. Nothing of it reaches the machine it was made from."""
        self._client._json("DELETE", "/v1/sandboxes/" + _id(sandbox_id, "sandbox_id"))

    def _machine_id(self, from_: str) -> str:
        if len(from_) == _MACHINE_ID_LEN and from_.startswith("m_"):
            return from_
        found = [m for m in self._client.machines.list() if m.name == from_]
        if not found:
            raise WheelmachineError('no machine of yours is named "{}": give its id (m_...) or its exact name'.format(from_))
        if len(found) > 1:
            raise WheelmachineError('more than one machine is named "{}": give its id (m_...)'.format(from_))
        return found[0].id


class Jobs(_Resource):
    """``client.jobs``: a command left running in a machine or sandbox, read and stopped later."""

    def start(self, machine_id: str, *, command: Optional[Sequence[str]] = None, shell: Optional[str] = None,
              env: Optional[Mapping[str, str]] = None, cwd: Optional[str] = None, idempotency_key: Optional[str] = None) -> Record:
        """Starts a command in a machine (or a sandbox) and leaves it running, with no time limit. A retry never starts two."""
        if isinstance(command, (str, bytes)):
            raise TypeError("command is a list of words, such as ['ls', '-la']; a line for the shell goes in shell=")
        if (command is None) == (shell is None):
            raise ValueError("give command (a list of words) or shell (a line for sh), one of the two")
        payload = _given(command=[str(w) for w in command] if command is not None else None, shell=shell,
                         env=dict(env) if env is not None else None, cwd=cwd)
        data, info = self._client._json("POST", "/v1/machines/{}/jobs".format(_id(machine_id, "machine_id")), payload=payload,
                                        idempotency_key=_key(idempotency_key))
        return _rec(data, info)

    def get(self, machine_id: str, job_id: str, *, offset: Optional[int] = None, max_bytes: Optional[int] = None,
            wait_s: Optional[float] = None) -> Record:
        """A job, and a part of its log. With ``wait_s`` (at most 600) it waits for the job to end first, then answers as it stands."""
        query: List = []
        if offset is not None:
            query.append(("offset", str(offset)))
        if max_bytes is not None:
            query.append(("max_bytes", str(max_bytes)))
        wait = min(max(wait_s or 0.0, 0.0), 600.0)
        if wait > 0:
            query.append(("wait_s", "{:g}".format(wait)))
        data, info = self._client._json("GET", "/v1/machines/{}/jobs/{}".format(_id(machine_id, "machine_id"), _id(job_id, "job_id")), query=query)
        return _rec(data, info)

    def list(self, machine_id: str) -> List[Record]:
        """A machine's jobs, the newest first, at most 100."""
        data, _ = self._client._json("GET", "/v1/machines/{}/jobs".format(_id(machine_id, "machine_id")))
        return _all(data)

    def stop(self, machine_id: str, job_id: str) -> Record:
        """Stops a job and everything it started. One that has ended is answered as it is."""
        data, info = self._client._json("POST", "/v1/machines/{}/jobs/{}/stop".format(_id(machine_id, "machine_id"), _id(job_id, "job_id")), repeatable=True)
        return _rec(data, info)


class Files(_Resource):
    """``client.files``: one-time links to upload or download a file or folder of a machine or sandbox."""

    def upload_link(self, machine_id: str, path: str, *, archive: Optional[str] = None, expires_in_s: Optional[int] = None) -> Record:
        """A link to upload one file to ``path`` (or with ``archive`` an archive unpacked into a folder): ``curl -fsS -T file URL``.
        It works once, needs no key, and runs out; keep it out of logs."""
        return self._link(machine_id, path, "PUT", archive, expires_in_s)

    def download_link(self, machine_id: str, path: str, *, archive: Optional[str] = None, expires_in_s: Optional[int] = None) -> Record:
        """A link to download the file at ``path``, or with ``archive`` the folder as one archive: ``curl -fsS -o out URL``.
        It works once, needs no key, and runs out; keep it out of logs."""
        return self._link(machine_id, path, "GET", archive, expires_in_s)

    def _link(self, machine_id: str, path: str, method: str, archive: Optional[str], expires_in_s: Optional[int]) -> Record:
        data, info = self._client._json(
            "POST", "/v1/machines/{}/transfers".format(_id(machine_id, "machine_id")),
            payload=_given(path=path, method=method, archive=archive, expires_in_s=expires_in_s), once=True)
        return _rec(data, info)


def _q(**fields: Any) -> List:
    return [(k, str(v).lower() if isinstance(v, bool) else str(v)) for k, v in fields.items() if v is not None]


class CIRepos(_Resource):
    def list(self) -> List[Record]:
        """The repositories set up for CI that you reach, each with the state of its worker and its ``rules``: what its branch's
        rules on GitHub wait for before a pull request may merge, and what to change."""
        data, _ = self._client._json("GET", "/v1/ci/repos")
        return _all(data)

    def get(self, ci_repo_id: str) -> Record:
        """A repository set up for CI, its worker, and its ``rules``: what its branch's rules on GitHub wait for before a pull
        request may merge, whether Wheelflow posts each check, and what to change - ``asks``, whether they ask for a change, and
        ``add_app``, where to add the Wheelflow CI app to the repository, where they ask for that."""
        data, info = self._client._json("GET", "/v1/ci/repos/" + _id(ci_repo_id, "ci_repo_id"))
        return _rec(data, info)

    def create(self, repo: str, *, host: Optional[str] = None, branch: Optional[str] = None, project: Optional[str] = None,
               cpus: Optional[int] = None, idempotency_key: Optional[str] = None) -> Record:
        """Sets a repository up for CI: a warm worker is made for it, on Wheelflow's own CI machines - made for CI and CD alone,
        ``cpus`` 2, 2 CPUs and 8 GB (4 and 8 open later) - and it answers at once, the worker ``making``; follow it with ``get``
        until it is ``ready``. The repository must be given to the team from a GitHub or GitLab connection first. Its ``rules``
        say what its branch's rules on GitHub wait for before a pull request may merge, and what to change."""
        data, info = self._client._json("POST", "/v1/ci/repos", payload=_given(repo=repo, host=host, branch=branch, project=project, cpus=cpus),
                                        idempotency_key=_key(idempotency_key))
        return _rec(data, info)

    _ALERTS = ("cant_start", "failed", "fixed", "slow", "email", "slack", "slack_on", "folded")

    def update(self, ci_repo_id: str, *, timeout: Optional[str] = None, keep: Optional[str] = None, new_badge: Optional[bool] = None,
               paused: Optional[bool] = None, skip_marked: Optional[bool] = None, cancel_older: Optional[bool] = None,
               agents_rerun: Optional[bool] = None, forks: Optional[str] = None, first_timers: Optional[str] = None,
               oidc: Optional[bool] = None, queue: Optional[str] = None, queue_branches: Optional[Sequence[str]] = None,
               queue_depth: Optional[int] = None, queue_method: Optional[str] = None, queue_retry_off: Optional[bool] = None,
               fix_clashes: Optional[str] = None, fix_scope: Optional[str] = None, fix_failures: Optional[str] = None,
               revert_breaks: Optional[str] = None, fix_model: Optional[str] = None, fix_cap_usd: Optional[float] = None, fix_month_usd: Optional[float] = None,
               cpus: Optional[int] = None, webhook: Optional[str] = None, webhook_on: Optional[bool] = None,
               alerts: Optional[Mapping[str, Any]] = None) -> Record:
        """Changes a repository's settings: each given is changed, the rest stay as they are. ``timeout`` is how long a run may go
        before it is stopped and fails, saying the step it was in: ``15m``, ``30m``, ``1h`` or ``6h``. ``keep`` is how long a run's
        logs are kept after it ends: ``7d``, ``30d`` or ``90d``. ``new_badge=True`` gives its badge - ``badge.url``, a picture of its
        newest result read with no key - a new address, and the one before answers no more. ``paused=True`` pauses it - a push, a
        pull request or a schedule begins no run, and a run asked for is refused - and ``paused=False`` resumes it.
        ``skip_marked``, ``True`` at first: a push whose newest commit's message holds ``[skip ci]``, ``[ci skip]``, ``[no ci]``,
        ``[skip actions]`` or ``[actions skip]`` begins no run; ``False`` runs those too. ``cancel_older``, ``True`` at first: a
        push's or a pull request's run on a branch cancels the runs a push or a pull request began there before it that are still
        going, each saying the newer commit - never on the branch its worker follows, nor a run asked for with ``ci.runs.start()``
        or ``ci.runs.rerun()``; ``False`` lets them run to their end. ``agents_rerun``, ``True`` at first: agents may run its runs
        again and open a failed run where it failed; ``False`` refuses each to an agent (403), never to a person, and only a person
        changes it. ``forks``, ``"sealed"`` at first: a pull request from a fork runs with no secret, none of what the
        repository's other runs reach, and its pull request's commit alone fetched; ``"off"`` runs none. A workflow's
        ``pull_request_target`` run for a pull request from a fork is never sealed - it gets the repository's secrets, since
        it runs the default branch's code - and ``"off"`` stops it too. ``first_timers``,
        ``"ask"`` at first: a first-time contributor's pull request from a fork, and GitHub's Re-run of a fork's pull request
        asked by someone who may not write to the repository, wait for a person to start them (``ci.runs.start_waiting()``, or
        Run it on GitHub); ``"run"`` starts one from a fork at once, sealed - refused to an agent (403) while ``agents_rerun`` is
        off. ``oidc``, ``True`` at first: each run's steps may sign in to AWS, Google Cloud or Azure with a token of their own
        and no stored key - they find ``WHEELMACHINE_OIDC_REQUEST_URL`` and ``WHEELMACHINE_OIDC_REQUEST_TOKEN``, but for a pull
        request from a fork - and the repository's ``oidc`` says the issuer and subjects to paste into a cloud's trust rule;
        ``False`` gives them none, and an agent may turn it off, never on. ``queue="on"`` turns Wheelflow's own merge queue on,
        for a repository on GitHub (``ci.queue``) - refused (409) for a branch whose rules on GitHub require GitHub's own merge
        queue, or branches up to date before merging - and ``"off"`` takes every pull request out; ``queue_branches`` are the
        branches it is on for, names or patterns, ``[]`` for the branch its worker follows, as at first; ``queue_depth``, 1 to 20,
        how many of a line are tested at once (5); ``queue_method``, how its pull requests are merged - ``"merge"`` at first,
        ``"squash"`` or ``"rebase"``; and ``queue_retry_off=True`` takes a pull request whose test failed out at once, where at
        first it runs once more. ``fix_clashes="queue"`` - at first, where the account keeps an Anthropic key as the secret
        ``ANTHROPIC_API_KEY`` - has Wheelflow's clash fixer fix a queued pull request that clashes with its branch (``ci.fixes``),
        and ``"off"`` takes it out, clashing; ``fix_scope``, ``"clashes"`` at first - the clashing lines alone, and the lock files
        beside them - or ``"wide"``, a little more; ``fix_failures="pulls"`` has a pull request of the repository's own whose
        checks failed fixed with nobody asking - its code changed so that the steps that failed pass, never a test or how the
        checks run, and pushed to its branch as one commit once those steps ran again and passed - and ``"off"``, as at first,
        leaves that to its people; ``revert_breaks="pulls"`` has a push to the branch its worker follows whose checks failed,
        where the push before it there passed at its parent, reverted with nobody asking - in a pull request of its own, opened
        once each step that failed ran again on the revert and passed, every other check with them; nothing is pushed to the
        branch itself, and no key is needed - and ``"off"``, as at first, leaves that to its people; ``fix_model``, the model that
        fixes, Sonnet 5.5 at first; ``fix_cap_usd``, 0.25 to 20, the most a fix may cost on the account's key, $2 at first; and
        ``fix_month_usd``, 1 to 1000, the most a month of its fixes may cost, $50 at first. An agent may turn the fixer and its
        reverts off, keep it to the clashing lines and lower its caps - never the other way (403). ``cpus`` - 2, 2 CPUs and 8 GB, on Wheelflow's own CI machines; 4 and 8 open later - is
        the size of its worker and its runs' copies, from when its worker is next made warm: one set up before has 2 GB for each
        CPU until it is said. ``webhook`` is an ``https://`` address
        each run's end is sent to as JSON, signed - ``Wheelmachine-Signature: sha256=`` and the body's HMAC-SHA256 under its secret,
        which the answer's ``webhook.secret`` says this once - and ``""`` takes it away; ``webhook_on=False`` stops sending, its
        address and secret kept. ``alerts`` changes who is told, and how, when a run fails, is fixed, is much slower than usual, or
        runs can't start - each key given, the rest as they are, each on at first, and told to the person who pushed: ``failed``;
        ``fixed``, a run that passed on a branch whose run before it failed; ``slow``, a run that took more than 1.5 times its
        usual and 30 seconds more at least (its ``slow``); ``cant_start``, told to their agents too; ``email``; ``folded``, a
        failing step told once on its branch until a run passes there, and a slow run once a day of the same kind and step;
        ``slack``, a Slack incoming webhook's address
        (``https://hooks.slack.com/services/...``) they go to as well, never shown again but for its last 4 characters - ``""``
        takes it away - and ``slack_on``, its switch. A repository's ``alerts`` says them, and its ``alarm`` why its runs can't
        start, and since when. In an organisation, its owners and admins change them."""
        if alerts is not None:
            unknown = sorted(set(alerts) - set(self._ALERTS))
            if unknown:
                raise ValueError("alerts takes {}: not {}".format(", ".join(self._ALERTS), ", ".join(unknown)))
        data, info = self._client._json("PATCH", "/v1/ci/repos/" + _id(ci_repo_id, "ci_repo_id"),
                                        payload=_given(timeout=timeout, keep=keep, new_badge=new_badge, paused=paused,
                                                       skip_marked=skip_marked, cancel_older=cancel_older, agents_rerun=agents_rerun,
                                                       forks=forks, first_timers=first_timers, oidc=oidc, queue=queue,
                                                       queue_branches=list(queue_branches) if queue_branches is not None else None,
                                                       queue_depth=queue_depth, queue_method=queue_method,
                                                       queue_retry_off=queue_retry_off, fix_clashes=fix_clashes,
                                                       fix_scope=fix_scope, fix_failures=fix_failures,
                                                       revert_breaks=revert_breaks, fix_model=fix_model,
                                                       fix_cap_usd=fix_cap_usd,
                                                       fix_month_usd=fix_month_usd, cpus=cpus,
                                                       webhook=webhook, webhook_on=webhook_on,
                                                       alerts=dict(alerts) if alerts is not None else None))
        return _rec(data, info)

    def delete(self, ci_repo_id: str) -> None:
        """Stops checking a repository: its worker is deleted, and every copy of it still kept."""
        self._client._json("DELETE", "/v1/ci/repos/" + _id(ci_repo_id, "ci_repo_id"))

    def refresh(self, ci_repo_id: str) -> Record:
        """Brings a repository's worker up to its branch's newest commit now, as a push to the branch does, so that the runs after it
        start warm. Dependencies are installed where a lockfile changed and the steps the commit reaches are run; a worker that failed
        or was deleted is made again. It answers at once, the worker ``warming``: follow it with ``get`` until it is ``ready``."""
        data, info = self._client._json("POST", "/v1/ci/repos/" + _id(ci_repo_id, "ci_repo_id") + "/refresh")
        return _rec(data, info)

    def days(self, ci_repo_id: str, *, days: Optional[int] = None) -> Record:
        """A repository's runs by day, UTC - the last 7, or ``days`` of them up to 31 - in its ``days``, the newest first and today's
        so far, with the days' sums: how many ``passed``, ``failed``, were ``canceled`` or ended in an error, each error by its
        cause in ``error_causes`` (``worker``, ``copy``, ``runner`` or ``restart``, on Wheelmachine's side; ``account``, ``change``
        or ``other``), and how many times a run started again by itself after an error on Wheelmachine's side, ``started_again``."""
        data, info = self._client._json("GET", "/v1/ci/repos/{}/days".format(_id(ci_repo_id, "ci_repo_id")), query=_q(days=days))
        return _rec(data, info)


class CIRunner(Record):
    """A repository's runner, as ``ci.runners`` answers it. Its ``token``, ``wmcr_...``, is in the answer that made it alone, and is
    never printed with it."""

    def __repr__(self) -> str:
        shown = [(k, v) for k, v in self.raw.items() if k != "token"][:6]
        return "{}({})".format(self.raw.get("object", "Record"), ", ".join("{}={!r}".format(k, v) for k, v in shown))


class CIRunnerClaim(Record):
    """A claim of a runner asked for, as ``ci.runners.claim`` answers it: ``state`` ``waiting`` while its ask waits for a person -
    claim again after ``retry_after_s`` - or ``claimed``, with the ``runner`` and its ``token``, ``wmcr_...``, in this answer
    alone. The token is never printed with it."""

    def __repr__(self) -> str:
        shown = [(k, v) for k, v in self.raw.items() if k not in ("token", "runner")][:6]
        return "{}({})".format(self.raw.get("object", "Record"), ", ".join("{}={!r}".format(k, v) for k, v in shown))


class CIRunners(_Resource):
    """A repository's runners of its person's own: each a token that computers of theirs - a sandbox of any provider's, a server, a
    laptop - start ``wm ci runner`` with, to do part of the work of the repository's runs. Listing them, and asking for one, are
    for agents' keys too; making and withdrawing one is for a person's key alone, never an agent's - in an organisation, its
    owners' and admins'."""

    def list(self, ci_repo_id: str) -> List[CIRunner]:
        """A repository's runners, the oldest first, never their tokens: how many of each one's computers are ``linked`` now and
        ``busy``, and each computer as it said itself as it linked. A computer says its system, processors, memory and free disk,
        and the run it works on."""
        data, _ = self._client._json("GET", "/v1/ci/repos/{}/runners".format(_id(ci_repo_id, "ci_repo_id")))
        return [CIRunner(item) for item in _items(data)]

    def create(self, ci_repo_id: str, *, name: Optional[str] = None) -> CIRunner:
        """For a person's key, never an agent's: makes a runner for a repository, called ``name`` - ``runner`` where it is left out
        - and answers it with its ``token``, ``wmcr_...``, in this answer alone: keep it as a secret. Start ``wm ci runner`` on each
        computer that is to do the repository's runs' work, the token in its environment as ``WM_CI_RUNNER_TOKEN`` or in a file
        named with ``--token-file``, never on its command line. It is sent once: a call sent again could make two runners, the
        token of one of them seen by nobody. A repository has 64 runners at most (409)."""
        data, info = self._client._json("POST", "/v1/ci/repos/{}/runners".format(_id(ci_repo_id, "ci_repo_id")),
                                        payload=_given(name=name) or None, once=True)
        return _answered(CIRunner(data if isinstance(data, dict) else {}), info)

    def delete(self, ci_repo_id: str, ci_runner_id: str) -> None:
        """For a person's key, as making one is: withdraws a repository's runner. Its token opens nothing after this, and each of
        its computers' links ends: a run's part one of them was doing is done again elsewhere."""
        self._client._json("DELETE", "/v1/ci/repos/{}/runners/{}".format(_id(ci_repo_id, "ci_repo_id"), _id(ci_runner_id, "ci_runner_id")))

    def ask(self, repo: str, *, name: Optional[str] = None, why: Optional[str] = None,
            idempotency_key: Optional[str] = None) -> MachineRequest:
        """Asks the key's person for a runner of a repository - ``repo`` is its CI id (``ci_...``) or its path, such as
        ``acme/api`` - for an agent's key too. The ask waits for the person's approval, signed in to the dashboard's Requests
        page, and in an organisation then for an owner's or an admin's; nothing is made before. Answers the ask, with its
        ``claim`` in this answer alone: the code the computer that is to do the work claims the runner's token with, and the one
        command that does it there, ``WM_CI_RUNNER_CLAIM=<code> wm ci runner``, the code in its environment and never on its
        command line. Keep the code as a secret until it is used: whoever holds it can claim the runner on a computer of theirs,
        until the first computer to claim it is paired with the ask - which the ask names (``computer``) for the person who
        approves it. A key has 5 asks for runners waiting at most (ConflictError)."""
        if not isinstance(repo, str) or not repo.strip():
            raise ValueError("repo is the repository: its CI id (ci_...) or its path, such as acme/api")
        data, info = self._client._json("POST", "/v1/requests", payload=_given(kind="runner", repo=repo, name=name, why=why),
                                        idempotency_key=_key(idempotency_key))
        return _answered(MachineRequest.from_dict(data or {}), info)

    def claim(self, code: str, pair: str, *, computer: Optional[str] = None) -> CIRunnerClaim:
        """Claims the runner an ask made, with the ask's code (``wmcc_...``) in place of the client's key: one call. ``pair`` is a
        secret of this computer's own - 32 to 128 letters, digits, ``-`` and ``_``, as ``secrets.token_urlsafe(32)`` makes one -
        sent at every claim of the code, the same each time: keep it with the code. The first claim pairs the ask with this
        computer, and the ask names it to the person who approves it by ``computer``, its name (letters, digits, ``.``, ``_``
        and ``-``); a claim with another ``pair`` is refused after (ConflictError). While the ask waits it answers ``state``
        ``waiting``, to be claimed again after ``retry_after_s``; once a person approved it, within the hour, it answers
        ``claimed``, with the ``runner`` and a fresh ``token`` for it, once - keep it as a secret - and the code opens nothing
        after. A code used, declined, run out or taken back, or of an ask whose asker no longer has it, is not found
        (NotFoundError), in the same words whatever it is. It is sent once: a claim lost on the way may have used the code."""
        if not isinstance(code, str) or not code.strip().startswith("wmcc_"):
            raise ValueError("code is the claim's code, wmcc_..., as the ask for the runner answered it")
        if not isinstance(pair, str) or not _CLAIM_PAIR.fullmatch(pair):
            raise ValueError("pair is a secret of this computer's own: 32 to 128 letters, digits, - and _, the same at every claim of the code")
        if computer is not None and (not isinstance(computer, str) or not _COMPUTER_NAME.fullmatch(computer)):
            raise ValueError("computer is this computer's name: letters, digits, '.', '_' and '-', up to 64")
        data, info = self._client._json("POST", "/v1/ci/runners/claim", payload=_given(pair=pair, computer=computer), once=True,
                                        key=code.strip())
        return _answered(CIRunnerClaim(data if isinstance(data, dict) else {}), info)


class CIWorkflows(_Resource):
    def list(self, ci_repo_id: str, *, commit: Optional[str] = None) -> Record:
        """A repository's GitHub workflow files, as Wheelflow reads them, at its worker's commit or at ``commit`` (a full hash):
        each file's ``problems`` at their lines - GitHub runs no file with one - its ``triggers``, the events that start it and
        whether Wheelflow hears them, the ``inputs`` a run asked for by hand takes, and its ``jobs``, each leg's check named as
        GitHub names it and saying whether it runs here, or why not. ``secrets_missing`` names the secrets a file reads that its
        runs are not given. A repository on GitLab has none."""
        data, info = self._client._json("GET", "/v1/ci/repos/" + _id(ci_repo_id, "ci_repo_id") + "/workflows", query=_q(commit=commit))
        return _rec(data, info)


class CIRuns(_Resource):
    _ENDED = ("passed", "failed", "error", "canceled")

    def list(self, *, ci_repo: Optional[str] = None, limit: Optional[int] = None) -> List[Record]:
        """CI runs, the newest first; ``ci_repo`` keeps to one repository's, ``limit`` is 1 to 200 (50)."""
        data, _ = self._client._json("GET", "/v1/ci/runs", query=_q(ci_repo=ci_repo, limit=limit))
        return _all(data)

    def get(self, ci_run_id: str) -> Record:
        """A CI run, with each failure and the steps' counts; ``coverage_percent`` where its steps wrote coverage reports; and
        ``slow`` - ``usual_ms``, ``took_ms``, ``step`` and ``step_more_ms`` - where it took much longer than its usual, else ``None``.
        Its ``why`` is ``merge_group`` for a group GitHub's merge queue tests: its ``branch`` the queue's branch for it, and its
        ``pull_request`` the pull request the group ends with; ``schedule`` for a schedule's - the repository's, or a workflow's
        cron - ``release`` for one a release on GitHub started, its ``branch`` the release's tag, ``tag`` for one a tag's push
        on GitHub started, its ``branch`` the tag, and ``workflow_run`` for one a run of another workflow here started as it was
        requested, began or ended, on the default branch. A run with a stack says each pull request with the ``head`` merged
        (``stack``), the ``tree`` they made, and ``clash``: the one that did not merge cleanly, its ``files`` and ``with`` - the
        pull request ahead of it it clashes with, None for the branch itself - or None. A run of a GitHub workflow file says its
        ``workflow`` - ``path`` and ``name`` - its ``event`` (``push`` - a tag's push too - ``pull_request``,
        ``pull_request_target``, ``merge_group``, ``schedule``, ``release`` or ``workflow_run``), ``title``, ``number`` among
        its workflow's runs and ``attempt``, and its ``jobs``: each leg, a job or one combination of its matrix, with its
        ``state`` - ``not_run`` where Wheelflow does not run it, as its ``words`` say. A ``pull_request_target`` run's
        ``branch`` and ``commit`` are the repository's default branch and its newest commit as the pull request's event came,
        whose file and code it ran - never the pull request's own - and its checks are on the pull request's head; only a
        private repository's pull requests start one, as GitHub blocks the event in a public repository by default. ``retried``
        lists each time it was started again by itself, from its start, after it could not start on Wheelmachine's side - ``at``
        and ``words``, why - twice at most; and each share of a split run's steps started again in a new copy, once at most,
        where its copy could not begin them or stopped before it ended them, its words beginning "a share of its steps"; empty
        for none."""
        data, info = self._client._json("GET", "/v1/ci/runs/" + _id(ci_run_id, "ci_run_id"))
        return _rec(data, info)

    def start(self, ci_repo: str, *, commit: Optional[str] = None, branch: Optional[str] = None, base: Optional[str] = None,
              machine: Optional[str] = None, folder: Optional[str] = None, only_reached: Optional[bool] = None,
              job: Optional[str] = None, stack: Optional[Sequence[Mapping[str, Any]]] = None, workflow: Optional[str] = None,
              inputs: Optional[Mapping[str, Any]] = None, change: Optional[Mapping[str, Any]] = None,
              keep_checking: Optional[bool] = None, idempotency_key: Optional[str] = None) -> Record:
        """Starts a run of a repository's checks, at ``commit``, at a ``branch``'s newest commit, or on the followed branch. It
        answers at once: follow it with ``wait``. With ``job`` (a step's name) and ``commit``, that one job alone runs again, every
        other job kept as it ended in that commit's newest run that passed or failed. With ``stack`` - such as ``[{"pull": 12},
        {"pull": 13, "head": sha}]``, 20 at most - those pull requests are merged on the commit first, one after another in their
        order, as the branch will be once each merges, each at ``head`` or its newest: the last is the one tested, and one that
        does not merge cleanly ends the run failed at once, as its ``clash`` says. Not with ``machine``, ``folder`` or ``job``.
        With ``workflow`` - one of its GitHub workflow files: its path, its file's name (``ci.yml``) or its name - that file
        runs alone, every job of it, as a push of the commit runs it, each leg a check of its own on GitHub, and the run is
        answered with its ``jobs``: for a repository on GitHub, where Wheelflow runs workflow files, and not with ``machine``,
        ``folder``, ``change``, ``job``, ``stack`` or ``only_reached``. With ``inputs`` too - such as ``{"environment":
        "staging"}``, ``{}`` for their defaults - it runs by hand, as GitHub's Run workflow runs it (``workflow_dispatch``,
        which its ``on`` must name): each input one the file declares, a ``boolean`` True or False, a ``number`` a number, a
        ``choice`` one of its options, any other a string; one not given is given its default, and the run's ``inputs`` say
        them.

        With ``change`` - ``{"base": sha, "branch": "main", "patch": ...}``, alone - a change not pushed is sent whole, as ``wm ci
        run`` sends the change in a checkout on a person's own computer: ``base`` the full hash of the commit on the host it grew
        from, ``branch`` its branch (left out where none is checked out), and ``patch`` what the checkout holds beyond that
        commit, its commits not pushed and its files not committed, as ``git diff --binary`` writes it, in base64 - 4 MB at most,
        before base64. It runs as a change read in a machine does: on its base, with no secret, its ``from_machine`` None.

        With ``keep_checking`` - with ``machine`` or ``folder`` alone - the checkout is kept checking: each time the commands run
        and the files written there settle with a change not checked yet, a run of only the steps it reaches starts by itself,
        the run before it canceled where it still goes, and each command's answer there says how the newest run stands, as
        ``checks``. It ends with a run of the checkout without it, with the machine deleted or its sandbox ended, and a day after
        its last run."""
        data, info = self._client._json(
            "POST", "/v1/ci/runs",
            payload=_given(ci_repo=ci_repo, commit=commit, branch=branch, base=base, machine=machine, folder=folder, only_reached=only_reached,
                           job=job, stack=[dict(p) for p in stack] if stack is not None else None, workflow=workflow,
                           inputs=dict(inputs) if inputs is not None else None, change=dict(change) if change is not None else None,
                           keep_checking=keep_checking),
            idempotency_key=_key(idempotency_key))
        return _rec(data, info)

    def wait(self, ci_run_id: str, *, timeout_s: float = 120.0, until: Literal["end", "failure"] = "end") -> Record:
        """Waits until the run has ended (``passed``, ``failed``, ``error`` or ``canceled``) and answers it. ``timeout_s`` is the
        whole wait (120, at most 3600): a run still going then is answered as it stands, so look at its ``state``. With
        ``until="failure"`` it answers at the run's first failed step too, said the moment the step fails, while its other steps
        still run: its ``failures`` hold it, its ``state`` still ``running``. A failure said early (``early``, with its ``test``)
        is held there too, but answers no such wait: it fails no step, and its step, still running, decides - and takes it back
        where it passes. Each wait says how many failures were seen, as one said early ends no step."""
        if until not in ("end", "failure"):
            raise WheelmachineError('until is "end" or "failure"')
        at_failure = until == "failure"
        until_at = time.monotonic() + min(max(timeout_s, 0.0), 3600.0)
        since: Optional[int] = None
        state: Optional[str] = None
        failures: Optional[int] = None
        while True:
            step = min(max(int(until_at - time.monotonic() + 0.999), 0), 60)
            query = [("timeout_s", str(step))]
            if since is not None:
                query.append(("since", str(since)))
            if state is not None:
                query.append(("state", state))
            if failures is not None:
                query.append(("failures", str(failures)))
            data, info = self._client._json("GET", "/v1/ci/runs/{}/wait".format(_id(ci_run_id, "ci_run_id")), query=query,
                                            timeout=self._client._held(float(step)))
            run = _rec(data, info)
            steps = run.get("steps") or {}
            # (a failure said early fails no step: its run's failures hold it, while its step still runs, and a wait until a failure
            # goes on past it to a step's own - _step_failed)
            said = len(run.get("failures") or [])
            if run.get("state") in self._ENDED or time.monotonic() >= until_at or at_failure and _step_failed(run.raw):
                return run
            since = int(steps.get("passed", 0)) + int(steps.get("failed", 0)) if steps else 0
            state = run.get("state")
            failures = said

    def log(self, ci_run_id: str, step: str, *, job: Optional[str] = None) -> str:
        """What a step printed, passed or failed, as text - its last 64 KB - for as long as the repository keeps its runs' logs
        (``keep``); ``step`` is the name the run gives it in its ``step_list``. In a workflow's run, ``step`` is its job's name and
        its own (``test (18) / Run make``), as its ``failures`` name a failed one - or, with ``job`` (a leg's id, its name, or its
        job's key where that job has one leg), the step's number or its name in that job. A step that did not run - its earlier pass
        reused, or skipped - has no log: that is refused (404), saying so."""
        query = [("step", step)]
        if job is not None:
            query.append(("job", job))
        answer = self._client._send("GET", "/v1/ci/runs/{}/log".format(_id(ci_run_id, "ci_run_id")), query=query, accept="text/plain", buffer=True)
        return answer.content.decode("utf-8", "replace")

    def tests(self, ci_run_id: str, *, state: Optional[str] = None, q: Optional[str] = None,
              limit: Optional[int] = None) -> PageIterator[Record]:
        """Each test a run that ended ran, with its result, page after page as it is iterated: those that failed first, then the
        flaky (failed, then passed run again in the same run), then the rest by their suite and name - Go's, and those of the
        JUnit XML reports its steps wrote. ``state`` keeps to one state, ``q`` to the tests whose names hold it; ``limit`` is how
        many come in each page (1 to 200). Kept for as long as the repository keeps its runs' logs (``keep``); a run still going is
        refused (409)."""
        path = "/v1/ci/runs/{}/tests".format(_id(ci_run_id, "ci_run_id"))
        base = _q(state=state, q=q, limit=limit)

        def page(after: Optional[str]):
            data, _ = self._client._json("GET", path, query=base + ([("after", after)] if after else []))
            return _all(data), _next(data)

        return PageIterator(page)

    def files(self, ci_run_id: str, *, limit: Optional[int] = None) -> PageIterator[Record]:
        """The files a run saved as it ended, page after page as it is iterated: those of its checkout its repository's settings
        name in ``[files] save`` (in ``.wheelmachine/ci.toml``), such as ``"dist/**"`` and ``"coverage/lcov.info"``, each its name
        and size, in the order they were packed - 1,000 files at most, 100 MB of them and 25 MB packed. ``limit`` is how many come
        in each page (1 to 200). Kept for as long as the repository keeps its runs' logs (``keep``); a run still going is refused
        (409)."""
        path = "/v1/ci/runs/{}/files".format(_id(ci_run_id, "ci_run_id"))
        base = _q(limit=limit)

        def page(after: Optional[str]):
            data, _ = self._client._json("GET", path, query=base + ([("after", after)] if after else []))
            return _all(data), _next(data)

        return PageIterator(page)

    def file(self, ci_run_id: str, name: str) -> bytes:
        """The bytes of a file a run saved, by its name as ``files()`` gives it, such as ``dist/app.js``."""
        answer = self._client._send("GET", "/v1/ci/runs/{}/files/{}".format(_id(ci_run_id, "ci_run_id"), _id(name, "name")),
                                    accept="application/octet-stream", buffer=True)
        return answer.content

    def cancel(self, ci_run_id: str) -> Record:
        """Stops a run, and deletes its copy. One that has ended is answered as it is."""
        data, info = self._client._json("POST", "/v1/ci/runs/{}/cancel".format(_id(ci_run_id, "ci_run_id")), repeatable=True)
        return _rec(data, info)

    def rerun(self, ci_run_id: str, *, job: Optional[str] = None, failed: Optional[bool] = None,
              idempotency_key: Optional[str] = None) -> Record:
        """Runs a run that ended again, as a new run at its commit: all of its checks, each run again and none reused from a pass
        before, or with ``job`` (a step's name, as ``step_list`` says it) that one job alone, run again whatever it passed with,
        every other job kept as it ended - and the new run's result is all of theirs. A run of a GitHub workflow runs again as its
        next ``attempt``: all of it; or with ``job`` one leg - its id, its name or its job's key - or with ``failed=True`` each leg
        that failed or was canceled, each with the legs that need it, every other leg kept as it ended (``reused_from``) and giving
        those that run its outputs and artifacts. It answers at once: follow it with ``wait``."""
        data, info = self._client._json("POST", "/v1/ci/runs/{}/rerun".format(_id(ci_run_id, "ci_run_id")),
                                        payload=_given(job=job, failed=failed), idempotency_key=_key(idempotency_key))
        return _rec(data, info)

    def start_waiting(self, ci_run_id: str) -> Record:
        """Starts a run that waits for a person (``state`` ``waiting``), sealed as every run from a fork is: a first-time
        contributor's pull request, or GitHub's Re-run of a fork's pull request asked by someone who may not write to the
        repository. It runs with no secret and none of what the repository's other runs reach. Answers at once, queued: follow
        it with ``wait``. Refused to an agent while the repository's ``agents_rerun`` is off, and where the run waits no longer
        (409)."""
        data, info = self._client._json("POST", "/v1/ci/runs/{}/start".format(_id(ci_run_id, "ci_run_id")))
        return _rec(data, info)


def _pull(pull: int) -> str:
    if isinstance(pull, bool) or not isinstance(pull, int) or pull <= 0:
        raise ValueError("pull is a pull request's number, such as 12")
    return str(pull)


class CIQueue(_Resource):
    """Wheelflow's own merge queue, for a repository on GitHub whose ``queue`` is on: for each branch it is on for, a line of pull
    requests, each tested as the branch will be once it merges - with those ahead of it merged on top, the first ``queue_depth`` at
    once - and merged on GitHub once its test passed and every pull request ahead of it merged, by ``queue_method``, in the name of
    whoever added it through their linked GitHub account, else by Wheelmachine's GitHub App. Its check run "Wheelflow queue" says
    how each stands."""

    def get(self, ci_repo_id: str, *, branch: Optional[str] = None) -> Record:
        """A branch's line - ``branch``, else the first the queue is on for: its ``entries`` in their order, ``place`` 1 merging
        next; how many are ``testing`` and how many ``waiting``; ``merged_today``, and ``typical_wait_ms``, how long one waited
        from added to merged."""
        data, info = self._client._json("GET", "/v1/ci/repos/{}/queue".format(_id(ci_repo_id, "ci_repo_id")), query=_q(branch=branch))
        return _rec(data, info)

    def entry(self, ci_repo_id: str, pull: int) -> Record:
        """A pull request's newest entry: its ``place`` in its line, or ``why`` it left - kept 30 days."""
        data, info = self._client._json("GET", "/v1/ci/repos/{}/queue/{}".format(_id(ci_repo_id, "ci_repo_id"), _pull(pull)))
        return _rec(data, info)

    def add(self, ci_repo_id: str, pull: int, *, jump: Optional[bool] = None) -> Record:
        """Adds an open pull request, not a draft, to the line of the branch it merges into, last - or first, with ``jump=True``,
        as a person may and an agent too: every test going then starts again, and the answer's ``restarted`` says how many. A push
        to it takes it out. One from a fork is tested with the repository's secrets, and added only by someone GitHub says may
        write to the repository, through their linked account. One in line already is answered as it stands; one taken out and
        added again within 10 minutes is back in its place."""
        data, info = self._client._json("POST", "/v1/ci/repos/{}/queue".format(_id(ci_repo_id, "ci_repo_id")),
                                        payload=_given(pull=int(_pull(pull)), jump=jump))
        return _rec(data, info)

    def remove(self, ci_repo_id: str, pull: int) -> Record:
        """Takes a pull request out of its line, ``why`` ``removed``, its test stopped: the tests behind it start again without it.
        Added again within 10 minutes, it is back in its place. Refused (409) while it is being merged."""
        data, info = self._client._json("DELETE", "/v1/ci/repos/{}/queue/{}".format(_id(ci_repo_id, "ci_repo_id"), _pull(pull)))
        return _rec(data, info)


class CIFixes(_Resource):
    """Wheelflow's clash fixer, for a repository on GitHub: a pull request's clashes with the branch it merges into, fixed by a model
    on the account's own Anthropic key - its secret ``ANTHROPIC_API_KEY``, which goes to Anthropic's API alone - in a copy of the
    repository's worker given no secret. Before anything is pushed, no clash marker is left, only what the repository's
    ``fix_scope`` allows is changed, no workflow file is touched, and the checks the change reaches pass; then one merge commit by
    Wheelflow is pushed to the pull request's own branch, and the pull request is told in a comment. Where a repository's
    ``fix_failures`` is ``"pulls"``, a pull request of its own whose checks failed is fixed the same way, with nobody asking: its
    code changed so that the steps that failed pass - never a test or how the checks run - and one commit pushed once those steps
    ran again and passed; such a fix's ``kind`` is ``"failure"``, and its ``failed_run`` the run whose checks failed. Where its
    ``revert_breaks`` is ``"pulls"``, a push that broke the branch its worker follows is reverted in a pull request of its own,
    asking no model: its ``kind`` is ``"revert"``, its ``head_before`` the commit it reverts, its ``failed_run`` the run that failed
    there, and its ``pull`` the pull request it opened - 0 until it opened one. A revert is never undone: its pull request is
    merged or closed. The model's use is the account's, on its key: Wheelmachine bills none of it, and ``spend_usd`` is an
    estimate."""

    def create(self, ci_repo_id: str, pull: int, *, idempotency_key: Optional[str] = None) -> Record:
        """Fixes a pull request's clashes with its branch, by whoever may run the repository's checks - an agent as a person.
        Answers at once: ``working`` - follow it with ``get`` - or ``failed`` where it could not begin, costing nothing, ``why``
        saying why: ``no_key``, ``fork``, ``protected`` or ``month_cap``. A pull request with a fix going, or whose head was tried
        against its branch's commit already, is refused (409); an account's fourth fix at once too (429)."""
        data, info = self._client._json("POST", "/v1/ci/fixes", payload=_given(ci_repo=_id(ci_repo_id, "ci_repo_id"), pull=int(_pull(pull))),
                                        idempotency_key=_key(idempotency_key))
        return _rec(data, info)

    def list(self, ci_repo_id: Optional[str] = None, *, pull: Optional[int] = None, state: Optional[str] = None,
             limit: Optional[int] = None) -> List[Record]:
        """The fixes of the repositories you reach - of clashes, of failing checks, and the reverts of a push that broke a branch -
        the newest first, each kept 90 days: of one repository, of its pull request (with ``ci_repo_id``; a revert's is the pull
        request it opened), in a state - ``working``, ``checking``, ``pushed``, ``undone`` or ``failed``."""
        if pull is not None:
            _pull(pull)
            if ci_repo_id is None:
                raise ValueError("pull goes with ci_repo_id: a pull request's number is its repository's")
        repo = _id(ci_repo_id, "ci_repo_id") if ci_repo_id is not None else None
        data, _ = self._client._json("GET", "/v1/ci/fixes", query=_q(ci_repo=repo, pull=pull, state=state, limit=limit))
        return _all(data)

    def get(self, ci_fix_id: str) -> Record:
        """A fix, as it stands."""
        data, info = self._client._json("GET", "/v1/ci/fixes/" + _id(ci_fix_id, "ci_fix_id"))
        return _rec(data, info)

    def log(self, ci_fix_id: str) -> Record:
        """What a fix ran and wrote, step by step - its copy made, the fetch and the merge, each of the model's answers and each
        tool it used, the checks of its fix, and its push or undo - 3 MB at most, ``cut`` saying where it was cut. Never a key."""
        data, info = self._client._json("GET", "/v1/ci/fixes/" + _id(ci_fix_id, "ci_fix_id") + "/log")
        return _rec(data, info)

    def undo(self, ci_fix_id: str) -> Record:
        """Undoes a fix within a day of its push, while nothing was pushed on top of it: the pull request's branch set back to
        ``head_before``, by a push that never drops a commit pushed meanwhile (409 where one was). A pull request in the merge
        queue at the fix's commit leaves it. Answers the fix, ``undone`` - as it stands where it was undone already. A revert is
        never undone (409): close its pull request instead."""
        data, info = self._client._json("POST", "/v1/ci/fixes/" + _id(ci_fix_id, "ci_fix_id") + "/undo")
        return _rec(data, info)


def _step_failed(run: Mapping[str, Any]) -> bool:
    """Whether a run has failed a step, as a wait until its first failure waits for. A failure said early (``early``) fails no
    step: its step still runs and decides, and where it passes - a Go test that failed beside others and passed run again
    alone, as a flaky test does - the failure is taken back."""
    steps = run.get("steps") or {}
    if int(steps.get("failed", 0) or 0) > 0:
        return True
    return any(isinstance(f, dict) and not f.get("early") for f in run.get("failures") or [])


class CIRunResult(Record):
    """A run as ``ci.run()`` answers it, once it ended: a run, with ``failure`` beside its ``failures``."""

    @property
    def failure(self) -> Optional[Record]:
        """The run's first failure - its ``step``, ``file``, ``line`` and ``words`` - a failed step's before one said early, of a
        step still running; or None where nothing failed."""
        failures = [f for f in self.raw.get("failures") or [] if isinstance(f, dict)]
        first = next((f for f in failures if not f.get("early")), failures[0] if failures else None)
        return Record(first) if first is not None else None


# Where a program runs in a computer of the account's in the cloud, or a sandbox: its id, which every command there is given, and
# the folders the API names a checkout there by - home/... and work/....
_HERE_ID = "WHEELMACHINE_MACHINE_ID"
_HERE_ROOTS = (("WHEELMACHINE_HOME", "home"), ("WHEELMACHINE_MACHINE_TREE", "work"))


def _checkout_top(path: str) -> Optional[str]:
    """The top of the git checkout a folder is in, or None."""
    d = os.path.abspath(path)
    while True:
        if os.path.isdir(os.path.join(d, ".git")):
            return d
        up = os.path.dirname(d)
        if up == d:
            return None
        d = up


def _folder_here(top: str) -> str:
    """A checkout's folder as the API says one where this runs (home/... or work/...); "." for it found by itself."""
    for name, root in _HERE_ROOTS:
        base = os.environ.get(name)
        if not base:
            continue
        for b in dict.fromkeys((base, os.path.realpath(base))):
            try:
                rel = os.path.relpath(top, b)
            except ValueError:
                continue
            if rel != "." and rel != ".." and not rel.startswith(".." + os.sep):
                return root + "/" + rel.replace(os.sep, "/")
    return "."


class Ci:
    """``client.ci``: ``repos``, ``runners``, ``runs``, ``workflows``, ``queue`` and ``fixes``, and ``run()``, which starts a run and
    waits for its end."""

    def __init__(self, client: Any) -> None:
        self.repos = CIRepos(client)
        self.runners = CIRunners(client)
        self.runs = CIRuns(client)
        self.workflows = CIWorkflows(client)
        self.queue = CIQueue(client)
        self.fixes = CIFixes(client)

    def run(self, repo: str, *, path: Optional[str] = None, machine: Optional[str] = None, commit: Optional[str] = None,
            branch: Optional[str] = None, stack: Optional[Sequence[Mapping[str, Any]]] = None, only_reached: Optional[bool] = None,
            workflow: Optional[str] = None, inputs: Optional[Mapping[str, Any]] = None, timeout_s: float = 3600.0,
            until: Literal["end", "failure"] = "end") -> CIRunResult:
        """Runs a repository's checks and waits for the run to end. ``repo`` is its CI id (``ci_...``) or its path
        (``owner/name``). With ``path`` - a folder of its checkout, ``"."`` the one this program runs in - the changes there are
        checked: its commits not pushed and its files not committed, on the commit they grew from. They are taken from where this
        runs, in a computer of the account's in the cloud or a sandbox (``WHEELMACHINE_MACHINE_ID`` says which); ``machine`` (its
        id) takes them from another, ``path`` then where the checkout is there (``home/...`` or ``work/...``). With ``commit`` or
        ``branch`` instead, that commit or the branch's newest is checked; with none of these, the followed branch's newest. With
        ``stack``, pull requests are merged on that commit first, in their order, as the branch will be once each merges
        (``runs.start``). With ``workflow``, one of its GitHub workflow files runs alone at that commit, as a push of it runs it -
        or, with ``inputs`` too, by hand, as GitHub's Run workflow runs it, given those inputs. ``timeout_s`` is the whole wait (at
        most 3600): a run still going then is answered as it stands; with ``until="failure"`` it is answered at its first failed
        step too, while its other steps still run. It answers the run: its ``state``, and ``failure``, its first failure or None."""
        if until not in ("end", "failure"):
            raise WheelmachineError('until is "end" or "failure"')
        if (path is not None or machine) and (commit or branch):
            raise WheelmachineError("give path, or commit or branch: the changes in a checkout are checked on the commit they grew from")
        if (path is not None or machine) and stack:
            raise WheelmachineError("give path, or stack: a stack's pull requests are merged on a pushed commit")
        if workflow and (path is not None or machine or stack or only_reached):
            raise WheelmachineError("give workflow, or path, stack or only_reached: workflow runs every job of a workflow file at a pushed commit")
        if inputs is not None and not workflow:
            raise WheelmachineError("give inputs with workflow: they are a workflow file's")
        folder: Optional[str] = None
        if path is not None and not machine:
            machine = os.environ.get(_HERE_ID) or None
            if not machine:
                raise WheelmachineError("path is a folder where this runs, in a computer of the account's in the cloud or a sandbox, "
                                        "and none says so here (WHEELMACHINE_MACHINE_ID): give machine too, and path where the checkout is there")
            top = _checkout_top(path)
            folder = _folder_here(top) if top else "."
        elif path is not None:
            folder = path
        ci_repo = repo if repo.startswith("ci_") else self._repo_id(repo)
        begun = self.runs.start(ci_repo, commit=commit, branch=branch, machine=machine, folder=folder, only_reached=only_reached,
                                stack=stack, workflow=workflow, inputs=inputs)
        ended = self.runs.wait(begun["id"], timeout_s=timeout_s, until=until)
        out = CIRunResult(ended.raw)
        if ended.last_response is not None:
            _answered(out, ended.last_response)
        return out

    def _repo_id(self, path: str) -> str:
        want = path.strip("/")
        if want.endswith(".git"):
            want = want[:-4]
        for r in self.repos.list():
            if r.get("repo", "").lower() == want.lower() or (r.get("host", "") + "/" + r.get("repo", "")).lower() == want.lower():
                return r["id"]
        raise WheelmachineError("no repository {} is set up for CI: ci.repos.list() lists them".format(path))


class CDEnvironments(_Resource):
    def list(self, ci_repo: Optional[str] = None) -> List[Record]:
        """What is live where: each environment of the repositories you reach (or of ``ci_repo``), with its address, live release and
        the releases kept to roll back to."""
        data, _ = self._client._json("GET", "/v1/cd/environments", query=_q(ci_repo=ci_repo))
        return _all(data)

    def get(self, cd_env_id: str) -> Record:
        data, info = self._client._json("GET", "/v1/cd/environments/" + _id(cd_env_id, "cd_env_id"))
        return _rec(data, info)

    def promote(self, cd_env_id: str, *, commit: Optional[str] = None, branch: Optional[str] = None, preview: Optional[str] = None,
                from_: Optional[str] = None, why: Optional[str] = None, ask: Optional[bool] = None, idempotency_key: Optional[str] = None) -> Record:
        """For a person's key: promotes a commit to the environment. It answers the release being made, or waiting for a person's approval."""
        data, info = self._client._json(
            "POST", "/v1/cd/environments/{}/promote".format(_id(cd_env_id, "cd_env_id")),
            payload=_given(commit=commit, branch=branch, preview=preview, **{"from": from_}, why=why, ask=ask) or {},
            idempotency_key=_key(idempotency_key))
        return _rec(data, info)

    def rollback(self, cd_env_id: str, release: Optional[str] = None) -> Record:
        """For a person's key: points the environment back at a release kept behind the live one (the newest when ``release`` is left out)."""
        data, info = self._client._json("POST", "/v1/cd/environments/{}/rollback".format(_id(cd_env_id, "cd_env_id")),
                                        payload=_given(release=release) or {}, once=True, timeout=self._client._held(120.0))
        return _rec(data, info)


class CDReleases(_Resource):
    def list(self, *, ci_repo: Optional[str] = None, environment: Optional[str] = None, state: Optional[str] = None,
             limit: Optional[int] = None) -> List[Record]:
        """Releases, the newest first: of a repository, an environment, or in one state (``waiting`` is what waits for a person)."""
        data, _ = self._client._json("GET", "/v1/cd/releases", query=_q(ci_repo=ci_repo, environment=environment, state=state, limit=limit))
        return _all(data)

    def get(self, cd_release_id: str) -> Record:
        data, info = self._client._json("GET", "/v1/cd/releases/" + _id(cd_release_id, "cd_release_id"))
        return _rec(data, info)

    def approve(self, cd_release_id: str) -> Record:
        """For a person's key: approves a release that waits. An agent's key is refused."""
        data, info = self._client._json("POST", "/v1/cd/releases/{}/approve".format(_id(cd_release_id, "cd_release_id")), once=True)
        return _rec(data, info)

    def deny(self, cd_release_id: str) -> Record:
        """For a person's key: denies a release that waits. An agent's key is refused."""
        data, info = self._client._json("POST", "/v1/cd/releases/{}/deny".format(_id(cd_release_id, "cd_release_id")), once=True)
        return _rec(data, info)


class CDPreviews(_Resource):
    def list(self, *, ci_repo: Optional[str] = None, pull_request: Optional[int] = None) -> List[Record]:
        """Pull requests' previews, the newest first; ``ci_repo`` and ``pull_request`` narrow them."""
        data, _ = self._client._json("GET", "/v1/cd/previews", query=_q(ci_repo=ci_repo, pull_request=pull_request))
        return _all(data)

    def get(self, cd_preview_id: str) -> Record:
        data, info = self._client._json("GET", "/v1/cd/previews/" + _id(cd_preview_id, "cd_preview_id"))
        return _rec(data, info)


class Cd:
    """``client.cd``: ``environments``, ``releases`` and ``previews``."""

    def __init__(self, client: Any) -> None:
        self.environments = CDEnvironments(client)
        self.releases = CDReleases(client)
        self.previews = CDPreviews(client)


class CodeMode(_Resource):
    """``client.code_mode``: Code Mode. One short program, written against the typed library, runs beside the API in a sandbox of
    its own, and only what it returns comes back (``client.code()`` is the git connections)."""

    def run(self, code: str, *, timeout_s: Optional[float] = None, wait_s: Optional[float] = None) -> Record:
        """Runs a program: ``code`` is the body of an async function given ``wm``, a client signed in as you with machines, sandboxes,
        jobs, files and CI/CD to read; what it ``return``\\ s comes back as ``result``. The program is TypeScript, run as written.
        Still going after ``wait_s`` (120, at most 600), it answers with ``state`` "running": follow it with ``get``."""
        if not isinstance(code, str) or not code.strip():
            raise ValueError("code is the program's text")
        wait = min(max(120.0 if wait_s is None else wait_s, 0.0), 600.0)
        data, info = self._client._json("POST", "/v1/code/runs", payload=_given(code=code, timeout_s=timeout_s, wait_s=wait), once=True,
                                        timeout=self._client._held(wait))
        return _rec(data, info)

    def get(self, run_id: str, *, wait_s: float = 0.0) -> Record:
        """A run, waiting up to ``wait_s`` seconds (0 to 600) for it to end first."""
        wait = min(max(wait_s, 0.0), 600.0)
        data, info = self._client._json("GET", "/v1/code/runs/" + _id(run_id, "run_id"), query=[("wait_s", "{:g}".format(wait))] if wait > 0 else None,
                                        timeout=self._client._held(wait))
        return _rec(data, info)

    def runs(self) -> List[Record]:
        """Your key's runs, the newest first."""
        data, _ = self._client._json("GET", "/v1/code/runs")
        return _all(data)

    def stop(self, run_id: str) -> Record:
        """Stops a run. One that has ended is answered as it is."""
        data, info = self._client._json("POST", "/v1/code/runs/{}/stop".format(_id(run_id, "run_id")), repeatable=True)
        return _rec(data, info)

    def search(self, q: str = "") -> Record:
        """The TypeScript declarations of the typed calls that match the words, the best first; with no words, the namespaces."""
        data, info = self._client._json("GET", "/v1/code/search", query=[("q", q)] if q else None)
        return _rec(data, info)
