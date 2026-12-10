package card

import (
	"bytes"
	"image/png"
	"testing"
)

func TestRenderMatchCard(t *testing.T) {
	raw, err := RenderMatchCard(MatchCard{
		TimeControl: "5+0 · Блиц",
		TitleFight:  true,
		TitleNote:   "БОЙ ЗА ПОЯС · 2 ЗАЩИТЫ",
		White:       Side{Name: "Артур 👑", LichessNick: "ArturChess", Rating: 1084, WinDelta: 14, LossDelta: -18, HasCrown: true},
		Black:       Side{Name: "Дима 🥋", LichessNick: "DimaBank", Rating: 1020, WinDelta: 18, LossDelta: -14, HasBelt: true},
		WinsW:       4,
		Draws:       1,
		WinsB:       3,
		StreakNote:  "последние 2 за Артур",
		LichessCode: "AbCd1234",
	})
	if err != nil {
		t.Fatalf("RenderMatchCard: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("png.Decode: %v", err)
	}
	if img.Bounds().Dx() != matchW || img.Bounds().Dy() != matchH {
		t.Fatalf("unexpected dimensions: %v", img.Bounds())
	}
}

func TestRenderEloChart(t *testing.T) {
	raw, err := RenderEloChart(EloChart{
		Title:    "Рейтинг ELO",
		Subtitle: "Команда банка · 24 партии",
		Series: []EloSeries{
			{Name: "Артур", Points: []int{1000, 1024, 1046, 1030, 1058}, Rating: 1058},
			{Name: "Дима", Points: []int{1000, 976, 998, 1014}, Rating: 1014},
			{Name: "Алия", Points: []int{1000}, Rating: 1000},
		},
	})
	if err != nil {
		t.Fatalf("RenderEloChart: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("png.Decode: %v", err)
	}
	if img.Bounds().Dx() != eloW || img.Bounds().Dy() != eloH {
		t.Fatalf("unexpected dimensions: %v", img.Bounds())
	}
}

func TestRenderWeeklyPoster(t *testing.T) {
	raw, err := RenderWeeklyPoster(WeeklyPoster{
		PeriodLabel:  "1 — 7 ДЕКАБРЯ",
		TotalGames:   14,
		Decisive:     12,
		Draws:        2,
		MvpName:      "Артур",
		MvpDelta:     42,
		TopPairNames: "Артур vs Дима",
		TopPairGames: 6,
		CrownHolder:  "Артур",
		CrownRating:  1084,
		BeltHolder:   "Дима",
		BeltDefenses: 2,
	})
	if err != nil {
		t.Fatalf("RenderWeeklyPoster: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("png.Decode: %v", err)
	}
	if img.Bounds().Dx() != weekW || img.Bounds().Dy() != weekH {
		t.Fatalf("unexpected dimensions: %v", img.Bounds())
	}
}
