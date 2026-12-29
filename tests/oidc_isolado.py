"""Cria um PostgreSQL exclusivo para a suíte OIDC e para o aceite no navegador."""
import subprocess
import time
from contextlib import contextmanager
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]


@contextmanager
def isolated_api(*ports):
    bd = ROOT.parent / "bd"
    published = [opt for port in ports for opt in ("-p", f"127.0.0.1:{port}:{port}")]
    network = [] if ports else ["--network", "none"]
    db = subprocess.check_output([
        "docker", "run", "--rm", "-d", *network, *published, "--tmpfs", "/var/lib/postgresql",
        "-e", "POSTGRES_USER=rumo_dev", "-e", "POSTGRES_DB=rumo", "-e", "POSTGRES_HOST_AUTH_METHOD=trust",
        "-v", str(bd/"migrate.sh")+":/migrate.sh:ro", "-v", str(bd/"migrations")+":/migrations:ro",
        "postgres:19.0-trixie", "-c", "listen_addresses=127.0.0.1",
    ], text=True).strip()
    try:
        for _ in range(120):
            if subprocess.call(["docker", "exec", db, "pg_isready", "-q", "-h", "127.0.0.1", "-U", "rumo_dev", "-d", "rumo"]) == 0:
                break
            time.sleep(.5)
        else:
            raise RuntimeError("O banco temporário não iniciou.")
        subprocess.run(["docker", "exec", db, "sh", "/migrate.sh"], stdout=subprocess.DEVNULL, check=True)
        yield ["docker", "run", "--rm", "--network", "container:"+db,
               "-e", "PGHOST=127.0.0.1", "-e", "PGDATABASE=rumo", "-e", "PGUSER=rumo_dev", "-e", "PGSSLMODE=disable",
               "-v", str(ROOT/"cmd")+":/app/cmd:ro", "-v", "rumo-api-dev_go-build-cache:/root/.cache/go-build"]
    finally:
        subprocess.run(["docker", "stop", "-t", "2", db], stdout=subprocess.DEVNULL, check=True)


if __name__ == "__main__":
    with isolated_api() as cmd:
        subprocess.run([*cmd, "rumo-api-dev-api", "go", "test", "-count=1", "-timeout", "5m",
                        "-tags", "rumo_oidc_test", "./cmd/api"], check=True)
