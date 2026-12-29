"""Testes sem rede. O serviço Auth0 e o assistente PostgreSQL são simulados."""
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT))
from scripts import production_auth0 as auth0


class Bootstrap(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.state = self.root / "auth0"
        self.state.mkdir(mode=0o700)
        self.token = self.root / "management"
        self.token.write_text("test-management-token")
        self.token.chmod(0o600)
        self.domain = "tenant.example.auth0.com"
        self.api = "https://api.example.test"
        self.front = "https://app.example.test"
        self.admin = dict(RUMO_FIRST_ADMIN_SUB="auth0|operator", RUMO_FIRST_ADMIN_NAME="Ana",
                          RUMO_FIRST_ADMIN_EMAIL="ana@example.test", RUMO_AUTH0_CONNECTION_ID="con_db",
                          RUMO_AUTH0_TOKEN_FILE=str(self.token))
        self.profile = {"user_id": "auth0|operator", "email": "ana@example.test", "email_verified": True,
                        "identities": [{"connection": "database", "provider": "auth0"}]}
        self.clients = []
        self.calls = []
        self.fail_patch = False
        self.lost_response = False
        self.enable(patch.dict(os.environ, self.admin, clear=True))
        self.enable(patch.object(auth0, "request", self.endpoint))
        self.db = self.enable(patch.object(auth0, "run_admin"))
        # Run without elevated privileges on developer workstations.
        if os.geteuid() != 0:
            check = auth0.protected_file
            self.enable(patch.object(auth0.os, "fchown"))
            self.enable(patch.object(auth0, "protected_file", lambda path, owner: check(path, os.getuid())))
        self.addCleanup(os.umask, os.umask(0o077))

    def enable(self, context):
        self.addCleanup(context.stop)
        return context.start()

    def endpoint(self, domain, method, route, token, body):
        self.assertEqual(domain, self.domain)
        self.assertEqual(token, "test-management-token")
        self.calls.append(method)
        if route.startswith("users/auth0%7Coperator?"):
            return self.profile
        if route.startswith("connections/con_db?"):
            return {"name": "database", "strategy": "auth0", "id": "con_db"}
        if route.startswith("clients?"):
            return {"clients": self.clients, "total": len(self.clients), "start": 0}
        if method == "POST" and route == "clients":
            self.assertEqual(body["callbacks"], [self.api+"/auth/callback"])
            self.assertEqual(body["grant_types"], ["authorization_code"])
            self.assertEqual(body["app_type"], "regular_web")
            self.assertEqual(body["token_endpoint_auth_method"], "client_secret_basic")
            if self.lost_response:
                raise TimeoutError()
            return {**body, "client_id": "id-1", "client_secret": "private-test-secret"}
        if method == "PATCH" and route == "connections/con_db/clients":
            self.assertEqual(body, [{"client_id": "id-1", "status": True}])
            if self.fail_patch:
                raise auth0.SetupError("não disponível")
            return {}
        self.fail(route)

    def prepare(self):
        return auth0.provision(self.state, self.domain, self.api, self.front)

    def test_create_then_reuse_without_privileged_token(self):
        self.assertEqual(self.prepare(), "id-1")
        secret = self.state / "oidc-client-secret"
        self.assertEqual(secret.stat().st_mode & 0o777, 0o400)
        if os.geteuid() == 0:
            self.assertEqual(secret.stat().st_uid, 65532)
        self.assertEqual(secret.read_text(), "private-test-secret")
        self.assertNotIn("secret", (self.state / "client.json").read_text())
        self.assertEqual([c.args[0] for c in self.db.call_args_list], ["--check-first-admin","--ensure-first-admin"])
        self.calls.clear()
        self.db.reset_mock()
        self.token.unlink()
        os.environ.clear()
        self.assertEqual(self.prepare(), "id-1")
        self.assertEqual(self.calls, [])
        self.db.assert_not_called()

    def test_resume_after_connection_error(self):
        self.fail_patch = True
        with self.assertRaises(auth0.SetupError):
            self.prepare()
        self.assertFalse((self.state/"complete").exists())
        self.fail_patch = False
        self.prepare()
        self.assertEqual(self.calls.count("POST"), 1)
        self.assertEqual(self.calls.count("PATCH"), 2)

    def test_resume_after_database_error(self):
        self.db.side_effect = [None, subprocess.CalledProcessError(1,"db"), None, None]
        with self.assertRaises(subprocess.CalledProcessError):
            self.prepare()
        self.assertFalse((self.state/"complete").exists())
        self.prepare()
        self.assertEqual(self.calls.count("POST"), 1)

    def test_refuse_to_adopt_existing_application(self):
        self.clients.append({"name": "manual", "callbacks": [self.api+"/auth/callback"]})
        with self.assertRaises(auth0.SetupError):
            self.prepare()
        self.assertNotIn("POST", self.calls)

    def test_reject_other_account_or_unverified_identity(self):
        for key, value in (("email_verified",False),("blocked",True),("email","other@example.test"),
                           ("user_id","auth0|other"),("identities",[])):
            with self.subTest(key=key), patch.dict(self.profile,{key:value}), self.assertRaises(auth0.SetupError):
                self.prepare()
        self.assertNotIn("POST", self.calls)

    def test_ambiguous_post_does_not_create_twice(self):
        self.lost_response = True
        with self.assertRaises(TimeoutError):
            self.prepare()
        with self.assertRaises(auth0.SetupError):
            self.prepare()
        self.assertEqual(self.calls.count("POST"),1)

    def test_refuse_to_switch_account_or_tenant_or_regenerate_secret(self):
        self.prepare()
        with patch.dict(os.environ, RUMO_FIRST_ADMIN_SUB="auth0|other"), self.assertRaises(auth0.SetupError):
            self.prepare()
        with self.assertRaises(auth0.SetupError):
            auth0.provision(self.state, "other.auth0.com", self.api, self.front)
        (self.state/"oidc-client-secret").unlink()
        with self.assertRaises(FileNotFoundError):
            self.prepare()
        self.assertEqual(self.calls.count("POST"),1)

    def test_reject_exposed_token(self):
        self.token.chmod(0o644)
        with self.assertRaises(auth0.SetupError):
            self.prepare()
        self.assertEqual(self.calls, [])

    def test_build_does_not_deploy_and_deploy_reuses_client(self):
        self.prepare()
        self.token.unlink()
        log = self.root / "commands"
        stub = self.root / "docker"
        stub.write_text("""#!/bin/sh
echo "$*" >> "$TEST_LOG"
case "$1" in
  network) echo true ;;
  image) exit 0 ;;
  compose)
    test "$RUMO_OIDC_CLIENT_ID" = id-1 &&
    test "$RUMO_OIDC_ISSUER" = https://tenant.example.auth0.com/ &&
    test -s "$RUMO_OIDC_CLIENT_SECRET_FILE" || exit 1 ;;
  *) exit 1 ;;
esac
""")
        stub.chmod(0o700)
        # The privileged host test runs the real configuration reader. A non-root
        # workstation checks only the shell wiring with a stand-in for that reader.
        if os.geteuid() != 0:
            reader = self.root / "python3"
            reader.write_text("#!/bin/sh\necho id-1\n")
            reader.chmod(0o700)
        dsn = self.root / "dsn"
        dsn.write_text("test-dsn")
        env = dict(PATH=f"{self.root}:{Path(sys.executable).parent}:/usr/bin:/bin", TEST_LOG=str(log),
                   RUMO_AUTH0_DOMAIN=self.domain, RUMO_API_ORIGIN=self.api, RUMO_FRONTEND_ORIGIN=self.front,
                   RUMO_AUTH0_DIR=str(self.state), RUMO_API_IMAGE="api:version", RUMO_API_DATABASE_URL_FILE=str(dsn))
        for command in ("build-production.sh", "deploy-production.sh"):
            result = subprocess.run([ROOT/command,"--bootstrap"], env=env, text=True, capture_output=True)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertNotIn("private-test-secret", result.stdout+result.stderr+log.read_text())
            if command.startswith("build"):
                self.assertNotIn("compose", log.read_text())
        self.assertIn("compose.oidc.yml up", log.read_text())

    def test_token_inside_docker_context_rejected_before_build(self):
        env = dict(PATH=os.defpath, RUMO_AUTH0_DOMAIN=self.domain, RUMO_API_ORIGIN=self.api,
                   RUMO_FRONTEND_ORIGIN=self.front, RUMO_AUTH0_TOKEN_FILE=str(ROOT/"cmd"/"token"))
        result = subprocess.run([ROOT/"build-production.sh","--bootstrap"],env=env,text=True,capture_output=True)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("fora do projeto",result.stderr)

    def test_conflicting_flags(self):
        result = subprocess.run([ROOT/"deploy-production.sh","--health-only","--bootstrap"], capture_output=True)
        self.assertNotEqual(result.returncode, 0)


if __name__ == "__main__":
    unittest.main()
