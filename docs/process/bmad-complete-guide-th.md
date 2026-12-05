# คู่มือ BMAD ฉบับสมบูรณ์ — Skills, Agents, และวิธีใช้งาน

**สำหรับทุกคนที่เริ่มโปรเจคใหม่ด้วย BMAD หรือเพิ่งเข้าร่วมโปรเจคที่ใช้ BMAD อยู่แล้ว**

คู่มือนี้ครอบคลุมทุก skill ที่มีใน BMAD Method v6.8.0 — ว่าทำอะไร ใช้เมื่อไหร่ และ command ที่ต้องพิมพ์ ไม่จำเป็นต้องมีประสบการณ์ BMAD มาก่อน

---

## สารบัญ

0. [แนวปฏิบัติ Software Engineering ที่ดี](#0-แนวปฏิบัติ-software-engineering-ที่ดี)
1. [BMAD คืออะไร](#1-bmad-คืออะไร)
2. [วิธีเรียกใช้ Skill](#2-วิธีเรียกใช้-skill)
3. [ภาพรวม Workflow ทั้งหมด](#3-ภาพรวม-workflow-ทั้งหมด)
4. [Phase 1 — Research & Discovery](#4-phase-1--research--discovery)
5. [Phase 2 — Product Definition (PRD)](#5-phase-2--product-definition)
6. [Phase 3 — Architecture](#6-phase-3--architecture)
7. [Phase 4 — UX Design](#7-phase-4--ux-design)
8. [Phase 5 — Epics & Stories](#8-phase-5--epics--stories)
9. [Phase 6 — Readiness & Documentation](#9-phase-6--readiness--documentation)
10. [Phase 7 — Sprint Planning](#10-phase-7--sprint-planning)
11. [Phase 8 — Implementation Loop](#11-phase-8--implementation-loop)
12. [Agent Personas](#12-agent-personas)
13. [Skills ด้าน Review & Quality](#13-skills-ด้าน-review--quality)
14. [Skills เสริมและ Utility](#14-skills-เสริมและ-utility)
15. [ตาราง Quick Reference ทุก Skill](#15-ตาราง-quick-reference)
16. [กฎสำคัญที่สุด](#16-กฎสำคัญที่สุด)

---

## 0. แนวปฏิบัติ Software Engineering ที่ดี

ก่อนเข้าใจ BMAD ควรเข้าใจก่อนว่า Software Engineering ที่ดีมีลำดับขั้นตอนอะไรบ้าง และทำไมลำดับถึงสำคัญ

BMAD ไม่ได้คิดค้น practices เหล่านี้ขึ้นมาใหม่ — มันเป็น framework ที่รวบรวม best practices ที่ industry ใช้มานาน แล้วนำมาให้ทำงานร่วมกับ AI agent ได้อย่างมีประสิทธิภาพ

---

### ลำดับแนวปฏิบัติที่ถูกต้อง

```
1. เข้าใจปัญหาก่อน (Problem Understanding)
        ↓
2. กำหนด requirement ให้ชัด (Requirements Definition)
        ↓
3. ออกแบบระบบก่อน code (System Design / Architecture)
        ↓
4. ออกแบบประสบการณ์ผู้ใช้ (UX Design)
        ↓
5. แตก scope เป็น task ย่อย (Task Decomposition)
        ↓
6. เขียน test ก่อน implement (Test-Driven Development)
        ↓
7. implement ทีละ task เล็กๆ (Incremental Implementation)
        ↓
8. review ก่อน merge (Code Review)
        ↓
9. ทบทวนและปรับปรุง (Retrospective)
```

---

### อธิบายแต่ละขั้นตอน

#### 1. เข้าใจปัญหาก่อน (Problem Understanding)

**ทำอะไร:** Research domain, user, และ context ก่อนตัดสินใจใดๆ

**ทำไมต้องทำก่อน:** "สร้างสิ่งที่ถูกต้อง" สำคัญกว่า "สร้างสิ่งให้ถูกต้อง" — ถ้าแก้ผิดปัญหา code ดีแค่ไหนก็ไม่มีประโยชน์ Developer ส่วนใหญ่รีบ code โดยไม่เข้าใจ domain พอ ผลคือสร้าง feature ที่ user ไม่ต้องการ หรือไม่รู้ข้อจำกัดสำคัญ (เช่น regulation, data availability) จนต้อง rebuild ทีหลัง

**ผลที่ได้:** รู้ว่าปัญหาจริงคืออะไร คู่แข่งแก้ยังไง และข้อจำกัดที่ต้องรู้มีอะไรบ้าง

---

#### 2. กำหนด Requirement ให้ชัด (Requirements Definition)

**ทำอะไร:** เขียนว่าระบบต้องทำอะไร (functional) และทำได้ดีแค่ไหน (non-functional) ในรูปแบบที่ทุกคนเข้าใจตรงกัน

**ทำไมต้องทำก่อน Architecture และ Code:** Requirement คือ "สัญญา" ระหว่าง product กับ development ถ้า requirement ยังไม่ชัด สิ่งที่ architect ออกแบบจะผิด สิ่งที่ developer code จะ miss feature สิ่งที่ tester test จะไม่ครบ ต้นทุนของการเปลี่ยน requirement ยิ่งค้นพบเร็วยิ่งถูก — เปลี่ยนก่อน code = แก้เอกสาร, เปลี่ยนหลัง launch = รื้อระบบ

**สัญญาณที่ requirement ยังไม่พร้อม:**
- requirement ใช้คำ vague เช่น "ระบบต้องเร็ว" หรือ "UI ต้องสวย" (วัดไม่ได้)
- ไม่ระบุว่า "ไม่ทำ" อะไรบ้าง (scope ไม่มีขอบ)
- ยังมีคำถามที่ยังไม่มีคำตอบหลายข้อ

---

#### 3. ออกแบบระบบก่อน Code (System Design / Architecture)

**ทำอะไร:** ตัดสินใจเรื่อง tech stack, data models, API patterns, security, performance strategy — *ก่อน* เขียน code บรรทัดแรก

**ทำไมต้องมาก่อน Code:** Architecture decision เป็น decision ที่แก้ยากที่สุด — ถ้าเลือก database ผิด หรือ API pattern ผิด การเปลี่ยนทีหลังต้อง refactor ทั้งระบบ นักพัฒนาหน้าใหม่มักข้ามขั้นนี้เพราะรู้สึกว่า "อยากเขียน code" แต่ทุก design decision ที่ไม่ได้คิดล่วงหน้าจะกลายเป็น technical debt ที่ต้องจ่ายดอกเบี้ยทุกวัน

**ทำไมต้องมาก่อน UX:** Tech constraints กำหนดว่า UX ทำได้อะไรบ้าง เช่น ถ้าเลือก static site generation ก็ไม่มี real-time update ได้ — UX designer ต้องรู้ก่อนออกแบบ

---

#### 4. ออกแบบประสบการณ์ผู้ใช้ (UX Design)

**ทำอะไร:** กำหนด information architecture, component behaviors, states, flows และ visual language ของ product

**ทำไมต้องมาก่อน Code:** UX decisions กำหนด component structure ของ frontend ถ้า design เปลี่ยนหลัง code — ไม่ใช่แค่ CSS เปลี่ยน แต่ component hierarchy, state management, และ data fetching pattern อาจต้องเปลี่ยนทั้งหมด นอกจากนี้ UX ที่ดีต้องผ่านการทดสอบความเข้าใจของ user ซึ่งทำได้ถูกกว่ามากตอนยังเป็น mockup

**ทำไมต้องมาหลัง Architecture:** UX designer ต้องรู้ว่า API ให้ข้อมูลอะไร เร็วแค่ไหน และมี limitation อะไร ก่อนออกแบบ interaction

---

#### 5. แตก Scope เป็น Task ย่อย (Task Decomposition)

**ทำอะไร:** แบ่ง requirement ออกเป็น epics และ stories ที่แต่ละชิ้นมีขนาดพอดีให้ developer คนเดียวทำเสร็จใน 1–2 วัน พร้อม acceptance criteria ที่ test ได้

**ทำไมต้องทำก่อน Code:** Developer ที่ implement โดยไม่มี story ที่ชัดเจนจะตีความ requirement เอง ซึ่งแต่ละคนตีความต่างกัน ผลคือ feature ออกมาไม่ตรง spec, ขาด edge case, หรือ over-engineer เกินจำเป็น Story ที่ดีทำให้ implementation เหลือเพียงการ "แปล spec เป็น code" ไม่ใช่การ "เดาว่าต้องทำอะไร"

**สัญญาณที่ story ยังไม่พร้อม:**
- AC เขียนว่า "ทำงานได้ถูกต้อง" โดยไม่บอกว่า "ถูกต้อง" วัดยังไง
- ไม่มีระบุ error states และ edge cases
- ยังไม่รู้ว่า files ไหนต้องแก้บ้าง

---

#### 6. เขียน Test ก่อน Implement (Test-Driven Development)

**ทำอะไร:** เขียน failing test ก่อน → เขียน code ให้ test ผ่าน → refactor โดยไม่ให้ test พัง (Red-Green-Refactor cycle)

**ทำไมต้องเขียน Test ก่อน:** การเขียน test ก่อนบังคับให้คิดถึง behavior ที่ต้องการก่อน implementation — ทำให้ design ชัดขึ้น ถ้าเขียน test ทีหลัง นักพัฒนามักเขียน test ที่ "test ว่าโค้ดทำอะไร" ไม่ใช่ "test ว่าโค้ดควรทำอะไร" ซึ่งต่างกันมาก นอกจากนี้ test suite ที่ครบถ้วนทำให้ refactor ได้อย่างมั่นใจ

**ผลลัพธ์ที่ได้:** Code ที่มี test coverage ตั้งแต่แรก ไม่ใช่การ retrofit tests ในภายหลัง

---

#### 7. Implement ทีละ Task เล็กๆ (Incremental Implementation)

**ทำอะไร:** Build ทีละ story ตามลำดับที่วางไว้ ไม่ implement หลาย feature พร้อมกัน

**ทำไมไม่ควร implement ทั้งหมดพร้อมกัน:** การ merge หลาย feature พร้อมกันทำให้ debug ยากมากเมื่อมีปัญหา — ไม่รู้ว่า bug มาจาก feature ไหน Incremental approach ทำให้ทุก state ของ codebase ยังทำงานได้ ง่ายต่อการ rollback และง่ายต่อการหา regression

---

#### 8. Review ก่อน Merge (Code Review)

**ทำอะไร:** ให้คนอื่น (หรือ AI reviewer) ตรวจ code ก่อน merge เข้า main branch โดยมองหา bugs, security issues, performance problems, และ spec violations

**ทำไมต้องทำก่อน Merge:** Developer มองไม่เห็น bug ในโค้ดตัวเองได้ดีเท่าคนอื่น เพราะรู้ว่าตัวเองตั้งใจจะทำอะไร — ซึ่งทำให้สมองอ่านสิ่งที่ตั้งใจเขียน ไม่ใช่สิ่งที่เขียนจริงๆ Code review อย่างน้อย 1 คน (หรือ AI) ลดจำนวน bugs ที่ไปถึง production ลงได้อย่างมีนัยสำคัญ

**สิ่งที่ review ควรหา:**
- Logic bugs และ edge cases ที่ test ไม่ได้ cover
- Security vulnerabilities
- Performance issues
- Deviation จาก spec และ acceptance criteria
- Code ที่ re-implement สิ่งที่มีอยู่แล้ว

---

#### 9. ทบทวนและปรับปรุง (Retrospective)

**ทำอะไร:** ท้าย sprint หรือ milestone ทบทวนว่าอะไรได้ผล อะไรไม่ได้ผล และจะเปลี่ยนอะไรใน iteration ถัดไป

**ทำไมต้องทำ:** Software development คือ process ที่ต้องเรียนรู้และปรับปรุงตลอดเวลา ทีมที่ไม่ retrospective มักทำผิดซ้ำ เพราะไม่เคยหยุดมองว่าอะไรทำให้ช้าหรือทำให้เกิด bugs บ่อย

---

### ทำไมลำดับถึงสำคัญ — มองจาก Cost of Change

หลักการสำคัญที่สุดใน SE คือ **"ยิ่งค้นพบปัญหาเร็ว ยิ่งแก้ถูก"**

```
ขั้นตอน          | ถ้าพบข้อผิดพลาดตอนนี้ | ถ้าพบตอน Production
-----------------|----------------------|--------------------
Problem Research | แก้ความเข้าใจ         | สร้าง wrong product
Requirements     | แก้เอกสาร            | รื้อ feature ทั้งหมด
Architecture     | เปลี่ยน design        | refactor ระบบทั้งหมด
UX Design        | แก้ mockup            | rebuild components
Stories          | แก้ AC               | implement ผิด spec
Tests            | แก้ test             | debug โดยไม่มี safety net
Implementation   | fix + retest         | hotfix + rollback risk
Code Review      | แก้ก่อน merge        | revert + fix in production
```

การข้ามขั้นตอนใดขั้นตอนหนึ่งไม่ได้ "ประหยัดเวลา" — มันแค่เลื่อนเวลาจ่ายออกไป พร้อม "ดอกเบี้ย" ที่แพงกว่าเดิมมาก

---

### ความสัมพันธ์กับ BMAD

BMAD ออกแบบมาเพื่อให้ทำตาม practices เหล่านี้ได้อย่างมีวินัยแม้เวลาทำงานกับ AI:

| SE Practice | BMAD Skill ที่รองรับ |
|---|---|
| Problem Understanding | `/bmad-domain-research`, `/bmad-market-research` |
| Requirements Definition | `/bmad-create-prd`, `/bmad-validate-prd` |
| Architecture | `/bmad-create-architecture` |
| UX Design | `/bmad-ux` |
| Task Decomposition | `/bmad-create-epics-and-stories`, `/bmad-create-story` |
| Test-Driven Development | `/bmad-dev-story` (Red-Green-Refactor) |
| Incremental Implementation | `/bmad-sprint-planning`, `/bmad-dev-story` |
| Code Review | `/bmad-code-review` |
| Retrospective | `/bmad-retrospective`, `/bmad-correct-course` |

---

## 1. BMAD คืออะไร

BMAD ย่อมาจาก **Business-driven Method for AI-assisted Development** คือ workflow สำหรับพัฒนา software โดยมี AI coding agent เป็นผู้ช่วย

**ปัญหาที่ BMAD แก้:**
> AI agent เก่งมากในการ execute งาน แต่แย่มากในการรู้ว่าต้อง execute *อะไร* ถ้าไม่มี specification ที่ดีพอ

วิธีแก้ของ BMAD คือ **วาง planning ก่อน coding เสมอ** — ผลิต artifact ที่มีคุณภาพสูง (PRD, Architecture, UX spec, Stories) *ก่อน* ที่จะเขียน code แม้แต่บรรทัดเดียว

**ผลลัพธ์:** AI coding agent มีข้อมูลครบพอที่จะ implement ถูกต้องตั้งแต่ครั้งแรก — ไม่ต้องเดา ไม่ต้องถาม ไม่ต้อง rebuild

### ทำไม Planning ก่อน ถึงสำคัญ

ยิ่งค้นพบข้อผิดพลาดเร็วเท่าไหร่ ยิ่งแก้ได้ถูกเท่านั้น:

| พบข้อผิดพลาดตอน | เวลาในการแก้ |
|---|---|
| อยู่ใน PRD | ~5 นาที |
| อยู่ใน Architecture | ~30 นาที |
| อยู่ใน UX spec | ~20 นาที |
| อยู่ใน Story AC | ~10 นาที |
| หลัง implement ไปแล้ว | หลายชั่วโมง + regression risk |

### Greenfield vs. Brownfield

- **Greenfield:** เริ่มโปรเจคใหม่ตั้งแต่ต้น เริ่มที่ Phase 1
- **Brownfield:** ต่อยอดจาก codebase ที่มีอยู่แล้ว ข้ามไปยัง phase ที่ต้องการได้เลย เช่น Phase 2 (PRD สำหรับ feature ใหม่) หรือ Phase 5 (เพิ่ม story ใหม่เข้า backlog)

---

## 2. วิธีเรียกใช้ Skill

พิมพ์ชื่อ skill นำหน้าด้วย `/` ใน Claude Code:

```
/ชื่อ-skill
```

หรือจะใส่ context เพิ่มด้วยก็ได้:

```
/ชื่อ-skill ข้อความหรือ context ที่ต้องการ
```

**ตัวอย่าง:**
```
/bmad-create-prd ฉันอยากสร้างแอปจัดการงานสำหรับทีม remote
```

Skill ทุกตัวเป็นแบบ interactive — จะทักทาย ถามคำถาม และ guide ทีละขั้นตอนเอง ไม่จำเป็นต้องรู้ internal ของมัน แค่เรียกใช้แล้วตอบคำถามที่มันถาม

---

## 3. ภาพรวม Workflow ทั้งหมด

```
RESEARCH
  /bmad-domain-research         ← เข้าใจ domain ของปัญหา
  /bmad-market-research         ← เข้าใจ user และ คู่แข่ง
  /bmad-product-brief           ← align vision ในหน้าเดียว
    ↓
PRODUCT DEFINITION
  /bmad-create-prd              ← Product Requirements Document เต็มรูปแบบ
  /bmad-validate-prd            ← ตรวจสอบคุณภาพ PRD
    ↓
ARCHITECTURE
  /bmad-create-architecture     ← ทุก technical decision พร้อม justification
    ↓
UX DESIGN
  /bmad-ux                      ← DESIGN.md + EXPERIENCE.md + validation
    ↓
EPICS & STORIES
  /bmad-create-epics-and-stories  ← แปลง PRD เป็น developer-ready stories
  /bmad-generate-project-context  ← รวม decisions สำคัญไว้ในไฟล์เดียว
  /bmad-check-implementation-readiness  ← ด่านสุดท้ายก่อนเริ่ม code
    ↓
SPRINT PLANNING
  /bmad-sprint-planning         ← จัด stories เป็น sprint, track status
    ↓
IMPLEMENTATION (วนซ้ำทุก story)
  /bmad-create-story            ← สร้าง story file ที่ enrich แล้ว
  /bmad-dev-story               ← implement (red-green-refactor)
  /bmad-code-review             ← adversarial review 3 reviewers
    ↓
RETROSPECTIVE & MAINTENANCE
  /bmad-retrospective           ← review ท้าย sprint
  /bmad-correct-course          ← เปลี่ยนทิศทางกลางโปรเจค
```

แต่ละขั้นตอนผลิตเอกสาร และแต่ละเอกสาร commit เข้า git รวมกันแล้วกลายเป็น "second brain" ของโปรเจค — developer คนใหม่อ่านได้เข้าใจทุกอย่างโดยไม่ต้องถามใคร

---

## 4. Phase 1 — Research & Discovery

### `/bmad-domain-research`

**ทำอะไร:** Research ลึกใน domain ที่โปรเจคจะดำเนินอยู่ ผลิต report ที่ครอบคลุม vocabulary, key players, ข้อจำกัดด้าน regulation, market dynamics และ technical landscape

**ใช้เมื่อไหร่:** ก่อนเขียน PRD — โดยเฉพาะถ้ากำลังสร้างสิ่งในโดเมนที่ไม่ถนัด เช่น fintech, healthcare, logistics, legal

**ได้อะไร:** Report เกี่ยวกับ domain concepts, terminology, ข้อจำกัด และ open questions สำหรับนำไปใส่ใน PRD

**ตัวอย่าง:**
```
/bmad-domain-research ฉันกำลังสร้าง platform สำหรับนักลงทุนรายย่อยในตลาดหุ้น
```

---

### `/bmad-market-research`

**ทำอะไร:** Research ความต้องการของ user, คู่แข่ง, ช่องว่างใน market, และ positioning

**ใช้เมื่อไหร่:** ก่อนหรือระหว่างเขียน PRD เมื่อต้องการเข้าใจว่าใครกำลังแก้ปัญหาเดิมอยู่ และผลิตภัณฑ์ของเราต่างออกไปอย่างไร

**ตัวอย่าง:**
```
/bmad-market-research คู่แข่งและ user needs สำหรับเครื่องมือวิเคราะห์ข่าวการเงินด้วย AI
```

---

### `/bmad-product-brief`

**ทำอะไร:** สร้าง product brief แบบกระชับหนึ่งหน้า — ปัญหา, solution, user เป้าหมาย, จุดต่างจากคู่แข่ง สั้นกว่า PRD ใช้สำหรับ align stakeholder ก่อนลงทุนเวลาทำ PRD เต็ม

**ใช้เมื่อไหร่:** เมื่ออยากทดสอบว่า idea ชัดเจนพอก่อนเริ่ม planning จริงจัง หรือเมื่อต้องสื่อสารโปรเจคให้คนที่ไม่ต้องการ PRD ละเอียด

**ตัวอย่าง:**
```
/bmad-product-brief แอป AI ที่สรุปข่าวตลาดหุ้นเป็นภาษาเข้าใจง่าย
```

---

### `/bmad-prfaq`

**ทำอะไร:** สร้างเอกสาร PR/FAQ แบบ Amazon — press release สมมติและ FAQ ที่ตอบคำถามที่ลูกค้าจะถามตอน launch บังคับให้คิดถึง customer value ก่อนสร้าง

**ใช้เมื่อไหร่:** ก่อนเขียน PRD โดยเฉพาะสำหรับ consumer product ที่คำถาม "ลูกค้าจะพูดถึงสิ่งนี้ว่าอะไร?" มีความสำคัญ

**ตัวอย่าง:**
```
/bmad-prfaq สำหรับแอปมือถือที่อธิบายข่าวตลาดหุ้นเป็นภาษาไทยเข้าใจง่าย
```

---

### `/bmad-brainstorming`

**ทำอะไร:** Brainstorm แบบ structured — รับ topic หรือปัญหา แล้วผลิตหลาย options และ angles เพื่อ evaluate เป็นเครื่องมือสร้าง options ไม่ใช่ตัดสินใจ

**ใช้เมื่อไหร่:** เมื่อติดอยู่กับทิศทาง, อยากสำรวจหลาย approach ก่อนเลือก หรือต้องการ ideas ใหม่

**ตัวอย่าง:**
```
/bmad-brainstorming วิธีนำเสนอ market sentiment ให้นักลงทุนทั่วไปเข้าใจได้
```

---

### `/bmad-investigate`

**ทำอะไร:** Research ลึกในคำถามเฉพาะจุด — technical, product, หรือ domain ละเอียดกว่า `/bmad-domain-research` เหมาะสำหรับคำถามที่มีขอบเขตชัดเจน

**ใช้เมื่อไหร่:** เมื่อมี Open Question ใน PRD ที่ต้องการข้อมูลจริงก่อน resolve ได้ เช่น "API ไหนให้ข้อมูลหุ้น real-time บ้าง?" หรือ "กฎหมาย AI ด้านการเงินในไทยมีอะไรบ้าง?"

**ตัวอย่าง:**
```
/bmad-investigate data provider ไหนให้ข้อมูลตลาดหลักทรัพย์ไทย real-time ผ่าน API
```

---

## 5. Phase 2 — Product Definition

### `/bmad-create-prd` (หรือ `/bmad-prd`)

**ทำอะไร:** ขั้นตอน planning ที่สำคัญที่สุด สัมภาษณ์คุณเหมือน Senior PM แล้วเขียน Product Requirements Document ที่ครบถ้วน ครอบคลุม:

- **Functional Requirements** — ทุก feature มีหมายเลข traceable
- **Non-Functional Requirements** — performance, reliability, security, accessibility, compliance
- **User Personas** — ผู้ใช้ที่ตั้งชื่อจริงพร้อม context และข้อจำกัดที่ realistic
- **User Journeys** — end-to-end flow จากมุมมองของผู้ใช้
- **Open Questions** — สิ่งที่ต้องตัดสินใจก่อนเริ่ม develop ได้
- **Out-of-Scope** — ประกาศชัดเจนว่าอะไรจะ *ไม่* สร้าง

**ใช้เมื่อไหร่:** เริ่มต้นทุกโปรเจค หรือทุกครั้งที่มี feature scope ใหม่ขนาดใหญ่ หลังจาก research เสร็จแล้ว

**ได้อะไร:** เอกสาร PRD บันทึกไว้ใน `_bmad-output/planning-artifacts/prds/`

**ตัวอย่าง:**
```
/bmad-create-prd
```
*ตอบคำถามที่ agent ถาม — มันจะถามเกี่ยวกับ user personas, requirements, ข้อจำกัด และขอบเขต*

---

### `/bmad-edit-prd`

**ทำอะไร:** เปิด PRD เดิมเพื่อแก้ไขแบบ structured — เพิ่ม/ลบ/เปลี่ยน requirement โดยไม่ต้องเขียนใหม่ทั้งหมด

**ใช้เมื่อไหร่:** เมื่อ requirement เปลี่ยน, มี stakeholder feedback ใหม่, หรือต้อง resolve Open Questions ที่ค้างอยู่

**ตัวอย่าง:**
```
/bmad-edit-prd ต้องการเพิ่ม requirement สำหรับ push notification
```

---

### `/bmad-validate-prd`

**ทำอะไร:** ตรวจสอบคุณภาพ PRD อย่างอิสระ — หา requirement ที่ vague, NFR ที่ขาดหาย, AC ที่ test ไม่ได้, ช่องว่างระหว่าง persona กับ feature, Open Question ที่ยังไม่ได้ resolve

**ใช้เมื่อไหร่:** หลังเขียน PRD เสร็จ ก่อนไป Architecture

**ได้อะไร:** Validation report พร้อม findings แยกตาม severity (critical, major, minor)

**ตัวอย่าง:**
```
/bmad-validate-prd
```

---

## 6. Phase 3 — Architecture

### `/bmad-create-architecture`

**ทำอะไร:** อ่าน PRD (และ codebase ที่มีอยู่สำหรับ brownfield) แล้วเขียน Architecture Decision Document ที่ทุก decision มีการอ้างอิงถึง requirement ที่รองรับ

ครอบคลุม:
- Technology stack และเหตุผลที่เลือก
- Data models และ schema decisions
- API design patterns
- Security และ authentication
- Testing infrastructure
- Performance strategies (caching, ISR, CDN ฯลฯ)
- Cross-cutting concerns (error handling, logging, timezone rules ฯลฯ)
- Directory structure และ naming conventions

**ใช้เมื่อไหร่:** หลัง PRD ผ่าน validation Architecture ต้องมาก่อน UX และ Stories เสมอ เพราะ tech constraints กำหนดว่าทำอะไรได้บ้าง

**ได้อะไร:** `_bmad-output/planning-artifacts/architecture.md` — เอกสาร technical อ้างอิงหลัก

**ตัวอย่าง:**
```
/bmad-create-architecture
```

---

### `/bmad-technical-research`

**ทำอะไร:** Research คำถาม technical เฉพาะ — เปรียบเทียบ library, ความสามารถของ API, approach ในการ implement ผลิต report พร้อม recommendation

**ใช้เมื่อไหร่:** เมื่อต้องตัดสินใจ technical ระหว่างทำ Architecture แต่ต้องการข้อมูลเพิ่ม

**ตัวอย่าง:**
```
/bmad-technical-research เปรียบเทียบ Zustand กับ Jotai สำหรับ server state ใน Next.js 15
```

---

## 7. Phase 4 — UX Design

### `/bmad-ux`

**ทำอะไร:** เป็น UX facilitator ไม่ใช่ designer — ดึง vision ของคุณออกมาผ่านคำถาม, สร้าง visual tools และ mockup, แล้วบันทึก decisions ทั้งหมดในเอกสาร 2 ชิ้น:

**`DESIGN.md`** — Visual identity spine:
- Color tokens พร้อม hex values และ usage rules
- Typography scale
- Spacing system
- Component visual specs (anatomy, states, variants)
- Do's and Don'ts

**`EXPERIENCE.md`** — Behavioral spine:
- Information Architecture (ทุก screen และ contents)
- Component behaviors (พฤติกรรมตอบสนองต่อ user actions)
- State patterns (loading, error, empty, stale, pending)
- Accessibility requirements (WCAG 2.1 AA)
- User flows พร้อม named protagonists

หลังผลิตเอกสารแล้ว จะรัน validation โดยใช้ parallel review subagents:
- **Rubric walker** — ตรวจ coverage และความครบถ้วน
- **Accessibility reviewer** — audit WCAG 2.1 AA
- **Compliance reviewer** — ตรวจ regulatory requirements (สำคัญมากสำหรับ fintech, health, legal)

**ใช้เมื่อไหร่:** หลัง Architecture เสร็จ ก่อนเขียน Stories UX spines กลายเป็น reference หลักที่ทุก story AC อ้างถึง

**ได้อะไร:** `DESIGN.md`, `EXPERIENCE.md`, validation reports, และ HTML mockup หน้าสำคัญๆ บันทึกไว้ใน `_bmad-output/planning-artifacts/ux-designs/`

**ตัวอย่าง:**
```
/bmad-ux
```
*Agent จะถามเกี่ยวกับ brand, screens ที่ต้องการ, user preferences และทิศทางการออกแบบ*

> **สำคัญ:** `DESIGN.md` และ `EXPERIENCE.md` คือ source of truth — ถ้า mockup ขัดแย้งกับ spine, spine ชนะ ถ้า implementation ขัดแย้งกับ spine, spine ชนะ

---

## 8. Phase 5 — Epics & Stories

### `/bmad-create-epics-and-stories`

**ทำอะไร:** Workflow 4 ขั้นตอนแบบ collaborative ที่แปลง PRD, Architecture, และ UX spines เป็น developer-ready stories

**ขั้นตอนที่ 1:** ดึง requirement ทั้งหมดจากทุก document มารวมเป็น inventory เดียว

**ขั้นตอนที่ 2:** เสนอโครงสร้าง epic — กลุ่มของ stories ที่รวมกันแล้ว deliver capability ที่ user เห็นได้ คุณ review และกำหนด grouping logic

**ขั้นตอนที่ 3:** เขียน stories ทีละ epic แต่ละ story มี:
- User/system voice ("As a [user type]…")
- Given/When/Then acceptance criteria ละเอียดพอที่จะ implement ได้โดยไม่ต้องถาม
- อ้างอิง FR และ NFR ที่ story นี้รองรับ

**ขั้นตอนที่ 4:** Coverage matrix และ dependency validation

**ใช้เมื่อไหร่:** หลัง UX design เสร็จ นี่คือขั้นตอน planning สุดท้ายก่อนเริ่ม code

**ได้อะไร:** `_bmad-output/planning-artifacts/epics.md` — backlog ครบถ้วนพร้อม code

**ตัวอย่าง:**
```
/bmad-create-epics-and-stories
```

> **คำแนะนำสำคัญ:** เมื่อ agent เสนอแต่ละ epic ให้ review อ่านจริงๆ ทุก story กลายเป็น developer task ถ้า AC ผิด แก้ตอนนี้เลย — ไม่ใช่ตอน implement

---

### `/bmad-generate-project-context`

**ทำอะไร:** อ่าน artifact ทั้งหมดแล้ว compress กฎที่สำคัญที่สุดไว้ในไฟล์เดียว ไฟล์นี้จะถูก load อัตโนมัติโดย dev-story และ code-review skills ทุก session

**ใช้เมื่อไหร่:** หลัง stories สร้างเสร็จ ก่อนเริ่ม implement รันครั้งเดียว

**ได้อะไร:** `_bmad-output/project-context.md` — โดยทั่วไปมี 50–100 critical rules ครอบคลุม architecture constraints, forbidden patterns, required patterns, และ conventions

**ตัวอย่าง:**
```
/bmad-generate-project-context
```

---

### `/bmad-check-implementation-readiness`

**ทำอะไร:** Validation อิสระ 6 ขั้นตอนที่เป็น final gate ก่อนเริ่ม code

1. ค้นหา artifact ทั้งหมด และ flag duplicates หรือ gaps
2. ดึง FR และ NFR ทั้งหมดจาก PRD ใหม่
3. Map FR/NFR ทุกข้อไปยัง story ที่ cover มัน (coverage matrix)
4. ตรวจว่า UX spines consistent กับ PRD และ Architecture
5. Review คุณภาพ epic และ story (vague AC, forward dependencies, missing spec references)
6. ผลิต readiness verdict พร้อม specific blockers

**ใช้เมื่อไหร่:** หลัง stories สร้างเสร็จและมี project-context.md แล้ว ก่อนเขียน code story แรก อย่า skip step นี้

**ได้อะไร:** `_bmad-output/planning-artifacts/implementation-readiness-report.md` — coverage matrix และ verdict เป็นลายลักษณ์อักษร (READY / CONDITIONALLY READY / NOT READY พร้อม specific blockers)

**ตัวอย่าง:**
```
/bmad-check-implementation-readiness
```

---

## 9. Phase 6 — Readiness & Documentation

### `/bmad-agent-tech-writer` (Paige)

**ทำอะไร:** เปิด Technical Writer persona "Paige" — อ่าน artifact ทั้งหมดแล้วผลิต developer documentation ครอบคลุม:

- `README.md` พร้อม architecture overview, setup instructions, และ API reference
- Workflow guides และ onboarding docs
- API documentation
- Component documentation
- Documentation ทุกชนิดที่โปรเจคต้องการ

**ใช้เมื่อไหร่:** หลัง readiness check ผ่าน เพื่อผลิต documentation สำหรับ onboard developer ใหม่ และหลัง milestone สำคัญเพื่ออัปเดต docs

**ตัวอย่าง:**
```
/bmad-agent-tech-writer เขียน README สมบูรณ์สำหรับโปรเจคนี้
/bmad-agent-tech-writer อัปเดต workflow guide ให้สะท้อน patterns ใหม่ที่เราสร้างขึ้น
```

---

### `/bmad-document-project`

**ทำอะไร:** Document โปรเจคที่มีอยู่แล้วโดยอ่าน codebase — ผลิต documentation ครอบคลุม architecture, components, API endpoints, และ conventions

**ใช้เมื่อไหร่:** เมื่อเข้าร่วมโปรเจคที่ไม่มี documentation หรือ docs เก่ามากจนใช้ไม่ได้

---

### `/bmad-shard-doc`

**ทำอะไร:** แยก document ขนาดใหญ่เป็นไฟล์เล็กๆ หลายไฟล์ เพื่อจัดการ context ได้ดีขึ้นในโปรเจคขนาดใหญ่

**ใช้เมื่อไหร่:** เมื่อ `epics.md` หรือ `architecture.md` ใหญ่เกิน ~100KB และ dev agent เริ่มมีปัญหา context window

---

### `/bmad-index-docs`

**ทำอะไร:** สร้าง index สำหรับ navigate เอกสารทั้งหมดในโปรเจค

**ใช้เมื่อไหร่:** เมื่อโปรเจคมีเอกสารหลายไฟล์และต้องการจุดเข้าถึงเดียว

---

## 10. Phase 7 — Sprint Planning

### `/bmad-sprint-planning`

**ทำอะไร:** อ่าน epics และ stories แล้วสร้าง `sprint-status.yaml` ที่ track status ของทุก story (backlog → ready-for-dev → in-progress → done) ให้จัด stories เป็น sprint และกำหนดลำดับ development

**ใช้เมื่อไหร่:** หลัง readiness check ผ่าน รันครั้งเดียวเพื่อ initialize sprint tracking

**ได้อะไร:** `_bmad-output/implementation-artifacts/sprint-status.yaml`

**ตัวอย่าง:**
```
/bmad-sprint-planning
```

---

### `/bmad-sprint-status`

**ทำอะไร:** แสดงสถานะปัจจุบันของ sprint — stories ไหน done, in-progress, ready, backlog

**ใช้เมื่อไหร่:** ต้องการ overview ว่าโปรเจคอยู่ที่ไหน

**ตัวอย่าง:**
```
/bmad-sprint-status
```

---

### `/bmad-retrospective`

**ทำอะไร:** Facilitate retrospective แบบ structured — review สิ่งที่ทำได้, สิ่งที่ defer, patterns ที่พบ, และสิ่งที่ควรเปลี่ยนใน sprint ถัดไป

**ใช้เมื่อไหร่:** ท้าย sprint หรือ epic ก่อนเริ่ม sprint ถัดไป

**ตัวอย่าง:**
```
/bmad-retrospective
```

---

### `/bmad-correct-course`

**ทำอะไร:** Workflow สำหรับเปลี่ยนทิศทางโปรเจคกลางคัน — แก้ PRD, เพิ่ม/ลบ stories, เปลี่ยน epic scope, อัปเดต architecture decisions แล้ว propagate การเปลี่ยนแปลงไปยัง artifact ที่ affected ทั้งหมดโดยอัตโนมัติ

**ใช้เมื่อไหร่:** เมื่อ requirement เปลี่ยน, ต้อง cut feature, มีข้อมูลใหม่ที่ invalidate decisions เดิม หรือ epic structure ต้องปรับกลางโปรเจค

> **ใช้ skill นี้แทนการแก้ document ด้วยมือ** การแก้ manual โดยไม่ propagate ทำให้เกิด inconsistency ระหว่าง artifact ซึ่งทำให้ AI agent และ developer สับสน

**ตัวอย่าง:**
```
/bmad-correct-course เราต้องตัด real-time pricing widget ออกจาก scope
```

---

## 11. Phase 8 — Implementation Loop

Core development cycle วนซ้ำสำหรับทุก story

### `/bmad-create-story`

**ทำอะไร:** อ่าน sprint status, หา story ถัดไปใน backlog, แล้วสร้างไฟล์ implementation guide ที่ enrich แล้ว — ละเอียดกว่าการ copy จาก `epics.md` มาก

**ครอบคลุม:**
- Acceptance criteria จาก epic
- Architecture rules ที่เกี่ยวข้องกับ story นี้โดยเฉพาะ
- Component specs จาก DESIGN.md และ EXPERIENCE.md
- Files ที่ต้องสร้างและแก้ไข
- Code patterns ที่ต้องใช้และ anti-patterns ที่ต้องหลีกเลี่ยง
- Test requirements
- Learnings จาก stories ก่อนหน้าใน epic เดียวกัน

**ใช้เมื่อไหร่:** ก่อนเริ่มทุก story — auto-discover story ถัดไป หรือระบุ story ID ก็ได้

**ได้อะไร:** Story file ใน `_bmad-output/implementation-artifacts/` เช่น `2-3-navbar-and-layout.md`

**ตัวอย่าง:**
```
/bmad-create-story
```
*(auto-discover story ถัดไปใน backlog)*

```
/bmad-create-story please create story 3-2
```
*(ระบุ story ที่ต้องการ)*

---

### `/bmad-dev-story`

**ทำอะไร:** AI coding agent ที่ implement story แบบ end-to-end ตาม discipline อย่างเคร่งครัด:

**Red phase:** เขียน failing tests ก่อน — ตรวจสอบว่า test มีความหมายจริงๆ  
**Green phase:** เขียน code ขั้นต่ำสุดเพื่อให้ tests ผ่าน  
**Refactor phase:** ทำความสะอาด code ขณะที่ tests ยังผ่านอยู่  
**Validation:** Run full test suite, TypeScript check, zero regressions

Agent ทำงานตาม Tasks/Subtasks checklist ใน story file และจะ mark task ว่า done เฉพาะเมื่อ tests ผ่านจริงๆ เท่านั้น ไม่มีการโกง

**ใช้เมื่อไหร่:** หลัง `/bmad-create-story` สร้าง story file แล้ว

**ตัวอย่าง:**
```
/bmad-dev-story
```
*(auto-discover story ที่ ready-for-dev)*

```
/bmad-dev-story _bmad-output/implementation-artifacts/2-4-sentimentbadge.md
```
*(ระบุ story file โดยตรง)*

---

### `/bmad-code-review`

**ทำอะไร:** Quality gate หลัง implement เสร็จ รัน adversarial reviewers 3 คน พร้อมกัน แต่ละคนมีบริบทต่างกัน:

| Reviewer | บริบทที่ได้รับ | ล่าหา |
|---|---|---|
| **Blind Hunter** | diff เท่านั้น | Logic bugs, inverted conditions, null deref, CSS conflicts, off-by-one |
| **Edge Case Hunter** | diff + อ่าน project ทั้งหมด | Boundary conditions, API contract gaps, test coverage gaps, type safety |
| **Acceptance Auditor** | diff + story spec | AC violations, spec deviations, skeleton mismatches |

**หลัง parallel review มี triage step:**
1. **Deduplicate** — bug เดียวกันจาก 2 reviewers → เก็บแค่อันเดียว
2. **Classify** — `patch` (แก้ตอนนี้), `defer` (pre-existing/นอก scope), `dismiss` (false positive)
3. **Present** — summary ให้คุณตัดสินใจ
4. **Apply patches** — แก้ทีเดียวหมดหรือเลือกบางส่วน
5. **Log deferred** → `_bmad-output/implementation-artifacts/deferred-work.md` พร้อม reason

**ใช้เมื่อไหร่:** หลัง `/bmad-dev-story` เสร็จและ tests ผ่านทั้งหมด ก่อน commit story ว่า done

**ตัวอย่าง:**
```
/bmad-code-review
```

> **อย่า skip step นี้** Adversarial reviewers catch สิ่งที่ตัวเองอ่านโค้ดตัวเองไม่เห็น 3 lenses อิสระที่ไม่ share context กัน ค้นพบ bug ที่ reviewer คนเดียวพลาดเสมอ

---

### `/bmad-quick-dev`

**ทำอะไร:** Implementation path ขนาดเบาสำหรับงานเล็กๆ ที่ไม่ต้องการ story file เต็มรูปแบบ — bug fix, UI tweak เล็กน้อย, config change

**ใช้เมื่อไหร่:** งานที่ชัดเจนและแตะ component เดียว อย่าใช้กับงานที่ affect หลาย component หรือต้องการ architectural decisions

**ตัวอย่าง:**
```
/bmad-quick-dev แก้ sort order ของ news feed ให้เรียงจากใหม่ไปเก่า
```

---

### `/bmad-spec`

**ทำอะไร:** ผลิต technical specification ที่แน่นสำหรับ feature, component, หรือ API endpoint เฉพาะ — ละเอียดกว่า story แต่ structured กว่า prompt

**ใช้เมื่อไหร่:** เมื่อต้องการ implementation detail มากกว่าที่ story ให้ไว้ หรือเมื่อส่ง task ให้ developer คนอื่น

**ตัวอย่าง:**
```
/bmad-spec เขียน spec สำหรับ SentimentBadge component รวมทุก state และ aria patterns
```

---

## 12. Agent Personas

BMAD มี agent personas ที่เป็น interactive assistant — active ตลอด session ไม่ใช่แค่ single workflow เหมาะเมื่อมีหลายงานที่เกี่ยวข้องกันใน session เดียวและอยากให้ context carry ต่อกัน

### `/bmad-agent-pm` — James (Product Manager)

รัน PRD workflows, ตอบคำถาม product, ช่วย prioritize features, guide product decisions

**ตัวอย่าง:**
```
/bmad-agent-pm ฉันต้อง re-scope MVP และอัปเดต PRD
```

---

### `/bmad-agent-architect` — Winston (Architect)

สร้าง/อัปเดต architecture documents, ตอบคำถาม architecture, evaluate technical tradeoffs

**ตัวอย่าง:**
```
/bmad-agent-architect ช่วยออกแบบ webhook ingestion และ deduplication system
```

---

### `/bmad-agent-ux-designer` — Sally (UX Designer)

รัน UX workflow ครบ — สร้างและอัปเดต DESIGN.md และ EXPERIENCE.md, รัน validation

**ตัวอย่าง:**
```
/bmad-agent-ux-designer มา redesign mobile layout สำหรับ news feed กัน
```

---

### `/bmad-agent-dev` — Alex (Developer)

Implement stories, ตอบคำถาม implementation, review code, อธิบายว่า code เดิมเกี่ยวข้องกับ spec อย่างไร

**ตัวอย่าง:**
```
/bmad-agent-dev ช่วย implement webhook deduplication logic
```

---

### `/bmad-agent-analyst` — Mary (Business Analyst)

Research, วิเคราะห์ requirements, หา gaps, ผลิต structured reports

**ตัวอย่าง:**
```
/bmad-agent-analyst วิเคราะห์ competitive landscape สำหรับ AI financial tools ในเอเชียตะวันออกเฉียงใต้
```

---

## 13. Skills ด้าน Review & Quality

### `/bmad-review-adversarial-general`

**ทำอะไร:** Adversarial review สำหรับ artifact ใดก็ได้ ไม่จำกัดแค่ code diff — PRD text, UX spec, API design, document ทุกชนิด หาช่องโหว่, missing cases, และ contradictions

**ตัวอย่าง:**
```
/bmad-review-adversarial-general review webhook ingestion design สำหรับ failure modes
```

---

### `/bmad-review-edge-case-hunter`

**ทำอะไร:** ล่าหา edge cases และ boundary conditions ใน code หรือ specification โดยเฉพาะ

**ใช้เมื่อไหร่:** หลัง implement feature ที่มี boundary conditions ซับซ้อน — pagination, concurrent writes, retry logic, async race conditions

---

### `/bmad-editorial-review-prose`

**ทำอะไร:** Review คุณภาพการเขียนของ documentation — ความชัดเจน, tone, consistency, readability

**ใช้เมื่อไหร่:** หลังเขียน/อัปเดต docs ก่อน share กับทีมหรือ publish

---

### `/bmad-editorial-review-structure`

**ทำอะไร:** Review โครงสร้างของ document — ลำดับ section, information hierarchy, heading consistency, navigation

**ใช้เมื่อไหร่:** เมื่อ document รู้สึก navigate ยาก หรือ structure เปลี่ยนไปมากจากการแก้หลายรอบ

---

### `/bmad-qa-generate-e2e-tests`

**ทำอะไร:** สร้าง end-to-end test specifications จาก user journeys ใน PRD และ EXPERIENCE.md ครอบคลุม happy paths, edge cases, และ error states

**ใช้เมื่อไหร่:** หลัง implement เสร็จ (ต่อ epic หรือรวม) เพื่อผลิต QA test plan

**ตัวอย่าง:**
```
/bmad-qa-generate-e2e-tests สำหรับ news feed และ article detail flow
```

---

## 14. Skills เสริมและ Utility

### `/bmad-help`

**ทำอะไร:** อธิบาย skill ใดก็ได้, workflow, หรือ concept ของ BMAD จุดแรกที่ควรไปเมื่อไม่แน่ใจว่าต้องใช้ skill ไหน

**ตัวอย่าง:**
```
/bmad-help ต่างกันยังไงระหว่าง bmad-create-story กับ bmad-dev-story
```

---

### `/bmad-advanced-elicitation`

**ทำอะไร:** เทคนิค interview และ elicitation ขั้นสูงสำหรับดึง requirement ที่ซับซ้อนหรืออธิบายได้ยากออกมา มีประโยชน์เมื่อคำถาม PRD มาตรฐานดึงสิ่งที่ต้องการออกมาไม่ครบ

**ใช้เมื่อไหร่:** เมื่อรู้ว่าต้องการอะไร แต่พูดออกมาเป็น requirement ไม่ถูก หรือเมื่อทำงานกับ domain expert ที่ต้องการคำถาม guided

---

### `/bmad-checkpoint-preview`

**ทำอะไร:** แสดง preview สถานะปัจจุบันของ planning artifacts — อะไร decided แล้ว, อะไร draft, อะไรยังค้างอยู่

**ใช้เมื่อไหร่:** เมื่อกลับมาที่โปรเจคหลังหยุดพัก หรือเมื่อส่งงานต่อให้ developer คนอื่น

---

### `/bmad-customize`

**ทำอะไร:** Guide การ customize BMAD สำหรับโปรเจค — ตั้ง defaults เฉพาะโปรเจค, ปรับ agent personas, ปรับ workflow steps, config output paths

**ใช้เมื่อไหร่:** ครั้งเดียวตอนเริ่มโปรเจคใหม่

---

### `/bmad-party-mode`

เพิ่ม energy และความสนุกสนานให้ BMAD sessions ไม่มีผลต่อ functionality

---

## 15. ตาราง Quick Reference

| Skill | Phase | ผลที่ได้ | เวลาโดยประมาณ |
|---|---|---|---|
| `/bmad-domain-research` | Research | Domain research report | 15–30 นาที |
| `/bmad-market-research` | Research | Market และ competitor analysis | 15–30 นาที |
| `/bmad-product-brief` | Research | Product brief หนึ่งหน้า | 10–20 นาที |
| `/bmad-prfaq` | Research | Press release + FAQ | 15–20 นาที |
| `/bmad-brainstorming` | Research | Options และ angles | 10–15 นาที |
| `/bmad-investigate` | Research | Focused research report | 15–30 นาที |
| `/bmad-create-prd` | Planning | Product Requirements Document | 60–120 นาที |
| `/bmad-edit-prd` | Planning | อัปเดต PRD | 10–30 นาที |
| `/bmad-validate-prd` | Planning | PRD validation report | 10–15 นาที |
| `/bmad-create-architecture` | Planning | Architecture decision document | 30–60 นาที |
| `/bmad-technical-research` | Planning | Technical comparison/recommendation | 15–30 นาที |
| `/bmad-ux` | Planning | DESIGN.md + EXPERIENCE.md + validation | 90–180 นาที |
| `/bmad-create-epics-and-stories` | Planning | Epics.md พร้อม stories ทั้งหมด | 60–120 นาที |
| `/bmad-generate-project-context` | Planning | project-context.md | 10–15 นาที |
| `/bmad-check-implementation-readiness` | Planning | Readiness report + verdict | 10–15 นาที |
| `/bmad-agent-tech-writer` | Docs | README, guides, API docs | 30–60 นาที |
| `/bmad-document-project` | Docs | Full project documentation | 30–60 นาที |
| `/bmad-shard-doc` | Docs | แยก document ใหญ่เป็นชิ้นเล็ก | 5–10 นาที |
| `/bmad-index-docs` | Docs | Documentation index | 5–10 นาที |
| `/bmad-sprint-planning` | Sprint | sprint-status.yaml | 10–20 นาที |
| `/bmad-sprint-status` | Sprint | Sprint overview ปัจจุบัน | 2–5 นาที |
| `/bmad-retrospective` | Sprint | Retrospective report | 20–30 นาที |
| `/bmad-correct-course` | Sprint | Updated artifacts | 20–60 นาที |
| `/bmad-create-story` | Impl | Enriched story file | 10–20 นาที |
| `/bmad-dev-story` | Impl | Code ที่ implement และ test แล้ว | 30–120 นาที/story |
| `/bmad-code-review` | Impl | Triage report + patches | 10–20 นาที |
| `/bmad-quick-dev` | Impl | Small fix หรือ feature | 5–20 นาที |
| `/bmad-spec` | Impl | Technical specification | 10–20 นาที |
| `/bmad-review-adversarial-general` | Review | Critical review report | 10–20 นาที |
| `/bmad-review-edge-case-hunter` | Review | Edge case findings | 10–15 นาที |
| `/bmad-qa-generate-e2e-tests` | Review | E2E test specifications | 15–30 นาที |
| `/bmad-editorial-review-prose` | Review | Writing quality feedback | 10–15 นาที |
| `/bmad-editorial-review-structure` | Review | Structure review | 10–15 นาที |
| `/bmad-agent-pm` | Agent | Persistent PM persona | ตลอด session |
| `/bmad-agent-architect` | Agent | Persistent Architect persona | ตลอด session |
| `/bmad-agent-ux-designer` | Agent | Persistent UX persona | ตลอด session |
| `/bmad-agent-dev` | Agent | Persistent Developer persona | ตลอด session |
| `/bmad-agent-analyst` | Agent | Persistent Analyst persona | ตลอด session |
| `/bmad-help` | Utility | คำอธิบาย skill ใดก็ได้ | 2–5 นาที |
| `/bmad-advanced-elicitation` | Utility | Structured requirement extraction | 20–40 นาที |
| `/bmad-checkpoint-preview` | Utility | สถานะ artifact ปัจจุบัน | 5 นาที |
| `/bmad-customize` | Utility | Project configuration | 15–30 นาที |

---

## 16. กฎสำคัญที่สุด

> **อย่าเขียน feature code ก่อนที่ planning artifacts จะครบและผ่าน validation**

จุดรวมของ BMAD คือยิ่งค้นพบปัญหาเร็วในกระบวนการ ยิ่งแก้ถูก:

- Requirement ผิดใน PRD → แก้ 5 นาที
- Architecture decision ผิด → แก้ 30 นาที
- UX spec ผิด → แก้ 20 นาที
- Acceptance criterion ผิดใน story → แก้ 10 นาที
- ปัญหาเดิมค้นพบหลัง implement → หลายชั่วโมง + regression risk + test rewrite

BMAD ไม่ได้ทำให้ช้าลง แต่ทำให้ implementation เร็วขึ้น เพราะ planning ที่ละเอียดเพียงพอ เมื่อ developer เปิด story file แล้วเจอ acceptance criteria ชัดเจน, component spec ครบ, anti-patterns ที่ต้องหลีกเลี่ยง, และ test requirements — ไม่ต้องเดาเลย และเมื่อไม่ต้องเดา ก็ไม่สร้างสิ่งผิด

---

### Minimum viable BMAD สำหรับการเพิ่ม feature ใหม่

ถ้าเพิ่ม feature เข้าโปรเจค BMAD ที่มีอยู่แล้ว นี่คือขั้นต่ำที่ห้าม skip:

```
1. /bmad-create-story     ← สร้าง story file ที่ enrich แล้ว
2. /bmad-dev-story        ← implement ด้วย red-green-refactor
3. /bmad-code-review      ← adversarial review + triage
4. commit
```

ถ้า scope กำลังเปลี่ยนอย่างมีนัยสำคัญ:

```
0. /bmad-correct-course   ← อัปเดต artifact ที่ affected ก่อน
   แล้วค่อยทำ 3 ขั้นตอนข้างบน
```

---

*BMAD Method v6.8.0 · Skills ติดตั้งอยู่ที่ `.claude/skills/`*
*สำหรับ context เฉพาะโปรเจค: อ่าน `_bmad-output/project-context.md`*
