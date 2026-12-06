# ASK v2 — Research: news sources (D-023) and market data provider (D-052)

**Date:** 2026-12-06 · **Status:** research input for the owner; nothing here is decided · **Related:** PRD OQ-1 / OQ-2, FR-N01–N04, D-023, D-052, D-057 → D-406, D-404, D-407, D-409, D-410

**Method.** Every feed URL marked "confirmed" was fetched on 2026-12-06 with a plain HTTP client (generic, non-browser User-Agent) and parsed: it returned RSS 2.0 with items. Cadence is estimated from the `pubDate` spread of the items in one snapshot (a Saturday/Sunday, so weekday volume is likely higher) and is approximate. Terms-of-use quotes come from the linked pages; where a site blocked automated access or has no terms page, that is stated. Sites that blocked automated clients (403/WAF) were **not** worked around. No accounts were created anywhere.

**Our intended use (the basis of every risk rating):** poll the feed every 30 min in market hours; store headline + the feed's own short summary + link back; never fetch or store full article text; show headline + summary + source name + link; derive a Claude analysis from headline + summary; non-commercial portfolio project.

> Important implementation note: several feeds (Prachachat, HoonSmart, The Standard, Thailand Business News) also carry the **full article** in `content:encoded`. The ingester must ignore `content:encoded` and use `description` only, or we would be storing full text we have no right to.

---

## 1. Recommendation at a glance

### 1.1 Recommended starter feeds (owner to choose; D-023)

Chosen for diversity of outlets and topics (owner input 2026-12-06: diverse, clearly categorised, concise), short factual summaries, and the lowest licensing risk we could find. Expected volume of the whole set ≈ 60–80 items/day, inside the ~100 articles/day budget assumed by D-409.

| # | Feed (confirmed URL) | Lang | Main category (FR-N03) | Per-item `<category>` tags (D-406) | Summary in feed | ToS risk | Why |
|---|---|---|---|---|---|---|---|
| 1 | Bangkok Post — Business · `https://www.bangkokpost.com/rss/data/business.xml` | EN | Macroeconomics / Thai Stocks (mixed) | No | Yes, ~1–2 sentences (avg ~220 chars) | **Low** | The only outlet that explicitly licenses RSS reuse as "headline + 100–150 char summary + link back" — exactly our use. |
| 2 | InfoQuest — ข่าวหุ้น (stocks) · `https://www.infoquest.co.th/stock/feed` | TH | Thai Stocks | Yes (ข่าวหุ้น, บริษัทจดทะเบียน, tickers) | Yes, factual wire-style (avg ~340 chars) | **Low–Medium** | Wire agency; explicit rule allows link + ≤200 chars without permission → truncate summary to 200 chars. |
| 3 | InfoQuest — ข่าวการเงิน (finance) · `https://www.infoquest.co.th/category/finance/feed` (redirects to `/finance/feed`) | TH | Macroeconomics (FX, rates, bonds, Fed) | Yes | Yes (avg ~320 chars) | **Low–Medium** | Same terms as #2; a different angle (rates/FX) from the same wire. |
| 4 | Prachachat Turakij — Finance · `https://www.prachachat.net/finance/feed` | TH | Macroeconomics / Global Markets (gold, bitcoin, economy) | Yes (Finance, Economic, ราคาทอง …) | Yes (avg ~350 chars) **+ full text in `content:encoded`** | **Medium** | Major Thai business paper; terms page could not be read (Cloudflare 403). |
| 5 | Kaohoon International · `https://www.kaohooninternational.com/feed` | EN | Thai Stocks (SET roundups) | Yes (Markets, SET Index, Stocks) | Yes, longer (avg ~500 chars) | **Medium** | English SET market coverage; no terms page found, only "© KAOHOON. All Rights Reserved." Also carries press releases. |
| 6 | HoonSmart · `https://www.hoonsmart.com/feed` | TH | Thai Stocks (listed companies, insurance) | Yes | Yes, short (avg ~175 chars) **+ full text in `content:encoded`** | **Medium** | Stock-focused Thai outlet with short summaries; terms page has no reuse clause. |
| 7 | Thailand Business News · `https://www.thailand-business-news.com/feed` | EN | Technology / Energy / Macro (mixed, some non-Thai items) | Yes (Banking, Economics, BOT, Generative AI …) | Yes (avg ~360 chars) **+ full text** | **Medium** | Fills the Technology/Energy gap; terms say "personal, non-commercial use only" and allow linking with a link to the source. |

**Category gaps:** no confirmed Thai feed is dedicated to **Global Markets**, **Technology** or **Energy**; these arrive mixed inside #1, #4, #7. Per-article categorisation (D-406) is therefore needed even for this starter set. Feeds #2–#7 carry `<category>` tags that can seed rule-based categorisation; Bangkok Post does not.

**Owner actions before production (cost nothing):** (a) optionally email the Bangkok Post webmaster (address on the republishing-policy page) as the policy invites; (b) decide whether to accept Medium-risk feeds for a non-commercial portfolio project, or start with #1–#3 only; (c) note Bangkok Post says "Content of the feeds can not be altered" — show headline/summary verbatim and label the Claude analysis as ours.

### 1.2 Market data (D-052)

**Recommendation: no provider yet** — keep `market.None()` and the D-407/D-112 default (legacy market endpoints 404 in production). Reason: every free option we found either does not cover SET, is "personal use only / no display" (EODHD, Twelve Data, Yahoo), or has unclear provenance. Legitimate public display of SET data goes through SET's own licensed products, which need a sign-up and have unpublished prices. If the owner wants a market widget later, the honest next step is to ask SET Information Services for a quote for a non-commercial display licence (owner action; sign-up/cost → ⏳ OWNER). See §3.

---

## 2. Task A — News sources (detail)

Legend — **Feed:** ✅ confirmed (fetched, valid RSS with items) · ❌ no feed found · ⚠️ unverified. Volume = items/hour in the sampled window (rough).

### 2.1 Thai-language business / stock news

| Source | Feed URL(s) | Topics / tags | Cadence (sample) | Summary | Terms of use (quote + link) | Risk |
|---|---|---|---|---|---|---|
| **InfoQuest** (สำนักข่าวอินโฟเควสท์, Dataxet) | ✅ `https://www.infoquest.co.th/feed` (all) · ✅ `https://www.infoquest.co.th/stock/feed` · ✅ `https://www.infoquest.co.th/category/finance/feed` | Per-item tags: ข่าวหุ้น, บริษัทจดทะเบียน, ข่าวการเงิน, อัตราแลกเปลี่ยน, ตราสารหนี้ …; `all` also has politics/world | all ≈3.5/h; stock ≈0.3/h; finance ≈0.2/h | Yes, factual lead paragraph | Guidance page: "Sharing the hyperlink together with displaying no more than 200 characters of the news content is allowed." (https://www.infoquest.co.th/?p=325183). Site terms 2.3: "ผู้ใช้บริการสามารถใช้ข้อมูลฯ เพียงเพื่อวัตถุประสงค์ส่วนตัวของผู้ใช้บริการและไม่ใช้ในเชิงพาณิชย์" (personal, non-commercial use only) (https://www.infoquest.co.th/terms) | Low–Medium (truncate to 200 chars) |
| **Prachachat Turakij** (ประชาชาติธุรกิจ, Matichon group) | ✅ `https://www.prachachat.net/feed` (all) · ✅ `https://www.prachachat.net/finance/feed` · ❌ `/economy/feed` returned no items | Tags: Finance, Economic, Real Estate, Tech, Politics, gold/bitcoin price tags | all ≈1.3/h; finance ≈0.5/h | Yes **+ full text in `content:encoded`** | Not verified: homepage and terms returned Cloudflare 403 to automated fetch; no terms page found by search | Medium |
| **Kaohoon** (ข่าวหุ้นธุรกิจ) | ✅ `https://www.kaohoon.com/feed` (= `/category/news/feed`) · ❌ `/category/news/stock/feed` (404) | Tags: ข่าว, Breaking News, ข่าวทั่วไป, ข่าวประชาสัมพันธ์ — main feed is general, not stock-only | ≈1.1/h | Yes (avg ~370 chars) | Only "© Copyright 2026 ข่าวหุ้นธุรกิจออนไลน์ All Rights Reserved." (footer, https://www.kaohoon.com/); no terms page found (only /privacypolicy) | Medium |
| **HoonSmart** | ✅ `https://www.hoonsmart.com/feed` (redirects to hoonsmart.com) | Tags: บริษัทจดทะเบียน, Insurance, Breaking News, ticker names | ≈0.4/h | Yes, short **+ full text** | Terms page has only "Copyright © 2021 Smart News Co., Ltd. All rights reserved." (https://hoonsmart.com/terms-of-use) | Medium |
| **The Standard — Wealth** | ✅ `https://thestandard.co/category/wealth/feed` (served as `text/html` content-type but valid RSS) · ⚠️ `https://thestandard.co/wealth/feed` returned RSS with 0 items | Tags: Business, Economic, Market, ก.ล.ต., ตลท. | ≈0.4/h | Truncated stub ending "[…] The post … appeared first on THE STANDARD." — needs cleanup **+ full text** | Only "© 2017- The Standard. All rights reserved." (https://thestandard.co/about/); no terms page found | Medium |
| **Thairath — Money** (ไทยรัฐ) | ✅ `https://www.thairath.co.th/rss/money` · ✅ `/rss/news` (general) · ⚠️ `/rss/business` stale (newest item 2025-08-04) | No item tags | money ≈0.3/h | Yes, short (avg ~160 chars) | Terms §4 (RSS): RSS content may be used by other websites "ต่อเมื่อมีการลงนามอนุญาตให้ใช้สิทธิเป็นลายลักษณ์อักษรเท่านั้น" (only with a signed written licence) (https://www.thairath.co.th/terms-condition) | **High — exclude** |
| **MGR Online** (ผู้จัดการออนไลน์) | ✅ `https://mgronline.com/store/rss/index.xml` (all sections only) | No item tags; mostly general/entertainment | ≈11.7/h (very high, mixed) | Yes | Reproduction/public distribution "ในลักษณะที่เป็นการแสวงหาประโยชน์ทางการค้า…โดยไม่ได้รับอนุญาตจาก MGR Online" (for commercial benefit without permission) is prohibited (https://mgronline.com/terms-condition) | Medium; poor fit (noise) — exclude |
| **Thansettakij** (ฐานเศรษฐกิจ) | ❌ `/rss`, `/feed`, `/rss/feed` return HTML; no `<link rel=alternate>` on homepage | — | — | — | Not checked | n/a |
| **Bangkok Biznews** (กรุงเทพธุรกิจ) | ❌ `/rss` HTML, `/feed` 404; none on homepage | — | — | — | Not checked | n/a |
| **Post Today** (โพสต์ทูเดย์) | ❌ `/rss`, `/feed` return HTML | — | — | — | Not checked | n/a |

### 2.2 English-language Thailand business news

| Source | Feed URL(s) | Topics / tags | Cadence | Summary | Terms of use | Risk |
|---|---|---|---|---|---|---|
| **Bangkok Post** | ✅ `https://www.bangkokpost.com/rss/data/business.xml` · ✅ `/most-recent.xml` · ✅ `/topstories.xml` · ✅ `/thailand.xml` · ✅ `/world.xml`; also listed: property, opinion, life, learning, sports, photos, video | One topic per feed; no item tags | business ≈0.5/h (10 items/feed) | Yes, short | "Bangkok Post Plc. has introduced official RSS feeds that web publishers, webmasters, website owners and any person may use to reproduce content from the Bangkok Post. The official RSS feeds typically contain a headline, a 100-150 character summary and a URL link back…" and "Only the official RSS feeds can be used for this purpose. Content of the feeds can not be altered." (https://www.bangkokpost.com/republishingpolicy). Note: the HTML page `/rss` redirects automated clients to `tollbit.bangkokpost.com` (pay-per-crawl gateway); the XML feeds themselves were served directly (200) | **Low** |
| **Kaohoon International** | ✅ `https://www.kaohooninternational.com/feed` | Tags: Markets, SET Index, Stocks, Bonds, Roundup | bursty (≈2/h on weekdays; newest item 2 days old on a weekend) | Yes, long (avg ~500 chars); includes press releases | Only "© KAOHOON. All Rights Reserved." (https://www.kaohooninternational.com/privacy-policy); no terms page | Medium |
| **Thailand Business News** | ✅ `https://www.thailand-business-news.com/feed` | Tags: news, Banking, Economics, BOT, Tourism, Generative AI; includes some non-Thai stories | ≈0.4/h | Yes **+ full text** | "Users are permitted to use the content for personal, non-commercial use only." Linking sites "must indicate the source of the Content by showing a link connected to the Content of our Website" (https://www.thailand-business-news.com/?p=113668; the page also mentions separate "RSS Terms" not retrieved) | Medium |
| **Thai Examiner** | ✅ `https://www.thaiexaminer.com/feed` | Tags: Thailand, Crime, Politics, Economy, Living | ≈0.1/h; long-form general news | Yes | "You will not post, distribute or reproduce in any way any copyrighted material…" (https://www.thaiexaminer.com/terms-and-conditions-of-service/) | High; poor fit — exclude |
| **The Nation Thailand** | ❌ `/rss`, `/feed`, `/rss/business` return HTML; no `<link rel=alternate>` | — | — | — | Grants "a limited, revocable, and non-exclusive license to access and make personal use of the Site" (per search snippet of https://www.nationthailand.com/privacy-policy; not fetched directly) | n/a |
| **Thai PBS World** | ❌ `/rss`, `/feed` → "Page Not Found" | — | — | — | Not checked | n/a |
| **Khaosod English** | ⚠️ `/feed` returned 403 (Cloudflare challenge) — not verified | — | — | — | Not checked | n/a |

### 2.3 Official sources

| Source | Feed | Notes | Terms | Risk / fit |
|---|---|---|---|---|
| **SET (Stock Exchange of Thailand)** — company news & announcements | ❌ No public RSS found. `https://www.set.or.th/...` returns 403 to automated clients (bot protection), so the site cannot be polled. SET offers a **News API** (real-time + 3 months history per symbol) through the SET SMART Marketplace, requiring login and an API key (https://media.set.or.th/set/Documents/2023/Nov/10_1_Investor_Alert_News_Data_Specification.pdf, https://www.set.or.th/app/online-data/developer-guide/getting-started?lang=en) | Highest-value source for Thai Stocks, but it is a paid/registered product | Terms page (https://set.or.th/en/terms-and-conditions) could not be fetched (403); search snippets mention a requirement for "written consent from SET beforehand" | Sign-up + likely cost → ⏳ OWNER; not in starter list |
| **Bank of Thailand** | ❌ No RSS on the News page (https://www.bot.or.th/en/news-and-media/news.html); only social channels. BOT API portal (https://apiportal.bot.or.th/bot/public) offers statistical data (FX, rates), not news | Press releases are low-volume and high-value (MPC decisions) | "BOT is pleased to allow Users to visit the Site and download and copy the information, documents and materials" for the user's own use (https://www.bot.or.th/en/terms-and-condition.html) | Low licensing risk, but no feed → would need HTML polling (not planned; architecture is RSS-only) |
| **SEC Thailand (ก.ล.ต.)** | ❌ No RSS found; `https://www.sec.or.th/...` returns 403 "Block Response" to automated clients. News list exists at https://www.sec.or.th/EN/Pages/NEWS_LISTVIEW.aspx; an "SEC E-Subscribe" e-mail service is mentioned in the site manual | — | Website policy (https://www.sec.or.th/EN/Pages/Footer/WebsitePolicy.aspx) could not be fetched (403) | Not usable without a feed |
| Indirect official coverage | InfoQuest, The Standard and Prachachat items are frequently tagged ก.ล.ต. / ตลท. / ธปท. — official announcements reach us through these feeds | | | Use this route for v2 |

### 2.4 Rejected / not pursued
- **Reuters:** no public RSS (the outbound feed sitemap returned 401). Paid licence only.
- **Google News RSS search feeds:** aggregator of other publishers' content; their terms would not grant us rights to those publishers' headlines. Not checked further.
- **Scraping any site** (HTML polling, full-text fetch): out of scope (D-023) and against most terms above.

---

## 3. Task B — Market data provider (detail)

What ASK needs (`backend-go/internal/market/provider.go`): `FetchSnapshot` (SET index level/change, market overview) and `FetchSectors` (sector performance), shown publicly on /stocks, refreshed a few times a day — so **public display rights** matter more than call volume.

| Option | SET / sector coverage | Free tier | Cost | Storage / display terms | Reliability | Verdict |
|---|---|---|---|---|---|---|
| **SET SMART Marketplace** (official APIs: EOD, Market Data API, Index, News) — https://set.or.th/en/services/connectivity-and-data/data/smart-marketplace | Full: stocks, SET index series, sectors, investor-type flows | None found | Monthly or one-time packages; **prices not published** in what we could read (pages 403 to fetch) | EOD product listed as "For Personal Use / Internal Use" (search snippet of https://set.or.th/en/services/connectivity-and-data/data/end-of-day); public display likely needs an information-vendor licence (https://media.set.or.th/set/Documents/2022/Mar/SET_Information_Services_Guideline.pdf, not read in full) | Authoritative | The only fully legitimate route for public display; needs sign-up + quote → ⏳ OWNER |
| **SETSMART** (SET's web research platform) | Full | No | Subscription; price not verified (searches returned an unrelated product "setsmart.io") | Personal subscriber use | Authoritative | Not an API for our use |
| **EODHD** — https://eodhd.com/exchange/BK | Yes: exchange `BK` (XBKK), 1,439 tickers, `^SET.BK` SET Index; sector indices not confirmed | 20 calls/day, EOD history 1 year, 15-min delayed prices (https://eodhd.com/pricing) | $19.99/month cheapest paid | Personal users are prohibited from "Selling, reselling, retransmitting, redistributing, displaying, or granting access to the Information or Services" (https://eodhd.com/financial-apis/terms-conditions) → **no public display** on free/personal plans | Good | Technically perfect, licence blocks a public site; OK only for private dev use |
| **Twelve Data** — https://twelvedata.com/pricing | SET/XBKK not mentioned on any plan | Basic: 8 credits/min, 800/day, 3 markets (US, FX, crypto) | Paid tiers from "Grow" | "Basic is not licensed for commercial use"; showing data to website users or the public needs a business plan | Good | No |
| **FinFeedAPI** — https://www.finfeedapi.com/blog/finfeed-cover-set-stock-exchange-of-thailand | Claims XBKK, 800+ companies, daily + intraday OHLCV; indices/sectors not stated | "free API key" mentioned; limits not stated | Not stated | Licence/redistribution not stated | Unknown | Unverified; would need sign-up to learn more → not recommended blind |
| **oanor.com "SET API"** (third-party reseller) — https://oanor.com/api/set-api | Claims SET coverage | Free plan 11,500 calls/month (search snippet) | $19 / $52 per month (snippet) | Data provenance and licence unknown | Unknown | Avoid (likely unlicensed redistribution) |
| **Yahoo Finance (unofficial, e.g. `^SET.BK`)** | Index + stocks; no SET sector indices confirmed | No official API | Free | yfinance README: Yahoo's API is "intended for personal use only" (https://pypi.org/project/yfinance) | Breaks without notice | Not for production |
| **Scraping set.or.th** | — | — | — | Bot-protected (403 observed); terms require SET's written consent | — | No |
| **BOT API** — https://apiportal.bot.or.th/bot/public | No SET data; FX, interest rates, macro | Free with registration | Free | BOT terms allow own use | Official | Possible future "macro" widget; not a SET provider |

**Recommendation:** keep **no provider** for v2 (D-052 stays ⏳ OWNER; D-407 default stays). This is the honest answer: there is no free source that both covers SET sectors and allows public display. Options for the owner, in order of preference:
1. **Do nothing now** (current state; /stocks hides the overview block). Zero cost, zero licence risk.
2. **Ask SET Information Services for a quote** for a non-commercial display licence (EOD index + sector indices only, refreshed after market close). Owner contact; may cost money.
3. **Private dev demo only:** an `eodhd` provider used locally with the free key (20 calls/day is enough for one daily snapshot) to show the `market.Provider` pattern working, never deployed to the public site. Needs owner sign-up and a secret.

---

## 4. Appendix — Future global-stock scope (D-410)

- **Sources.** Global outlets with RSS exist (e.g. CNBC, MarketWatch, Nasdaq, Yahoo Finance, SEC EDGAR Atom filings — EDGAR is US-government public data). **None were verified in this research**; Reuters and Bloomberg have no free public feeds. Licensing is the same problem as for Thai outlets: most are "personal use only".
- **Volume.** Global finance feeds publish hundreds of items/day; 5–6 feeds could easily give 300–1,000 items/day versus ~70/day for the Thai starter set. Filtering before analysis (keyword/ticker allow-list, dedupe D-404 first) becomes essential.
- **Claude cost** (claude-haiku-5-5, $0.10 / $0.50 per MTok; D-409 implies ≈ $0.001 per article): 300 items/day ≈ $9/month; 1,000 items/day ≈ $30/month. The recommended `CLAUDE_DAILY_BUDGET_USD=0.30` would cap analysis at roughly 300 articles/day, so either the budget rises or only a filtered subset is analysed.
- **How hard.** Moderate. Easy parts: sources are config (`config/sources.json`), "Global Markets" is already a category, per-article categorisation (D-406) and headline dedupe (D-404) are being designed source-agnostic. Harder parts: ticker validation (D-058) is SET-only — global needs exchange-qualified tickers (`AAPL.US`, `PTT.BK`) and a much larger catalogue; the prompt and sector enum need review; the UI/HTTP contract (v1) assumes SET tickers; market data for US stocks has more free APIs but the same "no public display" clauses. Estimate: one epic of work plus an owner decision on budget and sources.

---

## 5. What could not be verified

- Terms of use for **Prachachat** (Cloudflare 403), **Kaohoon / Kaohoon International**, **HoonSmart**, **The Standard** (no terms page with a reuse clause exists; only "All rights reserved").
- **SET** and **SEC** terms pages and product prices (both sites return 403 to automated clients; we did not bypass this). SET SMART Marketplace prices are not public in anything we could read.
- **FinFeedAPI** limits, price and licence; whether **EODHD** carries SET sector indices.
- Whether Bangkok Post's TollBit gateway will in future also cover the XML feeds (today they are served directly).
- Weekday cadence: the snapshot was taken on a weekend; volumes are rough.
- Khaosod English feed (403 challenge); The Nation's terms were read only via a search snippet.
