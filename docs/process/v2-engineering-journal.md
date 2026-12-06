# ASK v2 — บันทึกการเดินงาน (Engineering Journal)

> บันทึกนี้เขียน **ไปพร้อมกับงานจริง** ทีละขั้น เพื่อเรียนรู้ว่า software engineering practice ทำงานยังไง ผ่าน BMAD Method
> แต่ละขั้นตอบ 4 คำถาม: **ทำอะไร · ทำไม · ตรงกับหลัก SE ข้อไหน · เอาไปคุยกับผู้บริหารยังไง**

---

## ภาพรวม: BMAD คืออะไรในภาษา Software Engineering

BMAD ไม่ได้คิดหลักการใหม่ — มันเอา **SDLC (Software Development Life Cycle)** ที่องค์กรใหญ่ใช้กันมานาน มาทำเป็นขั้นตอนที่ AI ช่วยทำได้ โดยมีคนเป็นผู้ตัดสินใจทุกขั้น

| เฟส SDLC | ในองค์กรทั่วไป | ใน BMAD | ผลลัพธ์ (artifact) |
|---|---|---|---|
| Requirements | BA เก็บ requirement, เขียน BRD/SRS | `bmad-prd` (PM agent) | `prd.md` |
| Design (UX) | UX designer ทำ wireframe/spec | `bmad-ux` | `DESIGN.md`, `EXPERIENCE.md` |
| Design (Technical) | Architect เขียน solution design, ADR | `bmad-create-architecture` | `architecture.md` |
| Planning | แตก backlog, sprint planning | `bmad-create-epics-and-stories`, `bmad-sprint-planning` | `epics.md`, sprint status |
| Readiness gate | design review / sign-off | `bmad-check-implementation-readiness` | readiness report |
| Build | dev ทำตาม ticket | `bmad-create-story` → `bmad-dev-story` | story file + code |
| Review/QA | code review, QA test | `bmad-code-review`, `bmad-qa-generate-e2e-tests` | review findings, tests |
| Change management | change request / CAB | `bmad-correct-course` | change proposal |
| Retrospective | sprint retro | `bmad-retrospective` | lessons learned |

**ประโยคเดียวไว้คุยกับผู้บริหาร:** _"BMAD คือ SDLC ที่มี traceability ครบ — ทุกบรรทัดของโค้ดย้อนกลับไปหา story, ทุก story ย้อนไปหา requirement ได้ และ AI ทำงานภายใต้กฎที่เขียนไว้ ไม่ใช่ prompt ไปเรื่อย ๆ"_

เทียบกับงาน core banking: นี่คือ discipline เดียวกับที่ธนาคารใช้ (requirement sign-off, design review, change control) — ต่างกันที่ "คนทำงานในแต่ละเฟส" บางส่วนเป็น AI agent ที่มีบทบาทชัดเจน

---

## v1 → v2: ทำไมต้องมี v2

| | v1 (เสร็จแล้ว) | v2 (กำลังทำ) |
|---|---|---|
| Backend | Python / FastAPI | **Go** |
| Data pipeline | n8n Cloud (no-code, อาจารย์จ่าย) | **Go workers ในระบบเอง** (ฟรี) |
| Storage | in-memory (หายตอน restart) | **PostgreSQL บน Neon** (free tier) |
| Frontend | Next.js | Next.js — **ไม่แก้** (รักษา API contract เดิม) |

**แนวคิด SE ที่ใช้:** _Strangler / contract-preserving rewrite_ — เขียน backend ใหม่ทั้งตัว แต่ API หน้าตาเดิมทุกอย่าง ทำให้ frontend ไม่ต้องรู้ว่าข้างหลังเปลี่ยน → ความเสี่ยงต่ำ ทดสอบเทียบกับของเดิมได้

---

## บันทึกรายขั้น

### ขั้นที่ 0 — จัดระเบียบ repo (5 ธ.ค. 2026)

- **ทำอะไร:** audit repo, แก้เอกสารที่ไม่ตรงกับโค้ด, ย้าย secret ออกจาก source, เพิ่ม CI — รายละเอียดใน [repo-cleanup-2026-12-05.md](./repo-cleanup-2026-12-05.md)
- **ทำไม:** ก่อนเริ่มของใหม่ ฐานต้องสะอาดและรู้สถานะจริง — ไม่งั้น v2 จะสร้างบนความเข้าใจผิด (เช่น README บอก `/api/news` แต่ของจริงคือ `/news/`)
- **หลัก SE:** _Documentation drift_ — เอกสารที่ไม่ได้ทดสอบจะค่อย ๆ ไม่ตรงกับโค้ด · _Secrets management_ · _Continuous Integration_
- **คุยกับผู้บริหาร:** "ก่อน rewrite ผม/หนูทำ baseline audit ก่อน เจอเอกสารกับโค้ดไม่ตรงกัน 3 จุด และ secret หลุดใน repo 1 จุด — แก้และเพิ่ม CI ให้ป้องกันในอนาคต"

### ขั้นที่ 1 — เริ่ม Architecture v2: รวบรวม input (5 ธ.ค. 2026)

- **ทำอะไร:** เรียก `bmad-create-architecture` → สร้าง `architecture-v2.md` แยกจาก v1 และรวบรวมเอกสารที่ต้องใช้ (PRD, UX spec, API contract, n8n setup, project context)
- **ทำไม:**
  - Architecture ต้อง **อ้างอิง requirement** เสมอ — BMAD จะไม่ยอมเริ่มถ้าไม่มี PRD (ป้องกันการออกแบบลอย ๆ)
  - แยกไฟล์ v2 ไม่ทับ v1 → เก็บ **ประวัติการตัดสินใจ** ไว้ (ทำไมตอนนั้นเลือก n8n, ทำไมตอนนี้เปลี่ยน)
- **หลัก SE:** _Requirements traceability_ · _Architecture Decision Records (ADR)_ — การตัดสินใจทางเทคนิคต้องเขียนเหตุผลไว้ ไม่ใช่แค่ผลลัพธ์
- **สิ่งที่เจอ:** PRD พูดถึง n8n 13 จุด → ต้องแยกว่าข้อไหนคือ "สิ่งที่ product ต้องการ" (เช่น ข่าวต้องอัปเดตทุก 30 นาที) กับ "วิธีทำของ v1" (เช่น ใช้ n8n ส่ง webhook) — อันแรกต้องเก็บ อันหลังเปลี่ยนได้
- **คุยกับผู้บริหาร:** "requirement กับ implementation ปนกันใน PRD ได้ง่าย — ตอนเปลี่ยนเทคโนโลยีจะเห็นชัดเลยว่า requirement ที่ดีควรบอก *what* ไม่ใช่ *how*"

### ขั้นที่ 2 — Architecture v2 (5 ธ.ค. 2026, ทำโดย orchestrator ขณะเจ้าของไม่อยู่)

- **ทำอะไร:** แม่ใหญ่ (skill `ask-orchestrator`) ส่งน้อง `bmad-create-architecture` ไปทำครบ 8 step แบบ autonomous → ได้ [`architecture-v2.md`](../../_bmad-output/planning-artifacts/architecture-v2.md) และการตัดสินใจ 32 ข้อ (D-005–D-036) ใน [`decision-log-v2.md`](../../_bmad-output/planning-artifacts/decision-log-v2.md)
- **ผลลัพธ์สำคัญ:**
  - Go binary ตัวเดียว ทำทั้ง API และ worker · stdlib router · pgx + sqlc (SQL ตรง ๆ ไม่ใช้ ORM — คล้าย MyBatis) · goose migration (คล้าย Flyway)
  - **คิวงานเขียนเองบน Postgres** แทนการใช้ library คิวสำเร็จรูป — เหตุผลน่าสนใจมาก: Neon free tier ให้ compute 100 ชม./เดือน และจะ "หลับ" เมื่อว่าง 5 นาที ถ้าคิวคอย query ทุกวินาทีจะปลุก DB ตลอด → ใช้ ~186 ชม. เกินโควตา จึงออกแบบให้คิว "ตื่นเมื่อมีงาน" แทน
  - Idempotency ด้วย unique key ใน DB · งานต่อเนื่องถูกสร้างใน transaction เดียวกับข้อมูล (outbox pattern) · retry แบบ backoff + dead-letter
  - กันบิล Claude: ตัดซ้ำก่อนเรียก, rate limit, เพดานต่อวัน, บันทึกทุก call
  - **golden test** — บันทึก response จริงของ v1 ไว้ แล้วเทสต์ว่า v2 ตอบเหมือนกันทุก byte ที่สำคัญ
  - แยกส่วนที่ผูกกับ "หุ้น" (แหล่งข่าว, หมวด, prompt, ข้อมูลตลาด) ไว้ที่เดียว เผื่อเปลี่ยนหัวข้อ
- **ทำไม:** architecture คือการตัดสินใจที่ "แก้ทีหลังแพง" — ต้องตัดสินก่อนเขียนโค้ด และเขียนเหตุผลไว้ ไม่งั้น AI dev agent แต่ละตัวจะทำไปคนละทาง
- **หลัก SE:**
  - _ADR (Architecture Decision Record)_ — ทุกการตัดสินใจมี "ทำไม" และ "ทางเลือกที่ไม่เลือก"
  - _Constraint-driven design_ — ข้อจำกัดจริง (งบ 0 บาท, free tier) เป็นตัวกำหนดดีไซน์ ไม่ใช่ความชอบ
  - _Traceability_ — ทุก pattern โยงกลับไปหา requirement (กัน over-engineering)
  - _Delegation with guardrails_ — ตัดสินใจแทนเจ้าของได้ แต่เรื่องเงิน/secret/scope ต้องรอเจ้าของ (⏳ OWNER)
- **คุยกับผู้บริหาร:** "ตัวอย่างที่ชอบที่สุดคือเรื่องคิวงาน — library มาตรฐานใช้ได้ แต่จะทำให้ค่า DB เกินโควตาฟรี การเลือกเทคโนโลยีจึงต้องดูจาก cost model ของ infrastructure ด้วย ไม่ใช่แค่ฟีเจอร์ — เหมือนที่ธนาคารต้องคิดเรื่อง license/MIPS ก่อนเลือก solution"

### ขั้นที่ 3 — Independent review ของ architecture (5 ธ.ค. 2026)

- **ทำอะไร:** ส่งน้อง `bmad-review-adversarial-general` อีกตัวไปอ่าน `architecture-v2.md` โดย **ไม่ให้เห็น** decision log หรือความเห็นของแม่ใหญ่ ให้เทียบกับ PRD และโค้ด v1 จริงเท่านั้น → เจอ 26 ข้อ (ร้ายแรง 3, สำคัญ 11, เล็ก 12) → แม่ใหญ่คัดแยก (triage) → ส่งกลับให้น้อง architecture แก้เป็น **r2** (decision D-037–D-063) → ส่งให้รีวิวซ้ำอีกรอบ
- **ตัวอย่างข้อร้ายแรง:**
  1. **Race condition ในคิวงาน** — ปลุกตัวรันงานก่อน transaction commit → ตัวรันงานหาไม่เจอแล้วหลับ → ข่าวค้างไม่ถูกวิเคราะห์ (แก้: ปลุกหลัง commit เท่านั้น + เทสต์บังคับ)
  2. **Theme ซ้ำทุกวัน** — และเชื่อเวลาที่ AI ตอบมา (แก้: server คำนวณเอง ไม่เชื่อ AI)
  3. **เพดานค่า AI นับเป็น "ครั้ง" ไม่ใช่ "เงิน"** (แก้: งบเป็น USD/วัน + ไม่มีโมเดล default จนกว่าเจ้าของเลือก)
- **ผลข้างเคียงที่ดี:** รีวิวเวอร์ชี้ว่ามี **over-engineering** หลายจุด (rate limiter ที่ไม่มี requirement, webhook 4 ตัวที่ไม่มีคนเรียก) → ตัดออก ระบบเล็กลง ดูแลง่ายขึ้น
- **สถานะหลังแก้:** เอกสารประเมินตัวเองว่า **NOT READY** อย่างตรงไปตรงมา เพราะยังรอเจ้าของตัดสินใจหลายข้อ (โมเดล, งบ, host, แหล่งข่าว) — แต่ epic 1–5 (โครง, schema, API, webhook, คิว) เริ่มได้หลังเจ้าของอนุมัติ
- **ทำไม:** คนเขียนกับคนตรวจคนเดียวกันจะมองไม่เห็นจุดบอดของตัวเอง — ทั้งน้อง architecture และแม่ใหญ่ต่างคิดว่าเอกสาร "พร้อมแล้ว" แต่มีบัคร้ายแรงซ่อนอยู่ 3 ตัว
- **หลัก SE:**
  - _Independent review / separation of duties_ — คนตรวจต้องไม่ใช่คนทำ และต้องไม่ถูก "ชี้นำ" ด้วยข้อสรุปของคนทำ
  - _Shift-left_ — แก้บัคในเอกสารก่อนเขียนโค้ด ถูกกว่าแก้ในโค้ดหลายเท่า
  - _Triage_ — ไม่ใช่ทุกข้อต้องแก้แบบที่รีวิวเวอร์เสนอ (เช่น รีวิวเวอร์ให้ default เป็นโมเดลถูกสุด แต่แม่ใหญ่ไม่เลือกแทนเพราะเป็นเงินเจ้าของ → ทำให้ระบบ "ไม่เรียก AI จนกว่าเจ้าของเลือก" แทน)
  - _Honest status reporting_ — เอกสารเขียน NOT READY ตรง ๆ ดีกว่าเขียน READY แล้วพังตอน implement
- **คุยกับผู้บริหาร:** "เคสนี้เหมือน design review ในธนาคาร — race condition ในคิวงานคือบัคแบบที่ถ้าหลุดไปถึง production จะหายากมาก (เกิดแค่บางครั้ง) แต่จับได้ตั้งแต่ขั้นเอกสารเพราะมี reviewer อิสระ ต้นทุนแก้ตอนนี้คือแก้ข้อความไม่กี่บรรทัด"

### ขั้นที่ 4 — กฎสำหรับ AI coding agent (Go) (5 ธ.ค. 2026)

- **ทำอะไร:** น้อง `bmad-generate-project-context` แปลง architecture เป็น **กฎ 174 ข้อ** ใน [`project-context-v2-go.md`](../../_bmad-output/project-context-v2-go.md) — ทุกข้อต้อง "เปลี่ยนโค้ดที่ agent เขียน" เช่น wrap error ด้วย `%w`, ส่ง `context` ทุก I/O, ห้ามมี goroutine ที่ไม่มีเจ้าของ, ห้าม query DB ตอนว่าง (เพราะงบ Neon)
- **ระหว่างทำ เจอช่องโหว่ใน architecture อีก 13 ข้อ** (เช่น timeout ของ endpoint ขัดกัน, import cycle) → น้องไม่ตัดสินเองในโค้ด แต่จดไว้เป็น "known gaps" → แม่ใหญ่ปิดช่องโหว่ทั้งหมดในรอบเดียว (r3.1)
- **ทำไม:** AI agent เขียนโค้ดเร็ว แต่ถ้าไม่มีกฎกลาง แต่ละ story จะเขียนสไตล์ต่างกัน — กฎกลางคือ "coding standard" ที่ agent อ่านก่อนเขียนทุกครั้ง
- **หลัก SE:** _Coding standards_ · _Making implicit knowledge explicit_ — การเขียนกฎทำให้เจอช่องโหว่ที่คนออกแบบไม่ได้คิด (เหมือนการเขียน test ทำให้เจอ requirement ที่ไม่ชัด)
- **คุยกับผู้บริหาร:** "กฎ v1 ไม่ได้ทิ้ง — แยกเป็น v1 (frontend + Python) กับ v2 (Go) และบอกชัดว่ากฎไหนใช้ข้ามได้ ไหนใช้ไม่ได้"

### ขั้นที่ 5 — แตกงานเป็น Epics & Stories (5 ธ.ค. 2026)

- **ทำอะไร:** น้อง `bmad-create-epics-and-stories` แตกงานเป็น **9 epics / 51 stories** ใน [`epics-v2.md`](../../_bmad-output/planning-artifacts/epics-v2.md) ทุก story มี acceptance criteria แบบ Given/When/Then + เทสต์ที่ต้องมี + decision ID ที่ implement
- **ลำดับ epic ออกแบบตาม "ด่านเจ้าของ":**
  1. โครงโปรเจค + CI + spike ทดสอบ SDK · 2. Database + API อ่าน + parity test · 3. Webhook · 4. คิวงาน/scheduler — **ไม่ต้องรอเจ้าของ เริ่มได้เลยหลังอนุมัติแผน**
  5. ดึงข่าว RSS · 6. AI วิเคราะห์ · 7. Brief & Themes — **สร้างและเทสต์ด้วยของปลอม (fake) ก่อน** มีแค่ story สุดท้ายที่ต้องรอเจ้าของ (เลือกแหล่งข่าว / โมเดล / งบ)
  8. Deploy ฟรี · 9. Cut-over — ต้องรอเจ้าของ (host, go/no-go)
- **story สุดท้ายของทุก epic = เขียนคู่มือ debug Go** ([`docs/debugging-guide-go.md`](../debugging-guide-go.md) — จะถูกสร้างใน epic 1)
- **ทำไม:** ถ้าเจ้าของยังไม่ตัดสินใจเรื่องเงิน งานก็ยังเดินได้ — ไม่ให้ "การตัดสินใจที่ค้าง" มาบล็อกทั้งโปรเจค
- **หลัก SE:** _Incremental delivery_ (ได้ของที่รันได้ตั้งแต่ epic แรก) · _Dependency management_ · _Test doubles/fakes_ (แยก logic ออกจาก external service) · _Definition of Done_ ที่รวม documentation
- **คุยกับผู้บริหาร:** "วางแผนให้ decision ที่ค้างอยู่ไม่บล็อกงาน — ส่วนที่ต้องใช้งบหรือสัญญากับ vendor ถูกแยกไว้เป็น story เดียวท้าย epic เหมือนการแยก UAT/sign-off ออกจาก development"

### ขั้นที่ 6 — Implementation Readiness Check (5 ธ.ค. 2026)

- **ทำอะไร:** น้อง `bmad-check-implementation-readiness` (ตัวใหม่ ไม่เคยเห็นงานมาก่อน) ตรวจเอกสาร v2 ทั้ง 4 ชิ้นว่าสอดคล้องกัน → [รายงาน](../../_bmad-output/planning-artifacts/implementation-readiness-report-v2-2026-12-05.md)
- **ผล:**
  - **Epic 1–4: READY WITH CONDITIONS** — ทุก FR/NFR โยงถึง story แล้ว, ไม่มี story ที่ต้องรอ story ข้างหลัง
  - **Epic 5–9: NOT READY** — ต้องรอเจ้าของตัดสินใจ (แหล่งข่าว, โมเดล, งบ, host)
  - เจอช่องโหว่ระดับ story อีกหลายจุด เช่น story ที่บันทึก fixture จาก v1 ไม่มีข้อมูลที่ story อื่นต้องใช้, กฎ "dead เมื่อ ≥ หรือ >" เขียนไม่ตรงกันในสองเอกสาร → แม่ใหญ่สั่งแก้ทั้งหมดก่อนส่งมอบ
  - เจอเรื่องที่ต้องเป็นเจ้าของตัดสิน 2 เรื่องใหม่: ถ้าไม่มี brief 2 วันติดหน้าแรกจะว่าง, และ `/market/overview` ยังเป็นข้อมูลปลอมจาก v1
  - เครื่องยังไม่ได้ลง Go
- **ทำไม:** เอกสาร 4 ชิ้นเขียนโดย "คน" ต่างกัน — แต่ละชิ้นถูกต้องในตัวเอง แต่ตรงรอยต่อมักไม่ตรงกัน ต้องมีคนตรวจ "ข้ามเอกสาร" ก่อนเริ่มสร้าง
- **หลัก SE:** _Quality gate / Definition of Ready_ · _Requirements traceability matrix_ · _Integration of specs_ (บัคชอบอยู่ที่รอยต่อ ไม่ใช่ในตัวชิ้น)
- **คุยกับผู้บริหาร:** "เหมือน go/no-go meeting ก่อนเริ่ม development — คำตอบไม่ใช่ yes/no ทั้งโปรเจค แต่แยกว่าส่วนไหนเริ่มได้เลย ส่วนไหนรอการตัดสินใจทางธุรกิจ"

### ขั้นที่ 7 — แก้ช่องโหว่จาก readiness check + 🚦 หยุดรอเจ้าของ (5 ธ.ค. 2026)

- **ทำอะไร:** แก้ช่องโหว่ระดับ story ทั้งหมด (architecture r3.2, D-105–D-112) → แผนสุดท้าย **9 epics / 53 stories** (แตก story ใหญ่ 2 ตัวออก) → แม่ใหญ่ทำ [checklist ด่านเจ้าของ](./v2-owner-gates.md) แล้ว **หยุด** ไม่เริ่มเขียนโค้ด
- **ตัวเลขรวมของวันนี้:** การตัดสินใจ 112 ข้อ (ส่วนใหญ่ agent ตัดสินแทนพร้อมเหตุผล ข้อที่เป็นเรื่องเงิน/secret/scope ส่งให้เจ้าของ) · รีวิวอิสระ 2 รอบ + readiness check 1 รอบ · ยังไม่มีโค้ด Go สักบรรทัด
- **ทำไมต้องหยุด:** การเขียนโค้ดคือจุดที่ "ถอยยาก" ขึ้น และแผนนี้ใช้เงินของเจ้าของในบางส่วน — มนุษย์ต้องเป็นคนอนุมัติก่อนข้ามเส้นนี้ ไม่ว่า agent จะมั่นใจแค่ไหน
- **หลัก SE:** _Human-in-the-loop / approval gate_ · _Separation of planning and execution_
- **คุยกับผู้บริหาร:** "AI ช่วยทำงานวางแผนทั้งวันได้จริง แต่ต้องมี 3 อย่าง: กฎชัดว่าอะไรตัดสินแทนได้ อะไรห้าม, ทุกการตัดสินใจมีบันทึกย้อนดูได้, และมีด่านที่คนต้องอนุมัติ — นี่คือ governance แบบเดียวกับที่ธนาคารใช้กับ outsource vendor"

### ขั้นที่ 8 — เจ้าของผ่านด่าน 1 + เริ่มเขียนโค้ด: Story 1.1 (5 ธ.ค. 2026)

- **ทำอะไร:**
  - เจ้าของอนุมัติแผน (D-113) และตัดสินเรื่องค่า AI (D-114), แชท (D-115), การปล่อยให้คนใช้จริง (D-116)
  - ลบ `Co-Authored-By` ออกจากประวัติ git ทั้ง 55 commit แล้วเจ้าของ force push เอง
  - ทำ sprint plan (`sprint-status-v2.yaml`) แล้วเริ่ม Story 1.1: วางโครง Go module ใน `backend-go/` มี config ที่ตรวจค่าตอนเริ่มระบบ, การปิดค่าลับเวลา log และนาฬิกาเวลา Bangkok
  - รอบของแต่ละ story: สร้าง story file → เขียนโค้ดแบบ TDD (เขียนเทสต์ให้ fail ก่อน) → ให้ agent อีกตัวรีวิวโค้ด 3 มุมโดยไม่เห็นงานเดิม
  - รีวิว Story 1.1 แก้ไป 6 ข้อ ตัดสินใจ 3 ข้อ (D-120–D-122) และเลื่อนไปทำทีหลัง 3 ข้อ บันทึกใน `deferred-work-v2.md`
- **ทำไม:** โค้ดที่ agent เขียนแล้วตรวจเองมักเห็นแต่สิ่งที่ตั้งใจทำ ผู้รีวิวที่ไม่เห็นเหตุผลของคนเขียนจะเจอสิ่งที่ตกหล่น เช่น เทสต์ที่ควรกันค่าลับรั่วแต่จริง ๆ เช็คแค่จำนวน field ไม่ได้เช็คชื่อ
- **หลัก SE:**
  - _Test-Driven Development_
  - _Fail fast at startup_: config ผิดให้ล้มตั้งแต่ตอนเริ่ม อย่าไปล้มกลางคืน
  - _Secret redaction by design_
  - _Independent code review_
- **คุยกับผู้บริหาร:** "ทุก story มี definition of done ที่ตรวจได้จริง: เทสต์ผ่าน, lint ผ่าน และคนอื่นรีวิวแล้ว ข้อที่รีวิวเจอแต่ยังไม่แก้ก็ไม่ได้ทิ้ง แต่ลงทะเบียนหนี้เทคนิคไว้พร้อมระบุว่า story ไหนจะเป็นคนเก็บ"

### ขั้นที่ 9 — Story 1.2 (HTTP server) และ 1.3 (CI) (5 ธ.ค. 2026)

- **ทำอะไร:**
  - **1.2:** HTTP server ใช้ standard library ของ Go มี `/` และ `/health` พร้อม error 404/405 เป็น JSON แบบเดียวกับ v1 ทุก request มี request ID ติดไปใน log JSON ถ้าโค้ดพังกลางทาง (panic) server ไม่ล่ม ตอนปิดจะรอ request ที่ค้างอยู่ได้นานสุด 20 วินาที
  - **1.3:** เพิ่ม job `backend-go` ใน GitHub Actions ตรวจ format, vet, lint และรันเทสต์แบบเปิดตัวตรวจ race
  - รีวิว 1.2 แก้ไป 8 ข้อ ข้อหลัก: ถ้า panic หลังเริ่มส่งคำตอบแล้ว เดิม client จะได้คำตอบที่ขาดครึ่งแต่ดูเหมือนสำเร็จ ตอนนี้แก้ให้ตัดการเชื่อมต่อทิ้ง
  - รีวิว 1.3 แก้ไป 2 ข้อ ข้อหลัก: CI เคยเอาผลเทสต์เก่าจาก cache มาใช้ ทำให้เทสต์ที่ผ่านบ้างไม่ผ่านบ้าง (flaky) หลุดไปได้ ตอนนี้บังคับรันใหม่ทุกครั้ง (D-135)
- **เรื่องที่น่าเรียนรู้:**
  - แผนเดิมกำหนดให้ทำหน้า 404 ด้วย route `/` ที่จับทุก path น้อง dev ลองจริงแล้วพบว่าใน Go 1.27 ทำแบบนั้นจะไม่มีวันได้ 405 เลย
  - น้องรีวิวเขียนเทสต์พิสูจน์แยกเองแล้ว ยืนยันว่าจริง จึงเปลี่ยนวิธีทำ (D-123) โดยผลที่ client เห็นยังตรงสเปกเหมือนเดิม
  - บทเรียน: แผนที่ดีก็ยังผิดได้เมื่อเจอของจริง สิ่งสำคัญคือต้องมีหลักฐานทุกครั้งที่จะเปลี่ยนแผน
- **หลัก SE:**
  - _Graceful shutdown_
  - _Correlation ID / structured logging_
  - _Fail-safe defaults_
  - _CI as a quality gate_
  - _Evidence over assumption_
- **คุยกับผู้บริหาร:** "ทีมเปลี่ยนแผนได้ แต่ต้องมีหลักฐานที่คนอื่นพิสูจน์ซ้ำได้ และบันทึกไว้ว่าเปลี่ยนเพราะอะไร เหมือน change request ในธนาคาร ที่ไม่มีใครแก้สเปกเงียบ ๆ ได้"

### ขั้นที่ 10 — Story 1.4 (spike SDK), 1.5 (fixture จาก v1), 1.6 (คู่มือ debug) → 🚦 จบ Epic 1 (5 ธ.ค. 2026)

- **ทำอะไร:**
  - **1.4 Spike:** อ่านซอร์สโค้ดของ Claude SDK ภาษา Go แล้วเขียนเทสต์กับ server จำลอง ผลคือ SDK ส่ง JSON schema ไปตรง ๆ ได้ (Path A, D-136) งาน AI ใน Epic 6 จึงมีทางเดียวและง่ายขึ้น เสียเงินไป $0 ส่วนการเรียก Claude จริงเพื่อยืนยัน รอเจ้าของสั่งเอง
  - **1.5 Fixture:** เปิด v1 ตัวจริงโดยไม่แก้โค้ดเลย ล็อกเวลาไว้ที่จุดเดียว แล้วบันทึกคำตอบไว้ 49 กรณี รันกี่รอบก็ได้ไฟล์เหมือนเดิมทุกไบต์ ทำให้เจอว่าของจริงต่างจาก `docs/api.md` หลายจุด เช่น `?category=` ว่างได้ 422 และเวลาใน `/market/overview` ไม่ใช่เวลา Bangkok
  - **1.6 คู่มือ:** เขียน [`docs/debugging-guide-go.md`](../debugging-guide-go.md) ได้ 7 หมวด กฎคือทุกคำสั่งและทุก log ในคู่มือต้องได้จากการรันจริง ข้อไหนรันพิสูจน์ไม่ได้ต้องเขียนว่า "Not verified" กำกับไว้ มีไฟล์ตั้งค่า VS Code มาให้ด้วย
- **เรื่องที่น่าเรียนรู้:**
  - รีวิวของ 1.4 เจอ**เทสต์ที่ไม่มีวันล้ม** คือลบโค้ดป้องกันทิ้งแล้วเทสต์ก็ยังผ่าน วิธีจับคือ _mutation testing_: ลองทำโค้ดให้พังโดยตั้งใจ แล้วดูว่าเทสต์ล้มหรือเปล่า
  - เอกสาร API ที่คนเขียนกับพฤติกรรมของระบบจริงไม่เหมือนกันเสมอ จึงต้องบันทึกจากของจริง (_characterization test_) ก่อนจะเขียนระบบใหม่มาแทน
- **หลัก SE:**
  - _Spike / time-boxed experiment_
  - _Characterization (golden) tests_
  - _Deterministic test fixtures_
  - _Mutation testing_
  - _Docs as verified artifacts_
- **คุยกับผู้บริหาร:** "ก่อนย้ายระบบเก่า (legacy migration) ต้องบันทึกพฤติกรรมจริงของระบบเดิมไว้ก่อน ไม่ใช่เชื่อเอกสาร เหมือนเวลาย้าย core banking ที่ต้องเอา output ของระบบเก่ากับใหม่มาเทียบกัน (parallel run) งานนี้ใช้หลักการเดียวกันแต่ย่อขนาดลง"

### ขั้นที่ 11 — Epic 2: หน้าเว็บเดิมอ่านข้อมูลจาก v2 บน PostgreSQL (5–6 ธ.ค. 2026)

- **ทำอะไร:**
  - ทำ Story 2.1–2.7 เสร็จ ทั้งหมดผ่านรีวิวอิสระแล้ว: ระบบเก็บข้อมูลบน Postgres พร้อม migration และ `/ready`, type ของ domain และเครื่องมือเทียบผลกับ v1 (parity harness), endpoint ข่าว / daily brief / trends / market
  - ปิดท้ายด้วยการเปิดหน้าเว็บ Next.js ตัวเดิมให้วิ่งเข้า v2 โดย**ไม่แก้ frontend สักบรรทัด** ใช้ได้ครบ 11 หน้า ข้อความทั้งหน้าตรงกับ v1
  - parity test ที่ต่อฐานข้อมูลจริงมี 33 กรณี ทุกกรณีเทียบค่าตรงตัว ไม่ใช่แค่เทียบโครงสร้าง
  - เหลือ Story 2.8 (คู่มือ debug บทของ Epic 2)
- **เรื่องที่น่าเรียนรู้:**
  - **เครื่องมือเทสต์ก็มีบัคได้:** รีวิว 2.2 เจอว่า harness ยอมรับ UUID ตัวไหนก็ได้ ทำให้คำตอบที่ผิดผ่านการเทียบได้ ถ้าไม่เจอตรงนี้ เทสต์ของทุก story หลังจากนั้นจะผ่านแบบหลอก ๆ
  - **ห้ามแต่งตัวเลขเงินขึ้นมาเอง:** รีวิว 2.6 เจอว่าข้อมูลตลาดที่ขาดหายไปจะถูกแสดงเป็น 0 แก้ให้ระบบปฏิเสธข้อมูลแทน ระบบการเงินแสดง error ได้ แต่แสดงเลขผิดไม่ได้
  - **บนเครื่องผ่าน แต่บน production พัง:** การเรียงชื่อ (collation) ใน Docker บนเครื่องกับบน Neon อาจไม่เหมือนกัน แก้ด้วย `COLLATE "C"` ให้ทุกที่เรียงเหมือนกัน
  - **open redirect:** ทดลองโจมตีไป 9 แบบ ไม่หลุดสักแบบ และเก็บเป็นเทสต์ไว้กันการแก้โค้ดแล้วพังในอนาคต
- **หลัก SE:**
  - _Strangler fig migration_: แทนระบบเก่าทีละชิ้น โดยที่ client ไม่ต้องรู้ว่าเปลี่ยน
  - _Contract / parity testing_
  - _Testing the tests (mutation)_
  - _Fail closed on bad data_
  - _Environment parity (dev ≈ prod)_
- **คุยกับผู้บริหาร:** "เปลี่ยน backend ทั้งก้อนจาก Python เป็น Go และเปลี่ยนที่เก็บข้อมูลจาก in-memory เป็น database โดยหน้าเว็บไม่ต้องแก้สักบรรทัด ทำได้เพราะล็อกสัญญา API ไว้ด้วยข้อมูลที่บันทึกจากระบบจริง ไม่ได้ล็อกด้วยเอกสาร หลักการเดียวกับการย้าย core banking ที่ช่องทางของลูกค้าต้องไม่รู้ตัวว่ามีการเปลี่ยนระบบหลังบ้าน"

### ขั้นที่ 12 — จบ Epic 2 (commit + push) และ Story 3.1: ป้องกัน webhook (6 ธ.ค. 2026)

- **ทำอะไร:**
  - Story 2.8 คู่มือ debug บท Epic 2 → จบ Epic 2 แล้ว commit + push ขึ้น `feat/v2-go` (เจ้าของสั่งไว้ก่อนแล้ว)
  - Story 3.1 กันไม่ให้ใครเรียก webhook ได้ โดยใช้ 3 ชั้น
    - bearer token เทียบแบบ constant-time
    - จำกัด 10 ครั้งต่อ IP
    - ถ้าไม่ได้ตั้ง token ไว้ route นั้นจะไม่ถูกสร้างเลย
- **รีวิวแบบทีม security:** ลองยิง request หลอก ๆ เข้าไปกว่า 15 แบบ ไม่มีแบบไหนผ่าน token ได้
  - เจอช่องโหว่ทางการออกแบบ 1 จุด: เดิมตั้ง `INTERNAL_TOKEN` ให้ซ้ำกับ `WEBHOOK_TOKEN` ได้ ถ้า token ตัวหนึ่งหลุด อีกตัวก็หลุดไปด้วย ตอนนี้ระบบไม่ยอมให้ใช้ค่าเดียวกัน
  - ความเสี่ยงที่ยอมรับไว้และบันทึกเหตุผลแล้ว (D-222): ถ้ามีคนสุ่ม IP มาเยอะมาก อาจทำให้ผู้ใช้จริงโดน 429 ชั่วคราว แต่ไม่มีทางผ่าน token และไม่สร้างภาระให้ฐานข้อมูล
- **หลัก SE:**
  - _Defense in depth_
  - _Least privilege_ (ใช้ token แยกตามหน้าที่)
  - _Constant-time comparison_
  - _Secure by default_ (ไม่ตั้ง token ก็ไม่มี route)
  - _Risk acceptance ที่มีบันทึกเหตุผล_
- **คุยกับผู้บริหาร:** "ความปลอดภัยไม่ได้แปลว่าต้องไม่มีความเสี่ยงเลย ทุกความเสี่ยงต้องถูกระบุ ประเมินผลกระทบ และมีคนตัดสินใจว่าจะยอมรับพร้อมเหตุผล ซึ่งก็คือ risk register แบบที่ธนาคารใช้ แค่ทำในขนาดของโปรเจกต์เดียว"

### ขั้นที่ 13 — Story 3.2 รับข่าวและกันข่าวซ้ำ, Story 3.3 แนบผล AI analysis เอง, Story 3.4 คู่มือ debug → 🚦 จบ Epic 3 (6 ธ.ค. 2026)

- **ทำอะไร:**
  - Story 3.2: `POST /webhooks/news-ingest` รับข่าวเข้าระบบ
    - เช็คซ้ำ 2 ชั้น: URL ก่อน แล้วเช็คเนื้อหาที่ normalise แล้ว (ลอก HTML, ถอด entity, ยุบช่องว่าง, ตัวพิมพ์เล็ก แล้วทำ SHA-256)
    - ข่าวที่ซ้ำตอบ `duplicate` พร้อม id เดิม จึงยิงซ้ำ (retry/backfill) ได้อย่างปลอดภัย
    - body เกิน 1 MiB ตอบ 413
  - Story 3.3: `POST /webhooks/ai-analysis` ให้เจ้าของแนบหรือแก้ผลวิเคราะห์ของข่าวเอง
    - ครั้งแรกตอบ `attached` ครั้งต่อไปตอบ `updated`
    - ฉบับที่แนบเองนับเป็นฉบับแก้ไขของเจ้าของ worker AI ใน Epic 6 จะไม่วิเคราะห์ทับ
  - ทั้งสอง story ผ่าน create-story → dev → code review อิสระ, parity test กับ v1 ผ่าน, ลองรัน binary จริงแล้ว และไม่มี token หรือเนื้อข่าวหลุดลง log
  - Story 3.4: เพิ่มบท Epic 3 ใน `docs/debugging-guide-go.md`
    - มี curl ของทั้ง 2 webhook, log ที่แต่ละตัวพ่นออกมา, SQL หาข่าวซ้ำ และ failure catalogue (401/404/413/422/429/499/500)
    - ทุกคำสั่งรันกับ binary และ database จริงแล้ว reviewer ตรวจซ้ำกับโค้ดอีกรอบ
    - ข้อจำกัดที่เขียนไว้ชัด: คำนวณ hash แบบเดียวกับ Go ด้วย SQL ล้วน ๆ ไม่ได้ (D-249)
- **เรื่องที่น่าเรียนรู้:**
  - **ออกแบบถูกบนกระดาษ แต่ database ไม่ได้ทำงานแบบนั้น (D-236 → D-244):**
    - แบบที่ออกไว้ใช้ SQL statement เดียว ทั้ง `FOR UPDATE` ล็อกแถวข่าวและเช็คว่ามี analysis หรือยัง
    - dev ลองกับ Postgres จริงก่อนเขียนโค้ด พบว่า statement ที่ต้องรอ lock ยังใช้ snapshot เก่าจากตอนเริ่ม จึงมองไม่เห็นข้อมูลที่อีก request เพิ่ง commit ผลคือยิงพร้อมกัน 2 ครั้งได้ `attached` ทั้งคู่
    - แก้เป็น 2 statement คือล็อกก่อน แล้วค่อยเช็ค
    - เทสต์ที่ยิงพร้อมกัน 4 goroutine จับบัคนี้ไม่ได้ (ผ่าน 20/20 รอบแม้ลบ lock ทิ้ง) จึงเพิ่มเทสต์ที่บังคับลำดับให้ request ที่สองต้องรอ lock จริง
    - เทียบกับ Java: เหมือน `@Transactional` + `SELECT ... FOR UPDATE` ใน Spring ที่ดูถูกต้อง แต่ทำงานต่างไปเมื่อมีหลาย request พร้อมกัน ถ้าไม่ได้ทดสอบกับ database จริงจะไม่รู้
  - **ตั้ง isolation level ให้ชัด (D-233):** ตรรกะ "แพ้ race แล้วอ่านใหม่" ถูกเฉพาะใต้ READ COMMITTED จึงระบุไว้ในโค้ด ไม่ปล่อยให้ขึ้นกับค่า default ของ database
  - **เข้มกว่า v1 ในจุดที่ v1 พลาด (D-223/D-224):** เนื้อหาที่ลอก HTML แล้วว่างเปล่า หรือมีตัวอักษร NUL จะได้ 422 ถ้าไม่ดัก ข่าวว่างจะถูกนับเป็นข่าวซ้ำของข่าวอื่น และ NUL จะทำให้ Postgres ตอบ 500
- **หลัก SE:**
  - _Idempotency_ (ยิงซ้ำได้ผลเดิม)
  - _Content-based deduplication_
  - _Pessimistic locking และ transaction isolation_
  - _Deterministic concurrency test_ (เทสต์ race ที่ไม่ขึ้นกับดวง)
  - _Verify assumptions against the real system_
- **คุยกับผู้บริหาร:** "ระบบรับข้อมูลต้องรับข้อมูลชุดเดิมซ้ำได้โดยไม่เกิดรายการซ้ำ เหมือนการโอนเงินที่ต้องกดซ้ำได้โดยไม่ตัดเงินสองรอบ และเรื่องที่ทำงานพร้อมกันหลายทางต้องพิสูจน์กับระบบจริง ครั้งนี้ทีมเจอบัคในแบบที่ออกไว้ตั้งแต่ก่อนเขียนโค้ด เพราะทดลองกับ database จริงก่อน ไม่ได้เชื่อเอกสารอย่างเดียว"

<!-- ขั้นต่อไปจะเพิ่มเมื่อทำจริง -->
