"""Create local Compose credentials once, without printing their values."""

import argparse
import os
import secrets
from pathlib import Path


def initialize(directory: Path) -> None:
    # Refuse existing directories, including symlinks: never silently rotate a DB.
    directory.mkdir(mode=0o700, parents=True, exist_ok=False)
    password = secrets.token_hex(32)
    values = {
        "operator_token": secrets.token_hex(32),
        "metrics_token": secrets.token_hex(32),
        "postgres_password": password,
        "database_dsn": f"postgres://aios:{password}@postgres:5432/aios?sslmode=disable",
        "grafana_admin_password": secrets.token_hex(32),
    }
    for name, value in values.items():
        # Compose bind-mounts individual files. The private parent directory
        # protects host access; readable files support non-root container UIDs.
        fd = os.open(directory / name, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o444)
        with os.fdopen(fd, "w") as stream:
            stream.write(value + "\n")
        os.chmod(directory / name, 0o444)
    print("Created local credentials; keep the directory private and backed up.")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--directory", type=Path, default=Path(".local/secrets"))
    args = parser.parse_args()
    initialize(args.directory)
