"""What the API answers with, as typed objects. Field names are the API's own, so its reference reads one to one.

Each object keeps the JSON it was made from in ``raw`` (a field the API adds later is there before this library knows
it), and an object a call answered with directly says how that answer came in ``last_response``.
Times are the API's ISO 8601 strings in UTC, such as ``2026-10-23T07:00:00Z``.
"""

from __future__ import annotations

import base64
from dataclasses import dataclass, field
from typing import Any, Dict, List, Literal, Mapping, Optional, TypeVar

__all__ = [
    "MachineState",
    "Scope",
    "KeyState",
    "Role",
    "Level",
    "RuleWay",
    "RequestState",
    "DeployRuleWay",
    "RateLimit",
    "ResponseInfo",
    "APIObject",
    "Account",
    "Person",
    "PersonName",
    "PersonLimits",
    "Standing",
    "Key",
    "KeyCreated",
    "Me",
    "Org",
    "AuditPerson",
    "AuditEvent",
    "NoticeAbout",
    "NoticeLink",
    "Notice",
    "Project",
    "Size",
    "Location",
    "Machine",
    "Origin",
    "MachineRequest",
    "RequestMachine",
    "RequestCall",
    "RequestAgent",
    "WaitingOn",
    "TeamRules",
    "Backup",
    "ExecResult",
    "MetricsPoint",
    "MachineMetrics",
    "Secret",
    "Outside",
    "HeaderRule",
    "SecretPreset",
    "DeployBranch",
    "DeployBranches",
    "DeployGuess",
    "DeployLog",
    "DeployRepo",
    "DeployRun",
    "DeploySource",
    "DeployTemplate",
    "DeployTemplateService",
    "Deployment",
    "DeployProject",
    "DeployProtection",
    "DeployPushes",
    "DeployAlerts",
    "DeployAlertSwitches",
    "DeployAlertTo",
    "DeployChat",
    "DeployChatNews",
    "DeployChatTest",
    "DeployProjectDeploy",
    "DeployEnvironment",
    "DeployInstance",
    "DeployDisk",
    "DeployChange",
    "DeployChangeBy",
    "DeployChangeReplaced",
    "DeployChangesDeploy",
    "DeployChangesService",
    "DeployVar",
    "DeployVarBy",
    "DeployVarChange",
    "DeployRules",
    "DeployRuleSet",
    "DeployApproval",
    "Port",
    "PortLink",
    "AppKind",
    "App",
    "Region",
    "DatabaseSignInEmail",
    "DatabaseSignInEmailPage",
    "UsageLine",
    "DeploymentUsageLine",
    "Usage",
]

#: ``starting`` being made ready; ``running``; ``paused`` memory kept, nothing running; ``stopped`` files kept, memory
#: not; ``archived`` files in storage; ``recovering`` a fault on our side stopped it, and it is being brought back; ``deleted``;
#: ``failed`` it never came up, and ``failure`` says why - nothing is charged for it, and it is gone as a deleted
#: machine is.
MachineState = Literal["starting", "running", "paused", "stopped", "archived", "recovering", "deleted", "failed"]

#: What a key may do. ``cloud:*`` holds all of the others.
Scope = Literal[
    "cloud:*",
    "cloud:machines:read",
    "cloud:machines:write",
    "cloud:machines:exec",
    "cloud:deployments:read",
    "cloud:deployments:write",
    "cloud:deployments:exec",
    "cloud:sandboxes",
    "cloud:sandboxes:apply",
    "cloud:projects:write",
    "cloud:keys:write",
    "cloud:secrets:write",
    "cloud:folders:read",
    "cloud:folders:write",
]

KeyState = Literal["active", "revoked", "expired"]

#: A person's role in an organisation: ``owner`` may do everything; ``admin`` everything but change owners; ``billing``
#: sees what machines cost and the people, no machine, and changes nothing but a person's limit for the month;
#: ``member`` makes and uses machines in their teams - those they hold, and in a team they lead those its members hold.
#: In a person's own account they are its ``owner``.
Role = Literal["owner", "admin", "billing", "member"]

#: A team manager's level: ``approver`` sees the team's members' machines, watches their screens and decides the team's
#: hand-offs; ``manager`` also starts, stops, pauses and deletes those machines and puts people in the team; ``full``
#: also decides its forks, sets its rules and makes approvers. None uses or forks a member's machine.
Level = Literal["approver", "manager", "full"]

#: How a team's machines are handed off: ``free``; ``ask``, with a manager's OK; ``off``, not at all. Forks are ``ask``
#: or ``off`` alone (``TeamRules.forks``).
RuleWay = Literal["free", "ask", "off"]

#: A request's state: ``waiting`` on someone's OK (``waiting_on`` says whose); ``approved`` and being carried out;
#: ``done``; ``failed`` (``failure`` says why); ``declined``; ``expired`` after a day; ``taken_back`` by the one who asked.
RequestState = Literal["waiting", "approved", "done", "failed", "declined", "expired", "taken_back"]

#: What an agent may do on Deploy by itself under a rule of its account: ``alone``, done as any call is; ``ask``, held as a
#: request a person approves or declines, signed in; ``never``, refused.
DeployRuleWay = Literal["alone", "ask", "never"]

#: The deploy news a chat may take, whatever the alerts' switches say: ``deploy_live`` a deploy went live, ``deploy_fails`` a
#: deploy failed, ``rolled_back`` a service rolled back by itself, ``job_fails`` a scheduled job's run failed.
DeployChatNews = Literal["deploy_live", "deploy_fails", "rolled_back", "job_fails"]


@dataclass(frozen=True)
class RateLimit:
    """The key's rate as the answer gave it (the ``RateLimit`` and ``RateLimit-Policy`` headers)."""

    limit: Optional[int]
    """Calls a minute the key may make."""
    window_seconds: Optional[int]
    remaining: Optional[int]
    """Calls that could be made at once now."""
    reset_seconds: Optional[int]
    """Seconds until the whole allowance is back."""


@dataclass(frozen=True)
class ResponseInfo:
    """How an answer came: its status, the call's id, and whether it was a kept answer given again."""

    status: int
    request_id: Optional[str]
    replayed: bool
    """True when the API gave a create call's first answer again (the same ``Idempotency-Key``)."""
    rate_limit: Optional[RateLimit]


class APIObject:
    """What every answer object shares."""

    @property
    def raw(self) -> Dict[str, Any]:
        """The JSON this object was made from."""
        got = self.__dict__.get("_raw")
        return got if isinstance(got, dict) else {}

    @property
    def last_response(self) -> Optional[ResponseInfo]:
        """How the answer that carried this object came; None for an item of a list."""
        got = self.__dict__.get("_last_response")
        return got if isinstance(got, ResponseInfo) else None


_O = TypeVar("_O", bound=APIObject)


def _stamp(obj: _O, raw: Mapping[str, Any]) -> _O:
    obj.__dict__["_raw"] = dict(raw)
    return obj


def _answered(obj: _O, response: ResponseInfo) -> _O:
    """`obj`, marked with the answer that carried it."""
    obj.__dict__["_last_response"] = response
    return obj


# --- reading the JSON, tolerant of a field left out -------------------------------------------------------------


def _dict(d: Mapping[str, Any], k: str) -> Dict[str, Any]:
    v = d.get(k)
    return v if isinstance(v, dict) else {}


def _opt_dict(d: Mapping[str, Any], k: str) -> Optional[Dict[str, Any]]:
    v = d.get(k)
    return v if isinstance(v, dict) else None


def _str(d: Mapping[str, Any], k: str, default: str = "") -> str:
    v = d.get(k)
    return v if isinstance(v, str) else default


def _opt_str(d: Mapping[str, Any], k: str) -> Optional[str]:
    v = d.get(k)
    return v if isinstance(v, str) else None


def _num(v: Any) -> Optional[float]:
    if isinstance(v, bool) or not isinstance(v, (int, float)):
        return None
    return float(v)


def _float(d: Mapping[str, Any], k: str, default: float = 0.0) -> float:
    v = _num(d.get(k))
    return default if v is None else v


def _opt_float(d: Mapping[str, Any], k: str) -> Optional[float]:
    return _num(d.get(k))


def _amount(d: Mapping[str, Any], k: str) -> Optional[float]:
    """An amount in the account's currency: ``k`` - or, said by an API from before accounts had currencies, which says
    its amounts in dollars alone, ``k``_usd."""
    return _num(d.get(k)) if k in d else _num(d.get(k + "_usd"))


def _currency(d: Mapping[str, Any]) -> str:
    """The currency an answer's amounts are in: ``USD``, ``GBP`` or ``EUR`` - US dollars for an answer that says none."""
    return _opt_str(d, "currency") or "USD"


def _int(d: Mapping[str, Any], k: str, default: int = 0) -> int:
    v = _num(d.get(k))
    return default if v is None else int(v)


def _opt_int(d: Mapping[str, Any], k: str) -> Optional[int]:
    v = _num(d.get(k))
    return None if v is None else int(v)


def _bool(d: Mapping[str, Any], k: str, default: bool = False) -> bool:
    v = d.get(k)
    return v if isinstance(v, bool) else default


def _opt_bool(d: Mapping[str, Any], k: str) -> Optional[bool]:
    v = d.get(k)
    return v if isinstance(v, bool) else None


def _strs(d: Mapping[str, Any], k: str) -> List[str]:
    v = d.get(k)
    return [s for s in v if isinstance(s, str)] if isinstance(v, list) else []


def _labels(d: Mapping[str, Any], k: str) -> Dict[str, str]:
    v = d.get(k)
    if not isinstance(v, dict):
        return {}
    return {str(name): value for name, value in v.items() if isinstance(value, str)}


def _list(d: Mapping[str, Any], k: str) -> List[Dict[str, Any]]:
    v = d.get(k)
    return [item for item in v if isinstance(item, dict)] if isinstance(v, list) else []


# --- the objects --------------------------------------------------------------------------------------------------


@dataclass
class Account(APIObject):
    """The account a call acts in: a person's own, or an organisation's."""

    id: str
    kind: Optional[str] = None
    """``person`` for a person's own account; ``org`` for an organisation's."""
    name: Optional[str] = None
    """An organisation's name, or the person's in their own account."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "Account":
        return _stamp(cls(id=_str(d, "id"), kind=_opt_str(d, "kind"), name=_opt_str(d, "name")), d)


@dataclass
class Person(APIObject):
    """A person, by their own account's id. Their e-mail address is said with the dashboard's sign-in only, never to
    a key."""

    id: str
    name: str
    email: Optional[str]
    github_login: Optional[str]
    handle: str = ""
    """Their @handle, without its @: theirs alone; empty for a person not yet given one."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "Person":
        return _stamp(
            cls(id=_str(d, "id"), name=_str(d, "name"), email=_opt_str(d, "email"), github_login=_opt_str(d, "github_login"),
                handle=_opt_str(d, "handle") or ""),
            d,
        )


@dataclass
class HeldBy(APIObject):
    """Whose a machine of an organisation is: the person who holds it, by their own account's id and their name."""

    id: str
    name: str
    role: Optional[str]
    """Their role there (Role); None once they are no longer in it."""
    level: Optional[str]
    """Their level (Level) when they manage the machine's team; None otherwise."""
    handle: str = ""
    """Their @handle, without its @: theirs alone; empty for a person not yet given one."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "HeldBy":
        return _stamp(cls(id=_str(d, "id"), name=_str(d, "name"), role=_opt_str(d, "role"), level=_opt_str(d, "level"),
                          handle=_opt_str(d, "handle") or ""), d)


@dataclass
class PersonName(APIObject):
    """A person, by their own account's id and their name alone."""

    id: str
    name: str
    """As they signed in with it; empty when they gave none."""
    handle: str = ""
    """Their @handle, without its @: theirs alone; empty for a person not yet given one."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "PersonName":
        return _stamp(cls(id=_str(d, "id"), name=_str(d, "name"), handle=_opt_str(d, "handle") or ""), d)


@dataclass
class PersonLimits(APIObject):
    """A person's own limits in an organisation, beside the organisation's own: None is no limit of their own."""

    max_machines: Optional[int]
    """The machines they may hold."""
    max_vcpus: Optional[int]
    """The CPUs their machines may run at once."""
    month_cap_usd: Optional[float]
    """Deprecated: ``month_cap`` in US dollars at Wheelmachine's rate."""
    currency: str = "USD"
    """The organisation's currency, which ``month_cap`` is in."""
    month_cap: Optional[float] = None
    """What their machines may come to in a month, in the organisation's currency."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "PersonLimits":
        return _stamp(
            cls(max_machines=_opt_int(d, "max_machines"), max_vcpus=_opt_int(d, "max_vcpus"),
                month_cap_usd=_opt_float(d, "month_cap_usd"), currency=_currency(d), month_cap=_amount(d, "month_cap")),
            d,
        )


@dataclass
class Standing(APIObject):
    """Whether the account can spend now: nothing runs once its credit has run out."""

    can_spend: bool
    balance_usd: Optional[float]
    """Deprecated: ``balance`` in US dollars at Wheelmachine's rate."""
    credit_usd: Optional[float]
    """Deprecated: ``credit`` in US dollars at Wheelmachine's rate."""
    reason: Optional[str]
    """Why it cannot spend, in words a person reads."""
    currency: str = "USD"
    """The account's currency, which ``balance`` and ``credit`` are in."""
    balance: Optional[float] = None
    """What is left to spend this month under the account's limit; None for an account with no monthly limit."""
    credit: Optional[float] = None
    """The account's credit left; None for an organisation's member, who does not read it."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "Standing":
        return _stamp(
            cls(can_spend=_bool(d, "can_spend"), balance_usd=_opt_float(d, "balance_usd"), credit_usd=_opt_float(d, "credit_usd"),
                reason=_opt_str(d, "reason"), currency=_currency(d), balance=_amount(d, "balance"), credit=_amount(d, "credit")),
            d,
        )


@dataclass
class Key(APIObject):
    """An API key, never its secret."""

    id: str
    name: str
    scopes: List[str]
    projects: List[str]
    """The projects it is limited to; empty for every project of the account."""
    shown: str
    """Its first and last characters, to recognise it by."""
    state: str
    rate_per_minute: Optional[int]
    created_at: str
    expires_at: Optional[str]
    last_used_at: Optional[str]
    made_by: Optional[str]
    """In an organisation, the person who made it, by their own account's id; None in a person's own account."""

    @classmethod
    def _fields(cls, d: Mapping[str, Any]) -> Dict[str, Any]:
        return dict(
            id=_str(d, "id"),
            name=_str(d, "name"),
            scopes=_strs(d, "scopes"),
            projects=_strs(d, "projects"),
            shown=_str(d, "shown"),
            state=_str(d, "state", "active"),
            rate_per_minute=_opt_int(d, "rate_per_minute"),
            created_at=_str(d, "created_at"),
            expires_at=_opt_str(d, "expires_at"),
            last_used_at=_opt_str(d, "last_used_at"),
            made_by=_opt_str(d, "made_by"),
        )

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "Key":
        return _stamp(cls(**cls._fields(d)), d)


@dataclass
class KeyCreated(Key):
    """A key just made, with its secret: shown in this answer only, and never in this object's repr."""

    secret: str = field(repr=False)

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "KeyCreated":
        return _stamp(cls(secret=_str(d, "secret"), **cls._fields(d)), d)


@dataclass
class Me(APIObject):
    """The account and key a call is made with: the account it acts in, the person behind it - the one who made the
    key - and their role there; in an organisation, their teams and their own limits there too."""

    account: Account
    key: Key
    standing: Standing
    person: Optional[Person] = None
    role: Optional[str] = None
    """Their role in the account (Role); ``owner`` in their own."""
    teams: Optional[List[str]] = None
    """In an organisation, for a member, the projects of their teams - empty for one in no team yet; None for any other
    role, and in a person's own account."""
    limits: Optional[PersonLimits] = None
    """In an organisation, the person's own limits there; None in their own account."""
    scopes: List[str] = field(default_factory=list)
    """What the call holds."""
    levels: Dict[str, str] = field(default_factory=dict)
    """In an organisation, their level (Level) in each team they manage, by its project; empty otherwise."""
    plan: Optional[PlanBrief] = None
    """The account's plan in short, once plans are open; None until then, and for an account with no plan."""

    @property
    def in_org(self) -> bool:
        """Whether the call acts in an organisation."""
        return self.account.kind == "org"

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "Me":
        teams = d.get("teams")
        return _stamp(
            cls(
                account=Account.from_dict(_dict(d, "account")),
                key=Key.from_dict(_dict(d, "key")),
                standing=Standing.from_dict(_dict(d, "standing")),
                person=_opt(d, "person", Person.from_dict),
                role=_opt_str(d, "role"),
                teams=_strs(d, "teams") if isinstance(teams, list) else None,
                limits=_opt(d, "limits", PersonLimits.from_dict),
                scopes=_strs(d, "scopes"),
                levels=_labels(d, "levels"),
                plan=_opt(d, "plan", PlanBrief.from_dict),
            ),
            d,
        )


@dataclass
class ConfirmCodeSent(APIObject):
    """A confirm code on its way: what it is for, when it stops working, and the address it went to, in part."""

    step: str
    org: Optional[str]
    to: Optional[str]
    account: Optional[str]
    expires_at: str
    sent_to: str

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "ConfirmCodeSent":
        return _stamp(
            cls(step=_str(d, "step"), org=_opt_str(d, "org"), to=_opt_str(d, "to"), account=_opt_str(d, "account"),
                expires_at=_str(d, "expires_at"), sent_to=_str(d, "sent_to")),
            d,
        )


@dataclass
class Org(APIObject):
    """An organisation as one of its people sees it: their role in it, and whether they are its primary owner, the
    owner who transfers it."""

    id: str
    name: str
    role: str
    """Your role in it (Role)."""
    primary_owner: bool
    created_at: str
    people: int
    """How many people are in it."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "Org":
        return _stamp(
            cls(id=_str(d, "id"), name=_str(d, "name"), role=_str(d, "role"), primary_owner=_bool(d, "primary_owner"),
                created_at=_str(d, "created_at"), people=_int(d, "people")),
            d,
        )


@dataclass
class AuditPerson(APIObject):
    """The person who did what an event says, by their id and name."""

    id: str
    name: str

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "AuditPerson":
        return _stamp(cls(id=_str(d, "id"), name=_str(d, "name")), d)


@dataclass
class AuditEvent(APIObject):
    """A line of the account's audit: what was done, to which thing, by whom, from where."""

    id: str
    at: str
    action: str
    """Such as ``machine.create``, ``member.role`` or ``machine.terminal.open``."""
    target: str
    """What it was done to: a machine, a key, a person."""
    person: Optional[AuditPerson]
    """Who did it; None for what the API did by itself, and for Wheelmachine's staff."""
    by: str
    """The key (``key_...``) or the sign-in (``ses_...``) it was done with; ``system`` for what Wheelmachine did by itself,
    ``wheelmachine`` for Wheelmachine's staff."""
    address: str
    """Where it came from."""
    request_id: str
    detail: Dict[str, str]

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "AuditEvent":
        return _stamp(
            cls(id=_str(d, "id"), at=_str(d, "at"), action=_str(d, "action"), target=_str(d, "target"),
                person=_opt(d, "person", AuditPerson.from_dict), by=_str(d, "by"), address=_str(d, "address"),
                request_id=_str(d, "request_id"), detail=_labels(d, "detail")),
            d,
        )


@dataclass
class NoticeAbout(APIObject):
    """What a notice is about: its kind of thing (``deployment``, for the kinds there are now) and its id."""

    object: str
    id: str

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "NoticeAbout":
        return _stamp(cls(object=_str(d, "object"), id=_str(d, "id")), d)


@dataclass
class NoticeLink(APIObject):
    """Where to see to what a notice says, on the dashboard: its label and its address."""

    label: str
    url: str

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "NoticeLink":
        return _stamp(cls(label=_str(d, "label"), url=_str(d, "url")), d)


@dataclass
class Notice(APIObject):
    """One of the notices for your account: what it is about, and what to do."""

    id: str
    kind: str
    """What kind of notice it is; more kinds may come."""
    about: NoticeAbout
    title: str
    """A few words."""
    text: str
    """What happens, when, and what to do."""
    link: NoticeLink
    """Where to do it, on the dashboard."""
    at: str
    """When what it is about happens."""
    told_at: str
    """When it was told."""
    read_at: Optional[str]
    """When you first marked it read; None while it is unread."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "Notice":
        return _stamp(
            cls(
                id=_str(d, "id"),
                kind=_str(d, "kind"),
                about=NoticeAbout.from_dict(d.get("about") or {}),
                title=_str(d, "title"),
                text=_str(d, "text"),
                link=NoticeLink.from_dict(d.get("link") or {}),
                at=_str(d, "at"),
                told_at=_str(d, "told_at"),
                read_at=_opt_str(d, "read_at"),
            ),
            d,
        )


@dataclass
class Project(APIObject):
    id: str
    name: str
    created_at: str

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "Project":
        return _stamp(cls(id=_str(d, "id"), name=_str(d, "name"), created_at=_str(d, "created_at")), d)


@dataclass
class Size(APIObject):
    cpus: float
    memory_gb: float
    disk_gb: Optional[float]

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "Size":
        return _stamp(cls(cpus=_float(d, "cpus"), memory_gb=_float(d, "memory_gb"), disk_gb=_opt_float(d, "disk_gb")), d)


@dataclass
class Location(APIObject):
    city: Optional[str]
    country: Optional[str]
    """ISO 3166-1 alpha-2."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "Location":
        return _stamp(cls(city=_opt_str(d, "city"), country=_opt_str(d, "country")), d)


@dataclass
class NetworkPolicy(APIObject):
    """What a machine may reach on the internet."""

    internet: str
    """``"open"`` (the whole internet), ``"closed"`` (no internet in or out and no name lookups: a public port
    answers only as a private one), or ``"allowed"`` (only ``allow``). Whatever it is, your team's repositories and
    folders still work where given."""
    allow: List[str]
    """For ``"allowed"``: names (exact, or a leading ``*.``) for HTTP and HTTPS, IPv4/IPv6 ranges (CIDRs) for other ports."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "NetworkPolicy":
        return _stamp(cls(internet=_str(d, "internet", "open"), allow=_strs(d, "allow")), d)


def _opt(d: Mapping[str, Any], k: str, make: Any) -> Any:
    v = _opt_dict(d, k)
    return None if v is None else make(v)


@dataclass
class Machine(APIObject):
    id: str
    name: str
    project: str
    made_by: Optional[str]
    """In an organisation, the person who made it, by their own account's id; None in a person's own account."""
    held_by: Optional[HeldBy]
    """In an organisation, whose it is: the person who holds it, with their role there; None in a person's own
    account."""
    state: MachineState
    labels: Dict[str, str]
    secrets: List[str]
    """The names of the account's secrets its commands get as environment variables; never their values."""
    ai_keys: List[str]
    """The names of the account's AI keys - its secrets on every machine - that reach it: its commands get each as a
    placeholder, and the key is added on the way out, only to the key's hosts."""
    network: "NetworkPolicy"
    """What it may reach on the internet."""
    files_sealed: bool
    """Its files in storage are encrypted."""
    created_at: str
    size: Optional[Size]
    location: Optional[Location]
    """Where it runs now."""
    cpus: Optional[int]
    """Its CPU as a multiple (2 is CPU 2X), 1, 2, 4, 8 or 16; None where its size is not known."""
    memory_gb: Optional[float]
    """Its size's memory: Ultra's 2 GB for each CPU; None where its size is not known."""
    sleep_when_idle: bool
    """True: it pauses by itself once it is idle (nothing reached it for ``idle_after_s``, its programs quiet as long)."""
    idle_after_s: Optional[int]
    """How long it must be idle before it pauses by itself; None when it never does."""
    running_seconds: float
    """All the time it has run, which is what is charged."""
    disk_bytes: Optional[int]
    cpu_cores: Optional[float]
    """CPUs it used, about a minute's average, when running."""
    memory_bytes: Optional[int]
    last_used_at: Optional[str]
    ready_ms: Optional[float]
    """How long making it ready took, when this answer made it ready (create, start, fork)."""
    failure: Optional[str]
    """Why it never came up, in plain words, when its ``state`` is ``failed``."""
    clearing: bool = False
    """It is being handed off, or cleared for the person it was forked for: every way into it is refused meanwhile."""
    origin: Optional["Origin"] = None
    """Where it came from, when another person's machine was its start: a fork of theirs, or handed off by them."""
    access: str = "full"
    """What you may do with it: "full" - you hold it and use it all - or "watch": in an organisation, its owners and
    admins and its team's managers see a member's machine and watch its screen, and never use it."""
    given_by: Optional[PersonName] = None
    """In an organisation, who handed it off to the person who holds it: they watch it, and take it back whenever they
    choose (``machines.take_back``); its holder gives it back to them (``machines.give_back``). None when nobody did."""
    pause_reason: Optional["PauseReason"] = None
    """Why it is paused, while a limit holds it so: the limit's words as you are told them, and the limit; None
    otherwise - a machine paused by its holder, or by itself, has none."""
    size_id: Optional[str] = None
    """Its size by its ID in ``client.sizes()``, such as ``"ultra-2x-4gb"`` or ``"standard-8x-2gb"``; None where its size is not known."""
    kind: Optional[str] = None
    """Its size's kind, ``"ultra"`` or ``"standard"``; None where its size is not known."""
    root: bool = False
    """True: its commands and terminals run as root unless one asks for its user (``exec(..., user="user")``); False:
    as its user unless one asks for root."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "Machine":
        return _stamp(
            cls(
                id=_str(d, "id"),
                name=_str(d, "name"),
                project=_str(d, "project"),
                made_by=_opt_str(d, "made_by"),
                held_by=_opt(d, "held_by", HeldBy.from_dict),
                state=_str(d, "state", "starting"),  # type: ignore[arg-type]
                labels=_labels(d, "labels"),
                secrets=_strs(d, "secrets"),
                ai_keys=_strs(d, "ai_keys"),
                network=NetworkPolicy.from_dict(_opt_dict(d, "network") or {}),
                files_sealed=_bool(d, "files_sealed"),
                created_at=_str(d, "created_at"),
                size=_opt(d, "size", Size.from_dict),
                location=_opt(d, "location", Location.from_dict),
                cpus=_opt_int(d, "cpus"),
                memory_gb=_opt_float(d, "memory_gb"),
                size_id=_opt_str(d, "size_id"),
                kind=_opt_str(d, "kind"),
                sleep_when_idle=_bool(d, "sleep_when_idle", True),
                idle_after_s=_opt_int(d, "idle_after_s"),
                running_seconds=_float(d, "running_seconds"),
                disk_bytes=_opt_int(d, "disk_bytes"),
                cpu_cores=_opt_float(d, "cpu_cores"),
                memory_bytes=_opt_int(d, "memory_bytes"),
                last_used_at=_opt_str(d, "last_used_at"),
                ready_ms=_opt_float(d, "ready_ms"),
                failure=_opt_str(d, "failure"),
                clearing=_bool(d, "clearing"),
                origin=_opt(d, "origin", Origin.from_dict),
                access=_str(d, "access", "full"),
                given_by=_opt(d, "given_by", PersonName.from_dict),
                pause_reason=_opt(d, "pause_reason", PauseReason.from_dict),
                root=_bool(d, "root"),
            ),
            d,
        )


@dataclass
class PauseReason(APIObject):
    """Why a machine is paused, while a limit holds it so."""

    why: str
    """The limit, who can raise it and when it lifts by itself, in plain words."""
    limit: Dict[str, Any]
    """The limit itself: its ``scope``, ``measure``, ``limit``, ``used`` (None when you are not shown them),
    ``resets_at`` and ``raised_by``, as an error's ``limit`` says them."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "PauseReason":
        return _stamp(cls(why=_str(d, "why"), limit=dict(_opt_dict(d, "limit") or {})), d)


@dataclass
class Origin(APIObject):
    """Where a machine came from, when another person's machine was its start."""

    kind: str
    """``fork``: a fork of another person's machine; ``hand_off``: handed off by them."""
    from_: PersonName
    """The API's ``from``: the person whose machine it was."""
    machine_name: str
    """The name the machine it came from had then."""
    at: str

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "Origin":
        return _stamp(
            cls(kind=_str(d, "kind"), from_=PersonName.from_dict(_dict(d, "from")), machine_name=_str(d, "machine_name"),
                at=_str(d, "at")),
            d,
        )


@dataclass
class RequestMachine(APIObject):
    """The machine a request is of: by its name when it was picked, and by its id to those who reach it."""

    id: Optional[str]
    name: str

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "RequestMachine":
        return _stamp(cls(id=_opt_str(d, "id"), name=_str(d, "name")), d)


@dataclass
class WaitingOn(APIObject):
    """Whose OK a request waits on."""

    who: str
    """``asker``, the person who made the key, for one given or asked with a key - a library's, wm's or an agent's: they approve it signed
    in to the dashboard, as a key decides nothing by itself; ``holder``, the machine's holder; ``manager``, a manager
    of its team - for a fork, a full manager, or an owner or admin; ``admin``, an owner or admin; ``person``, for an agent's call held under its account's rules: a person who could
    make it themselves."""
    name: Optional[str]
    """The name of the person who made the key, or the holder's, when it waits on them."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "WaitingOn":
        return _stamp(cls(who=_str(d, "who"), name=_opt_str(d, "name")), d)


@dataclass
class MachineRequest(APIObject):
    """A request, in an organisation, to fork a machine for someone or to hand it off to them: given by its holder (or
    one above them), or asked for by the person who would get it - or a machine handed off, back with its giver, or a
    member's fork of a machine they hold (``machines.fork``), made once it is approved - or a repository asked for a
    team (``requests.ask_for_repository``), given once it is approved."""

    id: str
    kind: str
    """``fork`` or ``hand_off``; ``repo`` for a repository asked for a team; ``deploy`` for an agent's call held under its
    account's rules; ``database`` for a step of a database its rules hold for its person's OK; ``runner`` for a runner
    asked for a CI repository (``ci.runners.ask``)."""
    way: str
    """``give``: by the machine's holder or one above them - and a member's fork of their own machine, its ``holder``
    and ``receiver`` both them; ``ask``: by the one who would get it; ``back``: a machine handed off, back with the one
    who handed it off - taken back by them (``asked_by`` is the ``receiver``), or given back by its holder; ``agent``:
    an agent's call held under its account's rules; ``team``: a repository asked for a team, its ``from_team`` (its
    ``holder`` and ``receiver`` both the person who asked); ``runner``: a runner asked for, its ``holder`` and
    ``receiver`` both the person who asked."""
    machine: Optional[RequestMachine]
    """None while an ask waits for its holder to pick which of their machines."""
    holder: PersonName
    receiver: PersonName
    """Who gets the machine, or the fork."""
    asked_by: PersonName
    from_team: Optional[str]
    """The machine's team, by its project."""
    to_team: Optional[str]
    """The team it goes into, when it is another."""
    why: str
    state: RequestState
    waiting_on: Optional[WaitingOn]
    """Whose OK it waits on; None once it waits no more."""
    decided_by: Optional[PersonName]
    decision_why: str
    result: Optional[str]
    """The fork, by its id, once it is made; for a repository, the team's grant of it, once it is given."""
    backup: Optional[str]
    """A fork from one of the machine's backups: that backup's id; None for a fork of the machine as it is, and for a
    hand-off."""
    cpus: Optional[int]
    """A fork from a backup asked at another size: its CPUs; None for the machine's own size."""
    failure: Optional[str]
    """Why it could not be carried out, such as ``Machines cannot sign out yet``."""
    restarted: bool
    """The machine started again on the way, its programs ended."""
    keys_revoked: int
    """Wheelmachine keys found in it as it was cleared, and revoked."""
    created_at: str
    expires_at: str
    done_at: Optional[str]
    rule: Optional[str] = None
    """An agent's call held under its account's rules (kind ``deploy``): the rule it waits under, such as ``prod``; None
    for every other kind, as are the fields after it."""
    what: Optional[str] = None
    """What the call does, in plain words, such as ``Redeploy shop``."""
    call: Optional["RequestCall"] = None
    """The call as the agent made it, and the API's status once it was made."""
    agent: Optional["RequestAgent"] = None
    """The agent, as its person was shown it when they connected it."""
    deployment: Optional[str] = None
    """The deployment it is done to; None for one not made yet."""
    deploy_project: Optional[str] = None
    repo: Optional[str] = None
    """A repository asked for a team (kind ``repo``): its path on its host, such as ``acme/api``; None for every other
    kind, as are the fields after it."""
    access: Optional[str] = None
    """The access asked: ``read``, or ``write`` to push to it too."""
    connection: Optional[str] = None
    """The connection it named; None where it named none, and the one that reaches it is found as it is approved."""
    ci_repo: Optional[str] = None
    """A runner asked for a CI repository (kind ``runner``): the repository by its CI id - its path is ``repo`` - None
    for every other kind, as are the fields after it. ``result`` is the runner, once it is made."""
    runner_name: Optional[str] = None
    """The runner's name."""
    claimed: Optional[bool] = None
    """Whether the computer that is to do the work has claimed it, with its code."""
    claim: Optional["RunnerClaim"] = None
    """In the ask's own answer alone, never again: its claim (``ci.runners.ask``)."""
    computer: Optional[str] = None
    """The computer its claim is paired with - the first to claim it - by the name it gave, ``a computer`` where it gave
    none; None until a computer claims it. Approve it only when that is a computer of yours."""

    @property
    def open(self) -> bool:
        """Whether it still waits, or is being carried out."""
        return self.state in ("waiting", "approved")

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "MachineRequest":
        return _stamp(
            cls(
                id=_str(d, "id"),
                kind=_str(d, "kind"),
                way=_str(d, "way"),
                machine=_opt(d, "machine", RequestMachine.from_dict),
                holder=PersonName.from_dict(_dict(d, "holder")),
                receiver=PersonName.from_dict(_dict(d, "receiver")),
                asked_by=PersonName.from_dict(_dict(d, "asked_by")),
                from_team=_opt_str(d, "from_team"),
                to_team=_opt_str(d, "to_team"),
                why=_str(d, "why"),
                state=_str(d, "state", "waiting"),  # type: ignore[arg-type]
                waiting_on=_opt(d, "waiting_on", WaitingOn.from_dict),
                decided_by=_opt(d, "decided_by", PersonName.from_dict),
                decision_why=_str(d, "decision_why"),
                result=_opt_str(d, "result"),
                backup=_opt_str(d, "backup"),
                cpus=_opt_int(d, "cpus"),
                failure=_opt_str(d, "failure"),
                restarted=_bool(d, "restarted"),
                keys_revoked=_int(d, "keys_revoked"),
                created_at=_str(d, "created_at"),
                expires_at=_str(d, "expires_at"),
                done_at=_opt_str(d, "done_at"),
                rule=_opt_str(d, "rule"),
                what=_opt_str(d, "what"),
                call=_opt(d, "call", RequestCall.from_dict),
                agent=_opt(d, "agent", RequestAgent.from_dict),
                deployment=_opt_str(d, "deployment"),
                deploy_project=_opt_str(d, "deploy_project"),
                repo=_opt_str(d, "repo"),
                access=_opt_str(d, "access"),
                connection=_opt_str(d, "connection"),
                ci_repo=_opt_str(d, "ci_repo"),
                runner_name=_opt_str(d, "runner_name"),
                claimed=_opt_bool(d, "claimed"),
                claim=_opt(d, "claim", RunnerClaim.from_dict),
                computer=_opt_str(d, "computer"),
            ),
            d,
        )


@dataclass
class RunnerClaim(APIObject):
    """The claim of a runner asked for, in the ask's answer alone: ``code``, ``wmcc_...``, that the computer that is to do
    the work claims the runner's token with - keep it as a secret until it is used: it is never printed with it - ``command``,
    the one command that does it there, and ``expires_at``, when the ask runs out unless a person approves it."""

    code: str = field(repr=False)
    command: str = field(repr=False)
    """``WM_CI_RUNNER_CLAIM=wmcc_... wm ci runner``: run once on that computer, the code in its environment and never on its
    command line, it waits for the approval, keeps the runner's token in a file only its user can read, and links."""
    expires_at: str

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "RunnerClaim":
        return _stamp(cls(code=_str(d, "code"), command=_str(d, "command"), expires_at=_str(d, "expires_at")), d)


@dataclass
class RequestCall(APIObject):
    """An agent's call held under its account's rules: its method, its path and what it sent (any JSON, or None)."""

    method: str
    path: str
    body: Any
    status: Optional[int]
    """The API's status once it was made; None before."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "RequestCall":
        return _stamp(cls(method=_str(d, "method"), path=_str(d, "path"), body=d.get("body"), status=_opt_int(d, "status")), d)


@dataclass
class RequestAgent(APIObject):
    """The agent whose call waits, as its person was shown it."""

    name: str
    kind: str
    logo: Optional[str]

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "RequestAgent":
        return _stamp(cls(name=_str(d, "name"), kind=_str(d, "kind"), logo=_opt_str(d, "logo")), d)


@dataclass
class TeamRules(APIObject):
    """A team's rules, in an organisation: those set, else the defaults - hand-offs and forks ``ask``, open internet on,
    no budget."""

    project: str
    hand_offs: RuleWay
    """Whether its machines are handed off freely, with a manager's OK, or not at all."""
    forks: Literal["ask", "off"]
    """Whether its members fork its machines - every fork, of their own machine or for another person, waiting for the
    OK of a full manager of the team, an owner or an admin (``ask``) - or not at all (``off``). Never ``free``."""
    open_internet: bool
    """Whether its machines may have open internet; one open already stays open until changed."""
    month_budget_usd: Optional[float]
    """Deprecated: ``month_budget`` in US dollars at Wheelmachine's rate."""
    spent_usd: Optional[float]
    """Deprecated: ``spent`` in US dollars at Wheelmachine's rate."""
    open_machines: Optional[int]
    """Its machines whose internet is open; None as ``spent`` is."""
    models: str
    """``any``, until a team chooses its models."""
    set_by: Optional[PersonName]
    set_at: Optional[str]
    max_machine_vcpus: Optional[int] = None
    """The largest machine it holds, in CPUs: a bigger one is not made, forked, moved or handed into it, nor started in
    it. None for no rule."""
    idle_max_seconds: Optional[int] = None
    """The longest its machines stay up idle before they sleep, in seconds. None for no rule."""
    public_ports: Literal["on", "links_only", "off"] = "on"
    """Whether its machines' ports may be opened to the whole internet (``on``), only shared by a five-minute link
    (``links_only``), or neither (``off``)."""
    currency: str = "USD"
    """The organisation's currency, which ``month_budget`` and ``spent`` are in."""
    month_budget: Optional[float] = None
    """What its machines may come to in a month, in the organisation's currency; None for no budget."""
    spent: Optional[float] = None
    """What its machines came to this month: shown to its managers, owners, admins and billing; None to its members."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "TeamRules":
        return _stamp(
            cls(
                project=_str(d, "project"),
                hand_offs=_str(d, "hand_offs", "ask"),  # type: ignore[arg-type]
                forks=_str(d, "forks", "ask"),  # type: ignore[arg-type]
                open_internet=_bool(d, "open_internet", True),
                month_budget_usd=_opt_float(d, "month_budget_usd"),
                spent_usd=_opt_float(d, "spent_usd"),
                open_machines=_opt_int(d, "open_machines"),
                models=_str(d, "models", "any"),
                set_by=_opt(d, "set_by", PersonName.from_dict),
                set_at=_opt_str(d, "set_at"),
                max_machine_vcpus=_opt_int(d, "max_machine_vcpus"),
                idle_max_seconds=_opt_int(d, "idle_max_seconds"),
                public_ports=_str(d, "public_ports", "on"),  # type: ignore[arg-type]
                currency=_currency(d),
                month_budget=_amount(d, "month_budget"),
                spent=_amount(d, "spent"),
            ),
            d,
        )


@dataclass
class Backup(APIObject):
    """A backup: a machine's files as they were when it was taken. ``client.machines.fork(backup.machine,
    backup=backup)`` makes a new machine from it, at the machine's size or another."""

    id: str
    machine: str
    note: Optional[str]
    created_at: str

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "Backup":
        return _stamp(
            cls(id=_str(d, "id"), machine=_str(d, "machine"), note=_opt_str(d, "note"), created_at=_str(d, "created_at")),
            d,
        )


@dataclass
class ExecResult(APIObject):
    """What a command wrote and how it ended."""

    exit_code: int
    stdout: str
    """Empty when ``binary_output`` was asked for: then the bytes are in ``stdout_base64``."""
    stdout_base64: Optional[str]
    stderr: str
    duration_ms: float
    truncated: bool
    """True when the output was too long to come back whole: cut, past 8 MiB of a stream or as little as 5 MiB of one that
    is mostly <, >, & or control characters, or left out when it could not be brought back. ``exit_code`` is the
    command's either way."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "ExecResult":
        return _stamp(
            cls(
                exit_code=_int(d, "exit_code"),
                stdout=_str(d, "stdout"),
                stdout_base64=_opt_str(d, "stdout_base64"),
                stderr=_str(d, "stderr"),
                duration_ms=_float(d, "duration_ms"),
                truncated=_bool(d, "truncated"),
            ),
            d,
        )


@dataclass
class ScreenPicture(APIObject):
    """A picture of a machine's desktop. It shows whatever was on the screen, so take care where it goes."""

    width: int
    height: int
    scale: float
    """How far it was drawn down: 0.5 is half the desktop's size each way."""
    format: str
    """``png`` or ``jpeg``."""
    data_base64: str = field(repr=False)
    """The picture's file, in base64: what is on the screen, and many megabytes of it, so never in a repr."""

    def to_bytes(self) -> bytes:
        """The picture's file."""
        return base64.b64decode(self.data_base64)

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "ScreenPicture":
        return _stamp(
            cls(
                width=_int(d, "width"),
                height=_int(d, "height"),
                scale=_float(d, "scale"),
                format=_str(d, "format"),
                data_base64=_str(d, "data_base64"),
            ),
            d,
        )


@dataclass
class ScreenActionsDone(APIObject):
    """How many actions on a machine's desktop were done, all of them, and the picture when one was asked for."""

    done: int
    picture: Optional[ScreenPicture]

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "ScreenActionsDone":
        picture = _opt_dict(d, "picture")
        return _stamp(cls(done=_int(d, "done"), picture=ScreenPicture.from_dict(picture) if picture is not None else None), d)


@dataclass
class MetricsPoint(APIObject):
    """One step of a machine. A number that could not be read is None, and so are the rates of a step its readings
    cover none of (the first after it woke)."""

    at: str
    """Where the step begins."""
    cpu_percent: Optional[float]
    """Its CPUs' use, a share of its own size, 0 to 100."""
    memory_bytes: Optional[float]
    """The most memory it held in the step."""
    memory_limit_bytes: Optional[float]
    disk_read_bps: Optional[float]
    disk_write_bps: Optional[float]
    net_rx_bps: Optional[float]
    net_tx_bps: Optional[float]

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "MetricsPoint":
        return _stamp(
            cls(
                at=_str(d, "at"),
                cpu_percent=_opt_float(d, "cpu_percent"),
                memory_bytes=_opt_float(d, "memory_bytes"),
                memory_limit_bytes=_opt_float(d, "memory_limit_bytes"),
                disk_read_bps=_opt_float(d, "disk_read_bps"),
                disk_write_bps=_opt_float(d, "disk_write_bps"),
                net_rx_bps=_opt_float(d, "net_rx_bps"),
                net_tx_bps=_opt_float(d, "net_tx_bps"),
            ),
            d,
        )


@dataclass
class MachineMetrics(APIObject):
    """What a machine used, a point a step. A point a minute is kept, for up to the last day: ``kept_since`` is how far back that goes (None: nothing kept)."""

    machine: str
    step_s: int
    cpus: Optional[float]
    """What ``cpu_percent`` is a share of."""
    kept_since: Optional[str]
    points: List[MetricsPoint]

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "MachineMetrics":
        return _stamp(
            cls(
                machine=_str(d, "machine"),
                step_s=_int(d, "step_s", 60),
                cpus=_opt_float(d, "cpus"),
                kept_since=_opt_str(d, "kept_since"),
                points=[MetricsPoint.from_dict(p) for p in _list(d, "points")],
            ),
            d,
        )


@dataclass
class HeaderRule(APIObject):
    """A request header a secret kept outside the machines goes in, and how it is written there."""

    name: str
    format: str
    """How the value is written, with ``{value}`` once: ``Bearer {value}``, or ``{value}`` for the value alone."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "HeaderRule":
        return _stamp(cls(name=_str(d, "name"), format=_str(d, "format", "{value}")), d)


@dataclass
class Outside(APIObject):
    """How a secret kept outside the machines is sent - never its value, which never enters a machine: the machine
    holds a placeholder, and the value is added on the way out, only to requests going to ``hosts``."""

    preset: Optional[str]
    """The preset it follows (``client.secrets.presets()``), an AI key's; None for a policy of its own."""
    hosts: List[str]
    header: str
    """The first of ``headers``."""
    format: str
    headers: List[HeaderRule]
    """Every request header its value goes in."""
    query: List[str]
    """Query parameters whose value may carry it."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "Outside":
        return _stamp(
            cls(preset=_opt_str(d, "preset"), hosts=_strs(d, "hosts"), header=_str(d, "header"), format=_str(d, "format", "{value}"),
                headers=[HeaderRule.from_dict(h) for h in _list(d, "headers")], query=_strs(d, "query")),
            d,
        )


@dataclass
class Secret(APIObject):
    """A secret as the API shows it: its name, the machines and the deployments given it and how it is kept - never its
    value, which the API does not show again once it is set."""

    name: str
    machines: List[str]
    """The machines that name it, that the key in use can see."""
    outside: Optional[Outside]
    """Set when it is kept outside the machines; None for an ordinary secret, whose value reaches them."""
    every_machine: bool
    """On every machine of the account that may send it somewhere, not only on those that name it: an AI key is,
    unless it was set with ``every_machine=False``."""
    created_at: str
    updated_at: str
    """When its value was last set."""
    deployments: List[str] = field(default_factory=list)
    """The deployments whose app and commands get it, that the key in use can see, by id."""

    @property
    def ai_key(self) -> bool:
        """Whether it is an AI key: kept outside the machines by its name's preset."""
        return self.outside is not None and self.outside.preset is not None

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "Secret":
        return _stamp(
            cls(name=_str(d, "name"), machines=_strs(d, "machines"), outside=_opt(d, "outside", Outside.from_dict),
                every_machine=_bool(d, "every_machine"), created_at=_str(d, "created_at"), updated_at=_str(d, "updated_at"),
                deployments=_strs(d, "deployments")),
            d,
        )


@dataclass
class SecretPreset(APIObject):
    """A model provider's key as the API knows it by its names: set under one of ``names``, a secret is kept outside the
    machines, on every one of them, and sent only to ``hosts``."""

    id: str
    title: str
    """The provider, as people know it."""
    names: List[str]
    hosts: List[str]
    headers: List[HeaderRule]
    query: List[str]

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "SecretPreset":
        return _stamp(
            cls(id=_str(d, "id"), title=_str(d, "title"), names=_strs(d, "names"), hosts=_strs(d, "hosts"),
                headers=[HeaderRule.from_dict(h) for h in _list(d, "headers")], query=_strs(d, "query")),
            d,
        )


@dataclass
class ModelPrice(APIObject):
    """A model's list price: a million tokens in and a million out, in US dollars, as the provider that bills for it
    (``source``) lists it at ``url``, checked on ``as_of`` (a day). It is paid to that provider with the account's own
    key: Wheelmachine charges nothing for a model."""

    input_per_million_usd: float
    output_per_million_usd: float
    source: str
    url: str
    as_of: str

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "ModelPrice":
        return _stamp(
            cls(input_per_million_usd=_float(d, "input_per_million_usd"), output_per_million_usd=_float(d, "output_per_million_usd"),
                source=_str(d, "source"), url=_str(d, "url"), as_of=_str(d, "as_of")),
            d,
        )


@dataclass
class ModelIntelligence(APIObject):
    """A model's score on LMArena's text leaderboard: the best it has there at any effort, as a whole number, higher
    better - the board (``source``) at ``url``, its ``license``, and the day it was published (``as_of``)."""

    score: float
    source: str
    url: str
    license: str
    as_of: str

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "ModelIntelligence":
        return _stamp(
            cls(score=_float(d, "score"), source=_str(d, "source"), url=_str(d, "url"), license=_str(d, "license"), as_of=_str(d, "as_of")),
            d,
        )


@dataclass
class Model(APIObject):
    """A model one of the account's AI keys can use, as its provider lists it for the key. ``id`` is its provider and the
    provider's own id for it (``openai/gpt-6.1-sol``) - what a choice names."""

    id: str
    supplier: str
    """Its provider, as the presets name it."""
    model: str
    """The provider's own id for it."""
    name: str
    created_at: Optional[str]
    retiring_at: Optional[str]
    """When its provider says it is to be retired."""
    agents: List[str]
    """The agents of the account's machines that can use its provider's models."""
    price: Optional[ModelPrice] = None
    """What it costs, as the provider that bills for it lists it; None where that is not known."""
    intelligence: Optional[ModelIntelligence] = None
    """Its score on LMArena's text leaderboard; None where the board has none for it."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "Model":
        return _stamp(
            cls(id=_str(d, "id"), supplier=_str(d, "supplier"), model=_str(d, "model"), name=_str(d, "name"),
                created_at=_opt_str(d, "created_at"), retiring_at=_opt_str(d, "retiring_at"), agents=_strs(d, "agents"),
                price=_opt(d, "price", ModelPrice.from_dict), intelligence=_opt(d, "intelligence", ModelIntelligence.from_dict)),
            d,
        )


@dataclass
class ModelSupplier(APIObject):
    """A provider of the account's AI keys, and how its list stands: ``listed``, ``refused`` (the key), ``busy``,
    ``unreachable``, or ``unlisted`` - no agent works with its keys yet. ``detail`` says it in words when it is not
    listed; while a provider does not answer, the list it last gave in the last day is shown, read at ``listed_at``."""

    id: str
    title: str
    key: str
    """The name of the AI key its list is read with."""
    whose: str
    state: str
    listed_at: Optional[str]
    detail: Optional[str]

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "ModelSupplier":
        return _stamp(
            cls(id=_str(d, "id"), title=_str(d, "title"), key=_str(d, "key"), whose=_str(d, "whose"), state=_str(d, "state"),
                listed_at=_opt_str(d, "listed_at"), detail=_opt_str(d, "detail")),
            d,
        )


@dataclass
class AllowedModels(APIObject):
    """A list of the models an organisation's people may use, as its owners and admins keep it: for the whole
    organisation (``level`` ``organisation``), a team (``team``), a role - a person's level in the team: ``member``,
    ``approver``, ``manager`` or ``full`` (``role``) - or one person (``person``); by ``id`` and by ``name``; its
    ``models`` in order, the first the one an agent starts on where its person chose none of them; and who set it, when.
    A person's choices are limited to the most specific list they have: theirs, their role's, their team's, the
    organisation's."""

    level: str
    id: str
    name: str
    models: List[str]
    set_by: Optional[PersonName]
    set_at: str

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "AllowedModels":
        return _stamp(
            cls(level=_str(d, "level"), id=_str(d, "id"), name=_str(d, "name"), models=_strs(d, "models"),
                set_by=_opt(d, "set_by", PersonName.from_dict), set_at=_str(d, "set_at")),
            d,
        )


@dataclass
class ModelList(APIObject):
    """The models of the account's AI keys (``data``), their providers (``suppliers``), and the list of the models the
    caller may use that applies to them (``allowed``; None when none does) - its models alone are in ``data`` then."""

    data: List[Model]
    suppliers: List[ModelSupplier]
    allowed: Optional[AllowedModels] = None
    currency: str = "USD"
    """The account's currency; with ``rate``, what a US dollar is in it at Wheelmachine's rate (1 in an account counted
    in dollars), a provider's dollar price is shown beside it as a guide. The price itself is the provider's, in dollars."""
    rate: Optional[float] = None

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "ModelList":
        currency = _currency(d)
        rate = _opt_float(d, "rate")
        return _stamp(
            cls(data=[Model.from_dict(m) for m in _list(d, "data")], suppliers=[ModelSupplier.from_dict(s) for s in _list(d, "suppliers")],
                allowed=_opt(d, "allowed", AllowedModels.from_dict), currency=currency,
                rate=rate if rate is not None else (1.0 if currency == "USD" else None)),
            d,
        )


@dataclass
class AgentSupplier(APIObject):
    """A provider an agent can use, and the model it starts on with its key when none is chosen (None: its own)."""

    id: str
    title: str
    default: Optional[str]

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "AgentSupplier":
        return _stamp(cls(id=_str(d, "id"), title=_str(d, "title"), default=_opt_str(d, "default")), d)


@dataclass
class Agent(APIObject):
    """An agent of the account's machines, and the model it starts on. ``model`` is the one chosen for it - for it
    (``chosen_by`` ``you``), for every agent (``every_agent``), or by the list of the models you may use (``allowed``:
    its first the agent can use, where you chose none it holds); ``starts_on`` what it starts on with your keys; and
    ``state`` how that stands in a word: ``chosen``, ``default``, ``own``, ``no_key``, or - for a choice it cannot
    take - ``needs_key``, ``cannot_use`` or ``retired``, or ``not_allowed`` where it can use none of the models you may
    use, said in a sentence in ``note``."""

    name: str
    title: str
    suppliers: List[AgentSupplier]
    model: Optional[str]
    chosen_by: Optional[str]
    starts_on: Optional[str]
    state: str
    note: Optional[str]

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "Agent":
        return _stamp(
            cls(name=_str(d, "name"), title=_str(d, "title"), suppliers=[AgentSupplier.from_dict(s) for s in _list(d, "suppliers")],
                model=_opt_str(d, "model"), chosen_by=_opt_str(d, "chosen_by"), starts_on=_opt_str(d, "starts_on"),
                state=_str(d, "state"), note=_opt_str(d, "note")),
            d,
        )


@dataclass
class AgentList(APIObject):
    """The agents of the account's machines (``data``), the one model chosen for every agent (``every_agent``, its
    ``model`` and ``chosen_by``; None for none), and the list of the models you may use that applies to your choices in the
    team (``allowed``; None when none does)."""

    data: List[Agent]
    every_agent: Optional[Dict[str, Any]]
    allowed: Optional[AllowedModels] = None

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "AgentList":
        return _stamp(cls(data=[Agent.from_dict(a) for a in _list(d, "data")], every_agent=_opt_dict(d, "every_agent"),
                          allowed=_opt(d, "allowed", AllowedModels.from_dict)), d)


@dataclass
class DeploySource(APIObject):
    """Where a deployment's code comes from."""

    kind: str
    """``repo``, a repository of a connection; ``url``, a public repository's address; ``upload``, files sent; ``image``,
    an image ready in a registry."""
    provider: Optional[str]
    connection: Optional[str]
    host: Optional[str]
    """A repository's host, or an image's registry."""
    repo: Optional[str]
    url: Optional[str]
    image: Optional[str] = None
    """An image's name in full, its registry first: ``docker.io/acme/web:1.4``."""
    username: Optional[str] = None
    """The name a private image's registry is signed in to with."""
    password_secret: Optional[str] = None
    """The secret, by name, that holds a private image's token - never its value."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeploySource":
        return _stamp(
            cls(
                kind=_str(d, "kind"),
                provider=_opt_str(d, "provider"),
                connection=_opt_str(d, "connection"),
                host=_opt_str(d, "host"),
                repo=_opt_str(d, "repo"),
                url=_opt_str(d, "url"),
                image=_opt_str(d, "image"),
                username=_opt_str(d, "username"),
                password_secret=_opt_str(d, "password_secret"),
            ),
            d,
        )


@dataclass
class DeployStep(APIObject):
    """A step of a run, with when it began and ended."""

    step: str
    """As a run's ``step`` says it: ``machine``, ``files``, ``fetch``, ``unpack``, ``build``, ``before`` (its command before
    it starts), ``start``, ``check``, ``open`` or ``back``."""
    state: str
    """``done`` for every step but the last, which is ``working`` while the run is, and ends as the run did: ``done``,
    ``failed`` or ``cancelled``. Where the version before is put back (``back``), the step before it is ``failed``, and
    ``back`` is ``done`` once the version before is back."""
    started_at: str
    ended_at: Optional[str]
    """None while it goes on."""
    took_ms: Optional[int] = None
    """How long it took, in milliseconds; None while it goes on."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployStep":
        return _stamp(
            cls(step=_str(d, "step"), state=_str(d, "state"), started_at=_str(d, "started_at"), ended_at=_opt_str(d, "ended_at"),
                took_ms=_opt_int(d, "took_ms")),
            d,
        )


@dataclass
class DeployByItself(APIObject):
    """What Wheelmachine knows of a run it began by itself: the live version crashed 3 times in 10 minutes."""

    why: str
    """``crashed``."""
    version: Optional[str] = None
    """The run of the version that crashed; ``None`` once that run is no longer kept."""
    commit: Optional[str] = None
    """The commit of the version that crashed; ``None`` for files."""
    back_to_live_s: Optional[int] = None
    """How long the version it rolled back to (``rollback_to``) had been live, in seconds; ``None`` where not known."""
    stayed: Optional[str] = None
    """Where it did not roll back, why: ``no_version_ran_well`` or ``rolled_back_once``; ``None`` where it did."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployByItself":
        return _stamp(
            cls(
                why=_str(d, "why"),
                version=_opt_str(d, "version"),
                commit=_opt_str(d, "commit"),
                back_to_live_s=_opt_int(d, "back_to_live_s"),
                stayed=_opt_str(d, "stayed"),
            ),
            d,
        )


@dataclass
class DeployRestarts(APIObject):
    """How many times a deployment's live version was started again once its app ended by itself."""

    count: int
    """How many times, in every instance that runs it, since it first started."""
    last_at: str
    """When it was last started again, to the second."""
    last_exit_code: int
    """The exit code its app had ended with then: 137 where it was stopped by force, as when it ran out of memory."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployRestarts":
        return _stamp(cls(count=_int(d, "count"), last_at=_str(d, "last_at"), last_exit_code=_int(d, "last_exit_code")), d)


@dataclass
class DeployRun(APIObject):
    """One go at putting a version of a deployment live."""

    id: str
    why: str
    """``first``, ``redeploy``, ``files``, ``restart``, ``rollback``, ``push`` or ``changes``."""
    state: str
    """``queued``, ``working``, ``live``, ``failed`` or ``cancelled``."""
    step: str
    """Where it is, or where it ended: ``machine`` while it gets ready to run it; ``back`` puts the version before back,
    where a new one took its place and did not answer."""
    kept: bool
    """Its version is kept still, to roll back to: the live version, and the two before it."""
    rollback_to: Optional[str]
    """The run whose version a rollback made live again; ``None`` for any other run."""
    progress: int
    note: Optional[str]
    failure: Optional[str]
    commit: Optional[str]
    branch: Optional[str]
    files: Optional[int]
    created_at: str
    started_at: Optional[str]
    ended_at: Optional[str]
    pushed_by: Optional[str] = None
    """Who pushed, by their name on GitHub, GitLab or Bitbucket, for a run a push began (``why`` is ``push``)."""
    live: bool = False
    """Its version is the one live now (the deployment's ``live_run``)."""
    who: Optional["DeployWho"] = None
    """Who began it: a person, an agent you connected, who pushed, or Wheelmachine, for a ``restart``."""
    build_s: Optional[int] = None
    """How long its build took, in seconds, once it has built; None for one that built nothing - a rollback, one with no
    build command - and before its build ends well."""
    took_ms: Optional[int] = None
    """How long it took, in milliseconds, from when it was asked (``created_at``) until it was live or ended (``ended_at``);
    None while it goes on."""
    message: Optional[str] = None
    """The title of the commit it fetched (a rollback's, of the version it made live again); None for files."""
    steps: Optional[List[DeployStep]] = None
    """Each step it went through, in order; None before it has begun, and for a run from before steps were kept."""
    by_itself: Optional[DeployByItself] = None
    """For a run Wheelmachine began by itself, the live version having crashed 3 times in 10 minutes: what it knows of it."""
    ended_why: Optional[str] = None
    """Why its version stopped being live, where Wheelmachine knows it: ``rolled_back_by_itself``."""
    digest: Optional[str] = None
    """For a run of an image, pulled or built from a Dockerfile: the image it runs (``sha256:...``), the very one a rollback to
    it starts again. None for any other run, and before it has one."""
    waiting_for: Optional[str] = None
    """``room`` while it waits to start - busy just now - and goes on by itself as soon as it can (``note`` says so in
    words); None otherwise."""
    restarts: Optional[DeployRestarts] = None
    """For the live run in a deployment's runs, how many times its app was started again once it ended by itself, when it
    last was and how it had ended; its log says each as it comes ("Started again 0.4 s after it ended."). None for any other
    run, for one never started again so, and where that could not be read just now."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployRun":
        return _stamp(
            cls(
                id=_str(d, "id"),
                why=_str(d, "why"),
                state=_str(d, "state"),
                step=_str(d, "step"),
                kept=_bool(d, "kept"),
                rollback_to=_opt_str(d, "rollback_to"),
                progress=_int(d, "progress"),
                note=_opt_str(d, "note"),
                failure=_opt_str(d, "failure"),
                commit=_opt_str(d, "commit"),
                branch=_opt_str(d, "branch"),
                files=_opt_int(d, "files"),
                created_at=_str(d, "created_at"),
                started_at=_opt_str(d, "started_at"),
                ended_at=_opt_str(d, "ended_at"),
                pushed_by=_opt_str(d, "pushed_by"),
                live=_bool(d, "live"),
                who=_opt(d, "who", DeployWho.from_dict),
                build_s=_opt_int(d, "build_s"),
                took_ms=_opt_int(d, "took_ms"),
                message=_opt_str(d, "message"),
                steps=None if d.get("steps") is None else [DeployStep.from_dict(s) for s in _list(d, "steps")],
                by_itself=_opt(d, "by_itself", DeployByItself.from_dict),
                ended_why=_opt_str(d, "ended_why"),
                digest=_opt_str(d, "digest"),
                waiting_for=_opt_str(d, "waiting_for"),
                restarts=_opt(d, "restarts", DeployRestarts.from_dict),
            ),
            d,
        )


@dataclass
class DeployPullRequest(APIObject):
    """A preview's pull request."""

    number: int
    url: str

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployPullRequest":
        return _stamp(cls(number=_int(d, "number"), url=_str(d, "url")), d)


@dataclass
class DeployPushHook(APIObject):
    """Where GitLab sends a deployment's pushes, and the token it sends with them: add both on the project, under
    Settings, Webhooks, with Push events. Only the person who deployed it reads it (``deployments.push_hook()``)."""

    url: str
    token: str

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployPushHook":
        return _stamp(cls(url=_str(d, "url"), token=_str(d, "token")), d)


@dataclass
class DeployImage(APIObject):
    """A push of one of a deployment's versions to a registry, as a standard container image that runs wherever containers run
    (``deployments.push_image()``): ``pushing``, then ``pushed`` or ``failed``."""

    id: str
    """The push: ``dpi_...``."""
    state: str
    """``pushing``, ``pushed`` or ``failed``: ``failure`` says why."""
    to: str
    """Where it goes, in full: ``docker.io/acme/web:1`` for ``acme/web:1``."""
    run: str
    """The run whose version it is."""
    digest: Optional[str]
    """Once pushed, what the registry keeps it as (``sha256:...``): ``to`` without its tag, then ``@`` and this, names that very
    image for good."""
    size_bytes: Optional[int]
    """Once pushed, how large the image is, unpacked."""
    base: Optional[str]
    """Once pushed, for a version of code, the image it was put on, such as ``node:22-trixie-slim``; None for a version of an
    image or a Dockerfile."""
    failure: Optional[str]
    """Why it failed, in words to show as they are."""
    started_at: str
    ended_at: Optional[str]
    """When it ended; None while it goes, and for one cut short."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployImage":
        return _stamp(
            cls(
                id=_str(d, "id"),
                state=_str(d, "state"),
                to=_str(d, "to"),
                run=_str(d, "run"),
                digest=_opt_str(d, "digest"),
                size_bytes=_opt_int(d, "size_bytes"),
                base=_opt_str(d, "base"),
                failure=_opt_str(d, "failure"),
                started_at=_str(d, "started_at"),
                ended_at=_opt_str(d, "ended_at"),
            ),
            d,
        )


@dataclass
class DeployPlan(APIObject):
    """A deployment's plan: its kind and its size."""

    kind: str
    """``standard`` or ``ultra``."""
    size: str
    """Its size by its ID: ``ultra-2x-4gb`` is Ultra, CPU 2X, 4 GB; ``standard-2x-512mb`` is Standard, CPU 2X, 512 MB. The old IDs (``std-2c4g``, ``lite-512m``) are still taken in requests."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployPlan":
        return _stamp(cls(kind=_str(d, "kind"), size=_str(d, "size")), d)


@dataclass
class DeployEstimate(APIObject):
    """What a deployment comes to at its size, in the account's currency, at the prices ``sizes()`` says under ``deploy``: an
    hour of the instances serving now, and those instances left on all month. It is charged by the second while it runs; a
    database it uses is priced on its own."""

    size: str
    """The size it is priced at, by its ID: ``standard-2x-512mb``."""
    instances: int
    """How many instances it is priced for: those serving now, at least one."""
    currency: str
    """``USD``, ``GBP`` or ``EUR``."""
    hour: float
    """An hour of them."""
    month: float
    """A month of them left on all month (730 hours)."""
    words: str
    """The same in a line, such as: About $4.20 if left on all month: $0.0058 an hour, charged by the second while it runs."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployEstimate":
        return _stamp(cls(size=_str(d, "size"), instances=_int(d, "instances", 1), currency=_currency(d), hour=_float(d, "hour"),
                          month=_float(d, "month"), words=_str(d, "words")), d)


@dataclass
class DeploySizeNote(APIObject):
    """A cheaper size a deployment's last day says would do, and what it would come to - said where a deployment is read alone,
    once it has run a day at its size. Its size is never changed by itself: ``deployments.update(size=...)`` changes it."""

    size: str
    """The size it names, by its ID: ``standard-2x-512mb``."""
    currency: str
    """``USD``, ``GBP`` or ``EUR``."""
    month: float
    """What that size would come to for the instances serving now, left on all month (730 hours)."""
    month_now: float
    """What its own size comes to, the same way."""
    memory_mb: float
    """The most memory its app held in a minute of the day, in MB: what one of its instances held."""
    cpu_percent: float
    """Its processors at its busiest 15 minutes of the day, as a share of its own size, in percent."""
    words: str
    """The note in a line, such as: It used at most 90 MB and 1% CPU in the last day: standard-2x-512mb would come to $4.20 if
    left on all month, not $36.50."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeploySizeNote":
        return _stamp(cls(size=_str(d, "size"), currency=_currency(d), month=_float(d, "month"), month_now=_float(d, "month_now"),
                          memory_mb=_float(d, "memory_mb"), cpu_percent=_float(d, "cpu_percent"), words=_str(d, "words")), d)


@dataclass
class DeployJobRun(APIObject):
    """A scheduled job's run: one due on its schedule (``why`` ``schedule``, at ``due_at``), one someone ran by hand (``why``
    ``hand``, ``by`` who), or one kept skipped, saying why (``words``)."""

    id: str
    deployment: str
    """The scheduled job it is a run of."""
    why: str
    """``schedule`` or ``hand``."""
    by: Optional["DeployChangeBy"]
    """Who ran it by hand: a person, or an agent they connected; None for a run on its schedule."""
    state: str
    """``starting``, ``running``, ``succeeded``, ``failed``, ``stopped`` (at its time limit) or ``skipped``."""
    due_at: Optional[str]
    """The minute it was due, for a run on its schedule."""
    late_s: int
    """How late it began after ``due_at``, in seconds, where that was a minute or more; 0 otherwise."""
    started_at: Optional[str]
    ended_at: Optional[str]
    exit_code: Optional[int]
    """The code its command ended with, once it ended; None where it did not say one."""
    took_ms: Optional[int]
    """How long it ran, in milliseconds, once it ended; None for a run that never began."""
    time_limit_s: int
    words: Optional[str]
    """What is said of it beside how it ended - that it was skipped and why, that it started late, that it was stopped - in
    words to show as they are."""
    tail: Optional[str]
    """The end of what it printed, at most 4 KB, its secrets left out; None unless you may run its commands, with a key that
    holds ``cloud:deployments:exec``, and for a run skipped."""
    version: Optional[str]
    """The run whose version it ran (``deployments.runs()``)."""
    created_at: str

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployJobRun":
        return _stamp(
            cls(
                id=_str(d, "id"),
                deployment=_str(d, "deployment"),
                why=_str(d, "why"),
                by=_opt(d, "by", DeployChangeBy.from_dict),
                state=_str(d, "state"),
                due_at=_opt_str(d, "due_at"),
                late_s=_int(d, "late_s"),
                started_at=_opt_str(d, "started_at"),
                ended_at=_opt_str(d, "ended_at"),
                exit_code=_opt_int(d, "exit_code"),
                took_ms=_opt_int(d, "took_ms"),
                time_limit_s=_int(d, "time_limit_s"),
                words=_opt_str(d, "words"),
                tail=_opt_str(d, "tail"),
                version=_opt_str(d, "version"),
                created_at=_str(d, "created_at"),
            ),
            d,
        )


@dataclass
class DeployReach(APIObject):
    """What a deployment can reach of the internet."""

    to: str
    """``everything``, as every deployment could before it was said; ``names``, only ``names``; or ``nothing`` outside."""
    names: List[str] = field(default_factory=list)
    """For ``names``: each a name reached on the web's ports, 80 and 443 - exact, or ``*.example.com`` for every name under
    one - or a public IPv4 address or range, reached on any other port; at most 245."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployReach":
        return _stamp(cls(to=_str(d, "to", "everything"), names=_strs(d, "names")), d)


@dataclass
class Deployment(APIObject):
    """An app on the internet at a public address, with its current or last run - or a worker or a scheduled job, which
    have no address (``runs_as``)."""

    id: str
    name: str
    project: str
    held_by: Optional[HeldBy]
    kind: str
    source: DeploySource
    branch: Optional[str]
    commit: Optional[str]
    build: Optional[str]
    """What builds it; None unless you may run its commands, with a key that holds ``cloud:deployments:exec``."""
    start: Optional[str]
    """What starts it; None unless you may run its commands, with a key that holds ``cloud:deployments:exec``."""
    port: int
    """The port an app listens on; 0 for a worker or a job, which have no address."""
    cpus: Optional[int]
    type: Optional[str]
    region: Optional[str]
    keep_awake: bool
    secrets: List[str]
    url: Optional[str]
    """Its public address, once it has been live: its deploy project's name, ``https://shop.run.wheelmachine.ai`` - for
    another app of the project, its own name and its project's, ``https://api-shop.run.wheelmachine.ai``; a preview's, its
    own address. None for a worker or a job."""
    state: str
    """``waiting_for_deploy`` for a service added to a project, until Deploy is pressed (``deployments.apply()``);
    ``waiting_for_code`` for an empty block of a project made of blocks, until its code comes (``deployments.send_folder()``);
    ``building``, ``waiting_for_files``, ``live``, ``not_answering`` or ``failed``; ``run.failure`` says why."""
    last_status: Optional[int]
    run: Optional[DeployRun]
    created_at: str
    updated_at: str
    live_at: Optional[str]
    push_deploys: bool = False
    """Each push to its branch deploys it."""
    watch: List[str] = field(default_factory=list)
    """Its watch paths: a push deploys it only when it changes a file one of them matches, read as ``.gitignore`` reads a
    pattern - from its folder (``root``), or from the repository's top with a leading ``/``; ``**`` is any folders, and ``!``
    leaves files out. Empty for every push. A push whose files its host does not list - every push on Bitbucket - deploys
    it whatever they say."""
    previews: bool = False
    """Each pull request into its branch, from a branch of its repository, gets a preview (GitHub, Bitbucket)."""
    previews_get_secrets: bool = False
    """Its previews get its secrets: code in a pull request can read them."""
    auto_roll: bool = False
    """It is rolled back by itself when its app crashes 3 times in 10 minutes."""
    idle_after_s: Optional[int] = None
    """How long, in seconds, it waits with no visit before it sleeps, while it sleeps when idle (``keep_awake`` False): from
    300 (5 minutes) to 86400 (a day). None while it never sleeps by itself - kept awake, a worker, or a scheduled job, which
    sleeps between its runs."""
    parent: Optional[str] = None
    """A preview's: the deployment it was made from (``kind`` is ``preview``)."""
    pull_request: Optional[DeployPullRequest] = None
    """A preview's pull request."""
    deploy_project: Optional[str] = None
    """The deploy project it is a service of (``deployments.project()``); None for one in none."""
    environment: Optional[str] = None
    """Its environment in that project: its Production, or its pull request's preview."""
    live_run: Optional[str] = None
    """The run whose version is live now; None before one is."""
    asleep: Optional[bool] = None
    """Its app is asleep, and the next visit starts it again. None when this is not known just now."""
    running_state: Optional[str] = None
    """How it runs now: ``running``; ``paused``, asleep since nobody visited, and the next visit wakes it in about a
    second; ``stopped`` or ``archived``, asleep longer, and the next visit starts its app again; ``starting``; or
    ``recovering``, being started again after a fault. None when this is not known just now."""
    restarts_24h: Optional[int] = None
    """How many times its app was started again in the last 24 hours after it stopped answering or gave up, or after it
    was found stopped. Visits that wake a sleeping app are not counted, nor are deploys. None when this is not known
    just now."""
    restarted_at: Optional[str] = None
    """The last of those times; None when there were none."""
    private_address: Optional[str] = None
    """Its name in its project's private network, such as ``api.internal``: only the services of its environment reach it
    there. None for a worker, a job, a preview, or while it has no name there."""
    runtime: Optional[str] = None
    """What its code is - ``node``, ``python``, ``bun``, ``deno``, ``go``, ``rust``, ``docker`` or ``static`` - as the files of
    its live version (or, until one is live, its newest run's) say; None where nothing says."""
    plan: Optional[DeployPlan] = None
    """Its plan: its kind and its size; None when this is not known just now."""
    estimate: Optional[DeployEstimate] = None
    """What it comes to at its size: an hour, and a month left on all month, with a line saying both; None when this is not
    known just now."""
    size_note: Optional[DeploySizeNote] = None
    """Where it is read alone (``deployments.get()``, and its wait): a cheaper size its last day says would do, once it has run a
    day at its size; None where none is due, and in every other answer. Its size is never changed by itself."""
    framework: Optional[str] = None
    """What its code is built with - ``next``, ``vite``, ``astro``, ``remix``, ``sveltekit``, ``express``, ``fastapi``,
    ``django``, ``flask``, ``go`` or ``rust`` - as those files say, or its template, before a run has read them; None where
    nothing says."""
    template: Optional[str] = None
    """The template it was made from (``deployments.templates()``) - for a service of a template of several, the template
    and the service, ``next-go-api/web``; None for none."""
    root: Optional[str] = None
    """The folder of its repository it is built and started in, such as ``apps/web``, for a repository of several apps;
    None for the whole repository, and for files."""
    busy: Optional["DeployBusy"] = None
    """Whether its app is busy now, and why; None when it is not, or that is not known."""
    instances: int = 0
    """How many instances of it answer now, each a copy of its live version at its address: 0 before it has one
    (``deployments.add_instance()``)."""
    scaling: Optional["DeployScaling"] = None
    """How it scales by itself, from its fewest to its most instances as it is busy (``deployments.set_scaling()``); None for
    a worker and a scheduled job, which run as one instance, and for one in no deploy project."""
    runs_as: str = "app"
    """How it runs, chosen as it was made: ``app`` at its address; ``worker``, its start command kept running, with no
    address; ``job``, a scheduled job, its start command run on its schedule or by hand (``deployments.run_job()``)."""
    schedule: Optional[str] = None
    """A scheduled job's schedule: five fields as cron reads them, in UTC, such as ``0 2 * * *``; None for one run by hand
    alone, and for an app or a worker."""
    next_run_at: Optional[str] = None
    """When a scheduled job next runs on its schedule, once it has a live version."""
    time_limit_s: Optional[int] = None
    """The longest a scheduled job's run may take, in seconds; None for an app or a worker."""
    health_timeout_s: Optional[int] = None
    """An app's health check timeout: how many seconds, from 10 to 900, a new version has to answer its health check with a
    2xx or 3xx before it goes live - a run whose version does not fails, and the live one goes on. None for none, which takes
    any answer within two minutes, and for a worker or a job, which have no address to check."""
    before_start: Optional[str] = None
    """Its command before it starts: run once before each new version starts, such as a migration, in that version's folder
    with its variables and secrets. None for none - and unless you may run its commands, with a key that holds
    ``cloud:deployments:exec``."""
    last_job_run: Optional[DeployJobRun] = None
    """A scheduled job's newest run, without what it printed; None before it has run."""
    dockerfile: Optional[str] = None
    """The path of the Dockerfile in its code it is built from; None for one built by its ``build``, and for an image."""
    port_from_image: bool = False
    """Its ``port`` is the one its image says (0 until an image has been read): for an app of an image, or one built from its
    Dockerfile, made with no port."""
    digest: Optional[str] = None
    """The image live now (``sha256:...``), which a rollback to its version starts again; None before one is, and for one
    that runs no image."""
    reach: DeployReach = field(default_factory=lambda: DeployReach(to="everything"))
    """What it can reach of the internet: everything, only the names listed, or nothing outside - a preview's, its
    deployment's; one made from a type's, what the type says; one run from an image, everything for now. Its builds
    still fetch their packages."""
    disk: Optional["DeployDisk"] = None
    """Its disk, which keeps its files through every deploy (``deployments.disk()``); None for none."""
    upload_limit_mb: int = 0
    """The most a request to its address may carry, in MB, as its person set it: a larger one is answered 413, and one that
    says its size never reaches its app. 0 for none but the 512 MB every request has."""
    left_out: List[str] = field(default_factory=list)
    """What ``send_folder`` did not send, by its path in the folder."""
    needs: Optional[str] = None
    """What an empty block needs while it waits for its code (``state`` ``waiting_for_code``), in one line to show as it
    is; None for any other."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "Deployment":
        return _stamp(
            cls(
                id=_str(d, "id"),
                name=_str(d, "name"),
                project=_str(d, "project"),
                held_by=_opt(d, "held_by", HeldBy.from_dict),
                kind=_str(d, "kind"),
                source=DeploySource.from_dict(_opt_dict(d, "source") or {}),
                branch=_opt_str(d, "branch"),
                commit=_opt_str(d, "commit"),
                build=_opt_str(d, "build"),
                start=_opt_str(d, "start"),
                port=_int(d, "port"),
                cpus=_opt_int(d, "cpus"),
                type=_opt_str(d, "type"),
                region=_opt_str(d, "region"),
                keep_awake=_bool(d, "keep_awake"),
                idle_after_s=_opt_int(d, "idle_after_s"),
                secrets=_strs(d, "secrets"),
                url=_opt_str(d, "url"),
                state=_str(d, "state"),
                last_status=_opt_int(d, "last_status"),
                run=_opt(d, "run", DeployRun.from_dict),
                created_at=_str(d, "created_at"),
                updated_at=_str(d, "updated_at"),
                live_at=_opt_str(d, "live_at"),
                push_deploys=_bool(d, "push_deploys"),
                watch=_strs(d, "watch"),
                previews=_bool(d, "previews"),
                previews_get_secrets=_bool(d, "previews_get_secrets"),
                auto_roll=_bool(d, "auto_roll"),
                parent=_opt_str(d, "parent"),
                pull_request=_opt(d, "pull_request", DeployPullRequest.from_dict),
                deploy_project=_opt_str(d, "deploy_project"),
                environment=_opt_str(d, "environment"),
                live_run=_opt_str(d, "live_run"),
                asleep=_opt_bool(d, "asleep"),
                running_state=_opt_str(d, "running_state"),
                restarts_24h=_opt_int(d, "restarts_24h"),
                restarted_at=_opt_str(d, "restarted_at"),
                private_address=_opt_str(d, "private_address"),
                runtime=_opt_str(d, "runtime"),
                plan=_opt(d, "plan", DeployPlan.from_dict),
                estimate=_opt(d, "estimate", DeployEstimate.from_dict),
                size_note=_opt(d, "size_note", DeploySizeNote.from_dict),
                framework=_opt_str(d, "framework"),
                template=_opt_str(d, "template"),
                root=_opt_str(d, "root"),
                busy=_opt(d, "busy", DeployBusy.from_dict),
                instances=_opt_int(d, "instances") or 0,
                scaling=_opt(d, "scaling", DeployScaling.from_dict),
                runs_as=_opt_str(d, "runs_as") or "app",
                schedule=_opt_str(d, "schedule"),
                next_run_at=_opt_str(d, "next_run_at"),
                time_limit_s=_opt_int(d, "time_limit_s"),
                health_timeout_s=_opt_int(d, "health_timeout_s"),
                before_start=_opt_str(d, "before_start"),
                last_job_run=_opt(d, "last_job_run", DeployJobRun.from_dict),
                dockerfile=_opt_str(d, "dockerfile"),
                port_from_image=_bool(d, "port_from_image"),
                digest=_opt_str(d, "digest"),
                reach=DeployReach.from_dict(_opt_dict(d, "reach") or {}),
                needs=_opt_str(d, "needs"),
                disk=_opt(d, "disk", DeployDisk.from_dict),
                upload_limit_mb=_int(d, "upload_limit_mb"),
            ),
            d,
        )


@dataclass
class DeployDisk(APIObject):
    """A deployment's disk: a folder its code finds at ``path`` and in ``$DATA_DIR``, kept through every deploy, rollback,
    restart and crash, and while it sleeps. Its size comes out of the deployment's own space, at no other price. A
    deployment with one runs one instance, and each new version starts in place of the live one. A preview gets an empty
    disk of its own."""

    path: str
    size_gb: int
    used_bytes: Optional[int]
    """How much is on it, as last measured; None before it was."""
    measured_at: Optional[str]
    full: bool
    """What is on it is past its size. Files still go on until the deployment's space is full."""
    created_at: str
    applied: bool = True
    """False while a change of it waits for its app's next start - its app paused as it was added, moved or removed - which puts
    it in place first."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployDisk":
        return _stamp(
            cls(path=_str(d, "path"), size_gb=_int(d, "size_gb"), used_bytes=_opt_int(d, "used_bytes"),
                measured_at=_opt_str(d, "measured_at"), full=_bool(d, "full"), created_at=_str(d, "created_at"),
                applied=bool(d.get("applied", True))),
            d,
        )


@dataclass
class DeployScaling(APIObject):
    """How a deployment scales by itself: from ``min`` instances (Fewest) to ``max`` (Most), ``most`` being the most ``max``
    may be now - 3 more than ``min``, and 10 at most; 1 for one with a disk, which runs one instance. It adds instances by
    itself when it is busy, as many at once as carry it - 16 requests or more on their way to each over the last 10 seconds,
    looked at every 2 seconds, or its instances' average CPU at 70% or more in each of the last 2 whole minutes - and gives
    back what it no longer needs when it is quiet for 5 minutes. With its project's autoscaling switch on (``autoscaling``),
    it runs from ``min`` up to 100 instances - up to ``max``, where its scaling was set (``set_scaling()``), never more - as
    busy as it is, and ``budget`` does not apply. One that pauses when idle scales as any other: it sleeps only while it runs
    one instance, and may sleep again once it is back at one. The
    instances added when it is busy are kept to ``budget`` a calendar month (UTC), at its size's hourly price, by the second; ``spent``
    is what they came to this month so far, both in the account's ``currency``."""

    min: int
    max: int
    most: int
    budget: float
    spent: float
    currency: str
    state: str
    """``fixed``: ``min`` and ``max`` are the same, so it runs that many - or it has a disk, so it runs one; ``on``: it
    scales by itself between them; ``held``: its budget is reached, so those added when it was busy are stopped and none is
    added until the next month or a higher budget - or a new instance could not start, so none is added by itself until it is
    deployed again or its scaling is set again - or it has a disk, so none is added until its disk is removed; ``waiting``:
    an instance it adds cannot be made just now, and is tried again; ``auto``: its project's autoscaling switch is on."""
    words: str
    """What it does now, in a sentence to show as it is."""
    autoscaling: bool = False
    """Whether its project's autoscaling switch is on: from ``min`` up to 100 instances - up to ``max``, where its scaling was
    set - as busy as it is."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployScaling":
        return _stamp(
            cls(
                min=_int(d, "min", 1),
                max=_int(d, "max", 1),
                most=_int(d, "most", 1),
                budget=_float(d, "budget"),
                spent=_float(d, "spent"),
                currency=_str(d, "currency", "USD"),
                state=_str(d, "state"),
                words=_str(d, "words"),
                autoscaling=bool(d.get("autoscaling", False)),
            ),
            d,
        )


@dataclass
class DeployAutoscaleService(APIObject):
    """One service of a project as its autoscaling switch sees it: whether it gets more instances when busy while the switch is
    on (``scales``) - and then its ``size``, ``hour``, what one of its instances costs an hour in the switch's ``currency``, and
    ``most``, the most instances it runs then: 100, or its own Most where its scaling was set - or why it stays at one
    (``stays``: a worker, a scheduled job, it has a disk, or its Most is 1)."""

    id: str
    name: str
    scales: bool
    size: str = ""
    hour: float = 0.0
    most: int = 0
    stays: str = ""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployAutoscaleService":
        return _stamp(
            cls(id=_str(d, "id"), name=_str(d, "name"), scales=_bool(d, "scales"), size=_str(d, "size"), hour=_float(d, "hour"),
                most=_int(d, "most"), stays=_str(d, "stays")),
            d,
        )


@dataclass
class DeployAutoscaling(APIObject):
    """A deploy project's autoscaling switch (``deployments.autoscaling()``): ``on`` or off; ``most``, the most instances a
    service of it runs while it is on - the largest of its services' ``most``, 100 where none scales; each of its ``services``,
    whether it scales, what it costs and up to how many; ``hour_most``, what those that scale come to an hour, each at its most,
    in ``currency``; ``words``, what it does, in a line; and
    ``changed_at``, when it was last turned. On, each web service gets more instances when busy, within seconds, and fewer
    when quiet, each charged by the second while it runs, and one is added only while the account's credit covers an hour of
    it."""

    deploy_project: str
    on: bool
    most: int
    currency: str
    services: List[DeployAutoscaleService]
    hour_most: float
    words: str
    changed_at: Optional[str] = None

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployAutoscaling":
        return _stamp(
            cls(deploy_project=_str(d, "deploy_project"), on=_bool(d, "on"), most=_int(d, "most", 100), currency=_str(d, "currency", "USD"),
                services=[DeployAutoscaleService.from_dict(x) for x in _list(d, "services")], hour_most=_float(d, "hour_most"),
                words=_str(d, "words"), changed_at=_opt_str(d, "changed_at")),
            d,
        )


@dataclass
class DeployBusy(APIObject):
    """Why a deployment's app is busy: it took requests in the last five minutes, and its CPU use was at 85% of its size or
    more (``cpu_percent``), or its replies' p95 was at least 4 times its own of the 7 days before, where that was 1 ms or
    more, with at least 100 replies in the five minutes and 1,000 in the 7 days (``slower``) - or both; and for how long."""

    cpu_percent: Optional[float]
    """Its CPU use over the five minutes, a share of its size, where that is why; else None."""
    minutes: int
    """For how many minutes in a row it has been so, 64 at most."""
    slower: Optional[float]
    """How many times slower than usual its replies are, where that is why; else None."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployBusy":
        return _stamp(
            cls(
                cpu_percent=_opt_float(d, "cpu_percent"),
                minutes=_int(d, "minutes", 0),
                slower=_opt_float(d, "slower"),
            ),
            d,
        )


@dataclass
class DeployMetricsPoint(APIObject):
    """A step of a deployment's address: its numbers None before ``kept_since``, its reply times None when none was timed
    in it. The last may hold only part of its step, the minutes of it that show so far."""

    at: str
    """Where the step begins, on a whole step in UTC."""
    requests: Optional[int]
    """Every request its address took, refused ones too."""
    errors: Optional[int]
    """Its app's answers of 500 or more."""
    refused: Optional[int]
    """Requests Wheelmachine answered in its app's place."""
    p50_ms: Optional[float]
    """Half of its app's answers began within this time (within 12.5%)."""
    p95_ms: Optional[float]
    p99_ms: Optional[float]
    bytes_out: Optional[int]
    """What its app's answers carried."""
    cpu_percent: Optional[float] = None
    """Its CPU use in the step, a share of its size; None where none was read."""
    memory_mb: Optional[float] = None
    """The most memory its app held in a minute of the step - its app's own, never anything else that runs beside it; None where none was read."""
    p90_ms: Optional[float] = None
    """90 in 100 of its app's answers began within this time."""
    bytes_in: Optional[int] = None
    """What its visitors sent it: their requests' headers and bodies."""
    disk_mb: Optional[float] = None
    """What its files take: its disk's where it has one, else its app's own folder - measured about every 5 minutes, so
    None in a step none was measured in."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployMetricsPoint":
        return _stamp(
            cls(
                at=_str(d, "at"),
                requests=_opt_int(d, "requests"),
                errors=_opt_int(d, "errors"),
                refused=_opt_int(d, "refused"),
                p50_ms=_opt_float(d, "p50_ms"),
                p95_ms=_opt_float(d, "p95_ms"),
                p99_ms=_opt_float(d, "p99_ms"),
                bytes_out=_opt_int(d, "bytes_out"),
                cpu_percent=_opt_float(d, "cpu_percent"),
                memory_mb=_opt_float(d, "memory_mb"),
                p90_ms=_opt_float(d, "p90_ms"),
                bytes_in=_opt_int(d, "bytes_in"),
                disk_mb=_opt_float(d, "disk_mb"),
            ),
            d,
        )


@dataclass
class DeployMetrics(APIObject):
    """What a deployment's address - or a deploy project's - was asked, and how it answered: a point a step over the last
    hour (60 s), 6 hours (5 minutes), day (15 minutes) or 7 days (an hour), the oldest first. A minute shows about 20
    seconds after it ends."""

    range: str
    step_s: int
    services: List[str]
    """The deployments whose numbers are added up."""
    kept_since: Optional[str]
    """The first minute counted - the deployment's first, or 7 days and an hour ago: a point before it says nothing; one
    after it with no requests says 0."""
    points: List[DeployMetricsPoint]
    memory_limit_mb: Optional[int] = None
    """The memory its size may hold, its deployments' added up; None where that is not known."""
    busy_above_percent: Optional[float] = None
    """The CPU use, a share of its size, from which a deployment is busy."""
    instances: int = 0
    """How many instances of its deployments answer now: each point's CPU and memory are the average of a deployment's
    instances, what one of them used, and its requests all of theirs."""
    disk_size_gb: Optional[int] = None
    """The size of its disks in GB, added up; None where it has none."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployMetrics":
        return _stamp(
            cls(
                range=_str(d, "range"),
                step_s=_int(d, "step_s", 60),
                services=_strs(d, "services"),
                kept_since=_opt_str(d, "kept_since"),
                points=[DeployMetricsPoint.from_dict(p) for p in _list(d, "points")],
                memory_limit_mb=_opt_int(d, "memory_limit_mb"),
                busy_above_percent=_opt_float(d, "busy_above_percent"),
                instances=_opt_int(d, "instances") or 0,
                disk_size_gb=_opt_int(d, "disk_size_gb"),
            ),
            d,
        )


@dataclass
class DeployProjectDeploy(APIObject):
    """A deploy project's newest deploy, of any of its deployments."""

    run: str
    service: str
    """The deployment it deployed."""
    why: str
    """``first``, ``redeploy``, ``files``, ``rollback``, ``push`` or ``changes``."""
    state: str
    """``queued``, ``working``, ``live``, ``failed`` or ``cancelled``."""
    by: Optional[PersonName]
    """In an organisation, the person it went in the name of; None in your own account."""
    pushed_by: Optional[str]
    """Who pushed, by their name on GitHub, GitLab or Bitbucket, for one a push began."""
    who: "DeployWho"
    """Who did it: a person, an agent you connected by its name, or who pushed."""
    at: str
    """When it was asked for."""
    progress: Optional[int] = None
    """How far it is while it is under way, 0 to 99; None once it has ended."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployProjectDeploy":
        return _stamp(
            cls(
                run=_str(d, "run"),
                service=_str(d, "service"),
                why=_str(d, "why"),
                state=_str(d, "state"),
                by=_opt(d, "by", PersonName.from_dict),
                pushed_by=_opt_str(d, "pushed_by"),
                who=DeployWho.from_dict(d.get("who") or {}),
                at=_str(d, "at"),
                progress=_opt_int(d, "progress"),
            ),
            d,
        )


@dataclass
class DeployWho(APIObject):
    """Who did something on Deploy."""

    kind: str
    """``person``, ``agent`` (an agent you connected) or ``wheelmachine`` (what it did itself, such as starting an app
    again)."""
    id: Optional[str]
    """A person's id; None for an agent, Wheelmachine, and who pushed on GitHub, GitLab or Bitbucket."""
    name: str
    """A person's name; an agent's, as it was shown when you connected it; for a push, who pushed."""
    handle: Optional[str]
    """A person's handle, without the @."""
    logo: Optional[str]
    """Which logo to show with it: an agent's own, ``github``, ``gitlab`` or ``bitbucket`` for a push, ``wheelmachine``;
    None for a person."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployWho":
        return _stamp(
            cls(kind=_str(d, "kind"), id=_opt_str(d, "id"), name=_str(d, "name"), handle=_opt_str(d, "handle"),
                logo=_opt_str(d, "logo")),
            d,
        )


@dataclass
class DeployResult(APIObject):
    """How something done on Deploy went."""

    state: str
    """``deploying``, ``queued``, ``live``, ``failed``, ``cancelled``, ``done``, or ``not_done`` for an agent's call
    declined or run out, and for a push that changed nothing its service watches."""
    progress: Optional[int]
    """How far a deploy under way is, 0 to 99; None otherwise."""
    words: str
    """The same in plain words, such as ``Live`` or ``Deploying 42%``."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployResult":
        return _stamp(cls(state=_str(d, "state"), progress=_opt_int(d, "progress"), words=_str(d, "words")), d)


@dataclass
class DeployEventPart(APIObject):
    """A project or a deployment an event was of, by its id and name (None for a project that is gone)."""

    id: str
    name: Optional[str]

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployEventPart":
        return _stamp(cls(id=_str(d, "id"), name=_opt_str(d, "name")), d)


@dataclass
class DeployEvent(APIObject):
    """Something done to a deploy project: who did it, what, to which project and deployment, and how it went."""

    id: str
    at: str
    action: str
    """As the audit names it, such as ``deploy.create`` or ``deploy.rollback``."""
    what: str
    """What was done, in plain words."""
    who: DeployWho
    project: Optional[DeployEventPart]
    """None for an event from before projects whose deployment is gone."""
    service: DeployEventPart
    """The deployment it was done to."""
    run: Optional[str]
    """The run it began, for a deploy."""
    result: Optional[DeployResult]
    """How it went; None once that is no longer known."""
    detail: Optional[str] = None
    """For a deploy, the title of the commit its run put live, or was to; None otherwise."""
    rule: Optional[str] = None
    """For what an agent did or asked: the rule it met, such as ``prod``; None for what a person did."""
    approval: Optional["DeployApproval"] = None
    """How an agent's call went past its rule; None for what a person did."""
    request: Optional[str] = None
    """The request an agent's call waited as, where it waited."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployEvent":
        return _stamp(
            cls(
                id=_str(d, "id"),
                at=_str(d, "at"),
                action=_str(d, "action"),
                what=_str(d, "what"),
                who=DeployWho.from_dict(d.get("who") or {}),
                project=_opt(d, "project", DeployEventPart.from_dict),
                service=DeployEventPart.from_dict(d.get("service") or {}),
                run=_opt_str(d, "run"),
                result=_opt(d, "result", DeployResult.from_dict),
                detail=_opt_str(d, "detail"),
                rule=_opt_str(d, "rule"),
                approval=_opt(d, "approval", DeployApproval.from_dict),
                request=_opt_str(d, "request"),
            ),
            d,
        )


@dataclass
class DeployApproval(APIObject):
    """How an agent's call went past its rule: by itself, approved, declined or run out."""

    state: str
    """``auto`` (its rule is Alone), ``approved``, ``declined`` or ``expired``."""
    words: str
    """The same in plain words, such as ``Auto-approved`` or ``Approved by you``."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployApproval":
        return _stamp(cls(state=_str(d, "state"), words=_str(d, "words")), d)


@dataclass
class DeployRuleSet(APIObject):
    """Each rule agents deploy under: ``alone``, ``ask`` or ``never``."""

    preview: DeployRuleWay
    """Anything done to a preview."""
    prod: DeployRuleWay
    """A service's changes, a redeploy, its files, its webhook's token, its domains and its TCP ports."""
    rollback: DeployRuleWay
    """A roll back."""
    scale: DeployRuleWay
    """Setting how a service scales: its fewest and most instances, and its budget for those added when it is busy."""
    limit: DeployRuleWay
    """Raising a limit: a service's budget for scaling, or its fewest instances."""
    services: DeployRuleWay
    """A new service, project or copy of an environment, or a service's removal waiting for Deploy."""
    delete: DeployRuleWay
    """Deleting for good: a service, its disk, an environment with its services, or a project whole."""
    terminal: DeployRuleWay
    """Opening a terminal inside a service: ``alone`` or ``never``, as it opens as it is asked for."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployRuleSet":
        def way(k: str, default: str) -> DeployRuleWay:
            return _str(d, k, default)  # type: ignore[return-value]

        return _stamp(
            cls(preview=way("preview", "alone"), prod=way("prod", "alone"), rollback=way("rollback", "alone"), scale=way("scale", "alone"),
                limit=way("limit", "ask"), services=way("services", "alone"), delete=way("delete", "ask"), terminal=way("terminal", "never")),
            d,
        )


@dataclass
class DeployRules(APIObject):
    """What agents may do on Deploy by themselves in the account, rule by rule: those set, else the defaults. A person sets
    them signed in to the dashboard. An agent's call is one made through the hosted MCP server (api.wheelmachine.ai/mcp),
    signed in or with a key given to it: a key used as wm, wm-mcp and the libraries use one acts as its person, and meets
    none."""

    rules: DeployRuleSet

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployRules":
        return _stamp(cls(rules=DeployRuleSet.from_dict(_dict(d, "rules"))), d)


@dataclass
class DeployEnvironment(APIObject):
    """An environment of a deploy project: its Production, a copy of it such as staging, or a pull request's preview."""

    id: str
    name: str
    """``production``, a copy's own name such as ``staging``, or a preview's ``pr-`` and its pull request's number."""
    kind: str
    """``production``, ``copy`` or ``preview``."""
    pull_request: Optional[DeployPullRequest]
    """A preview's pull request; None for Production and a copy."""
    created_at: str
    from_: Optional[str] = None
    """A copy's and a preview's: the environment it was copied from (``den_...``); None for Production."""
    address: Optional[str] = None
    """Where its first app answers - a copy's at its own name, ``https://staging-shop.run.wheelmachine.ai``; None where it has
    no app, or no name yet."""
    services: List[str] = field(default_factory=list)
    """Its services you see, by their ids."""
    ready_ms: Optional[int] = None
    """A copy's or a preview's: how long it took from its making to every service of it live, the first time it was; None
    until then."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployEnvironment":
        return _stamp(
            cls(
                id=_str(d, "id"),
                name=_str(d, "name"),
                kind=_str(d, "kind"),
                pull_request=_opt(d, "pull_request", DeployPullRequest.from_dict),
                created_at=_str(d, "created_at"),
                from_=_opt_str(d, "from"),
                address=_opt_str(d, "address"),
                services=_strs(d, "services"),
                ready_ms=_opt_int(d, "ready_ms"),
            ),
            d,
        )


@dataclass
class DeployInstance(APIObject):
    """One of the instances a deployment of a deploy project has now."""

    service: str
    """The deployment it runs."""
    number: int
    kind: str
    """``first``."""
    created_at: str

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployInstance":
        return _stamp(
            cls(service=_str(d, "service"), number=_int(d, "number"), kind=_str(d, "kind"),
                created_at=_str(d, "created_at")),
            d,
        )


@dataclass
class DeployProtection(APIObject):
    """A deploy project's protection from floods, off until it is turned on: whether one address's requests past
    ``per_minute`` a minute are slowed down, whether it is under attack, and what was slowed today (UTC) at its deployments
    you can see, added together."""

    on: bool
    """False, as every project starts: no address is slowed (the server's own limits stay on)."""
    per_minute: int
    """100 to 10,000, in steps of 100."""
    slowed_today: int
    addresses_today: int
    """The addresses those came from, at each of its deployments, added together."""
    under_attack: bool = False
    """True: visitors' browsers pass a short check before its apps, programs calling them are told to wait, and one address
    may make at most 60 requests a minute of each of them."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployProtection":
        return _stamp(
            cls(on=_bool(d, "on"), per_minute=_int(d, "per_minute"), slowed_today=_int(d, "slowed_today"),
                addresses_today=_int(d, "addresses_today"), under_attack=_bool(d, "under_attack")),
            d,
        )


@dataclass
class DeployPushes(APIObject):
    """Whether each push to its branch deploys each of a deploy project's deployments from a repository, and each pull
    request gets a preview of each from GitHub or Bitbucket: False while one of them does not."""

    deploy_on_push: bool
    previews: bool

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployPushes":
        return _stamp(cls(deploy_on_push=_bool(d, "deploy_on_push"), previews=_bool(d, "previews")), d)


@dataclass
class DeployAlertSwitches(APIObject):
    """Which of a deploy project's alerts are on, each e-mailed where its alerts go - at most once a day for each deployment
    and version, a new version at once."""

    crash: bool
    """An app does not answer or keeps stopping, what was done about it - started again, rolled back by itself or not - and
    that it is back."""
    deploy_fails: bool
    """A deploy failed."""
    busy: bool
    """A deployment has been busy for 5 minutes."""
    errors: bool
    """Over 5 minutes, more than 2% of the requests an app answered were its errors (500 or more), at least 5 of them."""
    agent_asks: bool
    """An agent's call waits for a person's OK."""
    job_fails: bool = False
    """A scheduled job's run failed, or was stopped at its time limit. Off until it is turned on."""
    scaling_held: bool = False
    """A deployment's budget for scaling stopped the instances added when it was busy, or kept one from being added, until
    the next month or a higher budget. Off until it is turned on."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployAlertSwitches":
        return _stamp(
            cls(crash=_bool(d, "crash"), deploy_fails=_bool(d, "deploy_fails"), busy=_bool(d, "busy"), errors=_bool(d, "errors"),
                agent_asks=_bool(d, "agent_asks"), job_fails=_bool(d, "job_fails"), scaling_held=_bool(d, "scaling_held")),
            d,
        )


@dataclass
class DeployAlertTo(APIObject):
    """Where a deploy project's alerts go: someone in the account who sees the project - by name and @handle, and by id - at
    the e-mail address they sign in with, shown as the organisation's members list shows addresses (``None`` where it shows
    you none)."""

    kind: str
    """``"email"``."""
    to: Optional[str]
    name: str
    person: str
    """Who it is, by id: what ``set_alerts()`` takes in place of the address."""
    on: bool

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployAlertTo":
        return _stamp(cls(kind=_str(d, "kind"), to=_opt_str(d, "to"), name=_str(d, "name"), person=_str(d, "person"), on=_bool(d, "on")), d)


@dataclass
class DeployAlerts(APIObject):
    """A deploy project's alerts: each of the seven on or off - all but ``job_fails`` and ``scaling_held`` on as it is made -
    and where they go, in order: the address of the person who deployed it until they are set."""

    alerts: DeployAlertSwitches
    send_to: List[DeployAlertTo] = field(default_factory=list)

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployAlerts":
        return _stamp(
            cls(alerts=DeployAlertSwitches.from_dict(_dict(d, "alerts")), send_to=[DeployAlertTo.from_dict(x) for x in _list(d, "send_to")]),
            d,
        )


@dataclass
class DeployChat(APIObject):
    """A Slack or Discord channel or a Telegram chat a deploy project's alerts go to, and what it takes: the project's alerts
    as their switches say, while ``alerts``, and the deploy news picked for it whatever they say. Its webhook's address or its
    bot's token is never shown again: ``ends`` is its last 4 characters."""

    id: str
    kind: str
    """``slack``, ``discord`` or ``telegram``."""
    name: str
    """What you call it, if anything."""
    ends: str
    """The last 4 characters of its webhook's address or its bot's token."""
    chat_id: Optional[str]
    """A Telegram chat's id or @name; None for Slack and Discord."""
    alerts: bool
    """Whether it takes the project's alerts, as their switches say."""
    news: List[str]
    """The deploy news it takes, whatever the alerts' switches say (``DeployChatNews``)."""
    on: bool
    state: str
    """``on``; ``off``; or ``paused``: on, and stopped after 5 failed tries in a row - turn it on again to go on."""
    paused_at: Optional[str]
    why: Optional[str]
    """Why its last try failed, or why it is paused, in plain words."""
    last_sent_at: Optional[str]
    added_by: str
    """Who connected it, by id."""
    created_at: str

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployChat":
        return _stamp(
            cls(id=_str(d, "id"), kind=_str(d, "kind"), name=_str(d, "name"), ends=_str(d, "ends"), chat_id=_opt_str(d, "chat_id"),
                alerts=_bool(d, "alerts"), news=_strs(d, "news"), on=_bool(d, "on"), state=_str(d, "state"), paused_at=_opt_str(d, "paused_at"),
                why=_opt_str(d, "why"), last_sent_at=_opt_str(d, "last_sent_at"), added_by=_str(d, "added_by"), created_at=_str(d, "created_at")),
            d,
        )


@dataclass
class DeployChatTest(APIObject):
    """What came of a test message sent to a chat (``deployments.test_chat()``): whether it went, and if not, why."""

    sent: bool
    why: Optional[str]
    """Why it did not go, in plain words - as the chat answered, or that it did not answer within 5 seconds; None when it
    went."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployChatTest":
        return _stamp(cls(sent=_bool(d, "sent"), why=_opt_str(d, "why")), d)


@dataclass
class DeployProject(APIObject):
    """An app you deploy: its deployments are its services, in its environments - its Production, and a preview for each
    pull request that gets one."""

    id: str
    name: str
    """Its own in the account: small letters, digits and dashes."""
    project: str
    """The team its deployments are in; for an empty one, the team it was made in."""
    place: Optional[str]
    """The region its deployments run in, set as it is made; None where none was asked for."""
    state: Optional[str]
    """Its Production deployment's ``state`` - of several, the first's - such as ``live`` or ``waiting_for_deploy``; None
    while it has none: an empty project, or one whose last deployments are being deleted."""
    url: Optional[str]
    """Its Production deployment's address - of several, the first's - once it has been live."""
    last_deploy: Optional[DeployProjectDeploy]
    """Its newest deploy, of any of its deployments; None before there is one."""
    month_usd: float
    """What its deployments came to this month, in dollars."""
    created_at: str
    address: Optional[str] = None
    """The address of its name, ``https://shop.run.wheelmachine.ai``, from the moment it is made, live or not; None in the
    moments before it has one."""
    environments: List[DeployEnvironment] = field(default_factory=list)
    """Given for one project alone (``deployments.project()``): its Production first, then its previews."""
    services: List[Deployment] = field(default_factory=list)
    """Those of its deployments you can see: in the list (``deployments.projects()``) each with its ``id``, ``name``,
    ``kind``, ``state``, ``asleep``, ``running_state`` and ``plan`` alone; for one project, each whole."""
    instances: List[DeployInstance] = field(default_factory=list)
    """Given for one project alone: the instances those deployments have now."""
    protection: Optional[DeployProtection] = None
    """Given for one project alone: its protection from floods, and what it slowed today."""
    pushes: Optional[DeployPushes] = None
    """Given for one project alone: whether pushes deploy it and pull requests get previews."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployProject":
        return _stamp(
            cls(
                id=_str(d, "id"),
                name=_str(d, "name"),
                project=_str(d, "project"),
                place=_opt_str(d, "place"),
                state=_opt_str(d, "state"),
                url=_opt_str(d, "url"),
                last_deploy=_opt(d, "last_deploy", DeployProjectDeploy.from_dict),
                month_usd=_float(d, "month_usd"),
                created_at=_str(d, "created_at"),
                address=_opt_str(d, "address"),
                environments=[DeployEnvironment.from_dict(e) for e in _list(d, "environments")],
                services=[Deployment.from_dict(s) for s in _list(d, "services")],
                instances=[DeployInstance.from_dict(i) for i in _list(d, "instances")],
                protection=_opt(d, "protection", DeployProtection.from_dict),
                pushes=_opt(d, "pushes", DeployPushes.from_dict),
            ),
            d,
        )


@dataclass
class DeployName(APIObject):
    """Whether a deploy project made now with a name would be reached at it (``deployments.check_name()``). It never says
    whose project has a name."""

    label: str
    free: bool
    why: Optional[str]
    """Why not, in words to show as they are, such as ``That name is taken.``; None when it is free."""
    address: Optional[str]
    """The address it would have, such as ``https://shop.run.wheelmachine.ai``; None when it is not free."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployName":
        return _stamp(
            cls(label=_str(d, "label"), free=_bool(d, "free"), why=_opt_str(d, "why"), address=_opt_str(d, "address")), d
        )


@dataclass
class DeployChangeBy(APIObject):
    """Who made a change: a person, or an agent they connected."""

    kind: str
    """``person`` or ``agent``."""
    id: Optional[str]
    """A person's id; None for an agent."""
    name: str
    """A person's name; an agent's, as it was shown when it was connected."""
    handle: Optional[str]
    """A person's handle, without the @."""
    logo: Optional[str]
    """An agent's logo; None for a person."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployChangeBy":
        return _stamp(
            cls(kind=_str(d, "kind"), id=_opt_str(d, "id"), name=_str(d, "name"), handle=_opt_str(d, "handle"), logo=_opt_str(d, "logo")),
            d,
        )


@dataclass
class DeployChangeReplaced(APIObject):
    """A change that waited for a setting until a newer one took its place."""

    after: Any
    """What it would have made the setting; None for a command or a health path you can't read."""
    by: DeployChangeBy
    created_at: str

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployChangeReplaced":
        return _stamp(cls(after=d.get("after"), by=DeployChangeBy.from_dict(_dict(d, "by")), created_at=_str(d, "created_at")), d)


@dataclass
class DeployChange(APIObject):
    """A change to a deployment that waits for Deploy (``deployments.apply()``), or is being deployed."""

    id: str
    project: str
    """The deploy project."""
    environment: str
    """The environment of the deployment it changes."""
    service: str
    """The deployment it changes."""
    kind: str
    """``settings``: one of its settings; ``var``: one of its variables (``deployments.variables()``); ``remove``: it is deleted;
    ``add``: a service added to the project (``deployments.add_service()``), deployed for the first time - discarded, the
    service is deleted."""
    field: Optional[str]
    """The setting it changes, as ``deployments.update()`` names it; for a variable, its name; None for a removal and for a
    service added."""
    before: Any
    """What the setting is now; None for a removal, for a service added, and for a command or a health path you can't read.
    For a variable, what it is now - ``{"value": ...}``, ``{"from_secrets": True}`` or ``{"set_by": ...}`` - None where the
    deployment has none."""
    after: Any
    """What it becomes; None for a removal, for a service added, and for a command or a health path you can't read. For a
    variable, what it becomes, as ``before`` says it; None where it is removed."""
    words: str
    """The change in plain words, such as ``Port: 3000 → 8080``."""
    state: str
    """``waiting`` or ``deploying``."""
    run: Optional[str]
    """The run deploying it; None while it waits, and for a removal being done, which has none."""
    failure: Optional[str]
    """Why its last deploy failed, when it did: the live version stayed as it was, and it waits again."""
    replaced: Optional[DeployChangeReplaced]
    """The change that waited for the same setting before it, which it took the place of; None for none."""
    by: DeployChangeBy
    created_at: str

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployChange":
        return _stamp(
            cls(
                id=_str(d, "id"),
                project=_str(d, "project"),
                environment=_str(d, "environment"),
                service=_str(d, "service"),
                kind=_str(d, "kind"),
                field=_opt_str(d, "field"),
                before=d.get("before"),
                after=d.get("after"),
                words=_str(d, "words"),
                state=_str(d, "state"),
                run=_opt_str(d, "run"),
                failure=_opt_str(d, "failure"),
                replaced=_opt(d, "replaced", DeployChangeReplaced.from_dict),
                by=DeployChangeBy.from_dict(_dict(d, "by")),
                created_at=_str(d, "created_at"),
            ),
            d,
        )


@dataclass
class DeployChangesService(APIObject):
    """What became of one deployment's changes as Deploy was pressed."""

    service: str
    """The deployment."""
    state: str
    """``deploying``: its run is begun, with all its changes; ``removed``: it is deleted; ``waiting``: it could not be
    deployed now, and its changes wait (``words`` says why)."""
    run: Optional[str]
    """The run deploying its changes; None otherwise."""
    changes: List[str]
    """The changes it took, by id."""
    words: str
    """What became of it, in plain words."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployChangesService":
        return _stamp(
            cls(service=_str(d, "service"), state=_str(d, "state"), run=_opt_str(d, "run"), changes=_strs(d, "changes"), words=_str(d, "words")),
            d,
        )


@dataclass
class DeployChangesDeploy(APIObject):
    """What Deploy did with the changes that waited in an environment (``deployments.apply()``)."""

    project: str
    environment: str
    services: List[DeployChangesService]
    """Each deployment that had changes waiting."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployChangesDeploy":
        return _stamp(
            cls(project=_str(d, "project"), environment=_str(d, "environment"),
                services=[DeployChangesService.from_dict(x) for x in _list(d, "services")]),
            d,
        )


@dataclass
class DeployVarChange(APIObject):
    """A change of a variable that waits for Deploy, or is being deployed, for the deployments of its row."""

    kind: str
    """``add``: they get it once it is deployed; ``change``: they get it so in place of what they get now; ``remove``: they get
    it now, and no longer once it is deployed."""
    state: str
    """``waiting`` or ``deploying``."""
    changes: List[str]
    """The changes, by id, as ``deployments.changes()`` lists them."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployVarChange":
        return _stamp(cls(kind=_str(d, "kind"), state=_str(d, "state"), changes=_strs(d, "changes")), d)


@dataclass
class DeployVarDatabase(APIObject):
    """Where a variable a database of the account gives comes from: the database, and which of its values. Never the value."""

    database: str
    """The database, by its id."""
    name: Optional[str]
    """Its name as it is now; None where it is gone, or in a team the key does not reach."""
    value: str
    """``address``, or ``public_key``."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployVarDatabase":
        return _stamp(cls(database=_str(d, "database"), name=_opt_str(d, "name"), value=_str(d, "value")), d)


@dataclass
class DeployVarBy(DeployChangeBy):
    """Who changed a variable: a person, or an agent they connected - and whether it was you."""

    you: bool
    """It was you."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployVarBy":
        return _stamp(
            cls(kind=_str(d, "kind"), id=_opt_str(d, "id"), name=_str(d, "name"), handle=_opt_str(d, "handle"), logo=_opt_str(d, "logo"),
                you=_bool(d, "you")),
            d,
        )


@dataclass
class DeployVar(APIObject):
    """A variable of a deploy project, as its deployments get it as their apps start (``deployments.variables()``): one a name
    and what it is, with the deployments that get it so. Never a secret's value."""

    name: str
    environment: str
    """The environment."""
    value: Optional[str]
    """Its plain value, as it was written - one that names another service, such as ``${{api.ADDRESS}}``, too; None for a
    secret, and for an address another deployment sets."""
    secret: bool
    """Its value is a secret, and is never shown."""
    from_secrets: bool
    """It is the secret of the same name, from Secrets: each start opens it there."""
    set_by: Optional[str]
    """The deployment whose address it is, by its id; None otherwise."""
    used_by: List[str]
    """The deployments that get it so, by their ids."""
    change: Optional[DeployVarChange]
    """A change of it that waits for Deploy, or is being deployed, for these deployments: it is shown as it will be. None where
    they get it as shown."""
    changed_at: Optional[str]
    """When it last changed - for a change that waits, when it was made; None for a secret, whose list keeps no time."""
    changed_by: Optional[DeployVarBy]
    """Who changed it last; None where ``changed_at`` is."""
    references: List[str] = field(default_factory=list)
    """What its plain value names of the project's other services, each as ``service.VARIABLE``, such as ``api.ADDRESS``;
    none for a value that names none."""
    resolved: Optional[str] = None
    """Its plain value with each service it names resolved, as it would be deployed now: ``${{api.ADDRESS}}/v1`` as
    ``https://api-shop.run.wheelmachine.ai/v1``. None for a value that names none, and where one cannot be resolved - a
    variable named that is a secret now, a service that is gone. It is resolved again at each deploy."""
    from_database: Optional[DeployVarDatabase] = None
    """For a value of a database of the account it is linked to (``database`` as it is made): which database and which
    value - its address, or its public key, read as each build and start begins. None for every other."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployVar":
        return _stamp(
            cls(
                name=_str(d, "name"),
                environment=_str(d, "environment"),
                value=_opt_str(d, "value"),
                secret=_bool(d, "secret"),
                from_secrets=_bool(d, "from_secrets"),
                set_by=_opt_str(d, "set_by"),
                used_by=_strs(d, "used_by"),
                change=_opt(d, "change", DeployVarChange.from_dict),
                changed_at=_opt_str(d, "changed_at"),
                changed_by=_opt(d, "changed_by", DeployVarBy.from_dict),
                references=_strs(d, "references"),
                resolved=_opt_str(d, "resolved"),
                from_database=_opt(d, "from_database", DeployVarDatabase.from_dict),
            ),
            d,
        )


@dataclass
class FolderFiles:
    """What ``send_folder()`` would send of a folder: its files by their paths in it, how many bytes they come to, and what
    it would leave out. Asked of nothing but the folder."""

    files: List[str]
    bytes: int
    left_out: List[str]


@dataclass
class DeployGuess(APIObject):
    """How code most likely builds and starts, to change as needed. ``runtime`` says what its code is: a ``package.json``
    beside Bun's ``bun.lock`` or ``bun.lockb`` is ``bun``, installed, built and started with Bun; a ``deno.json`` or
    ``deno.jsonc`` with a ``start`` task is ``deno``, started with ``deno task start``; an app of one file with nothing to
    install - a lone ``server.js``, ``main.py`` - is started as it is, nothing built."""

    runtime: str
    build: str
    start: str
    port: int
    note: Optional[str]
    framework: Optional[str] = None
    """What it is built with, as a deployment's ``framework`` says it; None where nothing says."""
    dockerfile: Optional[str] = None
    """The Dockerfile it is most likely built from, by its path in its code, to give to ``create(dockerfile=...)``: one in
    its top folder, whatever code is beside it, which ``runtime`` then says. None for code built otherwise, for code beside
    its Dockerfile asked ``detect(as_code=True)``, and while ``deploy_images`` in ``client.sizes()`` is not open."""
    size: Optional[str] = None
    """The smallest size that fits it, by its ID, to give to ``create(size=...)``: what ``create()`` makes one of it at that
    names no size - ``standard-2x-512mb`` for most, more for a build that needs more, such as Next.js's, and ``ultra-2x-4gb``
    for MySQL's image. None from a server from before."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployGuess":
        return _stamp(
            cls(runtime=_str(d, "runtime"), build=_str(d, "build"), start=_str(d, "start"), port=_int(d, "port"), note=_opt_str(d, "note"),
                framework=_opt_str(d, "framework"), dockerfile=_opt_str(d, "dockerfile"), size=_opt_str(d, "size")),
            d,
        )


@dataclass
class DeployTemplate(APIObject):
    """An app a deployment can start from (``deployments.create(template=...)``), or a project of several services
    (``deployments.create_project(name, template=...)``): what it makes, a word for each part, and the makers' marks to
    show it with. One that cannot be deployed yet says why in ``opens_later``, and has no framework, runtime, commands,
    port, name or files; nor has one of several services, whose ``services`` say each."""

    id: str
    name: str
    category: str
    """``Frontend``, ``Backend``, ``Full stack``, ``Data``, ``AI`` or ``Jobs``."""
    kinds: List[str]
    marks: List[str]
    available: bool
    opens_later: Optional[str]
    """Why it cannot be deployed yet, in words to show as they are; None when it can."""
    framework: Optional[str]
    runtime: Optional[str]
    build: Optional[str]
    """What builds it; empty for nothing to build."""
    start: Optional[str]
    port: Optional[int]
    """The port it listens on, unless ``$PORT`` says another; None for a worker or a job."""
    default_name: Optional[str]
    """The name a deployment made from it takes when none is given."""
    files: List[str]
    """Its files' paths, sorted; none for one of several services, each of which lists its own."""
    runs_as: Optional[str] = None
    """How a deployment made from it runs: ``app``, ``worker`` or ``job``; None for one that opens later, and for one of
    several services."""
    dockerfile: Optional[str] = None
    """The Dockerfile in its files it is built from (its build then empty, its start empty for its image's own command);
    None for one built otherwise."""
    services: List["DeployTemplateService"] = field(default_factory=list)
    """For a template of several services, each, in the order they are made: a project is made from it
    (``deployments.create_project(name, template=...)``), never one service alone. Empty for a template of one."""
    block: Optional[str] = None
    """The block of a project it can be made as (``deployments.create_project(name, blocks=...)``): ``frontend``,
    ``backend``, ``worker``, ``job`` or ``database``; None for a whole project of several services, and for an agent."""
    size: Optional[str] = None
    """The size a deployment made from it starts at when none is given, by its ID: the smallest that fits what it is. None
    for one that opens later, and for one of several services, whose ``services`` say each its own."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployTemplate":
        return _stamp(
            cls(
                id=_str(d, "id"),
                name=_str(d, "name"),
                category=_str(d, "category"),
                kinds=_strs(d, "kinds"),
                marks=_strs(d, "marks"),
                available=_bool(d, "available"),
                opens_later=_opt_str(d, "opens_later"),
                framework=_opt_str(d, "framework"),
                runtime=_opt_str(d, "runtime"),
                build=_opt_str(d, "build"),
                start=_opt_str(d, "start"),
                port=_opt_int(d, "port"),
                default_name=_opt_str(d, "default_name"),
                files=_strs(d, "files"),
                runs_as=_opt_str(d, "runs_as"),
                dockerfile=_opt_str(d, "dockerfile"),
                services=[DeployTemplateService.from_dict(s) for s in _list(d, "services")],
                block=_opt_str(d, "block"),
                size=_opt_str(d, "size"),
            ),
            d,
        )


@dataclass
class DeployTemplateService(APIObject):
    """A service of a template of several: its name in the project made from it, how it builds and starts, its files, and
    the variables it is made with."""

    name: str
    framework: Optional[str]
    runtime: Optional[str]
    build: str
    """What builds it; empty for nothing to build."""
    start: str
    """What starts it, with its port in ``$PORT``."""
    port: int
    files: List[str]
    """Its files' paths, sorted."""
    variables: Dict[str, str] = field(default_factory=dict)
    """The variables it is made with, by name: those that reach the other services written as references to them, such as
    ``API_URL`` as ``${{api.ADDRESS}}``."""
    size: Optional[str] = None
    """The size it starts at, by its ID: the smallest that fits what it is."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployTemplateService":
        return _stamp(
            cls(
                name=_str(d, "name"),
                framework=_opt_str(d, "framework"),
                runtime=_opt_str(d, "runtime"),
                build=_str(d, "build"),
                start=_str(d, "start"),
                port=_int(d, "port"),
                files=_strs(d, "files"),
                variables=_labels(d, "variables"),
                size=_opt_str(d, "size"),
            ),
            d,
        )


@dataclass
class DeployRepo(APIObject):
    """A repository that can be deployed into a team."""

    connection: str
    provider: str
    host: str
    repo: str
    shared: bool
    """Given to the team already; False: deploying it gives it to the team to read first."""
    updated_at: Optional[str]

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployRepo":
        return _stamp(
            cls(
                connection=_str(d, "connection"),
                provider=_str(d, "provider"),
                host=_str(d, "host"),
                repo=_str(d, "repo"),
                shared=_bool(d, "shared"),
                updated_at=_opt_str(d, "updated_at"),
            ),
            d,
        )


@dataclass
class DeployBranch(APIObject):
    name: str
    commit: str

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployBranch":
        return _stamp(cls(name=_str(d, "name"), commit=_str(d, "commit")), d)


@dataclass
class DeployBranches(APIObject):
    """A repository's branches, and which is its default."""

    data: List[DeployBranch]
    default: Optional[str]
    known: bool
    """False for a public repository on a host none are read of: type the branch."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployBranches":
        return _stamp(cls(data=[DeployBranch.from_dict(b) for b in _list(d, "data")], default=_opt_str(d, "default"), known=_bool(d, "known")), d)


@dataclass
class DeployLog(APIObject):
    """A deployment's log: a run's own (``build``), or the end of what the app itself writes (``app``)."""

    kind: str
    run: Optional[str]
    text: str
    done: bool
    """With ``build``, the run has ended; with ``app``, the app is not running."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployLog":
        return _stamp(cls(kind=_str(d, "kind"), run=_opt_str(d, "run"), text=_str(d, "text"), done=_bool(d, "done")), d)


@dataclass
class DeployLogLine(APIObject):
    """A line an app wrote: when, to the millisecond (RFC 3339, UTC), to which stream (``stdout`` or ``stderr``;
    ``system`` for what Wheelmachine says of the app, such as when it ended) and by which of its instances. A version
    started before lines came with times gives neither."""

    at: Optional[str]
    stream: Optional[str]
    instance: int
    text: str

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployLogLine":
        return _stamp(cls(at=_opt_str(d, "at"), stream=_opt_str(d, "stream"), instance=_int(d, "instance", 1), text=_str(d, "text")), d)


@dataclass
class DeployLogLines(APIObject):
    """An app's lines after a place, oldest first. Ask again with ``next`` for the lines after them."""

    kind: str
    run: Optional[str]
    lines: List[DeployLogLine]
    next: str
    more: bool
    """More lines are there already: ask again now."""
    missed: bool
    """Some lines came faster than they are kept, and are no longer there."""
    done: bool
    """The app is not running."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployLogLines":
        return _stamp(cls(kind=_str(d, "kind"), run=_opt_str(d, "run"), lines=[DeployLogLine.from_dict(x) for x in _list(d, "lines")],
                          next=_str(d, "next"), more=_bool(d, "more"), missed=_bool(d, "missed"), done=_bool(d, "done")), d)


@dataclass
class DeployRequestLine(APIObject):
    """A request its address answered, as its request log keeps it - never its query string, nor its visitor's address."""

    at: str
    """When it came, to the millisecond."""
    method: str
    path: str
    """Its path, without its query string."""
    status: Optional[int]
    """The status its answer began with; None where it began with none, such as a WebSocket's."""
    ms: float
    """How long it took, from when it came to the end of its answer."""
    bytes_in: int
    """What its visitor sent: its headers and body."""
    bytes_out: int
    """What its answer carried."""
    request_id: str
    """Its id: the ``X-Request-Id`` its visitor was answered with - its app's own where it gave one."""
    instance: Optional[int]
    """Which of its instances answered it, 1 the first; None where Wheelmachine answered in its app's place."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployRequestLine":
        return _stamp(cls(at=_str(d, "at"), method=_str(d, "method"), path=_str(d, "path"), status=_opt_int(d, "status"),
                          ms=_float(d, "ms"), bytes_in=_int(d, "bytes_in"), bytes_out=_int(d, "bytes_out"),
                          request_id=_str(d, "request_id"), instance=_opt_int(d, "instance")), d)


@dataclass
class DeployRequestsNotKept(APIObject):
    """A second in which requests came that its request log did not keep: more than 200 came in it, or more at once than
    could be written."""

    at: str
    count: int

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployRequestsNotKept":
        return _stamp(cls(at=_str(d, "at"), count=_int(d, "count")), d)


@dataclass
class DeployRequestLines(APIObject):
    """A deployment's request log after a place, oldest first. Ask again with ``next`` for the lines kept after them."""

    kind: str
    lines: List[DeployRequestLine]
    not_kept: List[DeployRequestsNotKept]
    """When requests came among these that were not kept, and how many."""
    next: str
    more: bool
    """More lines were kept already: ask again now."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployRequestLines":
        return _stamp(cls(kind=_str(d, "kind"), lines=[DeployRequestLine.from_dict(x) for x in _list(d, "lines")],
                          not_kept=[DeployRequestsNotKept.from_dict(x) for x in _list(d, "not_kept")], next=_str(d, "next"),
                          more=_bool(d, "more")), d)


@dataclass
class DomainRecord(APIObject):
    """A record to make in a domain's DNS, and whether its last check found it."""

    type: str
    """``CNAME`` or ``TXT``."""
    name: str
    value: str
    found: bool

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DomainRecord":
        return _stamp(cls(type=_str(d, "type"), name=_str(d, "name"), value=_str(d, "value"), found=_bool(d, "found")), d)


@dataclass
class Domain(APIObject):
    """One of a deployment's own domains, such as shop.example.com, with the two records to make in its DNS."""

    name: str
    deployment: str
    state: str
    """``waiting`` for its records; ``issuing``: both found, its certificate on its way; ``active``: it shows what the
    deployment's address shows."""
    url: str
    records: List[DomainRecord]
    note: Optional[str]
    """What to do, or to know, when there is something."""
    checked_at: Optional[str]
    verified_at: Optional[str]
    """Since when its TXT record has proved it yours."""
    created_at: str

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "Domain":
        return _stamp(
            cls(
                name=_str(d, "name"),
                deployment=_str(d, "deployment"),
                state=_str(d, "state"),
                url=_str(d, "url"),
                records=[DomainRecord.from_dict(r) for r in _list(d, "records")],
                note=_opt_str(d, "note"),
                checked_at=_opt_str(d, "checked_at"),
                verified_at=_opt_str(d, "verified_at"),
                created_at=_str(d, "created_at"),
            ),
            d,
        )


@dataclass
class TCPPortRefusal(APIObject):
    """A connection a TCP port refused or closed, and why."""

    at: str
    why: str

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "TCPPortRefusal":
        return _stamp(cls(at=_str(d, "at"), why=_str(d, "why")), d)


@dataclass
class TCPPort(APIObject):
    """One of a deployment's TCP ports: the port its app listens on (``port``), reached from anywhere at ``address`` -
    ``host`` and ``public_port`` - every byte both ways as it is sent; whether it takes connections now (``open``), how many
    are open at it (``connections``), how many it carried (``taken``), the times one woke the app, whoever connected, each wake
    once (``woke``, the last at ``last_woke_at``), and those it refused or closed (``refused``, the last one in ``last_refused``)."""

    deployment: str
    port: int
    public_port: int
    host: str
    address: str
    open: bool
    connections: int
    taken: int
    woke: int
    last_woke_at: Optional[str]
    refused: int
    last_refused: Optional[TCPPortRefusal]
    created_at: str

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "TCPPort":
        return _stamp(
            cls(
                deployment=_str(d, "deployment"),
                port=_int(d, "port"),
                public_port=_int(d, "public_port"),
                host=_str(d, "host"),
                address=_str(d, "address"),
                open=_bool(d, "open"),
                connections=_int(d, "connections"),
                taken=_int(d, "taken"),
                woke=_int(d, "woke"),
                last_woke_at=_opt_str(d, "last_woke_at"),
                refused=_int(d, "refused"),
                last_refused=_opt(d, "last_refused", TCPPortRefusal.from_dict),
                created_at=_str(d, "created_at"),
            ),
            d,
        )


@dataclass
class TCPPortList(APIObject):
    """``deployments.tcp_ports()``: a deployment's TCP ports, by the port its app listens on (``data``), and whether TCP
    ports are open yet: ``opens_later`` says so until they are (``open``)."""

    data: List[TCPPort]
    open: bool
    opens_later: Optional[str]

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "TCPPortList":
        return _stamp(
            cls(data=[TCPPort.from_dict(x) for x in _list(d, "data")], open=_bool(d, "open"), opens_later=_opt_str(d, "opens_later")),
            d,
        )


@dataclass
class DeployTCPState(APIObject):
    """Whether a deployment may have TCP ports yet: ``open`` once it may; until then ``opens_later`` says so in the words to
    show beside them (``Opens later``), and an add is refused."""

    open: bool
    opens_later: Optional[str]

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployTCPState":
        return _stamp(cls(open=_bool(d, "open"), opens_later=_opt_str(d, "opens_later")), d)


@dataclass
class Port(APIObject):
    """A port of a machine, open at a web address of its own for the program listening on it."""

    machine: str
    port: int
    public: bool
    """True: anyone may reach the address. False: only a call with a key that can see the machine, and a browser
    that opened a link made for it."""
    url: str
    """``https://<port>-<the machine's id without m_>.run.wheelmachine.ai``."""
    created_at: str

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "Port":
        return _stamp(
            cls(
                machine=_str(d, "machine"),
                port=_int(d, "port"),
                public=_bool(d, "public"),
                url=_str(d, "url"),
                created_at=_str(d, "created_at"),
            ),
            d,
        )


@dataclass
class PortLink(APIObject):
    """A link that lets one browser into a private address: its ``url`` opens once, within five minutes. It is shown
    in this answer only, and never in this object's repr."""

    machine: str
    port: int
    url: str = field(repr=False)
    expires_at: str
    """When the link stops opening, if it was not opened."""
    access_s: int
    """How long the browser that opens it may reach the address."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "PortLink":
        return _stamp(
            cls(
                machine=_str(d, "machine"),
                port=_int(d, "port"),
                url=_str(d, "url"),
                expires_at=_str(d, "expires_at"),
                access_s=_int(d, "access_s"),
            ),
            d,
        )


#: ``web``: a page at the machine's private web address for its port; ``service``: reached from inside the machine
#: alone; ``agent``: an agent with a session of its own in the machine's terminal, running its ``command``;
#: ``terminal``: an agent run in its terminal by typing its ``command``.
AppKind = Literal["web", "service", "agent", "terminal"]


@dataclass
class App(APIObject):
    """An app in a machine, as the machine says it is now. ``link`` (with ``expires_at`` and ``access_s``) comes in the
    answer to turning a web app on and to ``link()``; ``token`` in the answer to turning on an app that has one of its
    own. Each is shown in that answer only, and neither ever in this object's repr."""

    machine: str
    name: str
    title: str
    kind: str
    """``web``, ``service``, ``agent`` or ``terminal`` (AppKind)."""
    on: Optional[bool]
    """Whether it is turned on; None for a terminal agent, which runs while it is typed."""
    running: Optional[bool]
    """Whether it runs now - for an agent, whether its session does; None for a terminal agent."""
    port: Optional[int]
    """Where it listens inside the machine, when that is said."""
    path: Optional[str]
    """A web app's own page on its address."""
    url: Optional[str]
    """A web app's private address: ``https://<port>-<the machine's id without m_>.run.wheelmachine.ai``."""
    command: Optional[str]
    """What an agent's session runs, or what to type in the machine's terminal to run a terminal agent."""
    logo: Optional[str] = None
    """A link to the app's logo, a square picture; None where the app has none."""
    added: bool = True
    """Whether it is in the machine. The AI apps are added when they are wanted: turning one on adds it, and turning it off
    takes it out, its own settings kept. Every other app is always in the machine."""
    bytes: Optional[int] = None
    """For an AI app: how much of the machine's disk it takes, or would take once added. None when the machine does not say
    it."""
    keys_changed: Optional[bool] = None
    """For an agent: whether its session, which runs, began with other AI keys than the machine has now. Turned off and
    on again, its next session begins with them. None when the machine does not say it."""
    suppliers: Optional[List[str]] = None
    """For an agent, and a web app with an agent of its own: the providers whose AI keys it can use, in the order it takes
    them. None when the machine does not say them (one made before models were chosen)."""
    model: Optional[str] = None
    """With ``suppliers``: what it last started on, as its provider and the provider's id for the model; None when it has not
    started yet, or picks a model of its own."""
    model_by: Optional[str] = None
    """With ``suppliers``: who chose what it last started on - ``chosen``, ``team``, ``default`` or ``agent``."""
    model_changed: Optional[bool] = None
    """With ``suppliers``: whether it runs on another model than the one chosen for it now; turned off and on again, it
    starts on the one chosen."""
    link: Optional[str] = field(default=None, repr=False)
    """A link that lets one browser into the app's address once, within five minutes, landing on its page."""
    expires_at: Optional[str] = None
    access_s: Optional[int] = None
    """How long the browser that opens ``link`` may reach the address."""
    token: Optional[str] = field(default=None, repr=False)
    """The app's own token, which its page asks for: shown in the answer to turning it on alone."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "App":
        return _stamp(
            cls(
                machine=_str(d, "machine"),
                name=_str(d, "name"),
                title=_str(d, "title"),
                kind=_str(d, "kind"),
                on=_opt_bool(d, "on"),
                running=_opt_bool(d, "running"),
                port=_opt_int(d, "port"),
                path=_opt_str(d, "path"),
                url=_opt_str(d, "url"),
                command=_opt_str(d, "command"),
                logo=_opt_str(d, "logo"),
                added=_bool(d, "added", True),
                bytes=_opt_int(d, "bytes"),
                keys_changed=_opt_bool(d, "keys_changed"),
                suppliers=_strs(d, "suppliers") if isinstance(d.get("suppliers"), list) else None,
                model=_opt_str(d, "model"),
                model_by=_opt_str(d, "model_by"),
                model_changed=_opt_bool(d, "model_changed"),
                link=_opt_str(d, "link"),
                expires_at=_opt_str(d, "expires_at"),
                access_s=_opt_int(d, "access_s"),
                token=_opt_str(d, "token"),
            ),
            d,
        )


@dataclass
class AccountApp(APIObject):
    """An app, and whether it is on in the new machines the account makes (``client.apps.list_for_new_machines()``)."""

    name: str
    title: str
    kind: str
    """``web``, ``service`` or ``agent``."""
    logo: Optional[str]
    """A link to the app's logo, a square picture."""
    on: bool
    """Whether it comes on in the account's new machines; always true for an app every new machine comes with."""
    default: bool
    """Whether every new machine comes with it, so that it is not turned on or off."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "AccountApp":
        return _stamp(cls(name=_str(d, "name"), title=_str(d, "title"), kind=_str(d, "kind"), logo=_opt_str(d, "logo"),
                          on=_bool(d, "on"), default=_bool(d, "default")), d)


@dataclass
class MachinePermission(APIObject):
    """A key's or a connected agent's leave on a machine (``client.apps.give_permission()``): ``apps``, to add and remove its
    AI apps."""

    machine: str
    holder_id: str
    """The key's id (``key_...``) or the connected agent's (``ags_...``)."""
    holder_kind: str
    """``key`` or ``connected_agent``."""
    holder_name: str
    permission: str
    """``apps``: it adds and removes the machine's AI apps."""
    given_at: str
    holder_logo: Optional[str] = None
    """For a connected agent: the mark the dashboard shows for it, when it knows the agent."""
    given_by: Optional[str] = None
    """In an organisation, the person who gave it; None for the account's own person."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "MachinePermission":
        holder = _dict(d, "holder")
        return _stamp(cls(machine=_str(d, "machine"), holder_id=_str(holder, "id"), holder_kind=_str(holder, "kind"),
                          holder_name=_str(holder, "name"), permission=_str(d, "permission"), given_at=_str(d, "given_at"),
                          holder_logo=_opt_str(holder, "logo"), given_by=_opt_str(d, "given_by")), d)


@dataclass
class AppChange(APIObject):
    """An AI app an agent added to a person's machine, or removed from it (``client.apps.list_changes()``), which its person
    can undo for 24 hours."""

    id: str
    machine: str
    app: str
    title: str
    change: str
    """``added`` or ``removed``."""
    agent_name: str
    """The agent that made it, as its key or connection was named."""
    summary: str
    """Such as "Codex added Ollama"."""
    can_undo: bool
    undo_until: str
    created_at: str
    agent_logo: Optional[str] = None
    undone_at: Optional[str] = None

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "AppChange":
        agent = _dict(d, "agent")
        return _stamp(cls(id=_str(d, "id"), machine=_str(d, "machine"), app=_str(d, "app"), title=_str(d, "title"),
                          change=_str(d, "change"), agent_name=_str(agent, "name"), summary=_str(d, "summary"),
                          can_undo=_bool(d, "can_undo"), undo_until=_str(d, "undo_until"), created_at=_str(d, "created_at"),
                          agent_logo=_opt_str(agent, "logo"), undone_at=_opt_str(d, "undone_at")), d)


@dataclass
class CodeConnection(APIObject):
    """A code host connected to the account: a GitHub App installation, a GitLab group, or a person on Bitbucket."""

    id: str
    provider: str
    """``github``, ``gitlab`` or ``bitbucket``."""
    host: str
    name: str
    suspended: bool
    added_at: str

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "CodeConnection":
        return _stamp(cls(id=_str(d, "id"), provider=_str(d, "provider"), host=_str(d, "host"), name=_str(d, "name"),
                          suspended=_bool(d, "suspended"), added_at=_str(d, "added_at")), d)


@dataclass
class CodeGrant(APIObject):
    """A repository a team is given, or every repository a connection reaches, now and later (``repo`` is ``"*"``): to
    ``read``, or to ``write`` (push) too."""

    id: str
    project: str
    connection: str
    host: str
    repo: str
    access: str
    granted_at: str

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "CodeGrant":
        return _stamp(cls(id=_str(d, "id"), project=_str(d, "project"), connection=_str(d, "connection"), host=_str(d, "host"),
                          repo=_str(d, "repo"), access=_str(d, "access"), granted_at=_str(d, "granted_at")), d)


@dataclass
class Code(APIObject):
    """The account's code hosts, and the repositories given to the teams the caller is in."""

    github: bool
    """Whether GitHub can be connected here."""
    connections: List[CodeConnection]
    grants: List[CodeGrant]
    bitbucket: bool = False
    """Whether Bitbucket can be connected: False until it opens."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "Code":
        return _stamp(cls(github=_bool(d, "github"), connections=[CodeConnection.from_dict(c) for c in _list(d, "connections")],
                          grants=[CodeGrant.from_dict(g) for g in _list(d, "grants")], bitbucket=_bool(d, "bitbucket")), d)


@dataclass
class CodeRepoMade(APIObject):
    """A repository made on a connection's host, and its team's grant of it: None where it could not be given yet, as
    ``note`` says."""

    connection: str
    host: str
    repo: str
    """Its path on its host, such as ``acme/api``."""
    url: str
    """Its address."""
    private: bool
    grant: Optional[CodeGrant]
    note: Optional[str]
    """Where it could not be given to the team yet: why, and what to do."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "CodeRepoMade":
        grant = d.get("grant")
        return _stamp(cls(connection=_str(d, "connection"), host=_str(d, "host"), repo=_str(d, "repo"), url=_str(d, "url"),
                          private=_bool(d, "private"), grant=CodeGrant.from_dict(grant) if isinstance(grant, Mapping) else None,
                          note=_opt_str(d, "note")), d)


@dataclass
class CodePush(APIObject):
    """A team's own rule for pushes to a repository: the branches its machines push to, none for any the account allows,
    and whether its tags too."""

    branches: List[str]
    tags: bool

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "CodePush":
        return _stamp(cls(branches=_strs(d, "branches"), tags=_bool(d, "tags")), d)


@dataclass
class MachineRepository(APIObject):
    """A repository a machine reaches: to ``read``, or to ``write`` (push) too."""

    provider: str
    """``github``, ``gitlab`` or ``bitbucket``."""
    host: str
    repository: str
    """Its path on its host, such as ``acme/api``."""
    access: str
    linked: bool
    """Whether the person who holds the machine has their own account linked there, and it still works."""
    can_push: bool
    """Whether a push will go: to ``write``, with their account linked - or none needed, on a company's own GitLab."""
    push: Optional[CodePush]
    """The team's own rule for pushes to it; None for any branch the account does not protect, and its tags."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "MachineRepository":
        push = d.get("push")
        return _stamp(cls(provider=_str(d, "provider"), host=_str(d, "host"), repository=_str(d, "repository"), access=_str(d, "access"),
                          linked=_bool(d, "linked"), can_push=_bool(d, "can_push"), push=CodePush.from_dict(push) if isinstance(push, Mapping) else None), d)


@dataclass
class MachineRepositories(APIObject):
    """The repositories a machine reaches now, and the branches no machine of the account pushes to."""

    data: List[MachineRepository]
    protected_branches: List[str]

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "MachineRepositories":
        return _stamp(cls(data=[MachineRepository.from_dict(r) for r in _list(d, "data")], protected_branches=_strs(d, "protected_branches")), d)


@dataclass
class PullRequest(APIObject):
    """A pull request opened from a machine (``opened``, on GitHub: its ``number`` and ``url``) - or, on GitLab, ``run``:
    the line of git to run in the clone in the machine, which opens a merge request as it pushes, and a ``note`` saying
    so."""

    opened: bool
    provider: str
    host: str
    repository: str
    head: str
    base: str
    draft: bool
    number: Optional[int]
    url: Optional[str]
    run: Optional[str]
    note: Optional[str]

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "PullRequest":
        return _stamp(cls(opened=_bool(d, "opened"), provider=_str(d, "provider"), host=_str(d, "host"), repository=_str(d, "repository"),
                          head=_str(d, "head"), base=_str(d, "base"), draft=_bool(d, "draft"), number=_opt_int(d, "number"), url=_opt_str(d, "url"),
                          run=_opt_str(d, "run"), note=_opt_str(d, "note")), d)


@dataclass
class FolderGrant(APIObject):
    """A folder given to a team (a project, in a person's own account): to ``view``, or to ``edit``."""

    folder: str
    folder_name: str
    project: str
    access: str
    granted_at: str

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "FolderGrant":
        return _stamp(cls(folder=_str(d, "folder"), folder_name=_str(d, "folder_name"), project=_str(d, "project"), access=_str(d, "access"),
                          granted_at=_str(d, "granted_at")), d)


@dataclass
class SharedFolder(APIObject):
    """A team folder, or a person's own (My files), as you may use it: ``edit``, ``view``, or ``size`` - how much it keeps,
    alone (another person's own, to an organisation's owners and admins)."""

    id: str
    kind: str
    """``team`` or ``own``."""
    name: str
    access: str
    teams: List[FolderGrant]
    bytes: int
    """What it keeps, its Trash included."""
    changed_at: Optional[str]
    left_at: Optional[str]
    """A person's own: when they left the organisation; it goes 30 days after (``goes_at``)."""
    goes_at: Optional[str]

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "SharedFolder":
        return _stamp(cls(id=_str(d, "id"), kind=_str(d, "kind"), name=_str(d, "name"), access=_str(d, "access"),
                          teams=[FolderGrant.from_dict(g) for g in _list(d, "teams")], bytes=int(d.get("bytes") or 0),
                          changed_at=d.get("changed_at"), left_at=d.get("left_at"), goes_at=d.get("goes_at")), d)


@dataclass
class FolderList(APIObject):
    """The folders you see - your own first - and, to those who are told, what the account keeps in them and may."""

    on: bool
    """Whether folders are set up here."""
    data: List[SharedFolder]
    used_bytes: Optional[int]
    cap_bytes: Optional[int]
    file_most_bytes: int

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "FolderList":
        return _stamp(cls(on=_bool(d, "on"), data=[SharedFolder.from_dict(f) for f in _list(d, "data")], used_bytes=d.get("used_bytes"),
                          cap_bytes=d.get("cap_bytes"), file_most_bytes=int(d.get("file_most_bytes") or 0)), d)


@dataclass
class FolderEntry(APIObject):
    """A file or a folder in a folder."""

    name: str
    type: str
    """``file`` or ``folder``."""
    size: int
    changed_at: str
    changed_by: Optional[str]
    """The name of who changed it last - from one of their machines too."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "FolderEntry":
        by = d.get("changed_by") or {}
        return _stamp(cls(name=_str(d, "name"), type=_str(d, "type"), size=int(d.get("size") or 0), changed_at=_str(d, "changed_at"),
                          changed_by=by.get("name") if isinstance(by, Mapping) else None), d)


@dataclass
class FolderListing(APIObject):
    """One page of what is in one folder of a folder: folders first, then files, each by name. ``next`` is where the
    next page starts, None after the last."""

    folder: str
    path: str
    entries: List[FolderEntry]
    next: Optional[str]

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "FolderListing":
        return _stamp(cls(folder=_str(d, "folder"), path=_str(d, "path"), entries=[FolderEntry.from_dict(e) for e in _list(d, "entries")],
                          next=_opt_str(d, "next")), d)


@dataclass
class FolderTrash(APIObject):
    """What one deletion put in a folder's Trash: put back from there until ``goes_at``."""

    id: str
    folder: str
    path: str
    type: str
    bytes: int
    deleted_at: str
    goes_at: str

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "FolderTrash":
        return _stamp(cls(id=_str(d, "id"), folder=_str(d, "folder"), path=_str(d, "path"), type=_str(d, "type"), bytes=int(d.get("bytes") or 0),
                          deleted_at=_str(d, "deleted_at"), goes_at=_str(d, "goes_at")), d)


@dataclass
class Region(APIObject):
    """A place a machine can be asked to run near."""

    id: str
    city: str
    country: str

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "Region":
        return _stamp(cls(id=_str(d, "id"), city=_str(d, "city"), country=_str(d, "country")), d)


@dataclass
class DatabaseSignInEmail(APIObject):
    """A sign-in e-mail a database sent, and what became of it - never its link or its code. ``state`` is ``sending``,
    ``sent``, ``delivered``, ``bounced``, ``complained``, ``failed``, ``refused``, ``held_back`` or ``not_sent``."""

    id: int
    """Its place in the log: passed as ``before``, the e-mails sent before it."""
    at: str
    to: str
    kind: str
    """``signup``, ``invite``, ``magic_link``, ``password_reset``, ``email_change``, ``reauthentication``, or a notice such as
    ``password_changed``."""
    state: str
    reason: Optional[str]
    """Why it was refused, held back or not sent, or what the receiving server said; None where there is nothing to say."""
    service_id: Optional[str]
    """The mail service's id for it, once it took it."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DatabaseSignInEmail":
        return _stamp(cls(id=_int(d, "id"), at=_str(d, "at"), to=_str(d, "to"), kind=_str(d, "kind"), state=_str(d, "state"),
                          reason=_opt_str(d, "reason"), service_id=_opt_str(d, "service_id")), d)


@dataclass
class DatabaseSignInEmailPage(APIObject):
    """``client.databases.signin.emails()``: a page of a database's sign-in e-mails, the newest first. ``next_before``,
    passed as ``before``, gives the page after; None on the last. Where ``delivery_followed`` is False, what becomes of an
    e-mail after it is sent is not followed: a sent one stays ``sent``."""

    database: str
    delivery_followed: bool
    data: List[DatabaseSignInEmail]
    next_before: Optional[int]

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DatabaseSignInEmailPage":
        return _stamp(cls(database=_str(d, "database"), delivery_followed=_bool(d, "delivery_followed"),
                          data=[DatabaseSignInEmail.from_dict(e) for e in _list(d, "data")], next_before=_opt_int(d, "next_before")), d)


@dataclass
class MachineSize(APIObject):
    """A size a machine comes in, by its ID - ``ultra-2x-4gb`` is Ultra, CPU 2X, 4 GB; ``standard-8x-2gb``
    is Standard, CPU 8X, 2 GB - and what an hour of it running comes to - what its time is counted at - and a month of it: 730 hours, never
    charged by itself (None at a size the price list does not price). One that cannot be made yet is listed with the rest:
    ``available`` is False, and ``opens_later`` says why."""

    cpus: Optional[int]
    """Its CPU as a multiple: 2 is CPU 2X. Set for Standard too."""
    memory_gb: float
    size: str
    kind: str
    """``standard`` or ``ultra``."""
    currency: str
    price_per_hour: float
    price_per_hour_usd: float
    price_per_month: Optional[float]
    price_per_month_usd: Optional[float]
    available: bool = True
    """A machine can be made at it now."""
    opens_later: Optional[str] = None
    """Why a machine cannot be made at it yet, in plain words; None when it can."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "MachineSize":
        return _stamp(
            cls(
                cpus=_opt_int(d, "cpus"),
                memory_gb=_float(d, "memory_gb"),
                size=_str(d, "size"),
                kind=_str(d, "kind"),
                currency=_currency(d),
                price_per_hour=_float(d, "price_per_hour"),
                price_per_hour_usd=_float(d, "price_per_hour_usd"),
                price_per_month=_opt_float(d, "price_per_month"),
                price_per_month_usd=_opt_float(d, "price_per_month_usd"),
                # (an API from before the price list of 2026-11-20 listed only the sizes a machine can be made at)
                available=_bool(d, "available", True),
                opens_later=_opt_str(d, "opens_later"),
            ),
            d,
        )


@dataclass
class DeployPrice(APIObject):
    """What a deployment of a size comes to: an hour of it, to the millionth, counted by the second as it runs; a month by
    the hour, to compare, never sold; and whether it can be deployed now, and if not, why it opens later."""

    size: str
    """Its size by its ID: ``ultra-2x-4gb`` is Ultra, CPU 2X, 4 GB; ``standard-2x-512mb`` is Standard, CPU 2X, 512 MB. The old IDs (``std-2c4g``, ``lite-512m``) are still taken in requests."""
    vcpus: Optional[int]
    """Its CPU as a multiple: 2 is CPU 2X."""
    memory_gb: float
    """Its memory, in GB: 0.25 is 256 MB."""
    kind: str
    """``standard`` or ``ultra``."""
    hour: float
    month: float
    available: bool
    opens_later: Optional[str]

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployPrice":
        return _stamp(
            cls(
                size=_str(d, "size"),
                vcpus=_opt_int(d, "vcpus"),
                memory_gb=_float(d, "memory_gb"),
                kind=_str(d, "kind"),
                hour=_float(d, "hour"),
                month=_float(d, "month"),
                available=_bool(d, "available"),
                opens_later=_opt_str(d, "opens_later"),
            ),
            d,
        )


@dataclass
class DeployImagesState(APIObject):
    """Whether a deployment may be made from an image, or built from its code's Dockerfile, yet: ``open`` once it may; until
    then ``opens_later`` says so, and each is refused."""

    open: bool
    opens_later: Optional[str]

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeployImagesState":
        return _stamp(cls(open=_bool(d, "open"), opens_later=_opt_str(d, "opens_later")), d)


@dataclass
class SizeList(APIObject):
    """``client.sizes()``: each size a machine comes in (``data``), the sizes of Wheelflow's own CI machines - a repository's
    worker, its runs' copies and its CD's machines, made for CI and CD alone, never a machine's size (``ci``) - and what a
    deployment of each size comes to (``deploy``) - in ``currency``, the account's - one that cannot be made yet listed with
    the rest, saying why;
    whether a deployment may be made from an image or a Dockerfile yet (``deploy_images``), and have TCP ports yet
    (``deploy_tcp``), which are shown before they open; and whether a project can be put on GitHub yet (``deploy_github``,
    ``deployments.put_on_github()``)."""

    data: List[MachineSize]
    deploy: List[DeployPrice]
    currency: str = "USD"
    deploy_images: Optional[DeployImagesState] = None
    deploy_github: Optional[DeployImagesState] = None
    deploy_tcp: Optional[DeployTCPState] = None
    ci: List[MachineSize] = field(default_factory=list)

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "SizeList":
        return _stamp(
            cls(
                data=[MachineSize.from_dict(s) for s in _list(d, "data")],
                deploy=[DeployPrice.from_dict(p) for p in _list(d, "deploy")],
                currency=_currency(d),
                deploy_images=_opt(d, "deploy_images", DeployImagesState.from_dict),
                deploy_github=_opt(d, "deploy_github", DeployImagesState.from_dict),
                deploy_tcp=_opt(d, "deploy_tcp", DeployTCPState.from_dict),
                ci=[MachineSize.from_dict(s) for s in _list(d, "ci")],
            ),
            d,
        )


@dataclass
class UsageLine(APIObject):
    machine: str
    name: Optional[str]
    """The machine's name."""
    project: Optional[str]
    made_by: Optional[str]
    """In an organisation, the person who made the machine; None in a person's own account."""
    held_by: Optional[HeldBy]
    """In an organisation, whose the machine is; None in a person's own account."""
    running_seconds: float
    usd: float
    """What it came to in US dollars, as it is counted."""
    amount: float = 0.0
    """What it came to, in the account's currency."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "UsageLine":
        return _stamp(
            cls(
                machine=_str(d, "machine"),
                name=_opt_str(d, "name"),
                project=_opt_str(d, "project"),
                made_by=_opt_str(d, "made_by"),
                held_by=_opt(d, "held_by", HeldBy.from_dict),
                running_seconds=_float(d, "running_seconds"),
                usd=_float(d, "usd"),
                amount=_num(d.get("amount")) if "amount" in d else _float(d, "usd"),
            ),
            d,
        )


@dataclass
class DeploymentUsageLine(APIObject):
    """A deployment's running time and cost in the month, with the deploy project it is a service of."""

    deployment: str
    name: Optional[str]
    """The deployment's name."""
    project: Optional[str]
    deploy_project: Optional[str]
    """The deploy project it is a service of; None for one in none."""
    made_by: Optional[str]
    """In an organisation, the person who made the deployment; None in a person's own account."""
    held_by: Optional[HeldBy]
    """In an organisation, whose the deployment is; None in a person's own account."""
    running_seconds: float
    amount: float
    """What it came to, in the account's currency."""
    usd: float
    """What it came to in US dollars, as it is counted."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "DeploymentUsageLine":
        return _stamp(
            cls(
                deployment=_str(d, "deployment"),
                name=_opt_str(d, "name"),
                project=_opt_str(d, "project"),
                deploy_project=_opt_str(d, "deploy_project"),
                made_by=_opt_str(d, "made_by"),
                held_by=_opt(d, "held_by", HeldBy.from_dict),
                running_seconds=_float(d, "running_seconds"),
                amount=_float(d, "amount") if "amount" in d else _float(d, "usd"),
                usd=_float(d, "usd"),
            ),
            d,
        )


@dataclass
class AccountLimit(APIObject):
    """The account's own limit for the month and Wheelmachine's under it: the lower holds (``in_force_amount``), in the
    account's currency (``currency``). Amounts are None to those not shown them; ``limited`` says to anyone whether a
    limit holds the account. Each ``*_usd`` amount is the same in US dollars at Wheelmachine's rate, deprecated."""

    name: str
    kind: str
    month_cap_usd: Optional[float]
    in_force_usd: Optional[float]
    in_force: str
    """Whose limit holds: ``"account"``, ``"wheelmachine"``, or ``""`` for none."""
    spent_usd: Optional[float]
    percent: Optional[int]
    limited: bool
    wheelmachine_month_cap_usd: Optional[float]
    changed_by: List[str]
    you_change: bool
    currency: str = "USD"
    month_cap: Optional[float] = None
    in_force_amount: Optional[float] = None
    spent: Optional[float] = None
    wheelmachine_month_cap: Optional[float] = None

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "AccountLimit":
        wm = _dict(d, "wheelmachine")
        return _stamp(
            cls(
                name=_str(d, "name"),
                kind=_str(d, "kind"),
                month_cap_usd=_opt_float(d, "month_cap_usd"),
                in_force_usd=_opt_float(d, "in_force_usd"),
                in_force=_str(d, "in_force"),
                spent_usd=_opt_float(d, "spent_usd"),
                percent=_opt_int(d, "percent"),
                limited=_bool(d, "limited"),
                wheelmachine_month_cap_usd=_opt_float(wm, "month_cap_usd"),
                changed_by=_strs(d, "changed_by"),
                you_change=_bool(d, "you_change"),
                currency=_currency(d),
                month_cap=_amount(d, "month_cap"),
                in_force_amount=_num(d.get("in_force_amount")) if "in_force_amount" in d else _opt_float(d, "in_force_usd"),
                spent=_amount(d, "spent"),
                wheelmachine_month_cap=_amount(wm, "month_cap"),
            ),
            d,
        )


@dataclass
class TeamLimit(APIObject):
    """A team's budget for the month, and what it spent to those who see it."""

    id: str
    name: str
    month_budget_usd: Optional[float]
    spent_usd: Optional[float]
    percent: Optional[int]
    yours: bool
    you_change: bool
    month_budget: Optional[float] = None
    spent: Optional[float] = None

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "TeamLimit":
        return _stamp(
            cls(
                id=_str(d, "id"),
                name=_str(d, "name"),
                month_budget_usd=_opt_float(d, "month_budget_usd"),
                spent_usd=_opt_float(d, "spent_usd"),
                percent=_opt_int(d, "percent"),
                yours=_bool(d, "yours"),
                you_change=_bool(d, "you_change"),
                month_budget=_amount(d, "month_budget"),
                spent=_amount(d, "spent"),
            ),
            d,
        )


@dataclass
class PersonLimit(APIObject):
    """A person's own limits in an organisation."""

    person_id: str
    name: str
    role: str
    month_cap_usd: Optional[float]
    spent_usd: Optional[float]
    percent: Optional[int]
    max_machines: Optional[int]
    max_vcpus: Optional[int]
    you_change: bool
    month_cap: Optional[float] = None
    spent: Optional[float] = None

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "PersonLimit":
        who = _dict(d, "person")
        return _stamp(
            cls(
                person_id=_str(who, "id"),
                name=_str(who, "name"),
                role=_str(d, "role"),
                month_cap_usd=_opt_float(d, "month_cap_usd"),
                spent_usd=_opt_float(d, "spent_usd"),
                percent=_opt_int(d, "percent"),
                max_machines=_opt_int(d, "max_machines"),
                max_vcpus=_opt_int(d, "max_vcpus"),
                you_change=_bool(d, "you_change"),
                month_cap=_amount(d, "month_cap"),
                spent=_amount(d, "spent"),
            ),
            d,
        )


@dataclass
class LimitNear(APIObject):
    """A limit for the month that applies to you, and how near it is."""

    scope: str
    name: str
    limit_usd: Optional[float]
    spent_usd: Optional[float]
    percent: Optional[int]
    reached: bool
    limit: Optional[float] = None
    spent: Optional[float] = None

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "LimitNear":
        return _stamp(
            cls(
                scope=_str(d, "scope"),
                name=_str(d, "name"),
                limit_usd=_opt_float(d, "limit_usd"),
                spent_usd=_opt_float(d, "spent_usd"),
                percent=_opt_int(d, "percent"),
                reached=_bool(d, "reached"),
                limit=_amount(d, "limit"),
                spent=_amount(d, "spent"),
            ),
            d,
        )


@dataclass
class UsageLimits(APIObject):
    """Every limit for the month that applies to the account, as you may see it: the account's own and Wheelmachine's, each
    team's budget, each person's own, those that apply to you, and the thresholds told this month."""

    month: str
    resets_at: str
    """When limits for the month start again: the first of the next month, 00:00 UTC."""
    alert_percents: List[int]
    account: AccountLimit
    teams: List[TeamLimit]
    people: List[PersonLimit]
    yours: List[LimitNear]
    currency: str = "USD"
    """The account's currency: every amount is in it."""
    plan: Optional[PlanBrief] = None
    """The account's plan in short, with its spending limit to those who watch its money, once plans are open; None
    until then, and for an account with no plan."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "UsageLimits":
        percents = d.get("alert_percents")
        return _stamp(
            cls(
                month=_str(d, "month"),
                resets_at=_str(d, "resets_at"),
                alert_percents=[int(p) for p in percents] if isinstance(percents, list) else [],
                account=AccountLimit.from_dict(_dict(d, "account")),
                teams=[TeamLimit.from_dict(t) for t in _list(d, "teams")],
                people=[PersonLimit.from_dict(p) for p in _list(d, "people")],
                yours=[LimitNear.from_dict(y) for y in _list(d, "yours")],
                currency=_currency(d),
                plan=_opt(d, "plan", PlanBrief.from_dict),
            ),
            d,
        )


@dataclass
class Usage(APIObject):
    """Each machine's and each deployment's running time and cost in a month - and what the account's folders came to,
    to those who watch its money (``folders``; None to anyone else) - in the account's currency at Wheelmachine's rate
    now (``currency``), and in US dollars as it is counted (``*_usd``)."""

    month: str
    total_usd: float
    machines: List[UsageLine]
    folders_usd: Optional[float] = None
    currency: str = "USD"
    total: float = 0.0
    folders: Optional[float] = None
    deployments: List[DeploymentUsageLine] = field(default_factory=list)
    """Each deployment's running time and cost, never among ``machines``; ``total`` adds both."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "Usage":
        folders = d.get("folders_usd")
        return _stamp(
            cls(
                month=_str(d, "month"),
                total_usd=_float(d, "total_usd"),
                machines=[UsageLine.from_dict(m) for m in _list(d, "machines")],
                folders_usd=float(folders) if isinstance(folders, (int, float)) and not isinstance(folders, bool) else None,
                currency=_currency(d),
                total=_amount(d, "total") or 0.0,
                folders=_amount(d, "folders"),
                deployments=[DeploymentUsageLine.from_dict(x) for x in _list(d, "deployments")],
            ),
            d,
        )


CreditEntryKind = Literal["welcome", "machine_time", "folders", "purchase", "refund", "staff_credit", "staff_debit"]


@dataclass
class CreditEntry(APIObject):
    """Credit put in (``amount`` above zero) or taken (below), in the account's currency (``amount_usd``, deprecated: in
    US dollars at Wheelmachine's rate)."""

    id: str
    kind: CreditEntryKind
    """``welcome`` the free credit your own account gets - 5 of its currency; ``machine_time`` running time of a day
    (UTC): a machine's or a deployment's; ``purchase`` credit bought, paid through Paddle (and a disputed payment that
    came back); ``refund`` credit refunded through Paddle, or disputed with a bank; ``staff_credit`` and ``staff_debit``
    credit Wheelmachine's staff put in or took back."""
    amount_usd: float
    reason: str
    """What it is, in words a person reads."""
    machine: Optional[str]
    """The machine whose running time it is; None for any other entry."""
    machine_name: Optional[str]
    """That machine's name, a deleted one's too."""
    at: str
    updated_at: str
    """When it last changed: a day's running time grows until the day ends; no other entry changes."""
    amount: float = 0.0
    deployment: Optional[str] = None
    """The deployment whose running time it is; None for any other entry."""
    deployment_name: Optional[str] = None
    """That deployment's name, a deleted one's too."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "CreditEntry":
        return _stamp(
            cls(id=_str(d, "id"), kind=_str(d, "kind"), amount_usd=_float(d, "amount_usd"),  # type: ignore[arg-type]
                reason=_str(d, "reason"), machine=_opt_str(d, "machine"), machine_name=_opt_str(d, "machine_name"),
                at=_str(d, "at"), updated_at=_str(d, "updated_at"), amount=_amount(d, "amount") or 0.0,
                deployment=_opt_str(d, "deployment"), deployment_name=_opt_str(d, "deployment_name")),
            d,
        )


@dataclass
class CreditOther(APIObject):
    """The other amount: any whole amount of the account's currency from ``min`` to ``max``, bought in one payment on one
    price at Paddle (``price_id``), so many of it. ``max`` is the account's own most now: a new account pays up to 1,000
    in all, the four amounts too, until one of its purchases has been paid for 14 days and not refunded or charged back,
    so ``max`` is what is left of it, and none is offered once less than 10 is left; then up to 25,000 a payment.
    While it is held so, ``raise_max`` is what it rises to, ``raise_at`` when (None while no such purchase is paid) and
    ``raise_after_days`` after how many days; all three None once it has risen."""

    price_id: str
    min: int
    max: int
    raise_max: Optional[int] = None
    raise_at: Optional[str] = None
    raise_after_days: Optional[int] = None

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "CreditOther":
        r = d.get("raise") if isinstance(d.get("raise"), Mapping) else None
        return _stamp(cls(price_id=_str(d, "price_id"), min=_int(d, "min"), max=_int(d, "max"),
                          raise_max=_opt_int(r, "max") if r is not None else None,
                          raise_at=_opt_str(r, "at") if r is not None else None,
                          raise_after_days=_opt_int(r, "after_days") if r is not None else None), d)


def _other(d: Mapping[str, Any]) -> Optional[CreditOther]:
    """The other amount an answer offers (``other``), or None where it offers none."""
    o = d.get("other")
    return CreditOther.from_dict(o) if isinstance(o, Mapping) else None


@dataclass
class PlanBrief(APIObject):
    """An account's plan in short, as ``client.me()``, ``client.credit.get()`` and ``client.limits.get()`` carry it once
    plans are open: which it is and where it is at - and, to those shown the account's credit, what is left of its
    included usage, and its extra usage against its spending limit."""

    id: str
    """``trial``, ``pro``, ``team``, ``business`` or ``enterprise``."""
    name: str
    state: str
    """``waiting`` a free trial that has not started; ``active``; ``over``."""
    period_end: Optional[str] = None
    """When the period under way ends; None for a plan that is not active."""
    included_left: Optional[float] = None
    extra_used: Optional[float] = None
    extra_limit: Optional[float] = None
    """The spending limit; None for no limit, and to those not shown the account's credit."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "PlanBrief":
        return _stamp(
            cls(id=_str(d, "id"), name=_str(d, "name"), state=_str(d, "state"), period_end=_opt_str(d, "period_end"),
                included_left=_opt_float(d, "included_left"), extra_used=_opt_float(d, "extra_used"),
                extra_limit=_opt_float(d, "extra_limit")),
            d,
        )


@dataclass
class PlanAllows(APIObject):
    """What a plan allows. A call past it is refused with ``forbidden``, in words that say which plan has it."""

    largest_cpus: Optional[int] = None
    """The largest machine, and the largest app, by its CPU; None for none of the plan's own."""
    largest_memory_gb: Optional[int] = None
    apps: Optional[int] = None
    """The apps - projects of Deploy, each with its services - it keeps; None for no limit."""
    custom_domains: bool = False
    previews: bool = False
    folders_gb: int = 0
    """The GB of folders it includes, free. Folders keep up to this or 25 GB, whichever is more; what they keep beyond what
    is included is usage."""
    logs_days: int = 0
    """The days a build log is kept after its run ended."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "PlanAllows":
        largest = _opt_dict(d, "largest") or {}
        return _stamp(
            cls(largest_cpus=_opt_int(largest, "cpus"), largest_memory_gb=_opt_int(largest, "memory_gb"), apps=_opt_int(d, "apps"),
                custom_domains=_bool(d, "custom_domains"), previews=_bool(d, "previews"), folders_gb=_int(d, "folders_gb"),
                logs_days=_int(d, "logs_days")),
            d,
        )


@dataclass
class PlanOffer(APIObject):
    """A plan there is to choose: a month of it, and the usage it includes, in the account's currency, and what it
    allows."""

    id: str
    name: str
    price: float
    included: float
    allows: Optional[PlanAllows] = None

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "PlanOffer":
        allows = _opt_dict(d, "allows")
        return _stamp(cls(id=_str(d, "id"), name=_str(d, "name"), price=_float(d, "price"), included=_float(d, "included"),
                          allows=PlanAllows.from_dict(allows) if allows is not None else None), d)


@dataclass
class PlanPeople(APIObject):
    """An organisation's people under its plan: those its plan includes (None for no number of its own), those it has,
    how many are beyond, and what each beyond comes to a month. Nobody is refused for it."""

    included: Optional[int] = None
    members: int = 0
    extra: int = 0
    each: float = 0.0

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "PlanPeople":
        return _stamp(cls(included=_opt_int(d, "included"), members=_int(d, "members"), extra=_int(d, "extra"), each=_float(d, "each")), d)


@dataclass
class PlanBilling(APIObject):
    """How a plan paid for through Paddle stands: Paddle's word for it (``status``), when a cancelled plan ends
    (``cancels_at``: the end of its period), and the plan a change down makes it when the period ends (``changes_to``)."""

    by: str = "paddle"
    status: str = ""
    """``active``; ``past_due`` or ``paused`` its last payment did not go through, and until it does no extra usage is
    drawn; ``canceled`` it has ended."""
    cancels_at: Optional[str] = None
    changes_to: Optional[str] = None

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "PlanBilling":
        return _stamp(cls(by=_str(d, "by"), status=_str(d, "status"), cancels_at=_opt_str(d, "cancels_at"), changes_to=_opt_str(d, "changes_to")), d)


@dataclass
class PlanInvoiceLine(APIObject):
    """A line of a bill: ``plan`` the plan's month, or the part of it the period ran; ``people`` an organisation's people
    beyond what its plan includes, 10 a month each (``quantity`` says how many); ``extra`` the period's extra usage."""

    what: str = ""
    quantity: int = 1
    amount: float = 0.0

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "PlanInvoiceLine":
        return _stamp(cls(what=_str(d, "what"), quantity=_int(d, "quantity", 1), amount=_float(d, "amount")), d)


@dataclass
class PlanInvoice(APIObject):
    """A period's bill, for an account that pays for its plan by invoice: billed once as the period ends, due 30 days on,
    in its currency (``currency``). A period that ended early, its plan changed, is billed for the part of the month it
    ran, or the included usage it used where that is more, and never for more than a whole month. ``url`` is where it
    is read and paid: None while it has no page."""

    id: str
    plan: str = ""
    currency: str = "USD"
    period_start: str = ""
    period_end: str = ""
    lines: List[PlanInvoiceLine] = field(default_factory=list)
    total: float = 0.0
    status: str = ""
    """``open``: not paid yet."""
    made_at: str = ""
    due_at: str = ""
    url: Optional[str] = None

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "PlanInvoice":
        period = _dict(d, "period")
        return _stamp(cls(id=_str(d, "id"), plan=_str(d, "plan"), currency=_currency(d), period_start=_str(period, "start"),
                          period_end=_str(period, "end"), lines=[PlanInvoiceLine.from_dict(x) for x in _list(d, "lines")],
                          total=_float(d, "total"), status=_str(d, "status"), made_at=_str(d, "made_at"), due_at=_str(d, "due_at"),
                          url=_opt_str(d, "url")), d)


@dataclass
class Plan(APIObject):
    """The account's plan: a month's price that includes the same in usage, spent on anything. Running time is drawn from
    the included usage first, then from the account's credit, then as extra usage up to the spending limit; at the
    limit nothing new starts, and what runs is paused and kept. Every amount is in the account's currency
    (``currency``). ``plan`` is None for an account with no plan, which runs on its credit."""

    account: str
    currency: str = "USD"
    plan: Optional[str] = None
    """``trial``, ``pro``, ``team``, ``business`` or ``enterprise``; None for an account with no plan."""
    name: Optional[str] = None
    state: Optional[str] = None
    """``waiting`` it has not started (``waits_for`` says what for); ``active`` usage is drawn from it; ``over`` it has
    ended (``over_at``, ``over_why``)."""
    price: Optional[float] = None
    """A month of it; 0 for a free trial, None where it is agreed with us."""
    period_start: Optional[str] = None
    period_end: Optional[str] = None
    included: Optional[float] = None
    """The usage the period includes; what is left of it ends with the period."""
    included_used: Optional[float] = None
    included_left: Optional[float] = None
    credit_used: Optional[float] = None
    """What the period has drawn from the account's credit, once nothing was left of its included usage."""
    extra_used: Optional[float] = None
    """Extra usage, counted once neither included usage nor credit is left."""
    extra_limit: Optional[float] = None
    """The spending limit: the most extra usage a period may come to. 0 for never; None for no limit."""
    extra_left: Optional[float] = None
    extra_limit_set: bool = False
    """Whether the limit was set (``client.billing.set_plan_limit``); False for the plan's own."""
    pays_by_invoice: bool = False
    waits_for: Optional[str] = None
    """What a plan that has not started waits for: ``github`` a free trial's GitHub account, linked on the dashboard's
    Code page, at least ``github_min_days`` old (``too_new_until``: the one linked is old enough then); ``payment`` an
    organisation's first month paid; ``setup`` Enterprise set up with you."""
    github_min_days: Optional[int] = None
    too_new_until: Optional[str] = None
    over_at: Optional[str] = None
    over_why: Optional[str] = None
    """``days`` a free trial's 30 days passed; ``used`` its usage was used up; ``had`` its person had a free trial
    before; ``cancelled`` it was cancelled, and its last period ended."""
    kept_until: Optional[str] = None
    """Until when the account's machines, apps and databases are kept, once its plan is over."""
    reason: Optional[str] = None
    """Why nothing starts now, in words to show; None while the plan lets things run."""
    allows: Optional[PlanAllows] = None
    """What the plan allows; None for an account with no plan."""
    people: Optional[PlanPeople] = None
    """An organisation's people under its plan; None for your own account."""
    billing: Optional[PlanBilling] = None
    """How a plan paid for through Paddle stands; None for any other."""
    plans: List[PlanOffer] = field(default_factory=list)
    """The plans there are to choose."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "Plan":
        period, included, extra = _opt_dict(d, "period") or {}, _opt_dict(d, "included") or {}, _opt_dict(d, "extra") or {}
        waits, over = _opt_dict(d, "waits") or {}, _opt_dict(d, "over") or {}
        allows, people, billing = _opt_dict(d, "allows"), _opt_dict(d, "people"), _opt_dict(d, "billing")
        return _stamp(
            cls(account=_str(d, "account"), currency=_currency(d), plan=_opt_str(d, "plan"), name=_opt_str(d, "name"),
                state=_opt_str(d, "state"), price=_opt_float(d, "price"), period_start=_opt_str(period, "start"),
                period_end=_opt_str(period, "end"), included=_opt_float(included, "amount"),
                included_used=_opt_float(included, "used"), included_left=_opt_float(included, "left"),
                credit_used=_opt_float(d, "credit_used"), extra_used=_opt_float(extra, "used"),
                extra_limit=_opt_float(extra, "limit"), extra_left=_opt_float(extra, "left"),
                extra_limit_set=_bool(extra, "limit_set"), pays_by_invoice=_bool(d, "pays_by_invoice"),
                waits_for=_opt_str(waits, "needs"), github_min_days=_opt_int(waits, "github_min_days"),
                too_new_until=_opt_str(waits, "too_new_until"), over_at=_opt_str(over, "at"), over_why=_opt_str(over, "why"),
                kept_until=_opt_str(over, "kept_until"), reason=_opt_str(d, "reason"),
                allows=PlanAllows.from_dict(allows) if allows is not None else None,
                people=PlanPeople.from_dict(people) if people is not None else None,
                billing=PlanBilling.from_dict(billing) if billing is not None else None,
                plans=[PlanOffer.from_dict(p) for p in _list(d, "plans")]),
            d,
        )


@dataclass
class CreditBalance(APIObject):
    """The account's credit - prepaid usage credit for Wheelmachine alone, counted in the account's currency
    (``currency``) - and a page of its entries, the newest first. Zero or below, the account cannot spend: its machines
    are paused, and none starts. Each ``*_usd`` amount is the same in US dollars at Wheelmachine's rate, deprecated."""

    account: str
    balance_usd: float
    empty: bool
    buy_open: bool
    """Whether credit can be bought here (``client.credit.buy``): False where it is not set up."""
    buy_amounts_usd: List[int]
    """The amounts credit is bought in, in dollars, one at a time: 10, 25, 50 and 100; empty while it cannot be."""
    entries: List[CreditEntry]
    next: Optional[str]
    """Where the page after this one begins; None for the last."""
    low_usd: float = 0.0
    """Below this the credit is running low, and those who buy it are e-mailed once."""
    charging: str = "on"
    """Whether its use is taken now: ``on``; ``from`` an account made before billing began, not charged before
    ``charging_from`` (None until its notice has gone out); ``off`` not charged at all."""
    charging_from: Optional[str] = None
    free_credit_usd: Optional[float] = None
    """Deprecated: ``free_credit`` in US dollars at Wheelmachine's rate."""
    currency: str = "USD"
    """The currency it is counted in: ``USD``, ``GBP`` or ``EUR``."""
    currency_fixed: bool = False
    """Whether the currency is fixed, by the account's first purchase or by Wheelmachine's support; until then
    ``client.credit.set_currency`` changes it."""
    balance: float = 0.0
    """The credit left, in the account's currency, to the millionth."""
    low: float = 0.0
    """Below this the credit is running low, and those who buy it are e-mailed once."""
    buy_amounts: List[int] = field(default_factory=list)
    """The amounts credit is bought in, in the account's currency, one at a time: 10, 25, 50 and 100; empty while it
    cannot be."""
    free_credit: Optional[float] = None
    """The free credit your own account is still to get - 5 of its currency - once you link a GitHub account on the
    dashboard's Code page; None when there is none to get."""
    buy_other: Optional[CreditOther] = None
    """Where it is set, any whole amount from its ``min`` to its ``max`` can be bought in one payment too
    (``client.credit.buy``); None where only the four amounts are bought."""
    plan: Optional[PlanBrief] = None
    """The account's plan in short, once plans are open; None until then, and for an account with no plan. With a plan
    the credit is drawn only once nothing is left of the plan's included usage, and ``empty`` alone stops nothing."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "CreditBalance":
        buy = d.get("buy") if isinstance(d.get("buy"), Mapping) else {}
        amounts = buy.get("amounts_usd") if isinstance(buy.get("amounts_usd"), list) else []
        local = buy.get("amounts") if isinstance(buy.get("amounts"), list) else amounts
        free = d.get("free_credit") if isinstance(d.get("free_credit"), Mapping) else None
        charging = d.get("charging") if isinstance(d.get("charging"), Mapping) else {}
        return _stamp(
            cls(account=_str(d, "account"), balance_usd=_float(d, "balance_usd"), empty=_bool(d, "empty"),
                buy_open=_bool(buy, "open"),
                buy_amounts_usd=[int(a) for a in amounts if isinstance(a, (int, float)) and not isinstance(a, bool)],
                entries=[CreditEntry.from_dict(e) for e in _list(d, "data")], next=_opt_str(d, "next"),
                low_usd=_float(d, "low_usd") if "low_usd" in d else 0.0,
                free_credit_usd=_float(free, "usd") if free is not None else None,
                charging=_str(charging, "state") or "on", charging_from=_opt_str(charging, "from"),
                currency=_currency(d), currency_fixed=_bool(d, "currency_fixed"), balance=_amount(d, "balance") or 0.0,
                low=_amount(d, "low") or 0.0,
                buy_amounts=[int(a) for a in local if isinstance(a, (int, float)) and not isinstance(a, bool)],
                free_credit=(_num(free.get("amount")) if "amount" in free else _float(free, "usd")) if free is not None else None,
                buy_other=_other(buy), plan=_opt(d, "plan", PlanBrief.from_dict)),
            d,
        )


@dataclass
class CreditCheckout(APIObject):
    """Where a purchase is paid: ``url``, the dashboard's Billing page, which opens Paddle's checkout on it for a person
    signed in there (with ``client_token``, Paddle's token made to be given to browsers, in Paddle's
    ``environment``), on ``quantity`` of ``price_id`` - or another of ``prices``, the four amounts', or so many of
    ``other``'s, the other amount's where it is offered - with ``custom_data``; ``transaction_id`` is Paddle's id for the
    purchase's transaction, or ``None`` while it has none: a purchase can have one before it is paid."""

    provider: str
    environment: str
    client_token: str
    transaction_id: Optional[str]
    price_id: str
    prices: List[Dict[str, Any]]
    custom_data: Dict[str, str]
    url: str
    currency: str = "USD"
    """The account's currency: each price is in it."""
    quantity: int = 1
    """How many of ``price_id`` the checkout is opened with: 1 of one of the four amounts' prices; the amount itself of
    the other amount's."""
    other: Optional[CreditOther] = None
    """The other amount, where it is offered; None otherwise."""

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "CreditCheckout":
        return _stamp(
            cls(provider=_str(d, "provider"), environment=_str(d, "environment"), client_token=_str(d, "client_token"),
                transaction_id=_opt_str(d, "transaction_id"), price_id=_str(d, "price_id"), prices=_list(d, "prices"),
                custom_data=_labels(d, "custom_data"), url=_str(d, "url"), currency=_currency(d), quantity=_int(d, "quantity", 1),
                other=_other(d)),
            d,
        )


@dataclass
class CreditPurchase(APIObject):
    """A checkout started to buy credit. Nothing is charged until it is paid in Paddle's checkout (``checkout.url``);
    ``amount`` of credit, in the account's currency, is there once Paddle says the payment is complete."""

    id: str
    account: str
    amount_usd: float
    """Deprecated: ``amount`` in US dollars at Wheelmachine's rate."""
    checkout: CreditCheckout
    created_at: str
    currency: str = "USD"
    amount: float = 0.0

    @classmethod
    def from_dict(cls, d: Mapping[str, Any]) -> "CreditPurchase":
        co = d.get("checkout") if isinstance(d.get("checkout"), Mapping) else {}
        return _stamp(
            cls(id=_str(d, "id"), account=_str(d, "account"), amount_usd=_float(d, "amount_usd"), checkout=CreditCheckout.from_dict(co),
                created_at=_str(d, "created_at"), currency=_currency(d), amount=_amount(d, "amount") or 0.0),
            d,
        )

