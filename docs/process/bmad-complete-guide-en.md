# BMAD Complete Guide — Skills, Agents, and When to Use Them

**For anyone starting a new project with BMAD, or joining an existing one.**

This guide covers every skill available in this installation of BMAD Method v6.8.0: what it does, when you should reach for it, and the exact command to invoke it. No prior BMAD experience required.

---

## Table of Contents

0. [Software Engineering Best Practices](#software-engineering-best-practices)
1. [What Is BMAD?](#what-is-bmad)
2. [How to Invoke a Skill](#how-to-invoke-a-skill)
3. [The Complete Workflow — At a Glance](#the-complete-workflow)
4. [Phase 1 — Research & Discovery](#phase-1--research--discovery)
5. [Phase 2 — Product Definition](#phase-2--product-definition)
6. [Phase 3 — Architecture](#phase-3--architecture)
7. [Phase 4 — UX Design](#phase-4--ux-design)
8. [Phase 5 — Epics & Stories](#phase-5--epics--stories)
9. [Phase 6 — Readiness & Handoff](#phase-6--readiness--handoff)
10. [Phase 7 — Sprint Planning](#phase-7--sprint-planning)
11. [Phase 8 — Implementation Loop](#phase-8--implementation-loop)
12. [Agent Personas](#agent-personas)
13. [Review & Quality Skills](#review--quality-skills)
14. [Utility & Support Skills](#utility--support-skills)
15. [Quick Reference Table — All Skills](#quick-reference-table)
16. [The Golden Rule](#the-golden-rule)

---

## Software Engineering Best Practices

Before diving into BMAD, it helps to understand the underlying software engineering practices it is built on — and why the order of those practices matters as much as the practices themselves.

BMAD didn't invent these practices. It's a framework that assembles well-established industry norms and makes them work effectively with AI coding agents.

---

### The Correct Sequence

```
1. Understand the Problem First         (Problem Understanding)
        ↓
2. Define Requirements Clearly          (Requirements Definition)
        ↓
3. Design the System Before Coding      (System Design / Architecture)
        ↓
4. Design the User Experience           (UX Design)
        ↓
5. Break Scope into Small Tasks         (Task Decomposition)
        ↓
6. Write Tests Before Implementing      (Test-Driven Development)
        ↓
7. Implement One Small Task at a Time   (Incremental Implementation)
        ↓
8. Review Before Merging                (Code Review)
        ↓
9. Reflect and Improve                  (Retrospective)
```

---

### Why Each Step Comes Where It Does

#### 1. Understand the Problem First (Problem Understanding)

**What it means:** Research the domain, the users, and the context before making any decisions.

**Why it comes first:** "Build the right thing" matters more than "build the thing right." If you're solving the wrong problem, clean code is worthless. Most developers jump straight to coding without enough domain understanding, and end up building features users don't need — or discovering critical constraints (regulation, data availability, competitor lock-in) only after significant work has been done.

**Output:** A shared understanding of what the real problem is, how others solve it, and what constraints you can't ignore.

---

#### 2. Define Requirements Clearly (Requirements Definition)

**What it means:** Write down what the system must do (functional) and how well it must do it (non-functional) in a form everyone interprets the same way.

**Why it comes before Architecture and Code:** Requirements are the contract between product and development. Vague requirements mean architects design the wrong system, developers miss features, and testers miss coverage. The cost of changing a requirement scales dramatically the later you catch it — before code it's editing a document, after launch it's dismantling a system.

**Signs requirements aren't ready:**
- Vague language like "the system must be fast" or "the UI must look good" (neither is measurable)
- No explicit out-of-scope list (unbounded scope)
- Unresolved open questions blocking design decisions

---

#### 3. Design the System Before Coding (System Design / Architecture)

**What it means:** Decide on tech stack, data models, API patterns, security approach, and performance strategy *before* writing the first line of code.

**Why it comes before Code:** Architecture decisions are the hardest to change — picking the wrong database or the wrong API pattern means a full-system refactor later. Developers who skip this step because they "just want to code" accumulate technical debt that compounds daily. Every unplanned design decision becomes a liability.

**Why it comes before UX:** Tech constraints determine what UX can do. If you choose static site generation, you can't have real-time updates. UX designers need to know that before they design interactions.

---

#### 4. Design the User Experience (UX Design)

**What it means:** Define information architecture, component behaviors, state handling, user flows, and the visual language of the product.

**Why it comes before Code:** UX decisions determine the component structure of the frontend. A design change after code isn't just a CSS tweak — it can require rethinking component hierarchy, state management, and data fetching patterns. Testing UX comprehension with a mockup costs a fraction of testing it with a deployed system.

**Why it comes after Architecture:** UX designers need to know what the API provides, how fast it responds, and what its limitations are before designing interactions around it.

---

#### 5. Break Scope Into Small Tasks (Task Decomposition)

**What it means:** Split requirements into epics and stories, each small enough for one developer to finish in 1–2 days, with acceptance criteria that can be verified by a test.

**Why it comes before Code:** A developer implementing without a clear story will interpret requirements on their own — and every developer interprets differently. The result is features that miss the spec, overlook edge cases, or are over-engineered. A well-written story reduces implementation to "translating a spec into code," not "guessing what to build."

**Signs a story isn't ready:**
- AC says "works correctly" without defining what "correctly" means
- No error states or edge cases specified
- It's unclear which files need to change

---

#### 6. Write Tests Before Implementing (Test-Driven Development)

**What it means:** Write a failing test first → write the minimum code to make it pass → refactor while keeping tests green. (Red-Green-Refactor)

**Why tests come before code:** Writing tests first forces you to think about the desired *behavior* before thinking about *implementation* — which leads to cleaner design. Tests written after the fact tend to test "what the code does" rather than "what the code should do." These are not the same thing. A complete test suite also allows confident refactoring without fear of silent regressions.

---

#### 7. Implement One Small Task at a Time (Incremental Implementation)

**What it means:** Build story by story in the planned order. Never implement multiple features simultaneously.

**Why not all at once:** Merging multiple features simultaneously makes debugging nearly impossible — you don't know which feature introduced the bug. Incremental development keeps every state of the codebase working, makes rollbacks straightforward, and makes regression tracing trivial.

---

#### 8. Review Before Merging (Code Review)

**What it means:** Have another person (or adversarial AI reviewer) examine code before it merges into the main branch — looking for bugs, security issues, performance problems, and spec violations.

**Why before merge:** Developers cannot see bugs in their own code as well as someone else can, because they know what they *intended* to write — so the brain reads the intention, not the literal code. A single independent reviewer consistently catches bugs that would otherwise reach production.

**What review should look for:**
- Logic bugs and edge cases not covered by tests
- Security vulnerabilities (injection, auth bypass, data exposure)
- Performance regressions
- Deviation from spec and acceptance criteria
- Code that re-implements something already in the codebase

---

#### 9. Reflect and Improve (Retrospective)

**What it means:** At the end of each sprint or milestone, review what worked, what didn't, and what to change in the next iteration.

**Why it matters:** Software development is a learning process. Teams that skip retrospectives repeat the same mistakes because they never pause to identify what's slowing them down or causing recurring bugs.

---

### Why Order Matters — The Cost of Change

The single most important principle in software engineering: **the earlier you find a problem, the cheaper it is to fix.**

```
Stage              | If caught here          | If caught at Production
-------------------|-------------------------|------------------------
Problem Research   | Correct your model      | Built the wrong product
Requirements       | Edit a document         | Rip out entire features
Architecture       | Revise the design       | Refactor the whole system
UX Design          | Update a mockup         | Rebuild component trees
Stories            | Fix acceptance criteria | Implement the wrong thing
Tests              | Fix the test            | Debug with no safety net
Implementation     | Fix and retest          | Hotfix + rollback risk
Code Review        | Fix before merge        | Revert + fix in production
```

Skipping a step doesn't save time — it defers a cost that arrives later with interest.

---

### How This Maps to BMAD

BMAD is designed to enforce these practices even when working with AI agents, which would otherwise skip planning entirely and produce code that looks correct but is built on unstated assumptions.

| SE Practice | BMAD Skill |
|---|---|
| Problem Understanding | `/bmad-domain-research`, `/bmad-market-research` |
| Requirements Definition | `/bmad-create-prd`, `/bmad-validate-prd` |
| System Design | `/bmad-create-architecture` |
| UX Design | `/bmad-ux` |
| Task Decomposition | `/bmad-create-epics-and-stories`, `/bmad-create-story` |
| Test-Driven Development | `/bmad-dev-story` (Red-Green-Refactor cycle) |
| Incremental Implementation | `/bmad-sprint-planning`, `/bmad-dev-story` |
| Code Review | `/bmad-code-review` |
| Retrospective | `/bmad-retrospective`, `/bmad-correct-course` |

---

## What Is BMAD?

BMAD (Business-driven Method for AI-assisted Development) is a structured workflow for building software with AI coding agents. It solves one specific problem:

> **AI agents are powerful at executing tasks. They are bad at knowing *what* to execute without detailed, structured specifications.**

Traditional "vibe coding" — describing your idea in chat and letting the AI figure it out — produces fast but incomplete, inconsistent, and untestable code. BMAD solves this by enforcing a planning-first approach:

1. You produce high-quality planning artifacts (PRD, architecture, UX specs, stories)
2. Each artifact builds on the previous one
3. The AI coding agent receives a story so detailed it can implement correctly on the first try — no guessing

**The core insight:** The earlier you catch a mistake, the cheaper it is to fix. A wrong color token in a UX spec takes 2 minutes to fix. The same mistake found after a developer has implemented 20 components takes hours.

### Greenfield vs. Brownfield

- **Greenfield:** Starting from scratch. Begin at Phase 1.
- **Brownfield:** Extending an existing codebase. Jump to whichever phase you need — often Phase 2 (PRD for a new feature scope) or Phase 5 (adding new stories to an existing backlog).

---

## How to Invoke a Skill

All BMAD skills are invoked with a forward slash in Claude Code:

```
/skill-name
```

Or with additional context:

```
/skill-name your message or context here
```

**Example:**
```
/bmad-create-prd I want to build a task management app for remote teams
```

Skills are conversational — they greet you, ask questions, and walk you through their workflow step by step. You don't need to understand the internals. Just invoke the skill and follow its prompts.

---

## The Complete Workflow

```
RESEARCH
  /bmad-domain-research        ← Understand the problem space
  /bmad-market-research        ← Understand users and competition
  /bmad-product-brief          ← One-page vision alignment
    ↓
PRODUCT DEFINITION
  /bmad-create-prd             ← Full Product Requirements Document
  /bmad-validate-prd           ← Independent PRD quality check
    ↓
ARCHITECTURE
  /bmad-create-architecture    ← All technical decisions, justified
    ↓
UX DESIGN
  /bmad-ux                     ← DESIGN.md + EXPERIENCE.md + validation
    ↓
EPICS & STORIES
  /bmad-create-epics-and-stories  ← Break PRD into developer-ready stories
  /bmad-generate-project-context  ← Compress all decisions into one file
  /bmad-check-implementation-readiness ← Final gate before coding
    ↓
SPRINT PLANNING
  /bmad-sprint-planning        ← Assign stories to sprints, track status
    ↓
IMPLEMENTATION (repeat per story)
  /bmad-create-story           ← Generate enriched story file
  /bmad-dev-story              ← Implement (red-green-refactor)
  /bmad-code-review            ← Adversarial 3-reviewer quality gate
    ↓
RETROSPECTIVE & MAINTENANCE
  /bmad-retrospective          ← End-of-sprint review
  /bmad-correct-course         ← Change scope or direction mid-project
```

Each step produces a document. Each document is committed to git. Together they form a self-contained knowledge base any developer can read to understand the full project without needing to talk to anyone.

---

## Phase 1 — Research & Discovery

### `/bmad-domain-research`

**What it does:** Deep research into the problem domain your product will operate in. Produces a structured report covering domain vocabulary, key players, regulatory constraints, market dynamics, and the technical landscape.

**When to use it:** At the very start of a project, before writing a PRD — especially if you're building in a domain you don't have deep expertise in (fintech, healthcare, legal, logistics, etc.).

**What you get:** A research report with domain concepts, terminology, constraints, and open questions to carry into your PRD.

**Example:**
```
/bmad-domain-research I'm building a platform for retail stock investors in Southeast Asia
```

---

### `/bmad-market-research`

**What it does:** Research into user needs, existing competitors, market gaps, and product positioning.

**When to use it:** Before or alongside PRD creation, when you need to understand who else is solving this problem and how your product is differentiated.

**What you get:** Competitor landscape, user need analysis, positioning recommendations, and market context.

**Example:**
```
/bmad-market-research competitors and user needs for AI-powered financial news aggregation
```

---

### `/bmad-product-brief`

**What it does:** Creates a concise one-page product brief — problem, solution, target user, key differentiators. Shorter than a PRD; useful for aligning stakeholders before committing to full planning.

**When to use it:** When you want to test whether an idea is coherent before investing in a full PRD, or when communicating the project to people who don't need full PRD detail.

**Example:**
```
/bmad-product-brief AI research assistant that summarizes financial news in plain language
```

---

### `/bmad-prfaq`

**What it does:** Produces an Amazon-style PR/FAQ — a fictional press release and FAQ that answers questions a customer would ask at launch. Forces you to articulate customer value before building anything.

**When to use it:** Before writing a PRD, especially for consumer products where the "what does a customer say about this?" question is important.

**Example:**
```
/bmad-prfaq for a mobile app that explains stock market news in plain language
```

---

### `/bmad-brainstorming`

**What it does:** Facilitates structured brainstorming. Takes a topic or problem and produces multiple angles, options, and creative directions. Generates options — not decisions.

**When to use it:** When stuck on a direction, or when you want to explore several feature approaches before narrowing down.

**Example:**
```
/bmad-brainstorming how to present market sentiment data to non-expert investors
```

---

### `/bmad-investigate`

**What it does:** Deep-dives into a specific question — technical, product, or domain. More focused than `/bmad-domain-research`; you hand it a specific question and it produces a structured investigation report.

**When to use it:** When a PRD Open Question requires actual research before it can be resolved. For example: "which third-party APIs provide real-time stock data?" or "what are the financial disclosure requirements for AI-generated content?"

**Example:**
```
/bmad-investigate what data providers offer real-time Thai stock market data via API
```

---

## Phase 2 — Product Definition

### `/bmad-create-prd` (also `/bmad-prd`)

**What it does:** The most important planning step. Interviews you like a senior product manager and produces a complete Product Requirements Document covering:

- **Functional Requirements** — every feature, numbered and traceable
- **Non-Functional Requirements** — performance, reliability, security, accessibility, compliance
- **User Personas** — named, realistic users with specific contexts and constraints
- **User Journeys** — end-to-end flows from the user's perspective
- **Open Questions** — what must be decided before development can begin
- **Out-of-Scope** — explicit declarations of what will NOT be built

**When to use it:** At the beginning of every project or major feature scope, after any domain/market research.

**What you get:** A structured PRD document saved to `_bmad-output/planning-artifacts/prds/`.

**Example:**
```
/bmad-create-prd
```
*Follow the agent's questions — it will probe your user personas, requirements, constraints, and scope boundaries.*

---

### `/bmad-edit-prd`

**What it does:** Opens the existing PRD for structured editing — add, change, or remove requirements without rewriting the whole document.

**When to use it:** After new requirements emerge, after stakeholder feedback, or to resolve Open Questions flagged during PRD creation.

**Example:**
```
/bmad-edit-prd I need to add a requirement for push notification support
```

---

### `/bmad-validate-prd`

**What it does:** Runs an independent quality check on your PRD. Looks for: ambiguous requirements, missing NFRs, untestable acceptance criteria, gaps between personas and features, unresolved open questions.

**When to use it:** After completing the PRD, before moving to architecture.

**What you get:** A validation report with specific findings categorized by severity (critical, major, minor).

**Example:**
```
/bmad-validate-prd
```

---

## Phase 3 — Architecture

### `/bmad-create-architecture`

**What it does:** Reads your PRD (and existing codebase for brownfield projects) and produces an Architecture Decision Document where every decision is linked to the specific requirement it serves.

Covers:
- Technology stack choices and why
- Data models and schema decisions
- API design patterns
- Security and authentication approach
- Testing infrastructure
- Performance strategies (caching, ISR, CDN, etc.)
- Cross-cutting concerns (error handling, logging, timezone rules, etc.)
- Directory structure and naming conventions

**When to use it:** After PRD is complete and validated. Architecture must precede UX and stories — tech constraints shape what's possible.

**What you get:** `_bmad-output/planning-artifacts/architecture.md` — the authoritative technical reference.

**Example:**
```
/bmad-create-architecture
```

---

### `/bmad-technical-research`

**What it does:** Researches specific technical questions — library comparisons, API capabilities, implementation approaches. Produces a structured report with recommendations.

**When to use it:** When facing a technical decision during architecture that requires more information. For example: "which state management library fits this use case?" or "how does Next.js ISR interact with error states?"

**Example:**
```
/bmad-technical-research compare Zustand vs Jotai for server state in Next.js 15 App Router
```

---

## Phase 4 — UX Design

### `/bmad-ux`

**What it does:** Acts as a UX facilitator — elicits your vision through targeted questions, produces visual tools and mockups, and captures all decisions in two structured documents:

**`DESIGN.md`** — The visual identity spine:
- Color tokens with hex values and usage rules
- Typography scale
- Spacing system
- Component visual specifications (anatomy, states, variants)
- Do's and Don'ts

**`EXPERIENCE.md`** — The behavioral spine:
- Information Architecture (every screen and its contents)
- Component behaviors (how they respond to user actions)
- State patterns (loading, error, empty, stale, pending)
- Accessibility requirements (WCAG 2.1 AA)
- User flows with named protagonists

After producing these documents, it runs a validation pass using parallel review subagents:
- **Rubric walker** — coverage and completeness
- **Accessibility reviewer** — WCAG 2.1 AA audit
- **Compliance reviewer** — regulatory requirements (especially for fintech, health, legal products)

**When to use it:** After architecture is complete, before writing stories. The UX spines become the authoritative reference that every story's acceptance criteria link to.

**What you get:** `DESIGN.md`, `EXPERIENCE.md`, validation reports, and HTML key-screen mockups in `_bmad-output/planning-artifacts/ux-designs/`.

**Example:**
```
/bmad-ux
```
*The agent asks about your brand, screens, user preferences, and visual direction.*

> **Important:** `DESIGN.md` and `EXPERIENCE.md` are the single source of truth. If a mockup conflicts with them, the spine wins. If a developer's implementation conflicts, the spine wins.

---

## Phase 5 — Epics & Stories

### `/bmad-create-epics-and-stories`

**What it does:** A collaborative four-step workflow that transforms PRD, Architecture, and UX spines into developer-ready stories.

**Step 1:** Extracts all requirements from all documents into one inventory.

**Step 2:** Proposes an epic structure — groups of stories that together deliver a complete user-facing capability. You review and shape the grouping logic.

**Step 3:** Writes stories epic by epic. Each story has:
- A user/system voice ("As a [user type]…")
- Given/When/Then acceptance criteria specific enough to implement without questions
- Explicit references to the FRs and NFRs it satisfies

**Step 4:** Coverage matrix and dependency validation.

**When to use it:** After UX design is complete. This is the last planning step before coding begins.

**What you get:** `_bmad-output/planning-artifacts/epics.md` — the complete story backlog.

**Example:**
```
/bmad-create-epics-and-stories
```

> **Key advice:** When the agent presents each epic for review, actually read the stories. Every story becomes a developer task. If the acceptance criteria are wrong, fix them now — not during implementation.

---

### `/bmad-generate-project-context`

**What it does:** Reads all planning artifacts and compresses the most critical implementation rules into a single `project-context.md` file. This file is loaded automatically by the dev-story and code-review skills in every session.

**When to use it:** After stories are created, before implementation begins. Run once.

**What you get:** `_bmad-output/project-context.md` — typically 50–100 critical rules covering architecture constraints, forbidden patterns, required patterns, and conventions.

**Example:**
```
/bmad-generate-project-context
```

---

### `/bmad-check-implementation-readiness`

**What it does:** An independent six-step validation that acts as the final gate before any code is written:

1. Discovers all artifacts, flags duplicates or gaps
2. Re-extracts all FRs and NFRs from the PRD
3. Maps every FR/NFR to a story that covers it (coverage matrix)
4. Checks UX spines are consistent with PRD and architecture
5. Reviews epic and story quality (vague ACs, forward dependencies, missing spec references)
6. Produces a readiness verdict with specific blockers

**When to use it:** After stories are created and `project-context.md` is generated. The last check before any feature code is written.

**What you get:** `_bmad-output/planning-artifacts/implementation-readiness-report.md` — a coverage matrix and written verdict (READY / CONDITIONALLY READY / NOT READY with specific blockers).

**Example:**
```
/bmad-check-implementation-readiness
```

> **Do not skip this step.** It's automated and takes 10 minutes. It frequently catches: missing FR coverage, inconsistent naming across documents, unresolved open questions, and story ACs that are too vague to implement.

---

## Phase 6 — Readiness & Handoff

### `/bmad-agent-tech-writer` (Paige)

**What it does:** Activates Paige, the Technical Writer persona. She reads all planning artifacts and produces developer-facing documentation. Can generate or rewrite:

- `README.md` with architecture overview, setup instructions, and API reference
- Workflow guides and onboarding docs
- API documentation
- Component documentation
- Any project documentation needed

**When to use it:** After the readiness check, to produce the documentation that onboards developers. Also useful after major milestones to keep docs current.

**Example:**
```
/bmad-agent-tech-writer write a complete README for this project
/bmad-agent-tech-writer update the workflow guide to reflect new patterns we established
```

---

### `/bmad-document-project`

**What it does:** Documents an existing project by reading the codebase — produces structured documentation covering architecture, components, API endpoints, and conventions.

**When to use it:** When joining a project with no documentation, or when existing docs are severely outdated.

---

### `/bmad-shard-doc`

**What it does:** Splits a large document into smaller sharded files for better context management. Useful when planning artifacts exceed the context window.

**When to use it:** When `epics.md` or `architecture.md` grows beyond ~100KB and the dev agent starts losing context.

---

### `/bmad-index-docs`

**What it does:** Creates a navigable index of existing documentation.

**When to use it:** When a project has many documentation files and needs a single entry point.

---

## Phase 7 — Sprint Planning

### `/bmad-sprint-planning`

**What it does:** Reads the epics and stories and produces a `sprint-status.yaml` file that tracks the status of every story (backlog → ready-for-dev → in-progress → done). Allows you to assign stories to sprints and establish development order.

**When to use it:** After the readiness check passes. Run once to initialize sprint tracking.

**What you get:** `_bmad-output/implementation-artifacts/sprint-status.yaml`.

**Example:**
```
/bmad-sprint-planning
```

---

### `/bmad-sprint-status`

**What it does:** Shows the current state of the sprint — which stories are done, in-progress, ready, and in backlog.

**When to use it:** Any time you want a quick project overview.

**Example:**
```
/bmad-sprint-status
```

---

### `/bmad-retrospective`

**What it does:** Facilitates a structured sprint retrospective — what was completed, what was deferred, what patterns emerged, what should change next sprint.

**When to use it:** At the end of a sprint or epic, before beginning the next.

**Example:**
```
/bmad-retrospective
```

---

### `/bmad-correct-course`

**What it does:** A structured workflow for making significant direction changes mid-project — modify the PRD, add/remove stories, change epic scope, update architecture decisions — and propagates those changes to all affected downstream artifacts.

**When to use it:** When requirements change, a feature needs to be cut, new information invalidates earlier decisions, or the epic structure needs restructuring mid-project.

> **Use this instead of editing documents manually.** Direct manual edits to planning artifacts without propagation create inconsistencies that confuse AI agents and future developers.

**Example:**
```
/bmad-correct-course we need to remove the real-time pricing widget from the scope
```

---

## Phase 8 — Implementation Loop

The core development cycle. For each story, run three skills in sequence.

### `/bmad-create-story`

**What it does:** Reads sprint status, finds the next story in backlog, and generates a comprehensive story implementation file. This is more than copying from `epics.md` — it's an enriched developer guide that includes:

- Acceptance criteria from the epic
- Architecture rules relevant to this specific story
- Component specs from DESIGN.md and EXPERIENCE.md
- Files to create and files to modify
- Code patterns to use and anti-patterns to avoid
- Test requirements
- Learnings from previous stories in the same epic

**When to use it:** Before starting each new story. Auto-discovers the next story, or accepts a specific story ID.

**What you get:** A story file in `_bmad-output/implementation-artifacts/` (e.g., `2-3-navbar-and-layout-foundation.md`).

**Example:**
```
/bmad-create-story
```
*(auto-discovers next backlog story)*

```
/bmad-create-story please create story 3-2
```

---

### `/bmad-dev-story`

**What it does:** The AI coding agent. Reads the story file and implements it end-to-end following strict discipline:

**Red phase:** Write failing tests first — proves tests are meaningful, not just passing  
**Green phase:** Write minimal code to make tests pass  
**Refactor phase:** Clean up code while keeping tests green  
**Validation:** Run full test suite, TypeScript check, zero regressions

The agent works through the story's Tasks/Subtasks checklist and only marks a task done when all conditions are met and tests actually pass.

**When to use it:** After `/bmad-create-story` has produced the story file.

**Example:**
```
/bmad-dev-story
```
*(auto-discovers the in-progress or next ready story)*

```
/bmad-dev-story _bmad-output/implementation-artifacts/2-4-sentimentbadge-component.md
```

---

### `/bmad-code-review`

**What it does:** The quality gate after each implementation. Runs three parallel adversarial reviewers against your diff:

| Reviewer | Context Given | Hunts For |
|---|---|---|
| **Blind Hunter** | Diff only | Logic bugs, inverted conditions, null dereferences, CSS conflicts, off-by-one errors |
| **Edge Case Hunter** | Diff + full project read | Boundary conditions, API contract gaps, test coverage gaps, type safety issues |
| **Acceptance Auditor** | Diff + story spec | AC violations, spec deviations, missing behaviors, skeleton mismatches |

After parallel review, a triage step:
1. **Deduplicates** findings (same bug from two reviewers → one finding)
2. **Classifies** each finding: `patch` (fix now), `defer` (pre-existing/out of scope), `dismiss` (false positive)
3. **Presents** triage summary for your decision
4. **Applies patches** (all at once or selectively)
5. **Logs deferred items** to `deferred-work.md` with source story and reason

**When to use it:** After `/bmad-dev-story` completes and all tests pass. Before marking the story done.

**Example:**
```
/bmad-code-review
```

> **Do not skip this step.** The adversarial reviewers catch different things than re-reading your own code. Three independent lenses with no shared context surface bugs that a single reviewer always misses.

---

### `/bmad-quick-dev`

**What it does:** A lighter implementation path for small, well-defined tasks that don't need a full story — bug fixes, minor UI tweaks, one-off config changes.

**When to use it:** For tasks clearly smaller than a story and touching a single component. Do NOT use it for anything that touches multiple components or requires architectural decisions.

**Example:**
```
/bmad-quick-dev fix the sort order on the news feed — items should be newest first
```

---

### `/bmad-spec`

**What it does:** Produces a tight technical specification for a specific feature, component, or API endpoint — more granular than a story, more structured than a prompt.

**When to use it:** When you need implementation detail beyond what's in a story, or when handing a technical task to another developer.

**Example:**
```
/bmad-spec write a spec for the SentimentBadge component including all states and aria patterns
```

---

## Agent Personas

BMAD includes specialized agent personas — interactive assistants that stay active for your whole session, rather than single-workflow skills. They're useful when you have multiple related tasks to do and want context to persist across them.

### `/bmad-agent-pm` — James (Product Manager)

Runs PRD-related workflows, answers product questions, helps prioritize features, guides product decisions.

**Example:**
```
/bmad-agent-pm I need to re-scope the MVP and update the PRD
```

---

### `/bmad-agent-architect` — Winston (Architect)

Creates or updates architecture documents, answers architecture questions, evaluates technical trade-offs.

**Example:**
```
/bmad-agent-architect help me design the webhook ingestion and deduplication system
```

---

### `/bmad-agent-ux-designer` — Sally (UX Designer)

Runs the full UX workflow — creates and updates DESIGN.md and EXPERIENCE.md, runs validation.

**Example:**
```
/bmad-agent-ux-designer let's redesign the mobile layout for the news feed
```

---

### `/bmad-agent-dev` — Alex (Developer)

Implements stories, answers implementation questions, reviews code, explains how existing code relates to specs.

**Example:**
```
/bmad-agent-dev I need help implementing the webhook deduplication logic
```

---

### `/bmad-agent-analyst` — Mary (Business Analyst)

Performs research, analyzes requirements, identifies gaps, produces structured reports.

**Example:**
```
/bmad-agent-analyst analyze competitive landscape for AI-powered financial tools in Southeast Asia
```

---

## Review & Quality Skills

### `/bmad-review-adversarial-general`

**What it does:** A general-purpose adversarial review — like the Blind Hunter angle from `/bmad-code-review`, but usable against any artifact: PRD text, UX specs, API designs, documents. Finds logical holes, missing cases, and contradictions.

**Example:**
```
/bmad-review-adversarial-general review the webhook ingestion design for failure modes
```

---

### `/bmad-review-edge-case-hunter`

**What it does:** Specifically hunts for edge cases and boundary conditions in code or specifications.

**When to use it:** After implementing features with complex boundary conditions — pagination, concurrent writes, retry logic, async race conditions.

---

### `/bmad-editorial-review-prose`

**What it does:** Reviews the writing quality of documentation — clarity, tone, consistency, and readability.

**When to use it:** After writing or updating docs, before sharing them with a team or making them public.

---

### `/bmad-editorial-review-structure`

**What it does:** Reviews the structural organization of a document — section order, information hierarchy, heading consistency, and navigation.

**When to use it:** When a document feels hard to navigate, or has evolved over many edits and lost coherence.

---

### `/bmad-qa-generate-e2e-tests`

**What it does:** Generates end-to-end test specifications based on user journeys from the PRD and EXPERIENCE.md. Covers happy paths, edge cases, and error states.

**When to use it:** After implementation is complete (per epic or overall) to produce a QA test plan.

**Example:**
```
/bmad-qa-generate-e2e-tests for the news feed and article detail flow
```

---

## Utility & Support Skills

### `/bmad-help`

**What it does:** Explains any BMAD skill, workflow, or concept. Your first stop when unsure which skill to use.

**Example:**
```
/bmad-help what's the difference between bmad-create-story and bmad-dev-story
```

---

### `/bmad-advanced-elicitation`

**What it does:** Advanced interview and elicitation techniques for extracting complex or hard-to-articulate requirements. Useful when standard PRD questions don't fully capture what you're building.

**When to use it:** When you know what you want but struggle to articulate it as a formal requirement, or when working with a domain expert who needs guided questioning.

---

### `/bmad-checkpoint-preview`

**What it does:** Shows a preview of the current state of planning artifacts — what's been decided, what's in draft, what's still open.

**When to use it:** When returning to a project after a break, or when handing off to another developer.

---

### `/bmad-customize`

**What it does:** Guides you through customizing BMAD for your project — setting project-specific defaults, customizing agent personas, adjusting workflow steps, configuring output paths.

**When to use it:** Once, at the start of a new project.

---

### `/bmad-party-mode`

Adds energy and enthusiasm to BMAD sessions. Does not change functionality.

---

---

## Quick Reference Table

| Skill | Phase | What It Produces | Typical Time |
|---|---|---|---|
| `/bmad-domain-research` | Research | Domain research report | 15–30 min |
| `/bmad-market-research` | Research | Market and competitor analysis | 15–30 min |
| `/bmad-product-brief` | Research | One-page product brief | 10–20 min |
| `/bmad-prfaq` | Research | Press release + FAQ | 15–20 min |
| `/bmad-brainstorming` | Research | Options and angles | 10–15 min |
| `/bmad-investigate` | Research | Focused research report | 15–30 min |
| `/bmad-create-prd` | Planning | Product Requirements Document | 60–120 min |
| `/bmad-edit-prd` | Planning | Updated PRD | 10–30 min |
| `/bmad-validate-prd` | Planning | PRD validation report | 10–15 min |
| `/bmad-create-architecture` | Planning | Architecture decision document | 30–60 min |
| `/bmad-technical-research` | Planning | Technical comparison/recommendation | 15–30 min |
| `/bmad-ux` | Planning | DESIGN.md + EXPERIENCE.md + validation | 90–180 min |
| `/bmad-create-epics-and-stories` | Planning | Epics.md with all stories | 60–120 min |
| `/bmad-generate-project-context` | Planning | project-context.md | 10–15 min |
| `/bmad-check-implementation-readiness` | Planning | Readiness report + verdict | 10–15 min |
| `/bmad-agent-tech-writer` | Docs | README, guides, API docs | 30–60 min |
| `/bmad-document-project` | Docs | Full project documentation | 30–60 min |
| `/bmad-shard-doc` | Docs | Split large doc into shards | 5–10 min |
| `/bmad-index-docs` | Docs | Documentation index | 5–10 min |
| `/bmad-sprint-planning` | Sprint | sprint-status.yaml | 10–20 min |
| `/bmad-sprint-status` | Sprint | Current sprint overview | 2–5 min |
| `/bmad-retrospective` | Sprint | Retrospective report | 20–30 min |
| `/bmad-correct-course` | Sprint | Updated artifacts | 20–60 min |
| `/bmad-create-story` | Impl | Enriched story file | 10–20 min |
| `/bmad-dev-story` | Impl | Implemented, tested code | 30–120 min/story |
| `/bmad-code-review` | Impl | Triage report + patches | 10–20 min |
| `/bmad-quick-dev` | Impl | Small fix or feature | 5–20 min |
| `/bmad-spec` | Impl | Technical specification | 10–20 min |
| `/bmad-review-adversarial-general` | Review | Critical review report | 10–20 min |
| `/bmad-review-edge-case-hunter` | Review | Edge case findings | 10–15 min |
| `/bmad-qa-generate-e2e-tests` | Review | E2E test specifications | 15–30 min |
| `/bmad-editorial-review-prose` | Review | Writing quality feedback | 10–15 min |
| `/bmad-editorial-review-structure` | Review | Structure review | 10–15 min |
| `/bmad-agent-pm` | Agent | Persistent PM persona | Session |
| `/bmad-agent-architect` | Agent | Persistent Architect persona | Session |
| `/bmad-agent-ux-designer` | Agent | Persistent UX persona | Session |
| `/bmad-agent-dev` | Agent | Persistent Developer persona | Session |
| `/bmad-agent-analyst` | Agent | Persistent Analyst persona | Session |
| `/bmad-help` | Utility | Explanation of any skill | 2–5 min |
| `/bmad-advanced-elicitation` | Utility | Structured requirement extraction | 20–40 min |
| `/bmad-checkpoint-preview` | Utility | Current artifact state | 5 min |
| `/bmad-customize` | Utility | Project configuration | 15–30 min |

---

## The Golden Rule

> **Never write feature code before your planning artifacts are complete and validated.**

The whole point of BMAD is that the earlier in the process you catch a problem, the cheaper it is to fix:

- A wrong requirement in the PRD → 5 minutes to fix
- A wrong architecture decision → 30 minutes
- A wrong UX spec → 20 minutes
- A wrong acceptance criterion in a story → 10 minutes
- The same mistake after implementation → hours of refactoring, regression risk, test rewrites

BMAD is not about slowing down. It's about making implementation fast by making planning thorough. When a developer opens a story file and finds specific acceptance criteria, exact component specs, explicit anti-patterns, and test requirements — they don't have to guess. And when they don't guess, they don't build the wrong thing.

---

### Minimum viable BMAD for adding a new feature

If you're adding a feature to an existing BMAD project, this is the minimum you should not skip:

```
1. /bmad-create-story     ← generate the enriched story file
2. /bmad-dev-story        ← implement with red-green-refactor
3. /bmad-code-review      ← adversarial review + triage
4. commit
```

If the scope is changing significantly:

```
0. /bmad-correct-course   ← update all affected artifacts first
   then the three steps above
```

---

*BMAD Method v6.8.0 · Skills installed at `.claude/skills/`*
*For project-specific context: read `_bmad-output/project-context.md`*
