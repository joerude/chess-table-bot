package bot

import (
	"bytes"
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"
	"time"

	tele "gopkg.in/telebot.v3"

	"github.com/joerude/chess-table-bot/internal/card"
	"github.com/joerude/chess-table-bot/internal/domain"
	"github.com/joerude/chess-table-bot/internal/storage"
)

func (b *Bot) onStats(c tele.Context) error {
	return b.sendStatsView(c, "rating", 0, domain.SpeedAll)
}

func (b *Bot) onRating(c tele.Context) error {
	speed := domain.SpeedAll
	if arg := strings.TrimSpace(c.Message().Payload); arg != "" {
		if parsed, ok := domain.ParseSpeedCategory(arg); ok {
			speed = parsed
		}
	}
	return b.sendStatsView(c, "rating", 0, speed)
}

func (b *Bot) onHistory(c tele.Context) error {
	return b.sendStatsView(c, "history", 0, domain.SpeedAll)
}

// onProfile opens a teammate's profile (/profile [name/@user/nick] or reply to message) or your own.
func (b *Bot) onProfile(c tele.Context) error {
	chat, ok := b.requireGroup(c)
	if !ok {
		return nil
	}
	var targetID int64
	query := strings.TrimSpace(c.Message().Payload)
	if query != "" {
		p, err := b.st.PlayerByUsernameOrName(chat.ChatID, query)
		if err != nil {
			return b.ephemeral(c, fmt.Sprintf("Игрок <code>%s</code> не найден. Посмотри <code>/players</code>.", esc(query)))
		}
		targetID = p.ID
	} else if c.Message().ReplyTo != nil && c.Message().ReplyTo.Sender != nil && !c.Message().ReplyTo.Sender.IsBot {
		if p, err := b.st.ResolveOrClaimByTg(chat.ChatID, c.Message().ReplyTo.Sender.ID, c.Message().ReplyTo.Sender.Username); err == nil {
			targetID = p.ID
		}
	}
	if targetID == 0 {
		if u := realSender(c); u != nil {
			if p, err := b.st.ResolveOrClaimByTg(chat.ChatID, u.ID, u.Username); err == nil {
				targetID = p.ID
			}
		}
	}
	return b.sendStatsView(c, "profile", targetID, domain.SpeedAll)
}

// onH2H shows head-to-head stats: "/h2h" for your matrix, or "/h2h <name/@user>" / reply for a pair breakdown.
func (b *Bot) onH2H(c tele.Context) error {
	chat, ok := b.requireGroup(c)
	if !ok {
		return nil
	}
	u := realSender(c)
	self, err := b.st.ResolveOrClaimByTg(chat.ChatID, u.ID, u.Username)
	if err != nil {
		return b.ephemeral(c, "Сначала привяжи ник: <code>/setnick ТвойНик</code>")
	}

	var opp *storage.Player
	query := strings.TrimSpace(c.Message().Payload)
	if query != "" {
		opp, err = b.st.PlayerByUsernameOrName(chat.ChatID, query)
		if err != nil {
			return b.ephemeral(c, fmt.Sprintf("Игрок <code>%s</code> не найден. Посмотри <code>/players</code>.", esc(query)))
		}
	} else if c.Message().ReplyTo != nil && c.Message().ReplyTo.Sender != nil && !c.Message().ReplyTo.Sender.IsBot {
		rep := c.Message().ReplyTo.Sender
		if rep.ID != u.ID {
			opp, _ = b.st.ResolveOrClaimByTg(chat.ChatID, rep.ID, rep.Username)
		}
	}

	if opp != nil && opp.ID != self.ID {
		text, mk := b.buildPairH2HView(chat, self.ID, opp.ID)
		_, err := b.send(chat.ChatID, text, mk, tele.NoPreview)
		return err
	}

	text, mk := b.buildH2HMatrixView(chat.ChatID, self.ID)
	_, err = b.send(chat.ChatID, text, mk, tele.NoPreview)
	return err
}

func (b *Bot) onH2HViewCB(c tele.Context) error {
	chat, ok := b.requireGroup(c)
	if !ok {
		return c.Respond()
	}
	parts := strings.Split(c.Data(), ":")
	if len(parts) != 2 {
		return c.Respond()
	}
	aID, _ := strconv.ParseInt(parts[0], 10, 64)
	bID, _ := strconv.ParseInt(parts[1], 10, 64)
	if bID == 0 {
		text, mk := b.buildH2HMatrixView(chat.ChatID, aID)
		_ = b.editCallbackMessage(c, text, mk)
		return c.Respond()
	}
	text, mk := b.buildPairH2HView(chat, aID, bID)
	_ = b.editCallbackMessage(c, text, mk)
	return c.Respond()
}

func (b *Bot) buildH2HMatrixView(chatID, selfID int64) (string, *tele.ReplyMarkup) {
	games, _ := b.st.CompletedDomainGames(chatID)
	pm, _, _ := b.st.PlayerMap(chatID)
	h2hList := domain.ComputeH2HAll(games, selfID)

	var sb strings.Builder
	fmt.Fprintf(&sb, "⚔️ <b>Личный счёт · %s</b>\n\n", esc(pm[selfID].DisplayName))
	if len(h2hList) == 0 {
		sb.WriteString("Пока нет сыгранных партий. Жми <code>/play</code>")
		return sb.String(), nil
	}

	rawRows := make([][]string, 0, len(h2hList))
	mk := &tele.ReplyMarkup{}
	var btns []tele.Btn
	for _, h := range h2hList {
		oppName := trimRunes(pm[h.OpponentID].DisplayName, 14)
		rawRows = append(rawRows, []string{oppName, formatH2HScore(h)})
		btns = append(btns, mk.Data(trimRunes(pm[h.OpponentID].DisplayName, 12), cbH2HView, fmt.Sprintf("%d:%d", selfID, h.OpponentID)))
	}
	for _, line := range alignRows(rawRows, []bool{false, true}) {
		fmt.Fprintf(&sb, "<code>%s</code>\n", esc(line))
	}
	sb.WriteString("\n<i>Нажми на соперника для подробностей</i>")

	var rows []tele.Row
	for i := 0; i < len(btns); i += 3 {
		end := i + 3
		if end > len(btns) {
			end = len(btns)
		}
		rows = append(rows, mk.Row(btns[i:end]...))
	}
	mk.Inline(rows...)
	return sb.String(), mk
}

func (b *Bot) buildPairH2HView(chat *storage.Chat, aID, bID int64) (string, *tele.ReplyMarkup) {
	games, _ := b.st.CompletedDomainGames(chat.ChatID)
	pm, active, _ := b.st.PlayerMap(chat.ChatID)
	names := make(map[int64]string, len(pm))
	for id, p := range pm {
		names[id] = p.DisplayName
	}

	h := domain.ComputeH2H(games, aID, bID)
	var sb strings.Builder
	fmt.Fprintf(&sb, "⚔️ <b>%s vs %s</b>\n\n", esc(pm[aID].DisplayName), esc(pm[bID].DisplayName))
	if h.Total() == 0 {
		sb.WriteString("Ещё не встречались за доской.\n")
	} else {
		fmt.Fprintf(&sb, "Счёт: <b>%s</b> (%d %s)\n", formatH2HScore(h), h.Total(), plural(h.Total(), "партия", "партии", "партий"))
		if h.StreakLen >= 2 && h.StreakOwnerID != 0 {
			fmt.Fprintf(&sb, "Текущая серия: <b>%d</b> за %s\n", h.StreakLen, esc(names[h.StreakOwnerID]))
		}
	}

	stakes := stakesLines(games, active, names, aID, bID, domain.SpeedOfTimeControl(chat.DefaultTC))
	if len(stakes) > 0 {
		sb.WriteString("\n" + strings.Join(stakes, "\n") + "\n")
	}

	// Show up to 5 most recent games between the pair.
	var recent []domain.GameRecord
	for i := len(games) - 1; i >= 0 && len(recent) < 5; i-- {
		g := games[i]
		if (g.WhiteID == aID && g.BlackID == bID) || (g.WhiteID == bID && g.BlackID == aID) {
			recent = append(recent, g)
		}
	}
	if len(recent) > 0 {
		sb.WriteString("\n<b>Последние встречи</b>\n")
		for _, g := range recent {
			score := "½:½"
			if g.Result == domain.ResultWhite {
				score = "1:0"
			} else if g.Result == domain.ResultBlack {
				score = "0:1"
			}
			fmt.Fprintf(&sb, "#%d · %s <b>%s</b> %s · <i>%s</i>\n",
				g.ID, esc(trimRunes(names[g.WhiteID], 10)), score, esc(trimRunes(names[g.BlackID], 10)), esc(g.TimeControl))
		}
	}

	tcCode := chat.DefaultTC
	if _, valid := domain.ParseTimeControl(tcCode); !valid {
		tcCode = domain.DefaultTimeControl.Code
	}
	mk := &tele.ReplyMarkup{}
	mk.Inline(mk.Row(
		styled(mk.Data("⚔️ Вызвать ("+tcCode+")", cbPlayTarget, fmt.Sprintf("%d:%s:keep", bID, tcCode)), stylePrimary),
		mk.Data("← Все H2H", cbH2HView, fmt.Sprintf("%d:0", aID)),
	))
	return sb.String(), mk
}

func (b *Bot) onMe(c tele.Context) error {
	chat, ok := b.requireGroup(c)
	if !ok {
		return nil
	}
	u := realSender(c)
	p, err := b.st.ResolveOrClaimByTg(chat.ChatID, u.ID, u.Username)
	if err != nil {
		return b.ephemeral(c, "Сначала привяжи ник: <code>/setnick ТвойНикНаLichess</code>")
	}
	// If triggered via ephemeral menu command, reply privately with clean text!
	if incomingEphemeral(c) != 0 {
		text := b.renderProfileText(chat.ChatID, p.ID)
		if b.privately(c, text, nil) {
			return nil
		}
	}
	return b.sendStatsView(c, "profile", p.ID, domain.SpeedAll)
}

func (b *Bot) sendStatsView(c tele.Context, tab string, targetID int64, speed domain.SpeedCategory) error {
	chat, ok := b.requireGroup(c)
	if !ok {
		return nil
	}
	if tab == "profile" && targetID == 0 {
		if p, err := b.st.ResolveOrClaimByTg(chat.ChatID, realSender(c).ID, realSender(c).Username); err == nil {
			targetID = p.ID
		}
	}
	text, mk := b.buildStatsView(chat.ChatID, tab, targetID, speed)
	_, err := b.send(chat.ChatID, text, mk, tele.NoPreview)
	return err
}

func (b *Bot) onStatsTabCB(c tele.Context) error {
	chat, ok := b.requireGroup(c)
	if !ok {
		return c.Respond()
	}
	data := c.Data()
	tab := data
	var targetID int64
	speed := domain.SpeedAll
	switch {
	case strings.HasPrefix(data, "p:"):
		tab = "profile"
		targetID, _ = strconv.ParseInt(strings.TrimPrefix(data, "p:"), 10, 64)
	case strings.HasPrefix(data, "r:"):
		tab = "rating"
		if parsed, ok := domain.ParseSpeedCategory(strings.TrimPrefix(data, "r:")); ok {
			speed = parsed
		}
	case tab == "profile":
		if p, err := b.st.ResolveOrClaimByTg(chat.ChatID, realSender(c).ID, realSender(c).Username); err == nil {
			targetID = p.ID
		}
	}
	text, mk := b.buildStatsView(chat.ChatID, tab, targetID, speed)
	_ = b.editCallbackMessage(c, text, mk)
	return c.Respond()
}

func (b *Bot) buildStatsView(chatID int64, tab string, targetID int64, speed domain.SpeedCategory) (string, *tele.ReplyMarkup) {
	if speed == "" {
		speed = domain.SpeedAll
	}
	mk := &tele.ReplyMarkup{}
	var rows []tele.Row

	tabBtn := func(id, label string) tele.Btn {
		btn := mk.Data(label, cbStatsTab, id)
		if tab == id {
			return disabled(styled(btn, stylePrimary))
		}
		return btn
	}
	rows = append(rows, mk.Row(
		tabBtn("rating", "🏆 Рейтинг"),
		tabBtn("profile", "👤 Профиль"),
		tabBtn("history", "📜 История"),
	))

	var text string
	switch tab {
	case "profile":
		players, _ := b.st.ListPlayers(chatID, true)
		if targetID == 0 && len(players) > 0 {
			targetID = players[0].ID
		}
		text = b.renderProfileText(chatID, targetID)
		// 1-tap challenge button for the viewed player.
		if targetID != 0 {
			tcCode := domain.DefaultTimeControl.Code
			if ch, err := b.st.GetChat(chatID); err == nil && ch.DefaultTC != "" {
				tcCode = ch.DefaultTC
			}
			rows = append(rows, mk.Row(
				styled(mk.Data("⚔️ Вызвать ("+tcCode+")", cbPlayTarget, fmt.Sprintf("%d:%s:keep", targetID, tcCode)), styleSuccess),
			))
		}
		// Add compact player switcher buttons below.
		var pBtns []tele.Btn
		for _, p := range players {
			lbl := trimRunes(p.DisplayName, 12)
			btn := mk.Data(lbl, cbStatsTab, fmt.Sprintf("p:%d", p.ID))
			if p.ID == targetID {
				btn = disabled(btn)
			}
			pBtns = append(pBtns, btn)
		}
		for i := 0; i < len(pBtns); i += 3 {
			end := i + 3
			if end > len(pBtns) {
				end = len(pBtns)
			}
			rows = append(rows, mk.Row(pBtns[i:end]...))
		}
	case "history":
		text = b.renderHistoryText(chatID)
	default:
		text = b.renderRatingText(chatID, speed)
		// Speed filter switcher (Overall + Bullet/Blitz/Rapid + Classical/OTB if played).
		games, _ := b.st.CompletedDomainGames(chatID)
		activeSpeeds := domain.ActiveSpeedCategories(games)
		filterList := []domain.SpeedCategory{domain.SpeedAll, domain.SpeedBullet, domain.SpeedBlitz, domain.SpeedRapid}
		for _, s := range activeSpeeds {
			if s == domain.SpeedClassical || s == domain.SpeedOTB {
				filterList = append(filterList, s)
			}
		}
		var speedBtns []tele.Btn
		for _, s := range filterList {
			lbl := s.Label()
			if s != domain.SpeedAll {
				lbl = s.Emoji() + " " + lbl
			}
			btn := mk.Data(lbl, cbStatsTab, "r:"+string(s))
			if s == speed {
				btn = disabled(btn)
			}
			speedBtns = append(speedBtns, btn)
		}
		if len(speedBtns) <= 4 {
			rows = append(rows, mk.Row(speedBtns...))
		} else {
			rows = append(rows, mk.Row(speedBtns[:4]...), mk.Row(speedBtns[4:]...))
		}
		rows = append(rows, mk.Row(mk.Data("📈 График ELO ("+speed.Label()+")", cbEloChart, string(speed))))
	}

	mk.Inline(rows...)
	return text, mk
}

func (b *Bot) renderRatingText(chatID int64, speed domain.SpeedCategory) string {
	allGames, _ := b.st.CompletedDomainGames(chatID)
	games := domain.FilterGamesBySpeed(allGames, speed)
	pm, active, _ := b.st.PlayerMap(chatID)
	rs := domain.ComputeRatings(games, active)
	belt := domain.ComputeBelt(allGames, active)

	header := "🏆 <b>Рейтинг ELO · Общий</b>"
	if speed != "" && speed != domain.SpeedAll {
		header = fmt.Sprintf("%s <b>Рейтинг ELO · %s</b>", speed.Emoji(), speed.Label())
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "%s · %d %s\n", header, len(games), plural(len(games), "партия", "партии", "партий"))
	if belt.HolderID != 0 {
		holder := pm[belt.HolderID].DisplayName
		def := ""
		if belt.Defenses > 0 {
			def = fmt.Sprintf(" · защит: %d", belt.Defenses)
		}
		fmt.Fprintf(&sb, "🥋 Пояс чемпиона: <b>%s</b>%s\n", esc(holder), def)
	}
	sb.WriteString("\n")

	if len(rs.Ladder) == 0 {
		if speed != "" && speed != domain.SpeedAll {
			fmt.Fprintf(&sb, "В категории «%s» партий пока нет.", speed.Label())
		} else {
			sb.WriteString("Пока нет сыгранных партий. Запускай первую через <code>/play</code>")
		}
		return sb.String()
	}

	rawRows := make([][]string, len(rs.Ladder))
	for i, pr := range rs.Ladder {
		name := trimRunes(pm[pr.PlayerID].DisplayName, 14)
		wdl := fmt.Sprintf("%d-%d-%d", pr.Wins, pr.Draws, pr.Losses)
		rawRows[i] = []string{name, strconv.Itoa(pr.Rating), wdl}
	}
	aligned := alignRows(rawRows, []bool{false, true, true})

	medals := []string{"🥇", "🥈", "🥉"}
	for i, pr := range rs.Ladder {
		prefix := fmt.Sprintf("%2d.", i+1)
		if i < 3 {
			prefix = medals[i]
		}
		suffix := ""
		if rs.CrownID == pr.PlayerID {
			suffix += " 👑"
		}
		if belt.HolderID == pr.PlayerID {
			suffix += " 🥋"
		}
		if pr.Streak >= domain.StreakHighlightMin {
			suffix += fmt.Sprintf(" 🔥%d", pr.Streak)
		}
		fmt.Fprintf(&sb, "%s <code>%s</code>%s\n", prefix, esc(aligned[i]), suffix)
	}
	sb.WriteString("\n<i>Формат: В-Н-П · старт 1000</i>")
	return sb.String()
}

func (b *Bot) renderProfileText(chatID, playerID int64) string {
	games, _ := b.st.CompletedDomainGames(chatID)
	pm, active, _ := b.st.PlayerMap(chatID)
	p, ok := pm[playerID]
	if !ok {
		return "Игрок не найден. Привяжи ник через <code>/setnick</code>."
	}

	rs := domain.ComputeRatings(games, active)
	belt := domain.ComputeBelt(games, active)
	rating, gCount := rs.RatingOf(playerID)
	rank := rs.RankOf(playerID)
	pr := rs.ByPlayer[playerID]

	var sb strings.Builder
	titleMarks := ""
	if rs.CrownID == playerID {
		titleMarks += " 👑"
	}
	if belt.HolderID == playerID {
		titleMarks += " 🥋"
	}
	fmt.Fprintf(&sb, "👤 <b>%s</b>%s\n", esc(p.DisplayName), titleMarks)
	if p.LichessNick != "" {
		fmt.Fprintf(&sb, "Lichess: <a href=\"https://lichess.org/@/%s\">%s</a>\n", esc(p.LichessNick), esc(p.LichessNick))
	}
	if p.Phrase != "" {
		fmt.Fprintf(&sb, "💬 <i>«%s»</i>\n", esc(p.Phrase))
	}

	if gCount == 0 || pr == nil {
		sb.WriteString("\nПартий пока нет — жми <code>/play</code>.")
		return sb.String()
	}

	// Per-speed ELO breakdown (Bullet / Blitz / Rapid / Classical / OTB).
	var speedParts []string
	for _, s := range domain.AllSpeedCategories {
		sr := domain.ComputeRatingsBySpeed(games, active, s)
		if spr := sr.ByPlayer[playerID]; spr != nil && spr.Games > 0 {
			speedParts = append(speedParts, fmt.Sprintf("%s %s: <b>%d</b> (%d)", s.Emoji(), s.Label(), spr.Rating, spr.Games))
		}
	}
	if len(speedParts) > 0 {
		fmt.Fprintf(&sb, "\n%s\n", strings.Join(speedParts, " · "))
	}

	winrate := (float64(pr.Wins) + 0.5*float64(pr.Draws)) / float64(pr.Games) * 100
	rankStr := ""
	if rank > 0 {
		rankStr = fmt.Sprintf(" (#%d)", rank)
	}
	fmt.Fprintf(&sb, "Общий ELO: <b>%d</b>%s · %d %s (%.0f%%)\n", rating, rankStr, pr.Games, plural(pr.Games, "партия", "партии", "партий"), winrate)
	fmt.Fprintf(&sb, "Счёт: <b>%d</b> В · <b>%d</b> Н · <b>%d</b> П", pr.Wins, pr.Draws, pr.Losses)
	if pr.BestStreak >= 2 {
		fmt.Fprintf(&sb, " · макс. серия: %d", pr.BestStreak)
	}
	if fav := domain.FavoriteOpening(games, playerID); fav != "" {
		fmt.Fprintf(&sb, "\n📖 Частый дебют: %s", esc(fav))
	}

	if badges := domain.ComputeBadges(games, playerID, active); len(badges) > 0 {
		var emojis []string
		for _, bg := range badges {
			emojis = append(emojis, bg.Emoji)
		}
		fmt.Fprintf(&sb, "\n🏅 Бейджи: %s", strings.Join(emojis, " "))
	}

	// H2H breakdown.
	h2hList := domain.ComputeH2HAll(games, playerID)
	if len(h2hList) > 0 {
		sb.WriteString("\n\n<b>Личный счёт (H2H)</b>\n")
		rawRows := make([][]string, 0, len(h2hList))
		for _, h := range h2hList {
			oppName := trimRunes(pm[h.OpponentID].DisplayName, 14)
			rawRows = append(rawRows, []string{oppName, formatH2HScore(h)})
		}
		aligned := alignRows(rawRows, []bool{false, true})
		for _, line := range aligned {
			fmt.Fprintf(&sb, "<code>%s</code>\n", esc(line))
		}
	}
	return sb.String()
}

func (b *Bot) renderHistoryText(chatID int64) string {
	games, err := b.st.ListGames(chatID, false, 12)
	if err != nil || len(games) == 0 {
		return "📜 <b>История партий</b>\n\nПока пусто."
	}
	pm, _, _ := b.st.PlayerMap(chatID)
	var sb strings.Builder
	sb.WriteString("📜 <b>Последние партии</b>\n\n")
	for _, g := range games {
		wName := trimRunes(pm[g.WhiteID].DisplayName, 11)
		bName := trimRunes(pm[g.BlackID].DisplayName, 11)
		score := "½:½"
		switch g.Result {
		case domain.ResultWhite:
			score = "1:0"
		case domain.ResultBlack:
			score = "0:1"
		}
		idPart := fmt.Sprintf("#%d", g.ID)
		if g.LichessURL != "" {
			idPart = fmt.Sprintf(`<a href="%s">#%d</a>`, esc(g.LichessURL), g.ID)
		}
		fmt.Fprintf(&sb, "%s · %s <b>%s</b> %s · <i>%s</i>\n",
			idPart, esc(wName), score, esc(bName), esc(g.TimeControl))
	}
	return sb.String()
}

func (b *Bot) onEloChartCB(c tele.Context) error {
	chat, ok := b.requireGroup(c)
	if !ok {
		return c.Respond()
	}
	speed := domain.SpeedAll
	if parsed, ok := domain.ParseSpeedCategory(c.Data()); ok {
		speed = parsed
	}
	allGames, _ := b.st.CompletedDomainGames(chat.ChatID)
	games := domain.FilterGamesBySpeed(allGames, speed)
	pm, active, _ := b.st.PlayerMap(chat.ChatID)
	rs := domain.ComputeRatings(games, active)
	if len(rs.Ladder) == 0 {
		return c.Respond(&tele.CallbackResponse{Text: "Нет данных для графика"})
	}
	series := make([]card.EloSeries, 0, len(rs.Ladder))
	for _, pr := range rs.Ladder {
		pts := make([]int, 0, len(pr.History)+1)
		pts = append(pts, domain.StartRating)
		for _, hp := range pr.History {
			pts = append(pts, hp.Rating)
		}
		series = append(series, card.EloSeries{
			Name:   pm[pr.PlayerID].DisplayName,
			Points: pts,
			Rating: pr.Rating,
		})
	}
	title := "Динамика рейтинга ELO"
	if speed != domain.SpeedAll {
		title += " · " + speed.Label()
	}
	pngBytes, err := card.RenderEloChart(card.EloChart{
		Title:    title,
		Subtitle: fmt.Sprintf("%d %s", len(games), plural(len(games), "партия", "партии", "партий")),
		Series:   series,
	})
	if err != nil {
		log.Printf("RenderEloChart: %v", err)
		return c.Respond(&tele.CallbackResponse{Text: "Не удалось нарисовать график"})
	}
	_ = c.Respond()
	photo := &tele.Photo{File: tele.FromReader(bytes.NewReader(pngBytes))}
	_, err = b.send(chat.ChatID, photo, tele.Silent)
	return err
}

func (b *Bot) onWeekly(c tele.Context) error {
	chat, ok := b.requireGroup(c)
	if !ok {
		return nil
	}
	return b.postWeeklyDigest(chat, false)
}

func (b *Bot) postWeeklyDigest(chat *storage.Chat, silent bool) error {
	loc := loadTZ(chat.TZ)
	now := time.Now().In(loc)
	since := now.AddDate(0, 0, -7).UTC()

	allGames, _ := b.st.CompletedDomainGames(chat.ChatID)
	pm, active, _ := b.st.PlayerMap(chat.ChatID)

	var beforeWeek, thisWeek []domain.GameRecord
	for _, g := range allGames {
		if g.CompletedAt.Before(since) {
			beforeWeek = append(beforeWeek, g)
		} else {
			thisWeek = append(thisWeek, g)
		}
	}
	if len(thisWeek) == 0 {
		if !silent {
			_, _ = b.quiet(chat.ChatID, "📅 За последние 7 дней партий не было. Пора размяться через <code>/play</code>.")
		}
		return nil
	}

	rsBefore := domain.ComputeRatings(beforeWeek, active)
	rsNow := domain.ComputeRatings(allGames, active)
	belt := domain.ComputeBelt(allGames, active)

	var decisive, draws int
	pairCounts := make(map[[2]int64]int)
	for _, g := range thisWeek {
		if g.Result == domain.ResultDraw {
			draws++
		} else {
			decisive++
		}
		a, cID := g.WhiteID, g.BlackID
		if a > cID {
			a, cID = cID, a
		}
		pairCounts[[2]int64{a, cID}]++
	}

	// Biggest ELO gainer this week.
	var mvpName string
	mvpDelta := 0
	for id, pr := range rsNow.ByPlayer {
		if !active[id] {
			continue
		}
		oldR, _ := rsBefore.RatingOf(id)
		if d := pr.Rating - oldR; d > mvpDelta {
			mvpDelta = d
			mvpName = pm[id].DisplayName
		}
	}

	// Most active pair.
	var topPair [2]int64
	topPairCnt := 0
	type pairKV struct {
		k [2]int64
		v int
	}
	var pairs []pairKV
	for k, v := range pairCounts {
		pairs = append(pairs, pairKV{k, v})
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].v != pairs[j].v {
			return pairs[i].v > pairs[j].v
		}
		return pairs[i].k[0] < pairs[j].k[0]
	})
	if len(pairs) > 0 {
		topPair, topPairCnt = pairs[0].k, pairs[0].v
	}
	topPairNames := ""
	if topPairCnt > 0 {
		topPairNames = fmt.Sprintf("%s vs %s", pm[topPair[0]].DisplayName, pm[topPair[1]].DisplayName)
	}

	crownHolder := ""
	crownRating := 0
	if rsNow.CrownID != 0 {
		crownHolder = pm[rsNow.CrownID].DisplayName
		crownRating, _ = rsNow.RatingOf(rsNow.CrownID)
	}
	beltHolder := ""
	if belt.HolderID != 0 {
		beltHolder = pm[belt.HolderID].DisplayName
	}

	period := fmt.Sprintf("%s — %s", since.In(loc).Format("02.01"), now.Format("02.01"))
	var sb strings.Builder
	fmt.Fprintf(&sb, "📅 <b>Итоги недели</b> (%s)\n\n", period)
	fmt.Fprintf(&sb, "♟ Партий: <b>%d</b> (побед: %d, ничьих: %d)\n", len(thisWeek), decisive, draws)
	if mvpName != "" && mvpDelta > 0 {
		fmt.Fprintf(&sb, "🚀 Прорыв недели: <b>%s</b> (+%d ELO)\n", esc(mvpName), mvpDelta)
	}
	if topPairNames != "" {
		fmt.Fprintf(&sb, "⚔️ Главная пара: <b>%s</b> (%d %s)\n", esc(topPairNames), topPairCnt, plural(topPairCnt, "партия", "партии", "партий"))
	}
	if crownHolder != "" {
		fmt.Fprintf(&sb, "👑 Корона ELO: <b>%s</b> (%d)\n", esc(crownHolder), crownRating)
	}
	if beltHolder != "" {
		fmt.Fprintf(&sb, "🥋 Пояс чемпиона: <b>%s</b> (защит: %d)\n", esc(beltHolder), belt.Defenses)
	}

	var opts []any
	if silent {
		opts = append(opts, tele.Silent)
	}

	if chat.CardsEnabled {
		pngBytes, err := card.RenderWeeklyPoster(card.WeeklyPoster{
			PeriodLabel:  period,
			TotalGames:   len(thisWeek),
			Decisive:     decisive,
			Draws:        draws,
			MvpName:      mvpName,
			MvpDelta:     mvpDelta,
			TopPairNames: topPairNames,
			TopPairGames: topPairCnt,
			CrownHolder:  crownHolder,
			CrownRating:  crownRating,
			BeltHolder:   beltHolder,
			BeltDefenses: belt.Defenses,
		})
		if err == nil {
			photo := &tele.Photo{
				File:    tele.FromReader(bytes.NewReader(pngBytes)),
				Caption: sb.String(),
			}
			_, err = b.send(chat.ChatID, photo, opts...)
			return err
		}
	}

	opts = append(opts, tele.NoPreview)
	_, err := b.send(chat.ChatID, sb.String(), opts...)
	return err
}

func loadTZ(name string) *time.Location {
	if name == "" {
		name = "Asia/Bishkek"
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return time.FixedZone("UTC+6", 6*3600)
	}
	return loc
}
