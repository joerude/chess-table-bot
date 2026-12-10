package domain

import (
	"fmt"
	"strconv"
	"strings"
)

// TimeControl defines a chess clock preset.
type TimeControl struct {
	Code      string // canonical code: "3+2", "5+0", "10+0", "unlimited", "OTB"
	LimitSecs int    // initial time per player in seconds (0 = unlimited/OTB)
	IncSecs   int    // increment per move in seconds
	Category  string // Russian category label: "Блиц", "Рапид", "Без часов", "Офис"
	Primary   bool   // shown directly in the 1-tap /play bar
}

var (
	PrimaryTimeControls = []TimeControl{
		{Code: "3+2", LimitSecs: 180, IncSecs: 2, Category: "Блиц", Primary: true},
		{Code: "5+0", LimitSecs: 300, IncSecs: 0, Category: "Блиц", Primary: true},
		{Code: "10+0", LimitSecs: 600, IncSecs: 0, Category: "Рапид", Primary: true},
	}

	ExtraTimeControls = []TimeControl{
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
	case "blitz", "блиц":
		return PrimaryTimeControls[1], true
	case "rapid", "рапид", "10":
		return PrimaryTimeControls[2], true
	case "5":
		return PrimaryTimeControls[1], true
	case "3":
		return PrimaryTimeControls[0], true
	case "unlimited", "inf", "∞", "безчасов":
		return ExtraTimeControls[4], true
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
