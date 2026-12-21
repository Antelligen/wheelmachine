"""A deployment's own variables, given as it is made: sent as the API takes them, and refused by the fake as the API refuses them."""

from __future__ import annotations

from support import APITest

from wheelmachine import BadRequestError, NotFoundError


class VariablesAsItIsMade(APITest):
    def test_create_and_add_service_send_its_variables(self) -> None:
        self.client.deployments.create(url="https://github.com/acme/shop", start="npm start", port=3000, name="shop",
                                       variables={"LOG_LEVEL": "debug", "EMPTY": ""})
        self.assertEqual(self.api.requests("POST", "/v1/deployments$")[-1].json()["variables"], {"LOG_LEVEL": "debug", "EMPTY": ""})
        p = self.client.deployments.create_project("stack")
        self.client.deployments.add_service(p.id, url="https://github.com/acme/api", start="./app", port=8080, variables={"MODE": "strict"})
        self.assertEqual(self.api.requests("POST", "/v1/deploy/projects/[^/]+/services$")[-1].json()["variables"], {"MODE": "strict"})

    def test_a_value_that_is_not_text_is_refused_before_anything_is_asked(self) -> None:
        with self.assertRaises(TypeError) as said:
            self.client.deployments.create(url="https://github.com/acme/shop", start="npm start", port=3000, variables={"COUNT": 31337})
        self.assertIn("COUNT", str(said.exception))
        self.assertNotIn("31337", str(said.exception))
        self.assertEqual(self.api.requests("POST", "/v1/deployments$"), [])

    def test_a_name_that_is_not_one_or_is_given_a_secret_too_is_refused(self) -> None:
        for variables, secrets, words in (
            ({"log level": "x"}, None, "a variable's name is capitals, digits and _, not beginning with a digit, at most 64: API_URL"),
            ({"API_KEY": "x"}, ["API_KEY"], "API_KEY is given in both variables and secrets: give it in one of them"),
        ):
            with self.assertRaises(BadRequestError) as said:
                self.client.deployments.create(url="https://github.com/acme/shop", start="npm start", port=3000, variables=variables, secrets=secrets)
            self.assertEqual(said.exception.detail, words)
        self.assertEqual(self.client.deployments.list(), [])


class DatabaseAsItIsMade(APITest):
    def test_create_and_add_service_link_a_database_of_the_account(self) -> None:
        self.api.databases["db_01jb2xk3n4p5q6r7s8t9v0w1x2"] = "teamboard"
        d = self.client.deployments.create(url="https://github.com/acme/board", start="bun run start", port=3000, name="board",
                                           database="teamboard", variables={"VITE_SUPABASE_ANON_KEY": "own"})
        self.assertEqual(self.api.requests("POST", "/v1/deployments$")[-1].json()["database"], "teamboard")
        listed = {v.name: v for v in self.client.deployments.variables(d.deploy_project)}
        self.assertEqual(listed["SUPABASE_URL"].from_database.value, "address")
        self.assertEqual(listed["NEXT_PUBLIC_SUPABASE_PUBLISHABLE_KEY"].from_database.value, "public_key")
        self.assertEqual(listed["SUPABASE_ANON_KEY"].from_database.name, "teamboard")
        self.assertIsNone(listed["SUPABASE_ANON_KEY"].value)
        self.assertEqual((listed["VITE_SUPABASE_ANON_KEY"].value, listed["VITE_SUPABASE_ANON_KEY"].from_database), ("own", None))
        p = self.client.deployments.create_project("stack")
        self.client.deployments.add_service(p.id, url="https://github.com/acme/api", start="./app", port=8080, database="db_01jb2xk3n4p5q6r7s8t9v0w1x2")
        self.assertEqual(self.api.requests("POST", "/v1/deploy/projects/[^/]+/services$")[-1].json()["database"], "db_01jb2xk3n4p5q6r7s8t9v0w1x2")

    def test_a_database_that_is_not_the_accounts_is_no_such_database(self) -> None:
        with self.assertRaises(NotFoundError) as said:
            self.client.deployments.create(url="https://github.com/acme/board", start="bun run start", port=3000, database="no-such-board")
        self.assertEqual(said.exception.detail, "no such database")
        self.assertEqual(self.client.deployments.list(), [])
