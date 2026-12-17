#!/usr/bin/env python3
"""Create a published example round using an existing organizer's access token."""

import argparse
import getpass
import json
import os
import secrets
from datetime import datetime, timedelta, timezone
from urllib.error import URLError
from urllib.request import Request, urlopen


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--api", default="http://localhost:8000/api/v1")
    args = parser.parse_args()
    token = os.environ.get("PRESENTATION_ORGANIZER_TOKEN") or getpass.getpass("Organizer access token: ")
    token = token.removeprefix("Bearer ").strip()
    if not token:
        parser.error("an organizer access token is required")

    def post(path, payload=None):
        data = None if payload is None else json.dumps(payload).encode()
        request = Request(args.api.rstrip("/") + path, data=data, method="POST")
        request.add_header("Content-Type", "application/json")
        request.add_header("Authorization", f"Bearer {token}")
        with urlopen(request, timeout=15) as result:
            return json.load(result)["data"]

    now = datetime.now(timezone.utc).replace(microsecond=0)
    end_of_booking = now + timedelta(hours=1)
    start = now + timedelta(hours=2)
    suffix = secrets.token_hex(4)
    room = post("/presentation-rooms", {"name": f"Demo Room {suffix}", "location": "Building A"})
    round_ = post("/presentation-rounds", {
        "title": f"Presentation Demo {suffix}",
        "timezone": "Asia/Tehran",
        "booking_opens_at": (now - timedelta(minutes=5)).isoformat(),
        "booking_closes_at": end_of_booking.isoformat(),
        "cancellation_deadline": (now + timedelta(minutes=90)).isoformat(),
        "reschedule_deadline": (now + timedelta(minutes=90)).isoformat(),
    })
    path = "/presentation-rounds/" + round_["id"]
    slots = post(path + "/slots/generate", {
        "room_id": room["id"],
        "starts_at": start.isoformat(),
        "ends_at": (start + timedelta(minutes=45)).isoformat(),
        "duration_minutes": 15,
    })
    round_ = post(path + "/publish")
    print(json.dumps({"round_id": round_["id"], "slot_ids": [slot["id"] for slot in slots]}, indent=2))


if __name__ == "__main__":
    try:
        main()
    except (URLError, KeyError, ValueError) as error:
        raise SystemExit(f"Demo setup failed: {error}") from None
