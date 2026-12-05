"""Send the contract cases to a running v1 server and save each response as a fixture.

Used only by record_v1_fixtures.sh. The cases run in the order below, because
later cases depend on data pushed by earlier ones: reads of the seed state come
first, then the webhook calls that add themes, sector performance and one new
article, then the reads of that data.

Each fixture is <out dir>/<case>.json:
  {"case", "request": {"method", "path", "body"}, "response": {"status", "headers", "body"}}
"path" is the exact request target sent (query string percent-encoded). Only the
headers listed in HEADERS_OF_INTEREST are kept; Date and Server change per run.

Usage: python record_v1_fixtures.py <base url> <out dir>
"""

import json
import sys
from pathlib import Path
from urllib.parse import urlencode

import httpx

# Every request carries this Host header, so redirect Location headers do not
# depend on the random port the recording server listens on.
HOST = "localhost:8000"
HEADERS_OF_INTEREST = ("content-type", "location", "allow")
# The frozen instant is 2026-06-22T03:00:00Z (v1_frozen_server.py).
SEED_NEWS_001_PUBLISHED_AT = "2026-06-21T21:00:00Z"

CATEGORIES = {
    "interest-rates": "ดอกเบี้ยโลก",
    "energy": "พลังงาน",
    "thai-stocks": "หุ้นไทย",
    "technology": "เทคโนโลยี",
    "global-markets": "ตลาดโลก",
}

THEME_ACTIVE = {
    "theme_id": "theme-fed-energy",
    "name": "ดอกเบี้ยเฟดกับราคาพลังงาน",
    "description": "สัญญาณลดดอกเบี้ยของเฟดและการขยายเวลาลดกำลังการผลิตของโอเปกพลัส",
    "overall_sentiment": "bullish",
    "article_count": 2,
    "last_article_at": "2026-06-22T00:00:00Z",
    "created_at": "2026-06-21T22:00:00Z",
    "constituent_article_ids": ["news-001", "news-002"],
}

THEME_ARCHIVED = {
    "theme_id": "theme-old-infrastructure",
    "name": "งบลงทุนโครงสร้างพื้นฐาน",
    "description": "ธีมเก่าที่ไม่มีข่าวใหม่เกิน 48 ชั่วโมง",
    "overall_sentiment": "neutral",
    "article_count": 1,
    "last_article_at": "2026-06-19T03:00:00Z",
    "created_at": "2026-06-18T03:00:00Z",
    "constituent_article_ids": ["news-003"],
}

SECTOR_PERFORMANCE = [
    {
        "sector_name": "พลังงาน",
        "change_pct": 1.25,
        "direction": "positive",
        "top_article_id": "news-002",
        "updated_at": "2026-06-22T02:45:00Z",
    },
    {
        "sector_name": "ธนาคาร",
        "change_pct": -0.4,
        "direction": "negative",
        "top_article_id": None,
        "updated_at": "2026-06-22T02:45:00Z",
    },
    {
        "sector_name": "เทคโนโลยี",
        "change_pct": 0.0,
        "direction": "neutral",
        "top_article_id": "news-004",
        "updated_at": "2026-06-22T02:45:00Z",
    },
]

NEW_ARTICLE = {
    "headline": "ธปท. คงดอกเบี้ยนโยบายที่ 2.00%",
    "source": "Bangkok Post",
    "source_url": "https://www.bangkokpost.com/business/fixture-bot-holds-rate",
    "published_at": "2026-06-21T16:00:00+07:00",
    "category": "ดอกเบี้ยโลก",
    "content": "คณะกรรมการนโยบายการเงินมีมติคงอัตราดอกเบี้ยนโยบายไว้ที่ร้อยละ 2.00 ต่อปี",
    "summary": "กนง. คงดอกเบี้ยตามคาด",
    "featured": False,
}


def analysis_for(news_id: str, summary: str, sentiment: str) -> dict:
    return {
        "news_id": news_id,
        "summary": summary,
        "affected_sectors": ["ธนาคาร"],
        "affected_stocks": ["KBANK", "SCB"],
        "sentiment": sentiment,
        "analysis_at": "2026-06-22T02:30:00Z",
    }


class Recorder:
    def __init__(self, client: httpx.Client, out_dir: Path) -> None:
        self.client = client
        self.out_dir = out_dir
        self.count = 0

    def record(self, case: str, method: str, path: str, body=None, query=None) -> dict:
        if query is not None:
            path = f"{path}?{urlencode(query)}"
        content = None
        headers = {"Host": HOST}
        if body is not None:
            content = json.dumps(body, ensure_ascii=False).encode()
            headers["Content-Type"] = "application/json"
        resp = self.client.request(method, path, content=content, headers=headers)

        raw = resp.content
        if not raw:
            resp_body = None
        elif resp.headers.get("content-type", "").startswith("application/json"):
            resp_body = json.loads(raw)
        else:
            sys.exit(f"{case}: unexpected non-JSON body ({resp.headers.get('content-type')!r})")

        fixture = {
            "case": case,
            "request": {"method": method, "path": path, "body": body},
            "response": {
                "status": resp.status_code,
                "headers": {h: resp.headers[h] for h in HEADERS_OF_INTEREST if h in resp.headers},
                "body": resp_body,
            },
        }
        target = self.out_dir / f"{case}.json"
        if target.exists():
            sys.exit(f"duplicate case name: {case}")
        target.write_text(json.dumps(fixture, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        self.count += 1
        return fixture


def expect(fixture: dict, status: int) -> dict:
    got = fixture["response"]["status"]
    if got != status:
        sys.exit(f"{fixture['case']}: v1 answered {got}, the recorder expected {status}")
    return fixture["response"]["body"]


def expect_outcome(body: dict, case: str, status: str, event_id: str | None = None) -> None:
    """Webhooks answer 200 for several outcomes; the case name must match the outcome v1 reports."""
    if body.get("status") != status or (event_id is not None and body.get("event_id") != event_id):
        sys.exit(f"{case}: v1 answered {body!r}, the recorder expected status {status!r} event_id {event_id!r}")


def run(r: Recorder) -> None:
    # --- Seed state (v1 seeds news, the daily brief and the market snapshot) ---
    expect(r.record("root", "GET", "/"), 200)
    expect(r.record("health", "GET", "/health"), 200)
    expect(r.record("health-trailing-slash", "GET", "/health/"), 307)
    expect(r.record("news-list-default", "GET", "/news/"), 200)
    for slug, category in CATEGORIES.items():
        expect(r.record(f"news-list-category-{slug}", "GET", "/news/", query={"category": category}), 200)
    expect(r.record("news-list-limit-1", "GET", "/news/", query={"limit": "1"}), 200)
    expect(r.record("news-list-limit-0", "GET", "/news/", query={"limit": "0"}), 422)
    expect(r.record("news-list-limit-51", "GET", "/news/", query={"limit": "51"}), 422)
    # D-062 cases: the README states their outcome as v1 fact, so a change must stop the run.
    expect(r.record("news-list-limit-abc", "GET", "/news/", query={"limit": "abc"}), 422)
    expect(r.record("news-list-category-empty", "GET", "/news/", query={"category": ""}), 422)
    expect(r.record("news-list-category-invalid", "GET", "/news/", query={"category": "invalid"}), 422)
    expect(r.record("news-categories", "GET", "/news/categories"), 200)
    seed_item = expect(r.record("news-item-seed", "GET", "/news/news-001"), 200)
    # v1 seeds news-001 at "now - 6 h"; any other value means the clock was not frozen.
    if seed_item["published_at"] != SEED_NEWS_001_PUBLISHED_AT:
        sys.exit(f"clock not frozen: news-001 published_at = {seed_item['published_at']}")
    expect(r.record("news-item-not-found", "GET", "/news/does-not-exist"), 404)
    expect(r.record("news-no-slash-redirect", "GET", "/news"), 307)
    expect(r.record("daily-brief", "GET", "/daily-brief/"), 200)
    expect(r.record("daily-brief-no-slash-redirect", "GET", "/daily-brief"), 307)
    expect(r.record("trends-no-slash-redirect", "GET", "/trends"), 307)
    expect(r.record("trends-list-empty", "GET", "/trends/"), 200)
    expect(r.record("market-snapshot", "GET", "/market/snapshot"), 200)
    expect(r.record("market-sectors-empty", "GET", "/market/sectors"), 200)
    expect(r.record("market-overview", "GET", "/market/overview"), 200)
    expect(r.record("market-ticker", "GET", "/market/ticker"), 200)
    expect(r.record("market-indices", "GET", "/market/indices"), 200)
    expect(r.record("not-found-path", "GET", "/no-such-path"), 404)
    expect(r.record("method-not-allowed", "POST", "/health"), 405)

    # --- Themes and sector performance, pushed through v1's own webhooks (D-081) ---
    body = expect(r.record("webhook-themes-active-created", "POST", "/webhooks/themes", body=THEME_ACTIVE), 200)
    expect_outcome(body, "webhook-themes-active-created", "created")
    body = expect(r.record("webhook-themes-archived-created", "POST", "/webhooks/themes", body=THEME_ARCHIVED), 200)
    expect_outcome(body, "webhook-themes-archived-created", "created")
    expect(r.record("trends-list", "GET", "/trends/"), 200)
    expect(r.record("trends-item-active", "GET", f"/trends/{THEME_ACTIVE['theme_id']}"), 200)
    expect(r.record("trends-item-archived", "GET", f"/trends/{THEME_ARCHIVED['theme_id']}"), 410)
    expect(r.record("trends-item-unknown", "GET", "/trends/unknown"), 404)
    expect(
        r.record("webhook-sector-performance", "POST", "/webhooks/sector-performance", body=SECTOR_PERFORMANCE), 200
    )
    expect(r.record("market-sectors", "GET", "/market/sectors"), 200)

    # --- News ingest: one new article without analysis (the pending case) ---
    created = expect(r.record("webhook-news-ingest-created", "POST", "/webhooks/news-ingest", body=NEW_ARTICLE), 200)
    expect_outcome(created, "webhook-news-ingest-created", "created")
    new_id = created["event_id"]
    pending = expect(r.record("news-item-pending", "GET", f"/news/{new_id}"), 200)
    if pending["ai_analysis"] is not None:
        sys.exit("news-item-pending: the new article already has an analysis")
    dup_url = {**NEW_ARTICLE, "headline": "หัวข้อใหม่ แต่ URL เดิม", "content": "เนื้อหาใหม่ที่ไม่ซ้ำ"}
    body = expect(r.record("webhook-news-ingest-duplicate-url", "POST", "/webhooks/news-ingest", body=dup_url), 200)
    expect_outcome(body, "webhook-news-ingest-duplicate-url", "duplicate", new_id)
    dup_content = {
        **NEW_ARTICLE,
        "source_url": "https://www.example.com/fixture-same-content-as-news-001",
        "content": seed_item["content"],
    }
    body = expect(
        r.record("webhook-news-ingest-duplicate-content", "POST", "/webhooks/news-ingest", body=dup_content), 200
    )
    expect_outcome(body, "webhook-news-ingest-duplicate-content", "duplicate", "news-001")
    missing = {k: v for k, v in NEW_ARTICLE.items() if k != "headline"}
    missing["source_url"] = "https://www.example.com/fixture-missing-headline"
    expect(r.record("webhook-news-ingest-missing-field", "POST", "/webhooks/news-ingest", body=missing), 422)
    bad_url = {**NEW_ARTICLE, "source_url": "ftp://www.example.com/fixture-bad-url"}
    expect(r.record("webhook-news-ingest-bad-url", "POST", "/webhooks/news-ingest", body=bad_url), 422)

    # --- AI analysis: attach to the new article, read it back, then update ---
    attach = analysis_for(new_id, "ดอกเบี้ยคงที่ หนุนส่วนต่างดอกเบี้ยของธนาคาร", "neutral")
    body = expect(r.record("webhook-ai-analysis-attached", "POST", "/webhooks/ai-analysis", body=attach), 200)
    expect_outcome(body, "webhook-ai-analysis-attached", "attached")
    expect(r.record("news-item-attached", "GET", f"/news/{new_id}"), 200)
    update = analysis_for(new_id, "ปรับมุมมอง: ธนาคารได้ประโยชน์จากดอกเบี้ยทรงตัว", "bullish")
    body = expect(r.record("webhook-ai-analysis-updated", "POST", "/webhooks/ai-analysis", body=update), 200)
    expect_outcome(body, "webhook-ai-analysis-updated", "updated")
    unknown = analysis_for("does-not-exist", "ไม่มีข่าวนี้", "neutral")
    expect(r.record("webhook-ai-analysis-not-found", "POST", "/webhooks/ai-analysis", body=unknown), 404)
    bad_sentiment = analysis_for(new_id, "ค่า sentiment ไม่ถูกต้อง", "very-bullish")
    expect(r.record("webhook-ai-analysis-bad-sentiment", "POST", "/webhooks/ai-analysis", body=bad_sentiment), 422)


def main() -> None:
    if len(sys.argv) != 3:
        sys.exit("usage: record_v1_fixtures.py <base url> <out dir>")
    base_url, out_dir = sys.argv[1], Path(sys.argv[2])
    with httpx.Client(base_url=base_url, follow_redirects=False, timeout=10.0, trust_env=False) as client:
        r = Recorder(client, out_dir)
        run(r)
    print(f"recorded {r.count} fixtures")


if __name__ == "__main__":
    main()
