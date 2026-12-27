"""Exercise an isolated Compose project; delete only this test's own volumes."""

import base64
import importlib.util
import json
import os
import shutil
import socket
import subprocess
import tempfile
import time
import urllib.error
import urllib.request
import uuid
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]


def port():
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return str(sock.getsockname()[1])


def eventually(check, timeout=90):
    deadline = time.monotonic() + timeout
    while True:
        try:
            result = check()
            if result:
                return result
        except (OSError, ValueError, AssertionError):
            pass
        if time.monotonic() >= deadline:
            raise RuntimeError("deployment condition did not become ready")
        time.sleep(1)


def main():
    compose = ["docker", "compose"]
    if shutil.which("docker-compose"):
        compose = ["docker-compose"]
    project = "aios-test-" + uuid.uuid4().hex[:12]
    (ROOT / ".cache").mkdir(exist_ok=True)
    with tempfile.TemporaryDirectory(prefix=project, dir=ROOT / ".cache") as temp:
        directory = Path(temp) / "secrets"
        spec = importlib.util.spec_from_file_location(
            "init_secrets", ROOT / "deployments/init-secrets.py"
        )
        module = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(module)
        module.initialize(directory)
        env = dict(
            os.environ,
            AIOS_SECRETS_DIR=str(directory),
            AIOS_WEB_PORT=port(),
            AIOS_PROMETHEUS_PORT=port(),
            AIOS_GRAFANA_PORT=port(),
        )
        command = compose + [
            "-p",
            project,
            "-f",
            str(ROOT / "deployments/compose.yml"),
            "--profile",
            "durable",
            "--profile",
            "monitoring",
        ]

        def run(*args, stdin=None, timeout=180):
            result = subprocess.run(
                command + list(args),
                env=env,
                cwd=ROOT,
                input=stdin,
                capture_output=True,
                check=False,
                timeout=timeout,
            )
            if result.returncode:
                # Redact mounted values before exposing diagnostic output.
                diagnostic = result.stderr.decode(errors="replace")
                for secret in directory.iterdir():
                    diagnostic = diagnostic.replace(
                        secret.read_text().strip(), "[redacted]"
                    )
                raise RuntimeError(f"Compose {args[0]} failed: {diagnostic[-3000:]}")
            return result.stdout

        token = (directory / "operator_token").read_text().strip()
        metrics = (directory / "metrics_token").read_text().strip()
        password = (directory / "grafana_admin_password").read_text().strip()
        opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))

        def request(path, credential=None, data=None, service="WEB", headers=None):
            url = f"http://127.0.0.1:{env['AIOS_' + service + '_PORT']}" + path
            header = dict(headers or {})
            if credential:
                header["Authorization"] = "Bearer " + credential
            if data is not None:
                header["Content-Type"] = "application/json"
            req = urllib.request.Request(
                url,
                data=json.dumps(data).encode() if data is not None else None,
                headers=header,
            )
            try:
                with opener.open(req, timeout=5) as response:
                    return response.status, response.read()
            except urllib.error.HTTPError as error:
                return error.code, error.read()

        def json_get(path, **kwargs):
            status, body = request(path, **kwargs)
            assert status == 200
            return json.loads(body)

        def status(run_id):
            return json.loads(
                run("run", "--rm", "--no-deps", "collab", "--status", run_id)
            )

        try:
            run(
                "up", "-d", "--no-build", "--wait", "--wait-timeout", "120", timeout=300
            )
            assert request("/healthz")[0] == 200
            assert request("/api/state")[0] == 401
            assert request("/api/state", metrics)[0] == 401
            assert request("/metrics", token)[0] == 401
            assert request("/metrics", metrics, headers={"Host": "aios:7400"})[0] == 200
            assert request("/api/state", token, headers={"Host": "aios:7400"})[0] == 403
            assert (
                request(
                    "/api/state", token, headers={"Origin": "https://untrusted.example"}
                )[0]
                == 403
            )
            code, body = request(
                "/api/runs",
                token,
                {"name": "container-smoke", "kind": "mock", "priority": 3},
            )
            assert code == 201
            run_id = json.loads(body)["run_id"]
            assert (
                request(f"/api/runs/{run_id}/control", token, {"action": "start"})[0]
                == 200
            )
            eventually(
                lambda: any(
                    r["state"] == "Completed"
                    for r in json_get("/api/state", credential=token)["runs"]
                )
            )
            print(
                "PASS: browser authority, separate credentials, health and runtime execution",
                flush=True,
            )

            def scraped():
                result = json_get(
                    "/api/v1/query?query=up%7Bjob%3D%22aios%22%7D", service="PROMETHEUS"
                )
                return any(row["value"][1] == "1" for row in result["data"]["result"])

            eventually(scraped)
            basic = "Basic " + base64.b64encode(("admin:" + password).encode()).decode()
            dashboard = eventually(
                lambda: json_get(
                    "/api/dashboards/uid/aios-runtime",
                    service="GRAFANA",
                    headers={"Authorization": basic},
                )
            )
            assert len(dashboard["dashboard"]["panels"]) == 9
            assert dashboard["meta"]["provisioned"]
            source = json_get(
                "/api/datasources/uid/aios-prometheus",
                service="GRAFANA",
                headers={"Authorization": basic},
            )
            assert source["url"] == "http://prometheus:9090"
            assert request("/api/datasources", service="GRAFANA")[0] == 401
            print(
                "PASS: live Prometheus scrape and authenticated Grafana provisioning",
                flush=True,
            )

            root = (
                run("run", "--rm", "--no-deps", "collab", "--create-values", "2,3,4")
                .decode()
                .strip()
            )
            eventually(lambda: status(root)["Root"]["State"] == "Completed")
            report = status(root)
            assert report["Root"]["Checkpoint"]["sum"] == 29
            assert len(report["Members"]) == 4
            run("stop", "collab")
            dump = run(
                "exec", "-T", "postgres", "pg_dump", "-U", "aios", "-d", "aios", "-Fc"
            )
            assert dump.startswith(b"PGDMP")
            run("exec", "-T", "postgres", "createdb", "-U", "aios", "aios_restore")
            run(
                "exec",
                "-T",
                "postgres",
                "pg_restore",
                "-U",
                "aios",
                "-d",
                "aios_restore",
                "--exit-on-error",
                stdin=dump,
            )
            original = run(
                "exec",
                "-T",
                "postgres",
                "pg_dump",
                "-U",
                "aios",
                "-d",
                "aios",
                "--data-only",
                "--inserts",
            )
            restored = run(
                "exec",
                "-T",
                "postgres",
                "pg_dump",
                "-U",
                "aios",
                "-d",
                "aios_restore",
                "--data-only",
                "--inserts",
            )
            # pg_dump adds randomized restriction markers: compare actual rows.
            rows = lambda data: sorted(
                line for line in data.splitlines() if line.startswith(b"INSERT INTO")
            )
            assert rows(original) and rows(original) == rows(restored)
            run(
                "up",
                "-d",
                "--no-build",
                "--force-recreate",
                "--wait",
                "postgres",
                "collab",
                "aios",
            )
            assert status(root)["Root"]["Checkpoint"]["sum"] == 29
            assert json_get("/api/state", credential=token)["runs"] == []
            print(
                "PASS: durable workflow survives recreation, backup restores all rows, console resets",
                flush=True,
            )
        finally:
            # project is generated above and never accepted from user/environment.
            run("down", "--volumes", "--remove-orphans")


if __name__ == "__main__":
    main()
