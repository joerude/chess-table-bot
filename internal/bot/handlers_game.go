package bot

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	tele "gopkg.in/telebot.v3"

	"github.com/joerude/chess-table-bot/internal/domain"
	"github.com/joerude/chess-table-bot/internal/lichess"
	"github.com/joerude/chess-table-bot/internal/storage"
)

// onImportGame handles /game <lichess-url-or-id> to record a game played directly on Lichess.
func (b *Bot) onImportGame(c tele.Context) error {
	chat, ok := b.requireGroup(c)
	if !ok {
		return nil
	}
	if b.lc == nil || b.lc.Offline {
		return b.ephemeral(c, "Включён режим <code>LICHESS_OFFLINE</code> (нет доступа к Lichess API). Запиши партию кнопками под матчем или через <code>/result</code>.")
	}
	raw := strings.TrimSpace(c.Message().Payload)
	gameID := lichess.ParseGameID(raw)
	if gameID == "" {
		return b.ephemeral(c, "Пришли ссылку или ID партии Lichess: <code>/game https://lichess.org/AbCd1234</code>")
	}

	if existing, err := b.st.GameByLichessID(chat.ChatID, gameID); err == nil {
		return b.ephemeral(c, fmt.Sprintf("Эта партия уже записана как <b>#%d</b>.", existing.ID))
	}

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	exp, err := b.lc.GetGame(ctx, gameID)
	if errors.Is(err, lichess.ErrGameNotFound) {
		return b.ephemeral(c, "Партия на Lichess не найдена.")
	}
	if err != nil {
		log.Printf("import GetGame %s: %v", gameID, err)
		return b.ephemeral(c, "Не удалось получить партию с Lichess, попробуй позже.")
	}
	if !exp.IsFinished() {
		return b.ephemeral(c, "Партия ещё идёт — доиграйте и повтори <code>/game</code>.")
	}
	res := exp.DomainResult()
	if res == "" {
		return b.ephemeral(c, "Партия была отменена на Lichess и не идёт в зачёт.")
	}

	white, errW := b.st.PlayerByLichessNick(chat.ChatID, exp.WhiteNick)
	black, errB := b.st.PlayerByLichessNick(chat.ChatID, exp.BlackNick)
	if errW != nil || errB != nil {
		var missing []string
		if errW != nil {
			missing = append(missing, exp.WhiteNick)
		}
		if errB != nil {
			missing = append(missing, exp.BlackNick)
		}
		return b.ephemeral(c, fmt.Sprintf("В лиге не найдены ники Lichess: <code>%s</code>.\nНужно привязать через <code>/setnick</code>.", esc(strings.Join(missing, ", "))))
	}
	if white.ID == black.ID {
		return b.ephemeral(c, "Оба цвета принадлежат одному игроку.")
	}

	completedAt := exp.LastMoveAt
	if completedAt.IsZero() {
		completedAt = time.Now().UTC()
	}
	g, err := b.st.CreateGame(storage.Game{
		ChatID:      chat.ChatID,
		WhiteID:     white.ID,
		BlackID:     black.ID,
		Status:      storage.StatusCompleted,
		Result:      res,
		Termination: exp.Status,
		TimeControl: exp.TimeControlCode(),
		Rated:       exp.Rated,
		Source:      "import",
		LichessID:   exp.ID,
		LichessURL:  "https://lichess.org/" + exp.ID,
		Opening:     exp.Opening,
		MovesCount:  exp.MovesCount,
		CreatedAt:   exp.CreatedAt,
		CompletedAt: completedAt,
	})
	if errors.Is(err, storage.ErrDuplicate) {
		return b.ephemeral(c, "Эта партия уже записана.")
	}
	if err != nil {
		return b.ephemeral(c, "Ошибка сохранения партии.")
	}

	b.postCompletedGame(g, false)
	return nil
}

// onResult starts a compact in-place manual recording picker (defaults to OTB untimed, or optional "/result 5+0").
func (b *Bot) onResult(c tele.Context) error {
	chat, ok := b.requireGroup(c)
	if !ok {
		return nil
	}
	players, err := b.st.ListPlayers(chat.ChatID, true)
	if err != nil || len(players) < 2 {
		return b.ephemeral(c, "Для записи нужно минимум 2 игрока в лиге (<code>/setnick</code>).")
	}
	tcCode := "OTB"
	if arg := strings.TrimSpace(c.Message().Payload); arg != "" {
		if tc, ok := domain.ParseTimeControl(arg); ok {
			tcCode = tc.Code
		}
	}
	mk := b.playerPickerMarkup(players, "w", 0, tcCode)
	_, err = b.send(chat.ChatID, fmt.Sprintf("♟ <b>Запись партии · %s</b>\nШаг 1/3 · Кто играл ⬜ белыми?", esc(tcDisplay(tcCode))), mk, tele.NoPreview)
	return err
}

func (b *Bot) playerPickerMarkup(players []storage.Player, step string, excludeID int64, tcCode string) *tele.ReplyMarkup {
	mk := &tele.ReplyMarkup{}
	var btns []tele.Btn
	for _, p := range players {
		if p.ID == excludeID {
			continue
		}
		payload := fmt.Sprintf("%s:%d:%s", step, p.ID, tcCode)
		if step == "b" {
			payload = fmt.Sprintf("b:%d:%d:%s", excludeID, p.ID, tcCode)
		}
		btns = append(btns, mk.Data(trimRunes(p.DisplayName, 16), cbResPick, payload))
	}
	var rows []tele.Row
	for i := 0; i < len(btns); i += 2 {
		if i+1 < len(btns) {
			rows = append(rows, mk.Row(btns[i], btns[i+1]))
		} else {
			rows = append(rows, mk.Row(btns[i]))
		}
	}
	rows = append(rows, mk.Row(styled(mk.Data("Отмена", cbResPick, "cancel"), styleDanger)))
	mk.Inline(rows...)
	return mk
}

func (b *Bot) onResultPickCB(c tele.Context) error {
	chat, ok := b.requireGroup(c)
	if !ok {
		return c.Respond()
	}
	data := c.Data()
	if data == "cancel" {
		_ = c.Edit("⚪ Запись партии отменена.", tele.NoPreview)
		return c.Respond()
	}
	parts := strings.Split(data, ":")
	switch parts[0] {
	case "w":
		if len(parts) < 2 {
			return c.Respond()
		}
		whiteID, _ := strconv.ParseInt(parts[1], 10, 64)
		tcCode := "OTB"
		if len(parts) >= 3 && parts[2] != "" {
			tcCode = parts[2]
		}
		white, err := b.st.PlayerByID(whiteID)
		if err != nil {
			return c.Respond(&tele.CallbackResponse{Text: "Игрок не найден"})
		}
		players, _ := b.st.ListPlayers(chat.ChatID, true)
		mk := b.playerPickerMarkup(players, "b", whiteID, tcCode)
		_ = c.Edit(fmt.Sprintf("♟ <b>Запись партии · %s</b>\n⬜ Белые: <b>%s</b>\n\nШаг 2/3 · Кто играл ⬛ чёрными?", esc(tcDisplay(tcCode)), esc(white.DisplayName)), mk, tele.NoPreview)
		return c.Respond()

	case "b":
		if len(parts) < 3 {
			return c.Respond()
		}
		whiteID, _ := strconv.ParseInt(parts[1], 10, 64)
		blackID, _ := strconv.ParseInt(parts[2], 10, 64)
		tcCode := "OTB"
		if len(parts) >= 4 && parts[3] != "" {
			tcCode = parts[3]
		}
		white, err1 := b.st.PlayerByID(whiteID)
		black, err2 := b.st.PlayerByID(blackID)
		if err1 != nil || err2 != nil {
			return c.Respond(&tele.CallbackResponse{Text: "Игрок не найден"})
		}
		mk := &tele.ReplyMarkup{}
		mk.Inline(
			mk.Row(
				styled(mk.Data("⬜ "+trimRunes(white.DisplayName, 12), cbResPick, fmt.Sprintf("o:%d:%d:white:%s", whiteID, blackID, tcCode)), styleSuccess),
				styled(mk.Data("⬛ "+trimRunes(black.DisplayName, 12), cbResPick, fmt.Sprintf("o:%d:%d:black:%s", whiteID, blackID, tcCode)), styleSuccess),
			),
			mk.Row(
				styled(mk.Data("🤝 Ничья", cbResPick, fmt.Sprintf("o:%d:%d:draw:%s", whiteID, blackID, tcCode)), stylePrimary),
				styled(mk.Data("Отмена", cbResPick, "cancel"), styleDanger),
			),
		)
		_ = c.Edit(fmt.Sprintf("♟ <b>Запись партии · %s</b>\n⬜ <b>%s</b> vs ⬛ <b>%s</b>\n\nШаг 3/3 · Кто победил?", esc(tcDisplay(tcCode)), esc(white.DisplayName), esc(black.DisplayName)), mk, tele.NoPreview)
		return c.Respond()

	case "o":
		if len(parts) < 4 {
			return c.Respond()
		}
		whiteID, _ := strconv.ParseInt(parts[1], 10, 64)
		blackID, _ := strconv.ParseInt(parts[2], 10, 64)
		outcome := parts[3]
		tcCode := "OTB"
		if len(parts) >= 5 && parts[4] != "" {
			tcCode = parts[4]
		}
		if outcome != domain.ResultWhite && outcome != domain.ResultBlack && outcome != domain.ResultDraw {
			return c.Respond()
		}
		var creatorID int64
		if p, err := b.st.ResolveOrClaimByTg(chat.ChatID, realSender(c).ID, realSender(c).Username); err == nil {
			creatorID = p.ID
		}
		g, err := b.st.CreateGame(storage.Game{
			ChatID:      chat.ChatID,
			WhiteID:     whiteID,
			BlackID:     blackID,
			Status:      storage.StatusCompleted,
			Result:      outcome,
			Termination: "manual",
			TimeControl: tcCode,
			Source:      "manual",
			CreatedBy:   creatorID,
			CompletedAt: time.Now().UTC(),
		})
		if err != nil {
			return b.ephemeral(c, "Не удалось записать партию.")
		}
		if c.Message() != nil {
			_ = b.tb.Delete(c.Message())
		}
		_ = c.Respond(&tele.CallbackResponse{Text: "Записано"})
		b.postCompletedGame(g, false)
		return nil
	}
	return c.Respond()
}

// postCompletedGame computes drama (ELO, belt, crown, streaks, badges) and publishes the result post.
func (b *Bot) postCompletedGame(g *storage.Game, removeMatchCard bool) {
	allGames, err := b.st.CompletedDomainGames(g.ChatID)
	if err != nil {
		log.Printf("postCompletedGame.games: %v", err)
		return
	}
	pm, active, err := b.st.PlayerMap(g.ChatID)
	if err != nil {
		return
	}
	names := make(map[int64]string, len(pm))
	for id, p := range pm {
		names[id] = p.DisplayName
	}

	// Split allGames into games strictly before g and games up to g.
	var before, upTo []domain.GameRecord
	var thisRec domain.GameRecord
	for _, r := range allGames {
		if r.ID == g.ID {
			thisRec = r
			upTo = append(upTo, r)
			break
		}
		before = append(before, r)
		upTo = append(upTo, r)
	}
	if thisRec.ID == 0 {
		thisRec = domain.GameRecord{
			ID: g.ID, WhiteID: g.WhiteID, BlackID: g.BlackID, Result: g.Result,
			Termination: g.Termination, TimeControl: g.TimeControl, Opening: g.Opening,
			MovesCount: g.MovesCount, CompletedAt: g.CompletedAt,
		}
		upTo = append(before, thisRec)
	}

	drama := domain.AnalyzeGameDrama(before, upTo, active, thisRec)
	white := pm[g.WhiteID]
	black := pm[g.BlackID]
	text := formatResultPost(g, white, black, drama, names)

	mk := resultMarkup(g)

	if removeMatchCard && g.PostMsgID != 0 {
		// Keep the match card clean without dangling action buttons.
		b.editGamePostQuietly(g, fmt.Sprintf("✅ Матч #%d завершён", g.ID), nil)
	}

	msg, err := b.send(g.ChatID, text, mk, tele.NoPreview)
	if err != nil {
		log.Printf("postCompletedGame.send: %v", err)
		return
	}
	_ = b.st.SetGamePost(g.ID, msg.ID, false)

	if drama.Reaction != "" {
		b.react(g.ChatID, msg.ID, drama.Reaction)
	}
}

func resultMarkup(g *storage.Game) *tele.ReplyMarkup {
	mk := &tele.ReplyMarkup{}
	var topRow []tele.Btn
	if g.LichessID != "" && g.LichessURL != "" {
		topRow = append(topRow, mk.URL("🔍 Анализ", g.LichessURL))
	}
	topRow = append(topRow, styled(mk.Data("🔄 Реванш", cbRematch, strconv.FormatInt(g.ID, 10)), stylePrimary))
	topRow = append(topRow, mk.Data("🗑", cbDeleteGame, strconv.FormatInt(g.ID, 10)))
	mk.Inline(mk.Row(topRow...))
	return mk
}

func (b *Bot) onDeleteGameCB(c tele.Context) error {
	chat, ok := b.requireGroup(c)
	if !ok {
		return c.Respond()
	}
	gameID, _ := strconv.ParseInt(c.Data(), 10, 64)
	g, err := b.st.GameByID(gameID)
	if err != nil {
		return c.Respond(&tele.CallbackResponse{Text: "Партия не найдена"})
	}
	p, _ := b.st.PlayerByTg(chat.ChatID, realSender(c).ID)
	isParticipant := p != nil && (p.ID == g.WhiteID || p.ID == g.BlackID)
	if !isParticipant && !b.isAdminOrOwner(c) {
		return b.ephemeral(c, "Удалить запись могут только участники партии или админ.")
	}
	if err := b.st.SetGameDeleted(g.ID, true); err != nil {
		return b.ephemeral(c, "Не удалось удалить запись.")
	}
	mk := &tele.ReplyMarkup{}
	mk.Inline(mk.Row(styled(mk.Data("↩️ Вернуть партию", cbUndoGame, strconv.FormatInt(g.ID, 10)), stylePrimary)))
	_ = c.Edit(fmt.Sprintf("🗑 <b>Партия #%d удалена</b> (рейтинг ELO пересчитан).", g.ID), mk, tele.NoPreview)
	return c.Respond(&tele.CallbackResponse{Text: "Удалено"})
}

func (b *Bot) onUndoGameCB(c tele.Context) error {
	chat, ok := b.requireGroup(c)
	if !ok {
		return c.Respond()
	}
	gameID, _ := strconv.ParseInt(c.Data(), 10, 64)
	g, err := b.st.GameByID(gameID)
	if err != nil {
		return c.Respond(&tele.CallbackResponse{Text: "Партия не найдена"})
	}
	p, _ := b.st.PlayerByTg(chat.ChatID, realSender(c).ID)
	isParticipant := p != nil && (p.ID == g.WhiteID || p.ID == g.BlackID)
	if !isParticipant && !b.isAdminOrOwner(c) {
		return b.ephemeral(c, "Вернуть запись могут только участники партии или админ.")
	}
	if err := b.st.SetGameDeleted(g.ID, false); err != nil {
		return b.ephemeral(c, "Не удалось вернуть запись.")
	}
	g, _ = b.st.GameByID(g.ID)
	// Re-render full result post in place.
	allGames, _ := b.st.CompletedDomainGames(chat.ChatID)
	pm, active, _ := b.st.PlayerMap(chat.ChatID)
	names := make(map[int64]string, len(pm))
	for id, pl := range pm {
		names[id] = pl.DisplayName
	}
	var before, upTo []domain.GameRecord
	var thisRec domain.GameRecord
	for _, r := range allGames {
		if r.ID == g.ID {
			thisRec = r
			upTo = append(upTo, r)
			break
		}
		before = append(before, r)
		upTo = append(upTo, r)
	}
	drama := domain.AnalyzeGameDrama(before, upTo, active, thisRec)
	text := formatResultPost(g, pm[g.WhiteID], pm[g.BlackID], drama, names)
	_ = c.Edit(text, resultMarkup(g), tele.NoPreview)
	return c.Respond(&tele.CallbackResponse{Text: "Возвращено"})
}
