package domain

import (
	"fmt"
	"strconv"
	"strings"
)

// SpeedCategory groups time controls into standard chess rating pools.
type SpeedCategory string

const (
	SpeedAll       SpeedCategory = "all"
	SpeedBullet    SpeedCategory = "bullet"
	SpeedBlitz     SpeedCategory = "blitz"
	SpeedRapid     SpeedCategory = "rapid"
	SpeedClassical SpeedCategory = "classical"
	SpeedOTB       SpeedCategory = "otb"
)

// AllSpeedCategories lists per-type rating categories in display order.
var AllSpeedCategories = []SpeedCategory{
	SpeedBullet,
	SpeedBlitz,
	SpeedRapid,
	SpeedClassical,
	SpeedOTB,
}

// Label returns the Russian display name for a speed category.
func (s SpeedCategory) Label() string {
	switch s {
	case SpeedBullet:
		return "Пуля"
	case SpeedBlitz:
		return "Блиц"
	case SpeedRapid:
		return "Рапид"
	case SpeedClassical:
		return "Классика"
	case SpeedOTB:
		return "Офис"
	default:
		return "Общий"
	}
}

// Emoji returns a concise icon for Telegram labels.
func (s SpeedCategory) Emoji() string {
	switch s {
	case SpeedBullet:
		return "⚡"
	case SpeedBlitz:
		return "🔥"
	case SpeedRapid:
		return "⏱"
	case SpeedClassical:
		return "🏛"
	case SpeedOTB:
		return "♟"
	default:
		return "🏆"
	}
}

// ParseSpeedCategory parses user input ("bullet", "пуля", "blitz", "блиц", "rapid", "рапид", etc.).
func ParseSpeedCategory(raw string) (SpeedCategory, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "all", "общий", "все":
		return SpeedAll, true
	case "bullet", "пуля":
		return SpeedBullet, true
	case "blitz", "блиц":
		return SpeedBlitz, true
	case "rapid", "рапид":
		return SpeedRapid, true
	case "classical", "classic", "классика", "unlimited":
		return SpeedClassical, true
	case "otb", "офис", "доска":
		return SpeedOTB, true
	default:
		return "", false
	}
}

// SpeedOfTimeControl maps any time control code ("1+0", "5+0", "10+0", "OTB", "unlimited") to its rating pool.
func SpeedOfTimeControl(code string) SpeedCategory {
	tc, ok := ParseTimeControl(code)
	if !ok {
		return SpeedBlitz
	}
	if tc.Code == "OTB" {
		return SpeedOTB
	}
	if tc.LimitSecs <= 0 {
		return SpeedClassical
	}
	est := tc.LimitSecs + 40*tc.IncSecs
	switch {
	case est < 180:
		return SpeedBullet
	case est < 480:
		return SpeedBlitz
	case est < 1500:
		return SpeedRapid
	default:
		return SpeedClassical
	}
}

// TimeControl defines a chess clock preset.
type TimeControl struct {
	Code      string // canonical code: "3+2", "5+0", "10+0", "unlimited", "OTB"
	LimitSecs int    // initial time per player in seconds (0 = unlimited/OTB)
	IncSecs   int    // increment per move in seconds
	Category  string // Russian category label: "Пуля", "Блиц", "Рапид", "Без часов", "Офис"
	Primary   bool   // shown directly in the 1-tap /play bar
}

var (
	PrimaryTimeControls = []TimeControl{
		{Code: "3+2", LimitSecs: 180, IncSecs: 2, Category: "Блиц", Primary: true},
		{Code: "5+0", LimitSecs: 300, IncSecs: 0, Category: "Блиц", Primary: true},
		{Code: "10+0", LimitSecs: 600, IncSecs: 0, Category: "Рапид", Primary: true},
	}

	ExtraTimeControls = []TimeControl{
		{Code: "1+0", LimitSecs: 60, IncSecs: 0, Category: "Пуля"},
		{Code: "2+1", LimitSecs: 120, IncSecs: 1, Category: "Пуля"},
		{Code: "3+0", LimitSecs: 180, IncSecs: 0, Category: "Блиц"},
		{Code: "5+3", LimitSecs: 300, IncSecs: 3, Category: "Блиц"},
		{Code: "10+5", LimitSecs: 600, IncSecs: 5, Category: "Рапид"},
		{Code: "15+10", LimitSecs: 900, IncSecs: 10, Category: "Рапид"},
		{Code: "unlimited", LimitSecs: 0, IncSecs: 0, Category: "Без часов"},
	}

	DefaultTimeControl = PrimaryTimeControls[1] // 5+0
)

// AllTimeControls returns primary + extra presets in display order.
func AllTimeControls() []TimeControl {
	out := make([]TimeControl, 0, len(PrimaryTimeControls)+len(ExtraTimeControls))
	out = append(out, PrimaryTimeControls...)
	out = append(out, ExtraTimeControls...)
	return out
}

// Label returns a human-readable short label like "5+0 · Блиц" or "Без часов".
func (tc TimeControl) Label() string {
	if tc.Code == "unlimited" {
		return "Без часов"
	}
	if tc.Code == "OTB" {
		return "Офис (доска)"
	}
	if tc.Category == "" {
		return tc.Code
	}
	return fmt.Sprintf("%s · %s", tc.Code, tc.Category)
}

// ShortLabel returns compact button text like "5+0" or "∞".
func (tc TimeControl) ShortLabel() string {
	if tc.Code == "unlimited" {
		return "Без часов"
	}
	return tc.Code
}

// ParseTimeControl parses presets, aliases ("blitz", "rapid", "10"), or custom "M+I" strings.
func ParseTimeControl(raw string) (TimeControl, bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return TimeControl{}, false
	}
	switch s {
	case "bullet", "пуля", "1":
		return ExtraTimeControls[0], true
	case "blitz", "блиц":
		return PrimaryTimeControls[1], true
	case "rapid", "рапид", "10":
		return PrimaryTimeControls[2], true
	case "5":
		return PrimaryTimeControls[1], true
	case "3":
		return PrimaryTimeControls[0], true
	case "unlimited", "inf", "∞", "безчасов":
		return ExtraTimeControls[len(ExtraTimeControls)-1], true
	case "otb", "офис", "доска":
		return TimeControl{Code: "OTB", Category: "Офис"}, true
	}
	for _, tc := range AllTimeControls() {
		if strings.EqualFold(tc.Code, s) {
			return tc, true
		}
	}
	// Custom M+I format (e.g. "7+2", "1+0", "20+10").
	parts := strings.Split(s, "+")
	if len(parts) == 2 {
		mins, err1 := strconv.Atoi(parts[0])
		inc, err2 := strconv.Atoi(parts[1])
		if err1 == nil && err2 == nil && mins >= 1 && mins <= 180 && inc >= 0 && inc <= 60 {
			cat := CategoryForClock(mins*60, inc)
			return TimeControl{
				Code:      fmt.Sprintf("%d+%d", mins, inc),
				LimitSecs: mins * 60,
				IncSecs:   inc,
				Category:  cat,
			}, true
		}
	}
	return TimeControl{}, false
}

// CategoryForClock classifies a chess clock using standard Lichess estimated duration rules.
func CategoryForClock(limitSecs, incSecs int) string {
	if limitSecs <= 0 {
		return "Без часов"
	}
	est := limitSecs + 40*incSecs
	switch {
	case est < 180:
		return "Пуля"
	case est < 480:
		return "Блиц"
	case est < 1500:
		return "Рапид"
	default:
		return "Классика"
	}
}
