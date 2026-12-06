package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
	"github.com/Suthidakhr/ASK/backend-go/internal/store/sqlc"
)

// The demo seed is v1's backend/app/services/mock_data.py NEWS_DATA,
// DAILY_BRIEF_DATA and MARKET_SNAPSHOT_DATA (store/market.go), verbatim (D-025: dev only, SEED_DEMO_DATA=true). v1
// computes its timestamps once, at import, as "now minus a fixed offset";
// SeedDemo does the same with the now it is given, so under the frozen fixture
// clock the rows equal v1's exactly.

type seedImpact struct {
	symbol    string
	direction domain.Direction
}

type seedAnalysis struct {
	summary         string
	affectedSectors []string
	affectedStocks  []string
	sentiment       domain.Sentiment
	analysedAgo     time.Duration
}

type seedNews struct {
	id           string
	headline     string
	summary      string
	sourceURL    string
	content      string
	category     domain.Category
	publishedAgo time.Duration
	source       string
	analysis     seedAnalysis
	stockImpacts []seedImpact
	featured     bool
}

// SeedDemo upserts the demo articles, their analyses, the demo daily brief and
// the demo market snapshot in one transaction (no sector performance: v1 had
// none until pushed). Running it again refreshes them (text and timestamps
// relative to now), like v1 rebuilding its in-memory seed at every start;
// other rows are untouched.
func (s *Store) SeedDemo(ctx context.Context, now time.Time) error {
	return s.WithTx(ctx, func(t Tx) error {
		q := s.q.WithTx(t.conn())
		for _, n := range demoNews() {
			if err := seedOne(ctx, q, n, now); err != nil {
				return fmt.Errorf("store: seed %s: %w", n.id, err)
			}
		}
		if err := seedBrief(ctx, q, now); err != nil {
			return fmt.Errorf("store: seed daily brief: %w", err)
		}
		if err := seedSnapshot(ctx, q, now); err != nil {
			return fmt.Errorf("store: seed market snapshot: %w", err)
		}
		return nil
	})
}

// seedBrief writes v1's DAILY_BRIEF_DATA dated as v1 dated it: brief_date is
// the UTC date of now (mock_data.py `_now.date()`, `_now` in UTC), not the
// Bangkok date, so between 00:00 and 07:00 Bangkok the seed is served as
// yesterday's fallback, as in v1 (D-192). A brief written by the brief job
// (model set) on the same date is left alone by the query.
func seedBrief(ctx context.Context, q *sqlc.Queries, now time.Time) error {
	return q.UpsertSeedDailyBrief(ctx, sqlc.UpsertSeedDailyBriefParams{
		BriefDate:        pgDate(domain.DateOf(now.UTC())),
		OverallSentiment: string(domain.SentimentBullish),
		KeyDevelopments: []string{
			"เฟดส่งสัญญาณลดดอกเบี้ย 2 ครั้งในปีนี้ หลัง CPI ชะลอตัวต่ำกว่าคาด — ตลาดหุ้นทั่วโลกตอบรับเชิงบวก",
			"OPEC+ ขยายเวลาลดกำลังผลิต 2.2 ล้านบาร์เรล/วัน ถึงสิ้นปี — Brent Crude แตะ $86.40",
			"จีนปล่อย stimulus 1 ล้านล้านหยวน หนุนอสังหาฯ และการบริโภค คาดนักท่องเที่ยวจีน +18% H2",
			"ครม. อนุมัติงบโครงสร้างพื้นฐาน 3.2 แสนล้านบาท — รถไฟฟ้า ทางหลวงพิเศษ สนามบินภูมิภาค",
		},
		Opportunities: []string{
			"กลุ่มอสังหาฯ และสาธารณูปโภค (SPALI, LH, EGCO) ได้แรงหนุนจากดอกเบี้ยขาลง",
			"กลุ่มพลังงาน (PTT, PTTEP, TOP) profitability สูงขึ้นตามราคาน้ำมัน",
			"กลุ่มรับเหมาก่อสร้าง (ITD, CK, STEC) มี pipeline งานภาครัฐระยะยาว",
			"กลุ่มท่องเที่ยวและค้าปลีก (AOT, MINT, ERW) ได้ประโยชน์จากนักท่องเที่ยวจีน",
		},
		Risks: []string{
			"ราคาน้ำมันสูงกดดันต้นทุนกลุ่มสายการบิน (AAV, THAI) และโรงงาน",
			"ความไม่แน่นอนของ Fed timeline — หาก CPI กลับมาสูง การลดดอกเบี้ยอาจล่าช้า",
			"ค่าเงินบาทแข็งจาก capital inflow กระทบผู้ส่งออก",
		},
		GeneratedAt: timestamptz(now.Add(-30 * time.Minute)),
	})
}

func seedOne(ctx context.Context, q *sqlc.Queries, n seedNews, now time.Time) error {
	impacts := make([]domain.StockImpact, 0, len(n.stockImpacts))
	for _, si := range n.stockImpacts {
		impacts = append(impacts, domain.StockImpact{Symbol: si.symbol, Direction: si.direction})
	}
	impactsJSON, err := encodeStockImpacts(impacts)
	if err != nil {
		return err
	}
	err = q.UpsertSeedNewsItem(ctx, sqlc.UpsertSeedNewsItemParams{
		ID:           n.id,
		Headline:     n.headline,
		Summary:      n.summary,
		Source:       n.source,
		SourceUrl:    n.sourceURL,
		Content:      n.content,
		ContentHash:  seedContentHash(n.content),
		Category:     string(n.category),
		PublishedAt:  timestamptz(now.Add(-n.publishedAgo)),
		Featured:     n.featured,
		StockImpacts: string(impactsJSON),
		CreatedAt:    timestamptz(now),
	})
	if err != nil {
		return err
	}
	return q.UpsertSeedAnalysis(ctx, sqlc.UpsertSeedAnalysisParams{
		NewsID:          n.id,
		Summary:         n.analysis.summary,
		AffectedSectors: n.analysis.affectedSectors,
		AffectedStocks:  n.analysis.affectedStocks,
		Sentiment:       string(n.analysis.sentiment),
		AnalysisAt:      timestamptz(now.Add(-n.analysis.analysedAgo)),
		Now:             timestamptz(now),
	})
}

// seedContentHash is v1's hash (SHA-256 of the raw content). Story 3.2 brings
// the normalised hash (domain/normalize.go, D-049) and must switch the seed to
// it, so a webhook duplicate of a seed article is found by content (DW-35).
func seedContentHash(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

func demoNews() []seedNews {
	return []seedNews{
		{
			id:           "news-001",
			headline:     "เฟดส่งสัญญาณลดดอกเบี้ย 2 ครั้งในปี 2025 หลังเงินเฟ้อ CPI ชะลอตัวดีกว่าคาด",
			summary:      "ธนาคารกลางสหรัฐฯ (Fed) แสดงสัญญาณชัดเจนถึงแนวโน้มลดอัตราดอกเบี้ย 2 ครั้งในปีนี้ หลังดัชนี CPI เดือนพฤษภาคมอยู่ที่ 3.1% ต่ำกว่าที่ตลาดคาดไว้ที่ 3.3% ส่งผลบวกต่อตลาดหุ้นและตราสารหนี้ทั่วโลก",
			sourceURL:    "https://www.bloomberg.com/news/articles/fed-rate-cut-signal-2025",
			content:      "ธนาคารกลางสหรัฐฯ (Fed) แสดงสัญญาณชัดเจนถึงแนวโน้มลดอัตราดอกเบี้ย 2 ครั้งในปีนี้ หลังดัชนี CPI เดือนพฤษภาคมอยู่ที่ 3.1% ต่ำกว่าที่ตลาดคาดไว้ที่ 3.3% ตลาดคาดการณ์การลดดอกเบี้ยครั้งแรกในเดือนกันยายน โดยมีโอกาส 72% ตาม CME FedWatch ค่าเงินบาทแข็งค่าจาก capital inflow และตลาดหุ้นทั่วโลกตอบรับเชิงบวก",
			category:     "ดอกเบี้ยโลก",
			publishedAgo: 6 * time.Hour,
			source:       "Bloomberg",
			analysis: seedAnalysis{
				summary:         "สัญญาณบวกที่ชัดเจน: ดอกเบี้ยขาลงหนุนตลาดหุ้นโดยรวม โดยเฉพาะกลุ่มที่มี P/E สูงและหุ้นปันผลสม่ำเสมอ กลุ่มธนาคารไทยอาจถูกกดดันระยะสั้น แต่หุ้นอสังหาฯ และสาธารณูปโภคได้รับผลบวก",
				affectedSectors: []string{"อสังหาฯ", "สาธารณูปโภค", "ธนาคาร"},
				affectedStocks:  []string{"SPALI", "LH", "EGCO", "RATCH"},
				sentiment:       "bullish",
				analysedAgo:     5*time.Hour + 45*time.Minute,
			},
			stockImpacts: []seedImpact{
				{"SPALI", "positive"},
				{"LH", "positive"},
				{"EGCO", "positive"},
				{"RATCH", "positive"},
				{"KBANK", "neutral"},
				{"SCB", "neutral"},
			},
			featured: true,
		},
		{
			id:           "news-002",
			headline:     "OPEC+ ประกาศยืดการลดกำลังผลิต 2.2 ล้านบาร์เรล/วัน ถึงสิ้นปี — น้ำมันดิบพุ่ง 2.1%",
			summary:      "กลุ่ม OPEC+ มีมติขยายเวลาลดกำลังผลิตน้ำมันดิบสมัครใจ 2.2 ล้านบาร์เรลต่อวันออกไปถึงสิ้นปี 2025 ราคา Brent Crude พุ่งขึ้นแตะ $86.40 ต่อบาร์เรล",
			sourceURL:    "https://www.reuters.com/business/energy/opec-extends-output-cuts-2025",
			content:      "กลุ่ม OPEC+ มีมติขยายเวลาลดกำลังผลิตน้ำมันดิบสมัครใจ 2.2 ล้านบาร์เรลต่อวันออกไปถึงสิ้นปี 2025 ราคา Brent Crude พุ่งขึ้นแตะ $86.40 ต่อบาร์เรล สูงสุดในรอบ 3 เดือน ซาอุดีอาระเบียและรัสเซียยืนยันจะรักษาระดับการลดผลิตต่อเนื่อง แม้ราคาน้ำมันสูงขึ้นจะกดดันต้นทุนกลุ่มสายการบินและโรงงาน",
			category:     "พลังงาน",
			publishedAgo: 5 * time.Hour,
			source:       "Reuters",
			analysis: seedAnalysis{
				summary:         "ผลบวกชัดเจนต่อหุ้นกลุ่มพลังงานไทย โดยเฉพาะ PTT, PTTEP และ TOP ที่ราคาน้ำมันดิบสูงขึ้นช่วยเพิ่ม margin แต่ต้องระวังผลกระทบต้นทุนต่อกลุ่มสายการบินและโรงพยาบาล",
				affectedSectors: []string{"พลังงาน", "สายการบิน"},
				affectedStocks:  []string{"PTTEP", "TOP", "PTT", "AAV", "THAI"},
				sentiment:       "neutral",
				analysedAgo:     4*time.Hour + 45*time.Minute,
			},
			stockImpacts: []seedImpact{
				{"PTTEP", "positive"},
				{"TOP", "positive"},
				{"PTT", "positive"},
				{"AAV", "negative"},
				{"THAI", "negative"},
			},
			featured: false,
		},
		{
			id:           "news-003",
			headline:     "ครม. อนุมัติงบลงทุนโครงสร้างพื้นฐาน 3.2 แสนล้านบาท หนุนรถไฟฟ้า-ทางหลวงพิเศษ",
			summary:      "คณะรัฐมนตรีไฟเขียวงบประมาณลงทุนโครงสร้างพื้นฐานวงเงิน 320,000 ล้านบาท ประกอบด้วยโครงการรถไฟฟ้าสายใหม่ 4 เส้นทาง ทางหลวงพิเศษ และพัฒนาสนามบินภูมิภาค",
			sourceURL:    "https://www.set.or.th/th/market/news/infrastructure-budget-2025",
			content:      "คณะรัฐมนตรีไฟเขียวงบประมาณลงทุนโครงสร้างพื้นฐานวงเงิน 320,000 ล้านบาท ประกอบด้วยโครงการรถไฟฟ้าสายใหม่ 4 เส้นทาง ทางหลวงพิเศษระหว่างเมือง และการพัฒนาสนามบินภูมิภาค โดยจะเริ่ม TOR ในไตรมาส 3 และคาดเซ็นสัญญาภายใน Q1 ปีหน้า บริษัทรับเหมาที่มีประวัติงานภาครัฐจะได้รับความได้เปรียบในการประมูล",
			category:     "หุ้นไทย",
			publishedAgo: 4 * time.Hour,
			source:       "SET",
			analysis: seedAnalysis{
				summary:         "ผลบวกระยะยาวต่อกลุ่มรับเหมาก่อสร้างและวัสดุก่อสร้าง บริษัทที่มีประวัติงานภาครัฐจะ outperform ตลาดในช่วง 6-12 เดือนข้างหน้า",
				affectedSectors: []string{"ก่อสร้าง", "วัสดุก่อสร้าง"},
				affectedStocks:  []string{"ITD", "CK", "STEC", "SCC"},
				sentiment:       "bullish",
				analysedAgo:     3*time.Hour + 45*time.Minute,
			},
			stockImpacts: []seedImpact{
				{"ITD", "positive"},
				{"CK", "positive"},
				{"STEC", "positive"},
				{"SCC", "positive"},
			},
			featured: false,
		},
		{
			id:           "news-004",
			headline:     "NVIDIA ทุบสถิติรายได้ Q2 แตะ $35.1B โตกว่า 122% YoY — AI Chip demand ยังแกร่ง",
			summary:      "NVIDIA รายงานผลประกอบการไตรมาส 2 ด้วยรายได้ $35.1 พันล้านดอลลาร์ เกินประมาณการนักวิเคราะห์ที่ $33.7B กำไรสุทธิโต 168% YoY",
			sourceURL:    "https://www.cnbc.com/2025/08/28/nvidia-earnings-q2-2025.html",
			content:      "NVIDIA รายงานผลประกอบการไตรมาส 2 ด้วยรายได้ $35.1 พันล้านดอลลาร์ เกินประมาณการนักวิเคราะห์ที่ $33.7B กำไรสุทธิโต 168% YoY ขับเคลื่อนจาก Data Center segment ที่โต 154% จากความต้องการ GPU สำหรับ AI training มีการประกาศ Blackwell architecture รุ่นใหม่ และ guidance Q3 สูงกว่าคาด",
			category:     "เทคโนโลยี",
			publishedAgo: 3 * time.Hour,
			source:       "CNBC",
			analysis: seedAnalysis{
				summary:         "ส่งผลบวกต่อความเชื่อมั่นตลาด Semiconductor โดยรวม กลุ่มไทยที่ได้รับอานิสงส์คือ Delta Electronics และกลุ่ม EMS อย่าง HANA",
				affectedSectors: []string{"เทคโนโลยี", "อิเล็กทรอนิกส์"},
				affectedStocks:  []string{"DELTA", "HANA", "KCE"},
				sentiment:       "bullish",
				analysedAgo:     2*time.Hour + 45*time.Minute,
			},
			stockImpacts: []seedImpact{
				{"DELTA", "positive"},
				{"HANA", "positive"},
				{"KCE", "positive"},
				{"INSET", "neutral"},
			},
			featured: false,
		},
		{
			id:           "news-005",
			headline:     "จีนปล่อย stimulus package ใหม่ 1 ล้านล้านหยวน กระตุ้นอสังหาฯ และการบริโภค",
			summary:      "รัฐบาลจีนประกาศมาตรการกระตุ้นเศรษฐกิจรอบใหม่มูลค่า 1 ล้านล้านหยวน โฟกัสภาคอสังหาริมทรัพย์ การบริโภคในประเทศ และโครงสร้างพื้นฐานสีเขียว",
			sourceURL:    "https://www.ft.com/content/china-stimulus-package-2025",
			content:      "รัฐบาลจีนประกาศมาตรการกระตุ้นเศรษฐกิจรอบใหม่มูลค่า 1 ล้านล้านหยวน โฟกัสภาคอสังหาริมทรัพย์ การบริโภคในประเทศ และโครงสร้างพื้นฐานสีเขียว คาดนักท่องเที่ยวจีน +18% H2 กลุ่มค้าปลีก โรงแรม และสนามบินไทยได้รับประโยชน์สูงสุด รวมถึงกลุ่มส่งออกอาหารและสินค้าเกษตร",
			category:     "ตลาดโลก",
			publishedAgo: 1 * time.Hour,
			source:       "Financial Times",
			analysis: seedAnalysis{
				summary:         "ผลบวกต่อการส่งออกไทยไปจีนและท่องเที่ยว คาดนักท่องเที่ยวจีน +18% H2 กลุ่มค้าปลีกและโรงแรมได้ประโยชน์สูงสุด",
				affectedSectors: []string{"ท่องเที่ยว", "ค้าปลีก", "ส่งออก"},
				affectedStocks:  []string{"AOT", "MINT", "ERW", "TU", "IVL"},
				sentiment:       "bullish",
				analysedAgo:     45 * time.Minute,
			},
			stockImpacts: []seedImpact{
				{"AOT", "positive"},
				{"MINT", "positive"},
				{"ERW", "positive"},
				{"TU", "positive"},
				{"IVL", "positive"},
			},
			featured: false,
		},
	}
}
