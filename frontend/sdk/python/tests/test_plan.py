"""The account's plan: read, its spending limit set, said in short by /v1/me, the credit and the limits - and not open
until plans are."""

from __future__ import annotations

from support import APITest

from wheelmachine import ConflictError, Plan, PlanAllows, PlanBilling, PlanBrief, PlanInvoice, PlanInvoiceLine, PlanPeople, WheelmachineError

PRO = {
    "plan": "pro", "name": "Pro", "state": "active", "currency": "GBP", "price": 16,
    "period": {"start": "2026-11-21T10:00:00Z", "end": "2026-12-21T10:00:00Z"},
    "included": {"amount": 16, "used": 6.4, "left": 9.6}, "credit_used": 1.5,
    "extra": {"used": 2, "limit": 16, "left": 14, "limit_set": False}, "pays_by_invoice": True,
    "waits": None, "over": None, "reason": None,
    "allows": {"largest": {"cpus": 8, "memory_gb": 16}, "apps": None, "custom_domains": True, "previews": True, "folders_gb": 100, "logs_days": 7},
    "plans": [{"id": "pro", "name": "Pro", "price": 16, "included": 16, "allows": {"largest": {"cpus": 8, "memory_gb": 16}, "apps": None,
               "custom_domains": True, "previews": True, "folders_gb": 100, "logs_days": 7}},
              {"id": "team", "name": "Team", "price": 79.2, "included": 79.2, "allows": {"largest": {"cpus": 8, "memory_gb": 16}, "apps": None,
               "custom_domains": True, "previews": True, "folders_gb": 500, "logs_days": 30}}],
}


class ThePlan(APITest):
    def test_until_plans_are_open_the_answer_is_not_open_and_nothing_names_a_plan(self) -> None:
        with self.assertRaises(WheelmachineError) as closed:
            self.client.billing.plan()
        self.assertEqual((closed.exception.status, closed.exception.code, closed.exception.detail), (501, "not_open", "Plans are not open yet"))
        with self.assertRaises(WheelmachineError) as closed:
            self.client.billing.set_plan_limit(10)
        self.assertEqual(closed.exception.code, "not_open")
        self.assertIsNone(self.client.me().plan)
        self.assertIsNone(self.client.credit.get().plan)
        self.assertIsNone(self.client.limits().plan)

    def test_the_plan_its_period_and_what_it_has_drawn(self) -> None:
        self.api.plan = dict(PRO)
        plan = self.client.billing.plan()
        self.assertIsInstance(plan, Plan)
        self.assertEqual((plan.account, plan.plan, plan.name, plan.state, plan.currency, plan.price), ("acct_test", "pro", "Pro", "active", "GBP", 16.0))
        self.assertEqual((plan.period_start, plan.period_end), ("2026-11-21T10:00:00Z", "2026-12-21T10:00:00Z"))
        self.assertEqual((plan.included, plan.included_used, plan.included_left, plan.credit_used), (16.0, 6.4, 9.6, 1.5))
        self.assertEqual((plan.extra_used, plan.extra_limit, plan.extra_left, plan.extra_limit_set), (2.0, 16.0, 14.0, False))
        self.assertEqual((plan.pays_by_invoice, plan.waits_for, plan.over_at, plan.reason), (True, None, None, None))
        self.assertEqual([(p.id, p.name, p.price, p.included) for p in plan.plans], [("pro", "Pro", 16.0, 16.0), ("team", "Team", 79.2, 79.2)])
        # what it allows, and what each plan offered does
        self.assertIsInstance(plan.allows, PlanAllows)
        self.assertEqual((plan.allows.largest_cpus, plan.allows.largest_memory_gb, plan.allows.apps, plan.allows.custom_domains, plan.allows.previews,
                          plan.allows.folders_gb, plan.allows.logs_days), (8, 16, None, True, True, 100, 7))
        self.assertEqual([(p.id, p.allows.folders_gb, p.allows.logs_days) for p in plan.plans], [("pro", 100, 7), ("team", 500, 30)])
        self.assertEqual((self.api.seen[-1].method, self.api.seen[-1].path), ("GET", "/v1/billing/plan"))
        # in short, wherever an answer says it
        for brief in (self.client.me().plan, self.client.credit.get().plan, self.client.limits().plan):
            self.assertIsInstance(brief, PlanBrief)
            self.assertEqual((brief.id, brief.name, brief.state, brief.period_end, brief.included_left, brief.extra_used, brief.extra_limit),
                             ("pro", "Pro", "active", "2026-12-21T10:00:00Z", 9.6, 2.0, 16.0))

    def test_the_spending_limit_is_set_and_taken_away(self) -> None:
        self.api.plan = dict(PRO, extra=dict(PRO["extra"]))
        plan = self.client.billing.set_plan_limit(40)
        self.assertEqual((plan.extra_limit, plan.extra_left, plan.extra_limit_set), (40.0, 38.0, True))
        self.assertEqual((self.api.seen[-1].method, self.api.seen[-1].path, self.api.seen[-1].json()), ("PUT", "/v1/billing/plan/limit", {"limit": 40}))
        self.assertEqual(self.client.billing.set_plan_limit(0).extra_limit, 0.0)
        plan = self.client.billing.set_plan_limit(None)
        self.assertEqual((plan.extra_limit, plan.extra_limit_set), (16.0, False))
        self.assertEqual(self.api.seen[-1].json(), {"limit": None})

    def test_an_organisations_plan_says_its_people_and_what_it_waits_for(self) -> None:
        self.api.plan = {"plan": "team", "name": "Team", "state": "waiting", "currency": "USD", "price": 99, "period": None,
                         "included": {"amount": 99, "used": 0, "left": 0}, "credit_used": 0,
                         "extra": {"used": 0, "limit": 99, "left": 99, "limit_set": False}, "pays_by_invoice": False,
                         "waits": {"needs": "payment", "github_min_days": None, "too_new_until": None}, "over": None,
                         "reason": "This organisation's plan starts once its first month is paid.",
                         "people": {"included": 10, "members": 12, "extra": 2, "each": 10}, "plans": []}
        plan = self.client.billing.plan()
        self.assertEqual((plan.waits_for, plan.github_min_days, plan.too_new_until), ("payment", None, None))
        self.assertIsInstance(plan.people, PlanPeople)
        self.assertEqual((plan.people.included, plan.people.members, plan.people.extra, plan.people.each), (10, 12, 2, 10.0))
        # Enterprise has no number of its own, and waits to be set up; a person's own plan says no people
        self.api.plan = dict(self.api.plan, plan="enterprise", name="Enterprise", price=None,
                             waits={"needs": "setup", "github_min_days": None, "too_new_until": None},
                             people={"included": None, "members": 3, "extra": 0, "each": 10})
        plan = self.client.billing.plan()
        self.assertEqual((plan.waits_for, plan.people.included, plan.people.members, plan.people.extra), ("setup", None, 3, 0))
        self.api.plan = dict(PRO, people=None)
        self.assertIsNone(self.client.billing.plan().people)

    def test_a_plan_paid_for_through_paddle_says_how_it_stands(self) -> None:
        self.api.plan = dict(PRO, billing={"by": "paddle", "status": "past_due", "cancels_at": "2026-12-21T10:00:00Z", "changes_to": None})
        plan = self.client.billing.plan()
        self.assertIsInstance(plan.billing, PlanBilling)
        self.assertEqual((plan.billing.by, plan.billing.status, plan.billing.cancels_at, plan.billing.changes_to),
                         ("paddle", "past_due", "2026-12-21T10:00:00Z", None))
        self.api.plan = dict(PRO, plan="business", name="Business", billing={"by": "paddle", "status": "active", "cancels_at": None, "changes_to": "team"})
        self.assertEqual(self.client.billing.plan().billing.changes_to, "team")
        # one over for its cancel says why; any other plan says no billing
        self.api.plan = dict(PRO, state="over", billing=None, over={"at": "2026-12-21T10:00:00Z", "why": "cancelled", "kept_until": "2027-01-20T10:00:00Z"})
        plan = self.client.billing.plan()
        self.assertEqual((plan.billing, plan.over_why), (None, "cancelled"))
        self.api.plan = dict(PRO)
        self.assertIsNone(self.client.billing.plan().billing)

    def test_an_account_that_pays_by_invoice_reads_its_bills(self) -> None:
        with self.assertRaises(WheelmachineError) as closed:
            self.client.billing.invoices()
        self.assertEqual(closed.exception.code, "not_open")
        self.api.plan = dict(PRO, plan="team", name="Team", currency="EUR")
        self.assertEqual(self.client.billing.invoices(), [])
        self.assertEqual((self.api.seen[-1].method, self.api.seen[-1].path), ("GET", "/v1/billing/invoices"))
        self.api.invoices = [{"id": "bill_2", "plan": "team", "currency": "EUR", "period": {"start": "2026-11-21T10:00:00Z", "end": "2026-12-06T10:00:00Z"},
                              "lines": [{"what": "plan", "quantity": 1, "amount": 44.55}, {"what": "people", "quantity": 2, "amount": 9},
                                        {"what": "extra", "quantity": 1, "amount": 7.5}],
                              "total": 61.05, "status": "open", "made_at": "2026-12-06T10:01:00Z", "due_at": "2027-01-05T10:01:00Z", "url": None}]
        bills = self.client.billing.invoices()
        self.assertEqual(len(bills), 1)
        b = bills[0]
        self.assertIsInstance(b, PlanInvoice)
        self.assertEqual((b.id, b.plan, b.currency, b.period_start, b.period_end, b.total, b.status, b.made_at, b.due_at, b.url),
                         ("bill_2", "team", "EUR", "2026-11-21T10:00:00Z", "2026-12-06T10:00:00Z", 61.05, "open", "2026-12-06T10:01:00Z",
                          "2027-01-05T10:01:00Z", None))
        self.assertIsInstance(b.lines[1], PlanInvoiceLine)
        self.assertEqual([(line.what, line.quantity, line.amount) for line in b.lines], [("plan", 1, 44.55), ("people", 2, 9.0), ("extra", 1, 7.5)])

    def test_a_trial_that_waits_one_that_is_over_and_an_account_with_no_plan(self) -> None:
        self.api.plan = {"plan": "trial", "name": "Free trial", "state": "waiting", "currency": "USD", "price": 0, "period": None,
                         "included": {"amount": 0, "used": 0, "left": 0}, "credit_used": 0, "extra": {"used": 0, "limit": 0, "left": 0, "limit_set": False},
                         "pays_by_invoice": False, "waits": {"needs": "github", "github_min_days": 30, "too_new_until": "2026-12-01T00:00:00Z"},
                         "over": None, "reason": "Your free trial starts when you link a GitHub account. Or choose a plan.", "plans": []}
        plan = self.client.billing.plan()
        self.assertEqual((plan.state, plan.period_end, plan.waits_for, plan.github_min_days, plan.too_new_until),
                         ("waiting", None, "github", 30, "2026-12-01T00:00:00Z"))
        self.assertEqual(plan.reason, "Your free trial starts when you link a GitHub account. Or choose a plan.")
        with self.assertRaises(ConflictError):
            self.client.billing.set_plan_limit(10)
        self.api.plan = dict(self.api.plan, state="over", waits=None,
                             over={"at": "2026-12-21T10:01:00Z", "why": "days", "kept_until": "2027-01-20T10:01:00Z"},
                             reason="Choose a plan to keep going. Your machines, apps and databases are kept for 30 days.")
        plan = self.client.billing.plan()
        self.assertEqual((plan.state, plan.over_at, plan.over_why, plan.kept_until), ("over", "2026-12-21T10:01:00Z", "days", "2027-01-20T10:01:00Z"))
        # no plan: every field of it None, and nothing in short
        self.api.plan = {"plan": None, "name": None, "state": None, "currency": "USD", "price": None, "period": None, "included": None,
                         "credit_used": None, "extra": None, "pays_by_invoice": False, "waits": None, "over": None, "reason": None, "plans": []}
        plan = self.client.billing.plan()
        self.assertEqual((plan.plan, plan.state, plan.price, plan.included, plan.extra_limit, plan.extra_limit_set), (None, None, None, None, None, False))
        self.assertIsNone(self.client.me().plan)
