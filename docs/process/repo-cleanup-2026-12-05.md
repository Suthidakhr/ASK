# บันทึกการจัดระเบียบ repo — 5 ธ.ค. 2026

> บันทึกไว้ให้ย้อนอ่าน: ทำอะไรไปบ้าง ทำไม และเหลืออะไรที่ต้องทำเอง

## สถานะโปรเจค ณ วันนี้

- **MVP เสร็จแล้ว** — 6 epics / 28 stories สถานะ `done` ทั้งหมด (commit ล่าสุดก่อนรอบนี้: 19 ก.ค. 2026)
- เทสต์ผ่านทั้งหมด: backend **203** (เพิ่มใหม่ 3) · frontend **196** · TypeScript typecheck ผ่าน
- ยังไม่ได้ทำ: retrospective ของแต่ละ epic, deploy, screenshot

## ปัญหาที่เจอ → สิ่งที่แก้

### 🔴 ความปลอดภัย

| ปัญหา | แก้ยังไง |
|---|---|
| URL webhook ของ n8n chat ถูก hardcode ใน `N8nChat.tsx` และ `ARCHITECTURE.md` (README เองบอกว่าห้าม commit) | ย้ายไปอ่านจาก env `NEXT_PUBLIC_N8N_CHAT_URL` — ถ้าไม่ตั้งค่า widget จะไม่โหลด · ลบ URL ออกจากเอกสาร · เพิ่ม `frontend/.env.example` |

### 🟠 Bug ที่เอกสารกับโค้ดไม่ตรงกัน

| ปัญหา | แก้ยังไง |
|---|---|
| README บอก endpoint เป็น `/api/news` แต่ของจริงคือ `/news/` (ไม่มี `/api`) | เขียน `docs/api.md` ใหม่จากโค้ดจริง |
| README บอกตั้ง `ALLOWED_ORIGINS` ได้ แต่ CORS ใน `main.py` hardcode `localhost:3000` → deploy จริงแล้ว frontend จะเรียก backend ไม่ได้ | `main.py` อ่าน `ALLOWED_ORIGINS` (คั่นด้วย comma) + เทสต์ใน `backend/tests/test_main.py` |
| `python-dotenv` อยู่ใน requirements แต่ไม่เคยถูกเรียก → ไฟล์ `backend/.env` ไม่ถูกอ่านเลย | เรียก `load_dotenv()` ใน `main.py` ก่อน import routers |
| README มี env `APP_ENV`, `DAILY_BRIEF_TRIGGER_TIME` ที่โค้ดไม่ได้ใช้ | เอาออกจากเอกสาร · `backend/.env.example` เหลือเฉพาะตัวที่ใช้จริง |
| ไฟล์ story 6-5 มีช่องว่างหลุดหน้า `---` ทำให้ frontmatter พัง (ยังไม่ commit) | ลบช่องว่างออก |

### 🟡 Structure

| ก่อน | หลัง | เหตุผล |
|---|---|---|
| `ARCHITECTURE.md` (root) | `docs/archive/architecture-prototype-th.md` + หมายเหตุว่าล้าสมัย | เป็นแผนช่วงต้นแบบ endpoint/โครงสร้างไม่ตรงของจริงแล้ว — เก็บไว้ดูพัฒนาการ |
| — | `docs/architecture.md` (ใหม่) | architecture ปัจจุบัน เขียนจากโค้ดจริง |
| `palette.jpg` (root) | `docs/assets/palette.jpg` | root สะอาดขึ้น |
| `docs/bmad-workflow-guide.md`, `docs/BMAD_INSTALL_GUIDE.md` | `docs/process/…` | แยกเอกสาร "วิธีทำงาน" ออกจากเอกสาร "ระบบ" |
| `docs/bmad-complete-guide*.md/.pdf` (ยังไม่เคย commit) | `docs/process/…` (md อังกฤษเปลี่ยนชื่อเป็น `-en.md`) | เหตุผลเดียวกัน |
| `docs/n8n-setup.md`, `e2e-validation.md`, `ai-quality-checklist.md` | **ไม่ย้าย** | story files กับ epics.md อ้างถึง path เดิม — ย้ายแล้ว traceability จะพัง |
| `.gitignore` | เพิ่ม `.pytest_cache/`, `**/__pycache__/`, `node_modules/` | ไฟล์ cache ไม่โผล่ใน git status อีก |

### 🟢 เอกสาร / portfolio

| ไฟล์ | คืออะไร |
|---|---|
| `README.md` | เขียนใหม่ให้อ่านใน 30 วิ: ทำอะไร → ทำงานยังไง → **How I built it (BMAD)** → highlights → quick start. ส่วนละเอียดย้ายไป `docs/` |
| `docs/README.md` | สารบัญเอกสารทั้งหมด รวมถึง BMAD artifacts |
| `docs/api.md` | endpoint ทั้งหมด + กฎ idempotency (ตรวจกับโค้ดแล้ว) |
| `docs/development.md` | setup, เทสต์, env vars, conventions พร้อมเหตุผลของแต่ละกฎ |
| `CLAUDE.md` | ให้ Claude Code ทุก session รู้ทันทีว่าต้องอ่าน `project-context.md` ก่อน, ห้าม commit เอง, คำสั่งรันเทสต์ |
| `.github/workflows/ci.yml` | GitHub Actions รัน pytest + tsc + vitest ทุก push/PR · badge อยู่บน README |

## โครงสร้างหลังจัด

```
ASK/
├── README.md              ← หน้าแรกสำหรับ portfolio
├── CLAUDE.md              ← คำสั่งสำหรับ Claude Code
├── .github/workflows/     ← CI
├── frontend/  backend/    ← โค้ด (ไม่ได้ย้ายอะไร)
├── docs/
│   ├── README.md          ← สารบัญ
│   ├── architecture.md  api.md  development.md
│   ├── n8n-setup.md  e2e-validation.md  ai-quality-checklist.md
│   ├── process/           ← BMAD guides + บันทึกนี้
│   ├── archive/           ← เอกสารเก่า
│   └── assets/
├── _bmad-output/          ← PRD, architecture, UX, epics, stories (ไม่ได้แตะ)
└── _bmad/  .claude/skills/← เครื่องมือ BMAD (ไม่ได้แตะ)
```

## ✅ สิ่งที่ต้องทำเอง

1. **ใส่ env ของแชท** — `frontend/.env.local`: `NEXT_PUBLIC_N8N_CHAT_URL=<url>` และใส่ใน env ของที่ deploy ด้วย ไม่งั้นแชทจะหายไปเงียบ ๆ
2. **Rotate webhook ใน n8n** — URL เดิมยังอยู่ใน git history ถ้า repo เป็น public ถือว่าหลุดแล้ว
3. **ตัดสินใจเรื่อง PDF** — `docs/process/*.pdf` รวม ~1.3MB ถ้าไม่อยากให้ repo หนัก ไม่ต้อง commit (md เป็นต้นฉบับอยู่แล้ว) — แต่ถ้าไม่ commit md ด้วย ลิงก์ใน `docs/README.md` จะพัง
4. **ใส่ screenshot** — ถ่ายหน้า home เซฟเป็น `docs/assets/home.png` แล้วแก้ comment `TODO` ใน README ให้เป็นรูป (สำคัญมากสำหรับ portfolio)
5. **LICENSE** — ยังไม่ได้ใส่ เพราะเป็นการตัดสินใจทางกฎหมายของเจ้าของ (ถ้าอยากให้คนอื่นใช้ได้อิสระ MIT เป็นตัวเลือกที่นิยม)
6. **รีวิว แล้ว commit** — ดู `git status` / `git diff` · แนะนำแยก commit เช่น
   - `fix: read n8n chat URL and CORS origins from env`
   - `docs: reorganize docs and rewrite README for portfolio`
   - `ci: add GitHub Actions for backend and frontend tests`
7. หลัง push ไปดูแท็บ **Actions** ใน GitHub ว่า CI ผ่าน (ยังไม่ได้ทดสอบรันบน GitHub จริง)

## ขั้นต่อไปที่แนะนำ (BMAD)

| อยากทำ | ใช้ |
|---|---|
| ลืมว่าต้องทำอะไรต่อ | `bmad-help` |
| เก็บบทเรียนแต่ละ epic (ได้ของไปเล่าใน portfolio/สัมภาษณ์) | `bmad-retrospective` |
| แก้/เพิ่มของเล็ก ๆ | `bmad-quick-dev` |
| งานใหญ่ เช่น เพิ่ม database | `bmad-correct-course` → `bmad-create-story` → `bmad-dev-story` → `bmad-code-review` |
| ขัดเกลา README | `bmad-editorial-review-structure` / `bmad-editorial-review-prose` |
