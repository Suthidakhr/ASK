"""Run the unmodified v1 FastAPI app with "now" frozen, for recording contract fixtures.

Used only by record_v1_fixtures.sh. Everything that makes the run reproducible is
applied here, from the outside, before v1 is imported; no v1 file is changed:

* freezegun freezes the wall clock at FROZEN_AT for the whole process. v1 builds
  its seed timestamps at import time, so the freeze must start before the import.
  No tz_offset: freezegun 1.5.5 adds it to aware now(tz) results too, which would
  shift every seed timestamp. Naive local time (datetime.now(), date.today())
  therefore reads as UTC. real_asyncio=True keeps the event loop on real
  monotonic time so the server still schedules its own work.
* uuid.uuid4 is replaced by a seeded generator, so ids of articles created
  through the webhooks are the same on every run (still valid UUIDv4 values).
* Environment variables v1 reads are set explicitly, so a stray .env file cannot
  change the recording (python-dotenv never overrides variables already set).

Usage: python v1_frozen_server.py <v1 backend dir> <port>
"""

import os
import random
import sys
import uuid

FROZEN_AT = "2026-06-22T03:00:00Z"
UUID_SEED = "ask-v1-contract-fixtures"


def _seeded_uuid4_factory():
    rng = random.Random(UUID_SEED)

    def seeded_uuid4() -> uuid.UUID:
        return uuid.UUID(int=rng.getrandbits(128), version=4)

    return seeded_uuid4


def main() -> None:
    if len(sys.argv) != 3:
        sys.exit("usage: v1_frozen_server.py <v1 backend dir> <port>")
    app_dir, port = sys.argv[1], int(sys.argv[2])

    os.environ["ALLOWED_ORIGINS"] = "http://localhost:3000"
    os.environ["NEWS_RETENTION_DAYS"] = "7"

    uuid.uuid4 = _seeded_uuid4_factory()

    from freezegun import freeze_time

    freeze_time(FROZEN_AT, real_asyncio=True).start()

    import uvicorn

    uvicorn.run("app.main:app", app_dir=app_dir, host="127.0.0.1", port=port, log_level="warning")


if __name__ == "__main__":
    main()
