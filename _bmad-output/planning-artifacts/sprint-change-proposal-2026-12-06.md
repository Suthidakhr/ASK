---
title: 'Sprint Change Proposal — near-duplicate dedupe, per-article categories, feed quality'
project_name: 'ASK (Aware Signals & Knowledge) — v2 (Go backend)'
date: '2026-12-06'
workflow: 'bmad-correct-course'
mode: 'autonomous (orchestrator on owner behalf; batch mode); owner decisions D-404, D-406, D-422 are the scope approval'
trigger: 'Owner input 2026-12-06: D-404 (near-duplicate dedupe in scope), D-406 (mixed-topic feeds in scope), D-422 (diverse, clearly categorised, concise feed); also D-403 (chat removed), D-410 (global stocks = future scope)'
decisions: 'D-411…D-426 in decision-log-v2.md; review triage D-428 (r2)'
scope_classification: 'Moderate — backlog reorganisation within Epic 5 plus AC changes in Epics 5 and 6; no rollback, no MVP change'
status: 'approved (autonomous mode) and applied; r2 — adversarial review triaged and applied (section 7, D-428)'
---

# Sprint Change Proposal — 2026-12-06

> **r2 note:** an independent adversarial review was triaged on the same day (D-428). Section 7 lists every change. The statements in sections 1–6 that it changed are corrected in place and marked *(r2)*.

## 1. Issue Summary

**Trigger.** Before Epic 5 (RSS ingestion) starts, the owner revised two planning decisions and added a feed-quality wish:

- **D-404** revises D-049: near-duplicate dedupe is in scope. The same story from different outlets (different URL, different wording, similar headline) must not show up as separate feed items. *(r2)* FR-N04 coverage improves to same-language near-duplicates on the RSS path. Cross-language pairs remain a known limit, so FR-N04 stays partial.
- **D-406** revises D-057: a source may publish several topics, so the category is assigned per article, not per source.
- **D-422** (owner, Thai, quoted in the log): "ขอข่าวหลากหลาย แต่ช่วยแยกให้ชัดเจน และนำเสนอหน้าสนใจ แต่ตรงประเด็นกระชับ". In English: varied news, clearly categorised, engaging presentation, concise and to the point.
- To record in the documents: **D-403** (chat widget removed from v2 scope) and **D-410** (global, non-Thai stock news is future scope).

**Category:** a new requirement from the stakeholder. The PRD already asked for both behaviours: FR-N04 says duplicates from different sources shall not appear as separate items, and FR-N03 says each item has exactly one primary category. The architecture had narrowed them on cost grounds (D-049 partial, D-057 one category per source). The owner has now asked for the full requirement.

**Evidence and context.** With several outlets (D-406, and the parallel source research in D-427 recommends 7 feeds from different outlets), the same story from more than one outlet becomes common. The current dedupe only catches the same URL or the same normalised body text. Mixed-topic feeds such as wire services cannot be filed under one category per source. The owner's constraints: Claude spend unchanged (no extra Claude call per article), deterministic methods preferred, idempotency and "duplicate → existing id" kept, zero DB calls while idle, Neon limits unchanged, frontend unchanged (only the five v1 categories), and a design that works whatever the source list turns out to be.

## 2. Checklist Results (bmad-correct-course `checklist.md`)

| Item | Status | Finding |
|---|---|---|
| 1.1 Triggering story | [x] | No failing story. The trigger is owner input before Epic 5. Affected built code: Story 3.2 (`service.News.Ingest`, `domain.NormalizeContent`/`ContentHash`). |
| 1.2 Core problem | [x] | New stakeholder requirement that restores PRD intent (FR-N03, FR-N04) and adds quality expectations (D-422). |
| 1.3 Evidence | [x] | D-049/D-057 rows, architecture "FR-N04 partial" and "mixed feeds out of scope"; code: dedupe stops at the hash (`service/news.go` `findDuplicate`). |
| 2.1 Current epic | [x] | Epic 3 is done and its stories stay unchanged. The new dedupe step goes inside the same `Ingest` call. *(r2)* It is switched on only by the RSS job; the webhook keeps URL + hash. |
| 2.2 Epic-level change | [x] | Epic 5 grows from 5 to 7 stories (5.6, 5.7). The Epic 6 ACs on summary concision are tightened (6.1, 6.4, 6.6). |
| 2.3 Remaining epics | [x] | Epic 6: no category in the analysis output (D-419). A near-duplicate is never inserted, so it gets no analysis job and Claude spend stays the same or falls. Epic 7: themes and brief benefit from fewer duplicates; no change. Epics 8–9: no change except the D-403 note in the Epic 9 gate. |
| 2.4 Obsolete or new epics | [x] | No epic is obsolete and no new epic is needed. |
| 2.5 Order or priority | [x] | Epic order unchanged. Inside Epic 5: 5.1 → 5.2 → 5.3 → 5.6 → 5.7 → 5.4 → 5.5 (D-420). |
| 3.1 PRD | [x] N/A for edits | The PRD is the shared v1 file and already states both behaviours, so it is not edited (D-411). The v2 reading of FR-N03 and FR-N04 lives in the epics-v2 Requirements Inventory. Adding D-410 to PRD §9 would edit a v1 artifact, so it goes to the owner (⏳ OWNER, default: not added). |
| 3.2 Architecture | [!] → done | Updated: ingestion rules, env vars, domain isolation, project tree, requirements mapping, coverage summary, gaps, future enhancements, concise-summary rule. r3.3 recorded in the frontmatter. |
| 3.3 UI/UX | [x] N/A | The frontend is unchanged and the categories stay within the five v1 values. "Engaging presentation" is recorded as a post-cut-over UX preference (D-426 ⏳ OWNER). |
| 3.4 Other artifacts | [!] → done / deferred to stories | `project-context-v2-go.md` rules updated (D-421). `docs/api.md` (v2 behaviour note), `.env.example`, the debugging-guide config table and the Epic 5 guide chapter are updated by Stories 5.6, 5.7 and 5.5, per the cross-cutting rules. CI, IaC and deployment: no impact. |
| 4.1 Direct adjustment | Viable | Effort medium (2 new stories of about 1–2 days each, plus AC edits). Risk low to medium: false positives in near-duplicate matching, mitigated by D-413. |
| 4.2 Rollback | Not viable | Nothing built needs reverting. The new step is added to the existing Ingest. |
| 4.3 MVP review | Not needed | The MVP is not reduced. This restores PRD scope. |
| 4.4 Selected path | [x] | **Direct adjustment.** |
| 5.1–5.5 Proposal components | [x] | Sections 1 and 3–6 of this document. |
| 6.1–6.3 Review and approval | [x] | Approved under autonomous mode. Scope comes from the owner (D-404, D-406, D-422). The mechanism choices are logged as D-411…D-426 for the owner to review. |
| 6.4 sprint-status | [x] | Two keys added as `backlog`. The 5.4 gate comment was updated. |
| 6.5 Handoff | [x] | Section 6. |

## 3. Impact Analysis

**Epic impact**

| Epic | Status | Impact |
|---|---|---|
| 3 (done) | unchanged | Story 3.2 code is extended by Story 5.6 through the same `Ingest` call, with an RSS-only option *(r2)*. Its ACs and fixtures still hold, and webhook behaviour is unchanged. |
| 5 (backlog) | changed | New Stories 5.6 and 5.7. Stories 5.1, 5.3, 5.4 and 5.5 updated. The 5.4 gate is reduced to D-023. |
| 6 (backlog) | ACs tightened | 6.1: concise prompt rules and no `category` field. 6.4: `summary_long` WARN. 6.6: concision check in the spot check. |
| 7–9 | no functional change | Epic 9 gate text: D-026 is confirmed by D-403. |

**Technical impact**

- **Schema:** no migration, no new column, and the category CHECK is unchanged. The near-duplicate check reads `id, headline, source` through the existing `idx_news_items_published_at` index.
- **Code (Stories 5.6/5.7, not written here):** `domain/normalize.go` (`NormalizeHeadline`, `HeadlineSimilarity`), `queries/news.sql` (`NewsHeadlinesInWindow`), `service/news.go` (step 3 of the dedupe order), `ingest/sources.go` (category modes, `max_new_per_run`, rules file), new `ingest/categorize.go`, new `config/category_rules.json`, and `golang.org/x/text`, which moves from an indirect to a direct dependency at the version already pinned.
- **New env vars:** `NEAR_DUP_THRESHOLD` (default 0.5, provisional; `0` turns the check off) and `NEAR_DUP_WINDOW_HOURS` (default 24).
- **Neon:** one indexed read (about 30 KB) per *new* RSS article that passes the URL and hash checks. *(r2)* The in-memory duplicate-URL set stops the same duplicate from being re-checked every slot, and one grouped COUNT per run serves the daily quota. It runs only inside an ingest slot that is already awake, so there are still no DB calls while idle. At about 100 articles a day this is roughly 90 MB a month of transfer, and the CU-hour budget does not change.
- **Claude:** no new call. Near-duplicates are never analysed, and shorter summaries mean fewer output tokens, so spend stays the same or falls.
- **Contract:** paths, fields and status codes are unchanged. *(r2)* No webhook behaviour change: the headline step runs only on the RSS path. `docs/api.md`'s v2 section and endpoint summary will say so (Story 5.6 AC). Not edited now (Story 5.6).
- **Robustness to the source list (D-427):** the near-duplicate check uses only headlines, so it still works for sources whose licence allows only a link plus a short excerpt.

## 4. Recommended Approach

**Direct adjustment** inside Epic 5, plus AC tightening in Epic 6.

- **Near-duplicates (D-412–D-416):** deterministic headline similarity. The check normalises the headline (NFKC, lowercase, punctuation removed, the article's own outlet suffix stripped), then computes the Jaccard similarity of rune-trigram sets. It compares against articles published within ±24 h of the new one and counts a match at a similarity of 0.5 or more (provisional values). Guards: a headline shorter than 12 runes never matches, and two headlines whose numbers share nothing never match. A labelled pair fixture must give zero false positives. The first stored article wins. There is no lock: a rare simultaneous near-duplicate pair can both be created, which is accepted as cosmetic. Headlines reworded beyond shared wording are a known limit, measured in Story 5.4. A paid method would be considered only if the owner asks after seeing that measurement.
- **Per-article category (D-417–D-419, D-423):** each source is either fixed (`category`) or per-article (`default_category` plus `category_map`). For a per-article source the order is: feed tag via the map, then keyword rules (`config/category_rules.json`; Thai keywords match as substrings, others as whole words; a tie falls to the default), then the default. The category is decided at ingest and Claude never sets it. Accuracy target: at least 90 % on 50 or more hand-labelled real articles in Story 5.4. A fixed source below the target switches to per-article mode.
- **Feed quality (D-422 → D-423…D-426):** clear categories (D-423); source diversity through a rolling 24 h quota per source (`MAX_NEW_PER_SOURCE_PER_DAY` 30, entry `max_per_day`), lowered from measured shares above 40 % *(r2, D-424 🔁 D-428)*; concise summaries through prompt rules, a WARN and a spot-check count, with no extra call (D-425); engaging presentation recorded as future frontend/UX work (D-426 ⏳ OWNER).

**Alternatives rejected:** a Claude call per article (paid, excluded by the owner); embeddings (paid, new service); a simhash/MinHash column (a migration for short headlines at about 100 a day, which does not need it); comparing body shingles (about 1 MB per check, against the Neon transfer limit); collapsing duplicates at read time (changes the feed query and still pays to analyse duplicates); interleaving sources at read time (breaks the v1 newest-first contract); a new category set (frontend change).

**Effort:** Story 5.6 is medium, Story 5.7 is medium, and the other AC changes are small. **Risk:** low to medium. The main risk is a near-duplicate false positive hiding a real article; it is mitigated by the asymmetric guards, the zero-false-positive fixture and the 5.4 measurement. **Timeline:** about two extra stories before Story 5.4. Story 5.4 still waits for D-023.

## 5. Detailed Change Proposals (applied)

### 5.1 Stories — `epics-v2.md`

| Story | Section | Old → New | Rationale |
|---|---|---|---|
| — | Frontmatter + Overview | added `revision: r1 — 2026-12-06 …` and a correct-course paragraph | change log |
| — | FR-N03 v2 scope | OLD "category assigned per source [D-057]" → NEW "fixed for single-topic sources [D-057]; per article for mixed-topic (feed tag → keywords → default), no Claude call [D-406, D-417–D-419]; ≥ 90 % target [D-423]" | D-406 |
| — | FR-N04 v2 scope | OLD "partial (near-duplicates ⏳ OWNER)" → NEW "URL → hash → headline near-duplicate (RSS path) within a window — *(r2)* partial: same-language; cross-language and rewording limits measured (D-416)" | D-404 |
| — | AR14, AR25 | AR14 now covers the category modes, rules file and near-duplicate check; AR25 adds "chat removed from v2 scope [D-403]" | D-403, D-406, D-404 |
| — | New subsection "Recorded as outside v2 scope" | chat (D-403), global stock news (D-410), engaging presentation (D-426 ⏳ OWNER) | D-403, D-410, D-426 |
| — | FR coverage map, Epic list, Epic 5 summary | FR-N03 → 5.1 + 5.7; FR-N04 → 3.2, 5.3, 5.6, 5.4, *(r2)* partial (same-language); Epic 5 has 7 stories and its gate is D-023 only | consistency |
| Epic 5 | Header | gate D-023 only; D-057 → D-406 and D-049 → D-404 noted; implementation order added | D-420 |
| 5.1 | Scope note + Implements | NEW: "fixed mode only; per-article mode is Story 5.7"; D-057 "(single-topic sources)" | D-420 |
| 5.3 | Implements + AC | "N04 (partial)" → "N04"; finish log line counts duplicates by `matched_by`; near-duplicate step arrives through the same call | D-414 |
| 5.4 | Gate, Implements, ACs | OLD gate D-023 + D-057 and "mixed-topic rule implemented here or split" → NEW gate D-023 only, needs 5.6 and 5.7; sources declare fixed or per-article with a `category_map` built from observed tags; **category accuracy ≥ 90 % on ≥ 50 labelled articles, fixed sources below the target switch mode; source share > 40 % → `max_new_per_run`; near-duplicate misses and false positives measured over ≥ 2 days, `NEAR_DUP_*` defaults finalised** | D-416, D-417, D-419, D-423, D-424 |
| 5.5 | Trace, SQL, catalogue | trace includes categorisation and the headline step (`matched_by`, `similarity`, `category_by`); SQL adds per-category per-source counts and the near-duplicate candidate query; catalogue replaces "D-049 gap" with near-duplicate missed or wrongly merged, and "wrong category" with which `category_by` step decided | D-414, D-417 |
| **5.6 (new)** | full story | *(r2: retitled "…on the RSS ingest path"; see section 7)* Near-duplicate headline dedupe: normaliser and similarity with table tests (Thai SARA AM, suffix, number guard), ≥ 40 labelled pairs with zero false positives, env vars, window query plus EXPLAIN, dedupe step 3, webhook behaviour and parity unchanged, integration tests (window edge, market wraps, idempotent retry, off switch, nothing written) | D-404, D-412–D-416 |
| **5.7 (new)** | full story | Per-article category for mixed-topic sources: entry modes (*(r2)* `max_new_per_run` dropped; the quota lives in 5.1/5.2), validated rules file with an English and Thai starter list, fetcher passes tags, `ingest.Categorize` table tests, labelled `mixed.xml` with 100 % expected categories, integration test through `/internal/tick` and the category filter, parity unchanged, no AI change | D-406, D-417–D-419, D-423, D-424 |
| 6.1 | AC | NEW: concise prompt rules (2–4 short plain sentences; what happened, then why it matters; no filler, restated headline or disclaimer; ≤ 400 chars in English), tested to be present in the prompt; no schema length keyword; schema has no `category` field | D-425, D-419 |
| 6.4 | AC | NEW: a summary over 600 characters *(r2: character count only)* → WARN `summary_long`, stored as returned, no retry or extra call | D-425 |
| 6.6 | AC | NEW: the spot check also counts length-rule breaks and filler; more than 3 of 20 → prompt revision before Epic 9 | D-425 |
| Epic 9 | Gate | "⏳ D-026 … confirmed at this point" → "D-026 is confirmed by D-403" | D-403 |

### 5.2 PRD — `prds/prd-ASK-2026-06-20/prd.md`

Not edited (D-411). FR-N03 and FR-N04 already require these behaviours, and §5/§9 already list the AI chat assistant as out of scope or post-MVP. **⏳ OWNER:** whether to add a "Global (non-Thai) stock news and analysis" row to PRD §9. That would edit a v1 artifact, so the default is not to add it; D-410 is recorded in epics-v2 and architecture-v2 instead.

### 5.3 Architecture — `architecture-v2.md` (r3.3)

- Frontmatter `revision` r3.3 added. The D-026 line now records D-403.
- Decision priority: ingestion bullet updated. The deferred near-duplicate gap is replaced by "semantic duplicate detection only if Story 5.4 shows the need".
- **Ingestion rules:** "Category by source … mixed feeds out of scope" replaced by the fixed/per-article rule. Per-source cap gets *(r2)* a rolling daily quota. Dedupe order gains step 3. A new "Headline near-duplicate" bullet covers the method, query, guards, no lock, cost and limit. "FR-N04 partial" removed.
- AI integration: new "Concise summaries" bullet (D-425).
- Env vars: `NEAR_DUP_THRESHOLD` and `NEAR_DUP_WINDOW_HOURS` added.
- Domain isolation: `sources.json` row extended; `category_rules.json` row added. Project tree: `config/category_rules.json` and `ingest/categorize.go` added.
- Requirements mapping: FR-N03 and FR-N04 are now Full (with measured limits). Coverage summary, gap list items 3, 5 and 9, future enhancements (D-410, D-403, D-426) and the validation trail (r3.3) updated.

### 5.4 Other

- `sprint-status-v2.yaml`: added `v2-5-6-near-duplicate-headline-dedupe-on-the-rss-ingest-path: backlog` *(r2 key)* and `v2-5-7-per-article-category-for-mixed-topic-sources: backlog` between 5.3 and 5.4, in implementation order. Header and 5.4 gate comments updated.
- `project-context-v2-go.md`: rules updated for dedupe order, ingest category and cap override, and the domain home of `category_rules.json`. Frontmatter `updated` and the architecture revision are recorded.
- `decision-log-v2.md`: D-411…D-426 added.
- UX documents and every v1 artifact: unchanged.

## 6. Implementation Handoff

**Scope:** Moderate. The backlog within Epic 5 is reorganised and Epic 6 ACs are tightened. No PM or architect replan is needed.

| Role | Responsibility |
|---|---|
| Orchestrator / SM (`bmad-create-story`) | Create the story files in sprint-status order: 5.1 → 5.2 → 5.3 → **5.6** → **5.7**, then 5.4 when D-023 is decided, then 5.5. Pass the D-411…D-426 rows to the dev agent. |
| Developer (`bmad-dev-story`) | Build 5.6 and 5.7 exactly as specified: no migration, no Claude call, no frontend change, and the new env vars documented in config, `.env.example` and the guide in the same story. |
| Reviewer (`bmad-code-review`) | Check the zero-false-positive fixture, that parity is unchanged, that there are no idle DB calls, that categories stay within the five, and that the webhook response shape is unchanged. |
| Owner | ⏳ items below. Review D-411…D-426 at the next gate. |

**Success criteria**

- The labelled headline-pair fixture gives 0 false positives, and recall is recorded.
- A reworded near-duplicate from another source returns `duplicate` with the first id on the RSS path. *(r2)* The webhook never matches by headline. Retries are idempotent. No false positives occur for the same outlet, recurring series or differing numbers.
- The mixed-feed fixture categorises 100 % correctly. On real sources (Story 5.4), at least 90 % of 50 or more labelled articles are correct.
- No source exceeds 40 % of two days of stored articles after its quota is set *(r2)*.
- Parity tests pass unchanged. `GET /news/categories` is unchanged. There are zero DB calls while idle.
- In the Story 6.6 spot check, at most 3 of 20 summaries break the concision rule.

**⏳ OWNER items raised by this proposal**

1. **D-411:** add D-410 (global stock news) to PRD §9? This edits a v1 artifact. Default: no.
2. **D-416:** a paid semantic duplicate method, only if the Story 5.4 measurement shows an unacceptable rate of missed duplicates. Default: deterministic only.
3. **D-419:** a `category` field in the analysis output, only if Story 5.4 accuracy stays below 90 % after tuning the rules. Default: rules only.
4. **D-426:** a more engaging feed presentation as frontend/UX work after cut-over. Default: frontend unchanged in v2.

## 7. Review Triage (r2, D-428)

An independent adversarial review found 21 issues. All were accepted; none were dismissed or deferred. They are applied to `epics-v2.md` (r2), `architecture-v2.md` (r3.3 note), `project-context-v2-go.md` and `sprint-status-v2.yaml`. There is still no Go code and no v1 change.

| # | Finding | Change |
|---|---|---|
| H1 | The number guard was defeated by the normaliser, which stripped `.` and `,` before numbers were compared. | Numbers are now extracted from the NFKC headline before punctuation is stripped. Thai digits map to ASCII, `[0-9][0-9,]*(\.[0-9]+)?` is one token, and thousand separators are dropped. Tests: 1,450.25 vs 1,425.50; 3.21 vs 1.30; Thai vs Arabic digits. |
| H2 | Recurring series and same-outlet follow-ups inside ±24 h could be merged. | New optional `outlet` per source (defaults to `name`; feeds of one publisher share it). Same-outlet candidates are skipped. A headline with no number only matches within 6 h. The fixture must keep recurring series, morning vs afternoon wraps and same-outlet follow-ups as `created`. |
| H3 | EN vs TH duplicates are never caught, so "full" was wrong. | FR-N04 is **partial: same-language similar headlines**. Cross-language is an explicit limit, with expected-miss pairs in the fixture. Story 5.4 measures same- and cross-language miss rates for the D-416 owner decision. |
| H4 | Near-duplicates are never stored, so they were re-checked and re-logged every slot, and the cost estimate was wrong. | The ingest job keeps an in-memory, per-process set (≤ 5 000) of `source_url`s that came back as duplicates, excluded before the caps. Losing it on restart is accepted. The Neon estimate is corrected. Story 5.4 counts distinct `source_url`s. |
| H5 | A webhook near-duplicate returned another article's id, which the attach flow would then overwrite. | The headline step runs **on the RSS path only**. The webhook keeps URL + hash dedupe. The `docs/api.md` wording, including the endpoint summary line, is a Story 5.6 AC. |
| H6 | SARA AM and NFKC differences broke Thai keyword matching. | One shared `domain.NormalizeText` is applied to keywords and map keys at boot and to tags, headline and content at runtime. Tests cover both directions. |
| H7 | The licensing constraints from the research (D-427) were missing, and 5.1 read `content:encoded`. | 5.1 stores the description only, never `content:encoded` (testdata contains it), with an optional rune-safe `max_content_chars`. 5.4 maps each source's terms to config and verifies that stored headline and content are verbatim apart from the configured truncation. |
| H8 | A per-run cap is a rate limiter, not diversity. | Rolling 24 h quota per source (`MAX_NEW_PER_SOURCE_PER_DAY` 30, entry `max_per_day`), computed by one grouped COUNT per run in the awake slot, in Story 5.2. It replaces the `max_new_per_run` override. |
| M1 | Thai text variants | `เเ`→`แ`, tone mark + NIKHAHIT reordered, zero-width characters removed, with tests. |
| M2 | Fixture realism | Fixture built from real candidate-feed items, with minimum counts per hard class. Re-run in 5.4. |
| M3 | Debuggability | The log carries the incoming and matched headline, source and `source_url`. Test helper `TestExplainHeadlineSimilarity`, shown in the 5.5 guide. |
| M4 | Labelling and rule quality | Labelling guide with a precedence order, written before labelling. Labels by the owner or a non-tuner. Minimum keyword length. Trap tests. |
| M5 | Tie rule | Highest similarity; ties go to the earliest `created_at`. |
| M6 | `summary_long` | Character count only (> 600 code points), with no sentence splitter. |
| L1 | Threshold floor | `NEAR_DUP_THRESHOLD` must be 0 (off) or between 0.3 and 1. |
| L2 | `LIMIT 500` | Trade-off documented, with a WARN when the limit is hit. It can only miss a duplicate. |
| L3 | Stale references | Sprint-status header and epics overview fixed (r3.3, 55 stories). |
| L4 | Collisions in existing data | AC added to scan the contract fixtures and demo seed for headline pairs above the threshold. |
| L5 | Content shown to users | v2 does not shorten the content it shows, apart from the configured `max_content_chars`. The content is the feed description, as the source terms require. |

**Changed story keys (r2):** `v2-5-6-near-duplicate-headline-dedupe-in-the-ingest-service` was renamed to `v2-5-6-near-duplicate-headline-dedupe-on-the-rss-ingest-path`. ACs changed in Stories 5.1, 5.2, 5.3, 5.4, 5.5, 5.6, 5.7, 6.4 and 6.6.

**Owner items after r2:** unchanged (D-411 PRD §9, D-416, D-419, D-426). D-416 now receives the miss rates split into same-language and cross-language, and a paid method is the only way to catch cross-language pairs.
