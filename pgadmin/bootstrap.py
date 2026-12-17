#!/usr/bin/env python3
"""Prepare project-aware server metadata, then run the official image entrypoint."""
import json
import os
from pathlib import Path


def main():
    # Connection metadata is public configuration; no database password is stored.
    servers = {
        "Servers": {
            "1": {
                "Name": os.environ.get("PGADMIN_PROJECT_NAME", "Project PostgreSQL"),
                "Group": "Project databases",
                "Host": "postgres",
                "Port": 5432,
                "MaintenanceDB": os.environ.get("PGADMIN_POSTGRES_DB", "go_api"),
                "Username": os.environ.get("PGADMIN_POSTGRES_USER", "postgres"),
                "SSLMode": "prefer",
            }
        }
    }
    target = Path(os.environ["PGADMIN_SERVER_JSON_FILE"])
    target.write_text(json.dumps(servers, ensure_ascii=False), encoding="utf-8")
    target.chmod(0o644)
    os.execv("/entrypoint.sh", ["/entrypoint.sh"])


if __name__ == "__main__":
    main()
