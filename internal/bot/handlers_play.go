package bot

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"math/rand/v2"
	"strconv"
	"strings"
	"time"

	tele "gopkg.in/telebot.v3"

	"github.com/joerude/chess-table-bot/internal/card"
	"github.com/joerude/chess-table-bot/internal/domain"
	"github.com/joerude/chess-table-bot/internal/lichess"
	"github.com/joerude/chess-table-bot/internal/storage"
)

// onPlay handles /play, /play 10+0, /play @user, /play 3+2 @user, and reply-to-message /play.
func (b *Bot) onPlay(c tele.Context) error {
	chat, ok := b.requireGroup(c)
	if !ok {
		return nil
	}
	u := realSender(c)
	caller, ok := b.requireRegisteredPlayer(c, chat.ChatID, u)
	if !ok {
		return nil
	}

	tcCode := chat.DefaultTC
	if _, valid := domain.ParseTimeControl(tcCode); !valid {
		tcCode = domain.DefaultTimeControl.Code
	}

	var targetQuery string
	for _, tok := range strings.Fields(c.Message().Payload) {
		if tc, ok := domain.ParseTimeControl(tok); ok && tc.Code != "OTB" {
			tcCode = tc.Code
		} else if targetQuery == "" {
			targetQuery = tok
		}
	}

	// Reply-to shortcut: replying "/play [tc]" to a colleague's message challenges them directly!
	if targetQuery == "" && c.Message().ReplyTo != nil && c.Message().ReplyTo.Sender != nil && !c.Message().ReplyTo.Sender.IsBot {
		repUser := c.Message().ReplyTo.Sender
		if repUser.ID != u.ID {
			if opp, err := b.st.PlayerByTg(chat.ChatID, repUser.ID); err == nil && opp.Active && opp.LichessNick != "" {
				return b.sendTargetedChallenge(c, chat, caller, opp, tcCode)
			}
			return b.ephemeral(c, fmt.Sprintf("%s ещё не привязал ник Lichess (<code>/setnick</code>).", esc(userDisplayName(repUser))))
		}
	}

	// Explicit @user / name shortcut.
	if targetQuery != "" {
		opp, err := b.st.PlayerByUsernameOrName(chat.ChatID, targetQuery)
		if err != nil {
			return b.ephemeral(c, fmt.Sprintf("Не нашёл игрока <code>%s</code>. Посмотри <code>/players</code>.", esc(targetQuery)))
		}
		if opp.ID == caller.ID {
			return b.ephemeral(c, "Самому себе вызов кидать нельзя — выбери коллегу или 🎲 Случайного.")
		}
		if opp.LichessNick == "" {
			return b.ephemeral(c, fmt.Sprintf("У %s ещё не привязан ник Lichess (<code>/setnick</code>).", esc(opp.DisplayName)))
		}
		return b.sendTargetedChallenge(c, chat, caller, opp, tcCode)
	}

	// Default: 1-screen low-cognitive-load /play hub.
	text, mk := b.buildPlayHub(chat.ChatID, caller.ID, tcCode, false)
	_, err := b.send(chat.ChatID, text, mk, tele.NoPreview)
	return err
}

// onRandom handles /random [tc] — 1-command random active teammate challenge!
func (b *Bot) onRandom(c tele.Context) error {
	chat, ok := b.requireGroup(c)
	if !ok {
		return nil
	}
	caller, ok := b.requireRegisteredPlayer(c, chat.ChatID, realSender(c))
	if !ok {
		return nil
	}
	tcCode := chat.DefaultTC
	if arg := strings.TrimSpace(c.Message().Payload); arg != "" {
		if tc, ok := domain.ParseTimeControl(arg); ok && tc.Code != "OTB" {
			tcCode = tc.Code
		}
	}
	return b.triggerRandomChallenge(c, chat, caller, tcCode, false)
}

func (b *Bot) requireRegisteredPlayer(c tele.Context, chatID int64, u *tele.User) (*storage.Player, bool) {
	if u == nil {
		return nil, false
	}
	p, err := b.st.ResolveOrClaimByTg(chatID, u.ID, u.Username)
	if err != nil || !p.Active {
		_ = b.ephemeral(c, "Сначала привяжи свой ник на Lichess: <code>/setnick ТвойНик</code>")
		return nil, false
	}
	// Also allow players without Lichess nick to play if Lichess API is in offline mode!
	if p.LichessNick == "" && (b.lc == nil || !b.lc.Offline) {
		_ = b.ephemeral(c, "У тебя не указан ник Lichess. Напиши <code>/setnick ТвойНик</code>")
		return nil, false
	}
	return p, true
}

func (b *Bot) buildPlayHub(chatID, callerID int64, tcCode string, showExtra bool) (string, *tele.ReplyMarkup) {
	players, _ := b.st.ListPlayers(chatID, true)
	games, _ := b.st.CompletedDomainGames(chatID)
	_, active, _ := b.st.PlayerMap(chatID)
	rs := domain.ComputeRatings(games, active)
	belt := domain.ComputeBelt(games, active)

	mk := &tele.ReplyMarkup{}
	var rows []tele.Row

	// Top row: 1-tap Open Challenge & 1-tap Random Teammate.
	btnOpen := styled(mk.Data("⚔️ Кто в шахматы?", cbPlayOpen, tcCode), stylePrimary)
	btnRand := mk.Data("🎲 Случайный", cbPlayRand, tcCode)
	rows = append(rows, mk.Row(btnOpen, btnRand))

	// Compact 2-column teammate grid (only active players with Lichess nick, excluding caller).
	var oppBtns []tele.Btn
	for _, p := range players {
		if p.ID == callerID || p.LichessNick == "" {
			continue
		}
		label := trimRunes(p.DisplayName, 14)
		if rs.CrownID == p.ID {
			label += " 👑"
		}
		if belt.HolderID == p.ID {
			label += " 🥋"
		}
		oppBtns = append(oppBtns, mk.Data(label, cbPlayTarget, fmt.Sprintf("%d:%s", p.ID, tcCode)))
	}
	for i := 0; i < len(oppBtns); i += 2 {
		if i+1 < len(oppBtns) {
			rows = append(rows, mk.Row(oppBtns[i], oppBtns[i+1]))
		} else {
			rows = append(rows, mk.Row(oppBtns[i]))
		}
	}

	// Bottom row: instant in-place time control switcher.
	if !showExtra {
		var tcBtns []tele.Btn
		for _, tc := range domain.PrimaryTimeControls {
			lbl := tc.ShortLabel()
			if tc.Code == tcCode {
				lbl = "• " + lbl + " •"
			}
			tcBtns = append(tcBtns, mk.Data(lbl, cbPlayHub, fmt.Sprintf("%d:%s:0", callerID, tc.Code)))
		}
		tcBtns = append(tcBtns, mk.Data("⚙ Ещё", cbPlayHub, fmt.Sprintf("%d:%s:1", callerID, tcCode)))
		rows = append(rows, mk.Row(tcBtns...))
	} else {
		var extraRow1, extraRow2 []tele.Btn
		for i, tc := range domain.ExtraTimeControls {
			lbl := tc.ShortLabel()
			if tc.Code == tcCode {
				lbl = "• " + lbl + " •"
			}
			btn := mk.Data(lbl, cbPlayHub, fmt.Sprintf("%d:%s:0", callerID, tc.Code))
			if i < 4 {
				extraRow1 = append(extraRow1, btn)
			} else {
				extraRow2 = append(extraRow2, btn)
			}
		}
		extraRow2 = append(extraRow2, mk.Data("← Назад", cbPlayHub, fmt.Sprintf("%d:%s:0", callerID, tcCode)))
		rows = append(rows, mk.Row(extraRow1...), mk.Row(extraRow2...))
	}

	mk.Inline(rows...)

	text := fmt.Sprintf("♟ <b>Сыграть</b> · <b>%s</b>\nЖми «Кто в шахматы?», «Случайный» или выбери коллегу:", esc(tcDisplay(tcCode)))
	return text, mk
}

func (b *Bot) onPlayHubCB(c tele.Context) error {
	parts := strings.Split(c.Data(), ":")
	if len(parts) != 3 {
		return c.Respond()
	}
	callerID, _ := strconv.ParseInt(parts[0], 10, 64)
	tcCode := parts[1]
	showExtra := parts[2] == "1"
	if callerID == 0 {
		if p, err := b.st.PlayerByTg(c.Chat().ID, realSender(c).ID); err == nil {
			callerID = p.ID
		}
	}
	text, mk := b.buildPlayHub(c.Chat().ID, callerID, tcCode, showExtra)
	_ = b.editCallbackMessage(c, text, mk)
	return c.Respond()
}

func (b *Bot) onPlayOpenCB(c tele.Context) error {
	chat, ok := b.requireGroup(c)
	if !ok {
		return c.Respond()
	}
	caller, ok := b.requireRegisteredPlayer(c, chat.ChatID, realSender(c))
	if !ok {
		return nil
	}
	tcCode := strings.TrimSpace(c.Data())
	if _, valid := domain.ParseTimeControl(tcCode); !valid {
		tcCode = chat.DefaultTC
	}

	g, err := b.st.CreateGame(storage.Game{
		ChatID:      chat.ChatID,
		WhiteID:     caller.ID,
		BlackID:     0,
		Status:      storage.StatusOpen,
		TimeControl: tcCode,
		Rated:       chat.RatedDefault,
		Source:      "bot",
		CreatedBy:   caller.ID,
	})
	if err != nil {
		return b.ephemeral(c, "Не удалось создать открытый вызов.")
	}

	speed := domain.SpeedOfTimeControl(tcCode)
	games, _ := b.st.CompletedDomainGames(chat.ChatID)
	_, active, _ := b.st.PlayerMap(chat.ChatID)
	rs := domain.ComputeRatingsBySpeed(games, active, speed)
	rsAll := domain.ComputeRatings(games, active)
	belt := domain.ComputeBelt(games, active)
	r, _ := rs.RatingOf(caller.ID)

	extra := ""
	if belt.HolderID == caller.ID {
		extra = "\n🥋 <b>На кону Пояс чемпиона</b>"
	} else if rsAll.CrownID == caller.ID {
		extra = "\n👑 <b>Вызов от лидера рейтинга</b>"
	}

	text := fmt.Sprintf("♟ <b>Открытый вызов</b> · %s\n\n<b>%s</b> (%s ELO %d) ждёт соперника%s\n\nКто первый нажмёт «Принять» — сразу получает ссылку Lichess.",
		esc(tcDisplay(tcCode)), esc(caller.DisplayName), speed.Label(), r, extra)

	mk := &tele.ReplyMarkup{}
	mk.Inline(mk.Row(
		styled(mk.Data("⚔️ Принять", cbAccept, strconv.FormatInt(g.ID, 10)), styleSuccess),
		styled(mk.Data("Отозвать", cbDecline, strconv.FormatInt(g.ID, 10)), styleDanger),
	))

	// Transform the /play hub message directly into the open challenge card to avoid extra clutter!
	if err := c.Edit(text, mk, tele.NoPreview); err == nil && c.Message() != nil {
		_ = b.st.SetGamePost(g.ID, c.Message().ID, false)
	} else if msg, sendErr := b.send(chat.ChatID, text, mk, tele.NoPreview); sendErr == nil {
		_ = b.st.SetGamePost(g.ID, msg.ID, false)
	}
	return c.Respond()
}

func (b *Bot) onPlayRandCB(c tele.Context) error {
	chat, ok := b.requireGroup(c)
	if !ok {
		return c.Respond()
	}
	caller, ok := b.requireRegisteredPlayer(c, chat.ChatID, realSender(c))
	if !ok {
		return nil
	}
	tcCode := strings.TrimSpace(c.Data())
	if _, valid := domain.ParseTimeControl(tcCode); !valid {
		tcCode = chat.DefaultTC
	}
	return b.triggerRandomChallenge(c, chat, caller, tcCode, true)
}

func (b *Bot) triggerRandomChallenge(c tele.Context, chat *storage.Chat, caller *storage.Player, tcCode string, fromHub bool) error {
	players, err := b.st.ListPlayers(chat.ChatID, true)
	if err != nil {
		return b.ephemeral(c, "Ошибка загрузки игроков.")
	}
	var activeIDs []int64
	byID := make(map[int64]storage.Player, len(players))
	for _, p := range players {
		if p.LichessNick != "" {
			activeIDs = append(activeIDs, p.ID)
			byID[p.ID] = p
		}
	}
	lastOpp, _ := b.st.LastOpponentID(chat.ChatID, caller.ID)
	oppID, found := domain.PickRandomOpponent(caller.ID, activeIDs, lastOpp, rand.IntN)
	if !found {
		return b.ephemeral(c, "Пока нет других игроков с ником Lichess. Позови коллег сделать <code>/setnick</code>.")
	}
	opp := byID[oppID]
	if fromHub && c.Message() != nil {
		_ = b.tb.Delete(c.Message())
		_ = c.Respond()
	}
	return b.sendTargetedChallengeWithTag(c, chat, caller, &opp, tcCode, "🎲 Случайный жребий")
}

func (b *Bot) onPlayTargetCB(c tele.Context) error {
	chat, ok := b.requireGroup(c)
	if !ok {
		return c.Respond()
	}
	caller, ok := b.requireRegisteredPlayer(c, chat.ChatID, realSender(c))
	if !ok {
		return nil
	}
	parts := strings.Split(c.Data(), ":")
	if len(parts) < 2 {
		return c.Respond()
	}
	oppID, _ := strconv.ParseInt(parts[0], 10, 64)
	tcCode := parts[1]
	keepMsg := len(parts) >= 3 && parts[2] == "keep"
	opp, err := b.st.PlayerByID(oppID)
	if err != nil || !opp.Active || (opp.LichessNick == "" && (b.lc == nil || !b.lc.Offline)) {
		return b.ephemeral(c, "Игрок недоступен или не привязал Lichess.")
	}
	if opp.ID == caller.ID {
		return b.ephemeral(c, "Самому себе вызов кидать нельзя.")
	}
	if !keepMsg && c.Message() != nil {
		_ = b.tb.Delete(c.Message())
	}
	_ = c.Respond()
	return b.sendTargetedChallenge(c, chat, caller, opp, tcCode)
}

func (b *Bot) sendTargetedChallenge(c tele.Context, chat *storage.Chat, caller, opp *storage.Player, tcCode string) error {
	return b.sendTargetedChallengeWithTag(c, chat, caller, opp, tcCode, "")
}

func (b *Bot) sendTargetedChallengeWithTag(c tele.Context, chat *storage.Chat, caller, opp *storage.Player, tcCode, headerTag string) error {
	g, err := b.st.CreateGame(storage.Game{
		ChatID:      chat.ChatID,
		WhiteID:     caller.ID,
		BlackID:     opp.ID,
		Status:      storage.StatusChallenged,
		TimeControl: tcCode,
		Rated:       chat.RatedDefault,
		Source:      "bot",
		CreatedBy:   caller.ID,
	})
	if err != nil {
		return b.ephemeral(c, "Не удалось создать вызов.")
	}

	games, _ := b.st.CompletedDomainGames(chat.ChatID)
	pm, active, _ := b.st.PlayerMap(chat.ChatID)
	names := make(map[int64]string, len(pm))
	for id, p := range pm {
		names[id] = p.DisplayName
	}

	title := "⚔️ <b>Вызов в шахматы</b>"
	if headerTag != "" {
		title = fmt.Sprintf("<b>%s</b>", esc(headerTag))
	}
	stakes := stakesLines(games, active, names, caller.ID, opp.ID, domain.SpeedOfTimeControl(tcCode))

	var sb strings.Builder
	fmt.Fprintf(&sb, "%s · %s\n\n", title, esc(tcDisplay(tcCode)))
	fmt.Fprintf(&sb, "%s вызывает %s\n", mention(*caller), mention(*opp))
	if len(stakes) > 0 {
		sb.WriteString("\n" + strings.Join(stakes, "\n"))
	}

	mk := &tele.ReplyMarkup{}
	mk.Inline(mk.Row(
		styled(mk.Data("⚔️ Принять", cbAccept, strconv.FormatInt(g.ID, 10)), styleSuccess),
		styled(mk.Data("Отказ", cbDecline, strconv.FormatInt(g.ID, 10)), styleDanger),
	))
	msg, err := b.send(chat.ChatID, sb.String(), mk, tele.NoPreview)
	if err != nil {
		return err
	}
	_ = b.st.SetGamePost(g.ID, msg.ID, false)
	return nil
}

func (b *Bot) onAcceptCB(c tele.Context) error {
	chat, ok := b.requireGroup(c)
	if !ok {
		return c.Respond()
	}
	gameID, _ := strconv.ParseInt(c.Data(), 10, 64)
	g, err := b.st.GameByID(gameID)
	if err != nil || g.Deleted || (g.Status != storage.StatusOpen && g.Status != storage.StatusChallenged) {
		return c.Respond(&tele.CallbackResponse{Text: "Вызов уже неактивен"})
	}
	acceptor, ok := b.requireRegisteredPlayer(c, chat.ChatID, realSender(c))
	if !ok {
		return nil
	}
	if acceptor.ID == g.CreatedBy {
		return b.ephemeral(c, "Нельзя принять собственный вызов — ждём соперника.")
	}
	if g.Status == storage.StatusChallenged && g.BlackID != acceptor.ID {
		return b.ephemeral(c, "Этот вызов адресован другому игроку.")
	}

	challenger, err := b.st.PlayerByID(g.CreatedBy)
	if err != nil || challenger.LichessNick == "" {
		return b.ephemeral(c, "У автора вызова пропал ник Lichess.")
	}

	return b.startAcceptedMatch(c, chat, g, challenger, acceptor)
}

func (b *Bot) startAcceptedMatch(c tele.Context, chat *storage.Chat, g *storage.Game, challenger, acceptor *storage.Player) error {
	games, _ := b.st.CompletedDomainGames(chat.ChatID)
	whiteID, blackID := domain.AssignColors(games, challenger.ID, acceptor.ID, rand.IntN(2))

	white, black := challenger, acceptor
	if whiteID == acceptor.ID {
		white, black = acceptor, challenger
	}

	tc, ok := domain.ParseTimeControl(g.TimeControl)
	if !ok {
		tc = domain.DefaultTimeControl
	}

	var lichessID, lichessURL string
	if b.lc != nil && !b.lc.Offline {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		ch, err := b.lc.CreateOpenChallenge(ctx, lichess.ChallengeRequest{
			LimitSecs: tc.LimitSecs,
			IncSecs:   tc.IncSecs,
			Rated:     g.Rated,
			WhiteNick: white.LichessNick,
			BlackNick: black.LichessNick,
			Name:      fmt.Sprintf("Chess League #%d", g.ID),
		})
		cancel()
		if err != nil {
			// Corporate proxy/firewall blocking Lichess API: degrade cleanly to client-side link + 1-tap finish buttons.
			log.Printf("lichess CreateOpenChallenge (falling back offline): %v", err)
			lichessURL = lichess.FriendChallengeURL(black.LichessNick)
		} else {
			lichessID = ch.ID
			lichessURL = ch.URL
		}
	} else {
		lichessURL = lichess.FriendChallengeURL(black.LichessNick)
	}

	if err := b.st.AcceptChallenge(g.ID, whiteID, blackID, lichessID, lichessURL); err != nil {
		if errors.Is(err, storage.ErrInvalidState) {
			return c.Respond(&tele.CallbackResponse{Text: "Вызов уже принят"})
		}
		return b.ephemeral(c, "Не удалось обновить статус вызова.")
	}
	g, _ = b.st.GameByID(g.ID)

	if c != nil {
		_ = c.Respond(&tele.CallbackResponse{Text: "Доска готова"})
	}

	b.publishActiveMatchCard(chat, g, white, black, games, c)
	if g.LichessID != "" {
		b.startWatch(g.ID)
	}
	return nil
}

func (b *Bot) publishActiveMatchCard(chat *storage.Chat, g *storage.Game, white, black *storage.Player, games []domain.GameRecord, c tele.Context) {
	pm, active, _ := b.st.PlayerMap(chat.ChatID)
	names := make(map[int64]string, len(pm))
	for id, p := range pm {
		names[id] = p.DisplayName
	}

	speed := domain.SpeedOfTimeControl(g.TimeControl)
	rs := domain.ComputeRatingsBySpeed(games, active, speed)
	rsAll := domain.ComputeRatings(games, active)
	belt := domain.ComputeBelt(games, active)
	h2h := domain.ComputeH2H(games, white.ID, black.ID)
	rw, gw := rs.RatingOf(white.ID)
	rb, gb := rs.RatingOf(black.ID)
	st := domain.MatchStakes(rw, rb, gw, gb)

	autoTracked := g.LichessID != ""
	statusLine := "⏳ Ждём игроков на Lichess · результат запишется сам"
	if !autoTracked {
		statusLine = "⚔️ Сыграйте (на Lichess с телефона или на доске) и отметьте исход в 1 тап:"
	}

	caption := fmt.Sprintf("♟ <b>Матч #%d</b> · %s\n⬜ %s (%s)\n⬛ %s (%s)\n\n%s",
		g.ID, esc(tcDisplay(g.TimeControl)),
		mention(*white), esc(white.LichessNick),
		mention(*black), esc(black.LichessNick), statusLine)

	mk := &tele.ReplyMarkup{}
	var kbRows []tele.Row
	if autoTracked {
		kbRows = append(kbRows, mk.Row(
			styled(mk.URL("▶ Играть на Lichess", g.LichessURL), styleSuccess),
			styled(mk.Data("Отменить", cbDecline, strconv.FormatInt(g.ID, 10)), styleDanger),
		))
	} else {
		// Offline / corporate-network mode: 1-tap finish buttons right under the Fight-Night card!
		kbRows = append(kbRows, mk.Row(
			styled(mk.Data("⬜ "+trimRunes(white.DisplayName, 11), cbFinish, fmt.Sprintf("%d:white", g.ID)), styleSuccess),
			mk.Data("🤝 Ничья", cbFinish, fmt.Sprintf("%d:draw", g.ID)),
			styled(mk.Data("⬛ "+trimRunes(black.DisplayName, 11), cbFinish, fmt.Sprintf("%d:black", g.ID)), styleSuccess),
		))
		var actionRow []tele.Btn
		if g.LichessURL != "" {
			actionRow = append(actionRow, mk.URL("▶ Вызвать на Lichess", g.LichessURL))
		}
		actionRow = append(actionRow, styled(mk.Data("Отменить", cbDecline, strconv.FormatInt(g.ID, 10)), styleDanger))
		kbRows = append(kbRows, mk.Row(actionRow...))
	}
	mk.Inline(kbRows...)

	// Try Fight-Night PNG matchup card if cards are enabled!
	if chat.CardsEnabled {
		titleFight := belt.IsBeltMatch(white.ID, black.ID)
		titleNote := ""
		if titleFight {
			if belt.HolderID == 0 {
				titleNote = "Бой за вакантный пояс"
			} else if belt.Defenses > 0 {
				titleNote = fmt.Sprintf("Бой за пояс · защит: %d", belt.Defenses)
			} else {
				titleNote = "Бой за пояс"
			}
		} else if rsAll.CrownID == white.ID || rsAll.CrownID == black.ID {
			rwAll, gwAll := rsAll.RatingOf(white.ID)
			rbAll, gbAll := rsAll.RatingOf(black.ID)
			stAll := domain.MatchStakes(rwAll, rbAll, gwAll, gbAll)
			if (rsAll.CrownID == white.ID && rbAll+stAll.BlackWin > rwAll+stAll.WhiteLoss) ||
				(rsAll.CrownID == black.ID && rwAll+stAll.WhiteWin > rbAll+stAll.BlackLoss) {
				titleFight = true
				titleNote = "Бой за корону ELO"
			}
		}
		streakNote := ""
		if h2h.StreakLen >= 2 && h2h.StreakOwnerID != 0 {
			streakNote = fmt.Sprintf("последние %d за %s", h2h.StreakLen, names[h2h.StreakOwnerID])
		}
		pngBytes, err := card.RenderMatchCard(card.MatchCard{
			TimeControl: tcDisplay(g.TimeControl),
			TitleFight:  titleFight,
			TitleNote:   titleNote,
			White: card.Side{
				Name: white.DisplayName, LichessNick: white.LichessNick,
				Rating: rw, WinDelta: st.WhiteWin, LossDelta: st.WhiteLoss,
				HasCrown: rsAll.CrownID == white.ID, HasBelt: belt.HolderID == white.ID,
			},
			Black: card.Side{
				Name: black.DisplayName, LichessNick: black.LichessNick,
				Rating: rb, WinDelta: st.BlackWin, LossDelta: st.BlackLoss,
				HasCrown: rsAll.CrownID == black.ID, HasBelt: belt.HolderID == black.ID,
			},
			WinsW:       h2h.WinsA,
			Draws:       h2h.Draws,
			WinsB:       h2h.WinsB,
			StreakNote:  streakNote,
			LichessCode: g.LichessID,
		})
		if err == nil {
			photo := &tele.Photo{
				File:    tele.FromReader(bytes.NewReader(pngBytes)),
				Caption: caption,
			}
			// Remove the temporary pre-accept text message so there is ONLY 1 crisp card in chat.
			if c != nil && c.Message() != nil && c.Message().ID != 0 {
				_ = b.tb.Delete(c.Message())
			}
			if msg, sendErr := b.send(chat.ChatID, photo, mk); sendErr == nil {
				_ = b.st.SetGamePost(g.ID, msg.ID, true)
				return
			}
		} else {
			log.Printf("RenderMatchCard: %v", err)
		}
	}

	// Fallback text card (or when cards_enabled=false).
	if c != nil && c.Message() != nil {
		if err := c.Edit(caption, mk, tele.NoPreview); err == nil {
			_ = b.st.SetGamePost(g.ID, c.Message().ID, false)
			return
		}
	}
	if msg, err := b.send(chat.ChatID, caption, mk, tele.NoPreview); err == nil {
		_ = b.st.SetGamePost(g.ID, msg.ID, false)
	}
}

func (b *Bot) onDeclineCB(c tele.Context) error {
	chat, ok := b.requireGroup(c)
	if !ok {
		return c.Respond()
	}
	gameID, _ := strconv.ParseInt(c.Data(), 10, 64)
	g, err := b.st.GameByID(gameID)
	if err != nil || g.Deleted {
		return c.Respond(&tele.CallbackResponse{Text: "Уже закрыто"})
	}
	if g.Status == storage.StatusCompleted || g.Status == storage.StatusCancelled || g.Status == storage.StatusAborted {
		return c.Respond(&tele.CallbackResponse{Text: "Уже завершено"})
	}
	u := realSender(c)
	p, _ := b.st.PlayerByTg(chat.ChatID, u.ID)
	isParticipant := p != nil && (p.ID == g.CreatedBy || p.ID == g.WhiteID || p.ID == g.BlackID)
	if !isParticipant && !b.isAdminOrOwner(c) {
		return b.ephemeral(c, "Отменить вызов могут только его участники или админ.")
	}

	b.stopWatch(g.ID)
	_ = b.st.CancelOrAbortGame(g.ID, storage.StatusCancelled)
	label := "⚪ Вызов отменён."
	if g.Status == storage.StatusChallenged && p != nil && p.ID == g.BlackID {
		label = fmt.Sprintf("⚪ <b>%s</b> отклонил вызов.", esc(p.DisplayName))
	}
	b.editGamePostQuietly(g, label, nil)
	return c.Respond(&tele.CallbackResponse{Text: "Отменено"})
}

func (b *Bot) onFinishMatchCB(c tele.Context) error {
	chat, ok := b.requireGroup(c)
	if !ok {
		return c.Respond()
	}
	parts := strings.Split(c.Data(), ":")
	if len(parts) != 2 {
		return c.Respond()
	}
	gameID, _ := strconv.ParseInt(parts[0], 10, 64)
	outcome := parts[1]
	if outcome != domain.ResultWhite && outcome != domain.ResultBlack && outcome != domain.ResultDraw {
		return c.Respond()
	}
	g, err := b.st.GameByID(gameID)
	if err != nil || g.Deleted || (g.Status != storage.StatusPending && g.Status != storage.StatusPlaying) {
		return c.Respond(&tele.CallbackResponse{Text: "Партия уже закрыта"})
	}
	p, _ := b.st.ResolveOrClaimByTg(chat.ChatID, realSender(c).ID, realSender(c).Username)
	isParticipant := p != nil && (p.ID == g.WhiteID || p.ID == g.BlackID)
	if !isParticipant && !b.isAdminOrOwner(c) {
		return b.ephemeral(c, "Записать исход могут только участники матча или админ.")
	}
	b.stopWatch(g.ID)
	if err := b.st.CompleteGame(g.ID, outcome, "manual", "", 0, time.Now().UTC()); err != nil {
		if errors.Is(err, storage.ErrInvalidState) {
			return c.Respond(&tele.CallbackResponse{Text: "Уже записано"})
		}
		return b.ephemeral(c, "Не удалось записать исход.")
	}
	g, _ = b.st.GameByID(g.ID)
	_ = c.Respond(&tele.CallbackResponse{Text: "Записано"})
	b.postCompletedGame(g, true)
	return nil
}

func (b *Bot) onRematchCB(c tele.Context) error {
	chat, ok := b.requireGroup(c)
	if !ok {
		return c.Respond()
	}
	prevID, _ := strconv.ParseInt(c.Data(), 10, 64)
	prev, err := b.st.GameByID(prevID)
	if err != nil {
		return c.Respond(&tele.CallbackResponse{Text: "Партия не найдена"})
	}
	caller, ok := b.requireRegisteredPlayer(c, chat.ChatID, realSender(c))
	if !ok {
		return nil
	}
	if caller.ID != prev.WhiteID && caller.ID != prev.BlackID {
		return b.ephemeral(c, "Реванш может бросить только участник этой партии.")
	}
	oppID := prev.BlackID
	if caller.ID == prev.BlackID {
		oppID = prev.WhiteID
	}
	opp, err := b.st.PlayerByID(oppID)
	if err != nil || !opp.Active || opp.LichessNick == "" {
		return b.ephemeral(c, "Соперник недоступен для реванша на Lichess.")
	}
	tcCode := prev.TimeControl
	if tc, ok := domain.ParseTimeControl(tcCode); !ok || tc.Code == "OTB" {
		tcCode = chat.DefaultTC
	}
	_ = c.Respond(&tele.CallbackResponse{Text: "Реванш отправлен"})
	return b.sendTargetedChallengeWithTag(c, chat, caller, opp, tcCode, "🔄 Реванш")
}

func (b *Bot) editGamePostQuietly(g *storage.Game, text string, mk *tele.ReplyMarkup) {
	if b.tb == nil || g == nil || g.PostMsgID == 0 {
		return
	}
	msg := &tele.Message{ID: g.PostMsgID, Chat: &tele.Chat{ID: g.ChatID}}
	if g.PostIsPhoto {
		if mk != nil {
			_, _ = b.tb.EditCaption(msg, text, mk)
		} else {
			_, _ = b.tb.EditCaption(msg, text)
		}
		return
	}
	if mk != nil {
		_, _ = b.tb.Edit(msg, text, mk, tele.NoPreview)
	} else {
		_, _ = b.tb.Edit(msg, text, tele.NoPreview)
	}
}
