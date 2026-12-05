import os
from contextlib import asynccontextmanager

from dotenv import load_dotenv

# Load backend/.env before importing routers — some read env vars at import time.
load_dotenv()

from fastapi import FastAPI  # noqa: E402
from fastapi.middleware.cors import CORSMiddleware
from app.routers import daily_brief, news, market, trends, webhooks
from app.services.daily_brief_store import daily_brief_store
from app.services.market_snapshot_store import market_snapshot_store
from app.services.mock_data import DAILY_BRIEF_DATA, MARKET_SNAPSHOT_DATA


def parse_allowed_origins(raw: str | None) -> list[str]:
    """Parse the comma-separated ALLOWED_ORIGINS env var; fall back to the local frontend."""
    origins = [o.strip() for o in (raw or "").split(",") if o.strip()]
    return origins or ["http://localhost:3000"]


@asynccontextmanager
async def lifespan(app: FastAPI):
    daily_brief_store.upsert(DAILY_BRIEF_DATA)
    market_snapshot_store.set(MARKET_SNAPSHOT_DATA)
    yield


app = FastAPI(
    lifespan=lifespan,
    title="ASK API",
    description="ASK (Aware Signals & Knowledge) — From news to understanding. AI financial research companion for Thai retail investors.",
    version="1.0.0",
)

app.add_middleware(
    CORSMiddleware,
    allow_origins=parse_allowed_origins(os.getenv("ALLOWED_ORIGINS")),
    allow_credentials=True,
    allow_methods=["*"],
    allow_headers=["*"],
)

app.include_router(news.router)
app.include_router(market.router)
app.include_router(trends.router)
app.include_router(webhooks.router)
app.include_router(daily_brief.router)


@app.get("/")
async def root():
    return {"service": "ASK API", "version": "1.0.0", "status": "ok"}


@app.get("/health")
async def health():
    return {"status": "healthy"}
