from contextlib import asynccontextmanager

from fastapi import FastAPI
from fastapi.middleware.cors import CORSMiddleware
from app.routers import daily_brief, news, market, trends, webhooks
from app.services.daily_brief_store import daily_brief_store
from app.services.market_snapshot_store import market_snapshot_store
from app.services.mock_data import DAILY_BRIEF_DATA, MARKET_SNAPSHOT_DATA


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
    allow_origins=["http://localhost:3000"],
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
