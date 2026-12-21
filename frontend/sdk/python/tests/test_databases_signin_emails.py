"""A database's sign-in e-mails: which were sent, to whom and what became of each - never the link or the code - the newest
first, a page at a time, of one address where asked; another account's database, or none, is not found."""

from __future__ import annotations

import unittest

from support import APITest

from wheelmachine import DatabaseSignInEmail, DatabaseSignInEmailPage, NotFoundError

DB = "db_0000000000000000000000000a"


class SignInEmails(APITest):
    def setUp(self) -> None:
        super().setUp()
        self.api.add_signin_email(DB, "ana@example.com", "signup", "delivered", service_id="4f1c2a7e-0000-4000-8000-000000000001")
        self.api.add_signin_email(DB, "bo@example.com", "magic_link", "held_back", reason="the database sent its 100 e-mails of the hour")
        self.api.add_signin_email(DB, "Ana@Example.com", "password_reset", "sent", service_id="4f1c2a7e-0000-4000-8000-000000000002")

    def test_the_newest_first_with_what_became_of_each(self) -> None:
        page = self.client.databases.signin.emails(DB)
        self.assertIsInstance(page, DatabaseSignInEmailPage)
        self.assertEqual((page.database, page.delivery_followed, page.next_before), (DB, True, None))
        self.assertEqual([(e.to, e.kind, e.state) for e in page.data], [
            ("Ana@Example.com", "password_reset", "sent"), ("bo@example.com", "magic_link", "held_back"), ("ana@example.com", "signup", "delivered")])
        held = page.data[1]
        self.assertIsInstance(held, DatabaseSignInEmail)
        self.assertEqual((held.reason, held.service_id), ("the database sent its 100 e-mails of the hour", None))
        self.assertEqual(page.data[2].service_id, "4f1c2a7e-0000-4000-8000-000000000001")
        assert page.last_response is not None
        self.assertEqual(page.last_response.status, 200)

    def test_a_page_at_a_time_and_one_address(self) -> None:
        first = self.client.databases.signin.emails(DB, limit=2)
        self.assertEqual(len(first.data), 2)
        assert first.next_before is not None
        rest = self.client.databases.signin.emails(DB, limit=2, before=first.next_before)
        self.assertEqual(([e.to for e in rest.data], rest.next_before), (["ana@example.com"], None))
        sent = self.api.requests("GET", "/signin/emails$")[-1]
        self.assertEqual(sent.query, {"limit": ["2"], "before": [str(first.next_before)]})

        ana = self.client.databases.signin.emails(DB, to="ANA@example.com")
        self.assertEqual([e.kind for e in ana.data], ["password_reset", "signup"])
        self.assertEqual(self.api.requests("GET", "/signin/emails$")[-1].query, {"to": ["ANA@example.com"]})

    def test_another_accounts_database_is_not_found(self) -> None:
        with self.assertRaises(NotFoundError) as caught:
            self.client.databases.signin.emails("db_00000000000000000000000zzz")
        self.assertIn("no such database", str(caught.exception))
        with self.assertRaises(ValueError):
            self.client.databases.signin.emails("")
        with self.assertRaises(ValueError):
            self.client.databases.signin.emails(DB, limit=0)


if __name__ == "__main__":
    unittest.main()
