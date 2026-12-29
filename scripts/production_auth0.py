"""Provision the Auth0 web client on the production host, outside the image build."""
import fcntl
import http.client
import json
import os
from pathlib import Path
import re
import stat
import subprocess
import sys
from urllib.parse import quote, urlencode

ROOT = Path(__file__).resolve().parents[1]
ADMIN = ROOT.parent / "bd" / "create-first-admin.sh"
CLIENT_NAME = "Rumo Insights - Production"


class SetupError(Exception):
    pass


def require(condition, message):
    if not condition:
        raise SetupError(message)


def required(name):
    value = os.environ.get(name, "")
    require(value and value.strip() == value, f"Confira {name}.")
    return value


def protected_file(path, owner):
    info = path.lstat()
    require(stat.S_ISREG(info.st_mode) and info.st_uid == owner and not info.st_mode & 0o077 and info.st_size,
            f"Confira o proprietário, conteúdo e permissões de {path}.")


def request(domain, method, path, token, body=None):
    # No redirects. The Management API token must never leave the selected tenant.
    conn = http.client.HTTPSConnection(domain, timeout=20)
    try:
        headers = {"Authorization": "Bearer " + token, "Content-Type": "application/json"}
        conn.request(method, "/api/v2/" + path, json.dumps(body) if body is not None else None, headers)
        response = conn.getresponse()
        require(response.status in (200, 201, 204),
                f"Auth0 respondeu HTTP {response.status} em {method} {path.split('/')[0].split('?')[0]}. "
                "Confira o token e as permissões antes de repetir.")
        if response.status == 204:
            return {}
        data = json.load(response)
        require(isinstance(data, dict), "Resposta inesperada da Management API.")
        return data
    finally:
        conn.close()


def check_identity(call, connection, subject, email):
    record = call("GET", "users/" + quote(subject, safe="") +
                  "?fields=user_id,email,email_verified,blocked,identities&include_fields=true")
    require(record.get("user_id") == subject and record.get("email_verified") is True
            and record.get("email", "").casefold() == email.casefold() and not record.get("blocked"),
            "O sub deve corresponder a uma conta ativa com o e-mail confirmado no Auth0.")
    database = call("GET", f"connections/{connection}?fields=id,name,strategy&include_fields=true")
    require(database.get("id") == connection and database.get("strategy") == "auth0" and database.get("name")
            and any(item.get("connection") == database["name"] and item.get("provider") == "auth0"
                    for item in record.get("identities", [])),
            "A identidade não pertence à conexão de banco de usuários indicada.")


def check_clients(call, callback):
    page = seen = 0
    while True:
        params = urlencode(dict(fields="client_id,name,callbacks", include_fields="true",
                                page=page, per_page=100, include_totals="true"))
        result = call("GET", "clients?" + params)
        rows = result.get("clients")
        require(isinstance(rows, list) and isinstance(result.get("total"), int)
                and result.get("start") == seen, "Paginação inesperada na lista de aplicações do Auth0.")
        for client in rows:
            require(client.get("name") != CLIENT_NAME and callback not in (client.get("callbacks") or []),
                    "Já existe um cliente com esse nome ou callback. Restaure os arquivos originais "
                    "ou use a configuração OIDC manual.")
        seen += len(rows)
        if seen >= result["total"]:
            return
        require(rows, "Lista incompleta de aplicações do Auth0.")
        page += 1


def run_admin(mode):
    subprocess.run([ADMIN, "--production", mode], stdin=subprocess.DEVNULL,
                   stdout=subprocess.DEVNULL, check=True)


def save(path, data, uid=None):
    with path.open("x", encoding="utf-8") as stream:
        stream.write(data)
        stream.flush()
        if uid is not None:
            os.fchmod(stream.fileno(), 0o400)
            os.fchown(stream.fileno(), uid, uid)
        os.fsync(stream.fileno())


def provision(directory, domain, api, frontend):
    settings = directory / "client.json"
    secret = directory / "oidc-client-secret"
    done = directory / "complete"
    callback = api + "/auth/callback"
    config = {"domain": domain, "callback": callback, "frontend": frontend}
    existing = settings.exists()
    if existing:
        protected_file(settings, 0)
        protected_file(secret, 65532)
        saved = json.loads(settings.read_text())
        require(all(saved.get(k) == v for k, v in config.items()),
                "Domínio ou origens divergem do cliente já provisionado.")
        client_id = saved["client_id"]
        require(re.fullmatch(r"[a-zA-Z0-9_-]+", client_id), "ID de cliente inválido no arquivo local.")
        for env, key in (("RUMO_AUTH0_CONNECTION_ID", "connection"), ("RUMO_FIRST_ADMIN_SUB", "sub"),
                         ("RUMO_FIRST_ADMIN_EMAIL", "email")):
            require(not os.environ.get(env) or os.environ[env] == saved[key],
                    f"{env} diverge da primeira instalação. A automação não troca a conta ou a conexão.")
        if done.exists():
            protected_file(done, 0)
            require(done.read_text() == client_id, "Marcador de conclusão incompatível.")
            return client_id
    else:
        require(not secret.exists() and not done.exists(), "Instalação incompleta. Restaure os arquivos do cliente.")

    subject = required("RUMO_FIRST_ADMIN_SUB")
    email = required("RUMO_FIRST_ADMIN_EMAIL")
    connection = required("RUMO_AUTH0_CONNECTION_ID")
    require(re.fullmatch(r"con_[a-zA-Z0-9_-]+", connection), "Informe o ID con_... da conexão Auth0.")
    require(subject.startswith("auth0|"), "Informe o User ID completo da conta de banco do Auth0.")
    required("RUMO_FIRST_ADMIN_NAME")
    token_path = Path(required("RUMO_AUTH0_TOKEN_FILE"))
    require(token_path.is_absolute() and ROOT.parent not in token_path.resolve().parents,
            "Guarde o token fora dos repositórios, em caminho absoluto.")
    protected_file(token_path, 0)
    token = token_path.read_text().strip()
    require(token and token.isascii() and not any(c.isspace() for c in token), "Token administrativo inválido.")

    def call(method, path, body=None):
        return request(domain, method, path, token, body)

    run_admin("--check-first-admin")
    check_identity(call, connection, subject, email)
    if not existing:
        check_clients(call, callback)
        # Persist intent first. A lost POST response cannot be retried blindly.
        pending = directory / "creating"
        require(not pending.exists(), "Criação anterior sem confirmação. Confira a aplicação no Auth0 e o README.")
        save(pending, callback)
        result = call("POST", "clients", {
            "name": CLIENT_NAME, "app_type": "regular_web", "oidc_conformant": True,
            "callbacks": [callback], "grant_types": ["authorization_code"],
            "token_endpoint_auth_method": "client_secret_basic", "jwt_configuration": {"alg": "RS256"},
        })
        client_id = result.get("client_id", "")
        require(re.fullmatch(r"[a-zA-Z0-9_-]+", client_id) and result.get("client_secret")
                and result.get("callbacks") == [callback], "Confira a aplicação criada no Auth0 antes de prosseguir.")
        save(secret, result["client_secret"], 65532)
        config.update(client_id=client_id, connection=connection, sub=subject, email=email)
        save(settings, json.dumps(config))
        pending.unlink()
    call("PATCH", f"connections/{connection}/clients", [{"client_id": client_id, "status": True}])
    run_admin("--ensure-first-admin")
    save(done, client_id)
    return client_id


def main():
    require(os.geteuid() == 0, "Execute a preparação no host de produção como root.")
    os.umask(0o077)
    domain = required("RUMO_AUTH0_DOMAIN")
    require(re.fullmatch(r"(?:[a-z0-9][a-z0-9-]*\.)+auth0\.com", domain)
            and required("RUMO_OIDC_ISSUER") == f"https://{domain}/", "Use o domínio padrão do tenant Auth0.")
    directory = Path(required("RUMO_AUTH0_DIR"))
    require(directory.is_absolute() and ROOT.parent not in directory.resolve().parents,
            "Use um diretório absoluto de configuração fora dos repositórios.")
    directory.mkdir(mode=0o700, parents=True, exist_ok=True)
    info = directory.lstat()
    require(stat.S_ISDIR(info.st_mode) and info.st_uid == 0 and not info.st_mode & 0o077,
            "O diretório de configuração deve pertencer ao root e ter modo 0700.")
    with (directory / "lock").open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        print(provision(directory, domain, required("RUMO_API_ORIGIN"), required("RUMO_FRONTEND_ORIGIN")))


if __name__ == "__main__":
    try:
        main()
    except SetupError as exc:
        sys.exit(f"Erro: {exc}")
    except subprocess.CalledProcessError:
        sys.exit("Erro: falha no assistente do banco. Verifique as migrações e o administrador.")
    except (OSError, ValueError, KeyError, TypeError, AttributeError, http.client.HTTPException) as exc:
        sys.exit(f"Erro na preparação do Auth0 ({type(exc).__name__}). Confira os arquivos, a rede e o estado do cliente.")
