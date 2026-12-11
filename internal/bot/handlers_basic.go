package bot

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	tele "gopkg.in/telebot.v3"

	"github.com/joerude/chess-table-bot/internal/domain"
	"github.com/joerude/chess-table-bot/internal/lichess"
	"github.com/joerude/chess-table-bot/internal/storage"
)

func (b *Bot) onStart(c tele.Context) error {
	if !b.isGroup(c) {
		return b.onHelp(c)
	}
	chat, ok := b.requireGroup(c)
	if !ok {
		return nil
	}
	tid := chat.ThreadID
	if tid == 0 {
		tid = incomingThreadID(c)
	}
	return b.sendWelcome(chat.ChatID, tid)
}

func (b *Bot) onAddedToGroup(c tele.Context) error {
	if !b.isGroup(c) {
		return nil
	}
	chat, _ := b.st.EnsureChat(c.Chat().ID, c.Chat().Title)
	// In forum supergroups (groups with topics), never spam General (# Общие вопросы)
	// when added: wait for /settopic or /start inside the target chess topic.
	if c.Chat().IsForum && (chat == nil || chat.ThreadID == 0) {
		return nil
	}
	tid := 0
	if chat != nil {
		tid = chat.ThreadID
	}
	return b.sendWelcome(c.Chat().ID, tid)
}

func (b *Bot) sendWelcome(chatID int64, threadID int) error {
	text := "♟ <b>Шахматная лига</b>\n\n" +
		"1. <code>/setnick ник [Имя]</code> — привязать Lichess\n" +
		"2. <code>/play</code> — вызов коллеге, открытый или случайный\n" +
		"3. Играете на Lichess — ELO, Корона 👑 и Пояс 🥋 считаются сами"
	mk := &tele.ReplyMarkup{}
	mk.Inline(mk.Row(
		styled(mk.Data("♟ Сыграть", cbQuickPlay), stylePrimary),
		mk.Data("🏆 Рейтинг", cbQuickRate),
	))
	_, err := b.sendInThread(chatID, threadID, text, mk, tele.Silent, tele.NoPreview)
	return err
}

func (b *Bot) onQuickPlayCB(c tele.Context) error {
	chat, ok := b.requireGroup(c)
	if !ok {
		return c.Respond()
	}
	caller, ok := b.requireRegisteredPlayer(c, chat.ChatID, realSender(c))
	if !ok {
		return nil
	}
	tcCode := chat.DefaultTC
	if _, valid := domain.ParseTimeControl(tcCode); !valid {
		tcCode = domain.DefaultTimeControl.Code
	}
	text, mk := b.buildPlayHub(chat.ChatID, caller.ID, tcCode, false)
	_ = c.Respond()
	_, err := b.send(chat.ChatID, text, mk, tele.NoPreview)
	return err
}

func (b *Bot) onQuickRateCB(c tele.Context) error {
	chat, ok := b.requireGroup(c)
	if !ok {
		return c.Respond()
	}
	text, mk := b.buildStatsView(chat.ChatID, "rating", 0, domain.SpeedAll)
	_ = c.Respond()
	_, err := b.send(chat.ChatID, text, mk, tele.NoPreview)
	return err
}

func (b *Bot) onHelp(c tele.Context) error {
	text := "♟ <b>Команды</b>\n" +
		"<code>/setnick ник [Имя]</code> — привязать Lichess\n" +
		"<code>/play</code> · <code>/random</code> — сыграть или случайный соперник\n" +
		"<code>/result [5+0]</code> — записать партию (по умолчанию офис без часов)\n" +
		"<code>/players</code> · <code>/profile [имя]</code> · <code>/h2h [имя]</code> — игроки и личка\n" +
		"<code>/rating [blitz|rapid|bullet|otb]</code> · <code>/stats</code> · <code>/me</code>\n" +
		"<code>/phrase текст</code> · <code>/weekly</code> · <code>/history</code>\n\n" +
		"<b>FAQ</b>\n" +
		"• <b>Офлайн без часов?</b> Жми <code>/result</code> → Белые → Чёрные → исход (пойдёт в рейтинг «Офис» и Общий). С контролем: <code>/result 10+0</code>.\n" +
		"• <b>Игра на Lichess с телефона?</b> Через <code>/play</code> жми «▶ Вызвать на Lichess» (откроет приложение), после партии отметь исход в 1 тап под карточкой.\n" +
		"• <b>Как считается рейтинг?</b> ELO со старта 1000, отдельно для Пули, Блица, Рапида, Офиса + Общий.\n" +
		"• <b>Корона 👑 и Пояс 🥋?</b> Корона у №1 по ELO. Пояс забирает тот, кто обыграл чемпиона (ничья = защита).\n" +
		"• <b>Записали ошибочно?</b> Кнопка <code>🗑</code> под постом (есть возврат <code>↩️</code>, ELO пересчитается сам)."
	if b.privately(c, text, nil) {
		return nil
	}
	return b.ephemeral(c, text)
}

func (b *Bot) onSetNick(c tele.Context) error {
	chat, ok := b.requireGroup(c)
	if !ok {
		return nil
	}
	u := realSender(c)
	fields := strings.Fields(strings.TrimSpace(c.Message().Payload))
	if len(fields) == 0 {
		return b.ephemeral(c, "Укажи свой ник на Lichess (и опционально имя): <code>/setnick sebajun777 Zhoomart</code>")
	}
	nick := strings.TrimPrefix(fields[0], "@")
	customName := strings.TrimSpace(strings.Join(fields[1:], " "))

	canonicalNick := nick
	var profile *lichess.UserProfile
	unverified := false

	if b.lc != nil && !b.lc.Offline {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		pCheck, err := b.lc.ValidateUser(ctx, nick)
		cancel()
		if errors.Is(err, lichess.ErrUserNotFound) {
			return b.ephemeral(c, fmt.Sprintf("Аккаунт <code>%s</code> на Lichess не найден. Проверь написание.", esc(nick)))
		}
		if err != nil {
			// Corporate proxy/firewall blocking Lichess: degrade gracefully instead of blocking registration.
			log.Printf("validate lichess user %q (falling back offline): %v", nick, err)
			unverified = true
		} else {
			profile = pCheck
			canonicalNick = pCheck.Username
		}
	} else {
		unverified = true
	}

	var p *storage.Player
	var err error
	if customName != "" {
		p, err = b.st.UpsertPlayerByTgWithName(chat.ChatID, u.ID, u.Username, customName, canonicalNick)
	} else {
		p, err = b.st.UpsertPlayerByTg(chat.ChatID, u.ID, u.Username, userDisplayName(u), canonicalNick)
	}
	if errors.Is(err, storage.ErrNickTaken) {
		return b.ephemeral(c, fmt.Sprintf("Ник <code>%s</code> уже привязан к другому участнику чата.", esc(canonicalNick)))
	}
	if err != nil {
		log.Printf("upsert player: %v", err)
		return b.ephemeral(c, "Не удалось сохранить ник.")
	}

	extra := ""
	if profile != nil && (profile.BlitzRating > 0 || profile.RapidRating > 0) {
		var parts []string
		if profile.BlitzRating > 0 {
			parts = append(parts, fmt.Sprintf("Блиц %d", profile.BlitzRating))
		}
		if profile.RapidRating > 0 {
			parts = append(parts, fmt.Sprintf("Рапид %d", profile.RapidRating))
		}
		extra = fmt.Sprintf("\nLichess: %s", strings.Join(parts, " · "))
	} else if unverified {
		extra = "\n<i>Сохранено без онлайн-проверки Lichess</i>"
	}
	msg := fmt.Sprintf("✅ <b>%s</b> привязан к <a href=\"https://lichess.org/@/%s\">%s</a>%s\nМожно вызывать коллег через <code>/play</code>",
		esc(p.DisplayName), esc(p.LichessNick), esc(p.LichessNick), extra)
	if b.privately(c, msg, nil) {
		return nil
	}
	_, err = b.quiet(chat.ChatID, msg)
	return err
}

func (b *Bot) onPlayers(c tele.Context) error {
	chat, ok := b.requireGroup(c)
	if !ok {
		return nil
	}
	players, err := b.st.ListPlayers(chat.ChatID, true)
	if err != nil {
		return b.ephemeral(c, "Ошибка загрузки списка игроков.")
	}
	if len(players) == 0 {
		return b.ephemeral(c, "Пока никто не зарегистрирован. Напиши <code>/setnick ТвойНикНаLichess</code>")
	}
	games, _ := b.st.CompletedDomainGames(chat.ChatID)
	_, active, _ := b.st.PlayerMap(chat.ChatID)
	rs := domain.ComputeRatings(games, active)
	belt := domain.ComputeBelt(games, active)

	var sb strings.Builder
	fmt.Fprintf(&sb, "👥 <b>Участники лиги (%d)</b>\n\n", len(players))
	mk := &tele.ReplyMarkup{}
	var pBtns []tele.Btn
	for _, p := range players {
		r, gCount := rs.RatingOf(p.ID)
		badges := ""
		if rs.CrownID == p.ID {
			badges += " 👑"
		}
		if belt.HolderID == p.ID {
			badges += " 🥋"
		}
		nick := "<i>нет ника</i>"
		if p.LichessNick != "" {
			nick = fmt.Sprintf(`<a href="https://lichess.org/@/%s">%s</a>`, esc(p.LichessNick), esc(p.LichessNick))
		}
		eloStr := "новый"
		if gCount > 0 {
			pr := rs.ByPlayer[p.ID]
			eloStr = fmt.Sprintf("ELO %d (%d-%d-%d)", r, pr.Wins, pr.Draws, pr.Losses)
		}
		fmt.Fprintf(&sb, "• <b>%s</b>%s · %s · %s\n", esc(p.DisplayName), badges, nick, eloStr)
		pBtns = append(pBtns, mk.Data("👤 "+trimRunes(p.DisplayName, 12), cbStatsTab, fmt.Sprintf("p:%d", p.ID)))
	}
	sb.WriteString("\n<i>Нажми на игрока ниже, чтобы открыть его профиль и H2H</i>")

	var rows []tele.Row
	for i := 0; i < len(pBtns); i += 3 {
		end := i + 3
		if end > len(pBtns) {
			end = len(pBtns)
		}
		rows = append(rows, mk.Row(pBtns[i:end]...))
	}
	mk.Inline(rows...)
	_, err = b.quiet(chat.ChatID, sb.String(), mk)
	return err
}

func (b *Bot) onPhrase(c tele.Context) error {
	chat, ok := b.requireGroup(c)
	if !ok {
		return nil
	}
	u := realSender(c)
	p, err := b.st.PlayerByTg(chat.ChatID, u.ID)
	if err != nil {
		return b.ephemeral(c, "Сначала привяжи ник: <code>/setnick ТвойНикНаLichess</code>")
	}
	raw := strings.TrimSpace(c.Message().Payload)
	if raw == "-" {
		_ = b.st.SetPlayerPhrase(p.ID, "")
		msg := "💬 Фраза победителя убрана."
		if b.privately(c, msg, nil) {
			return nil
		}
		return b.ephemeral(c, msg)
	}
	phrase, errMsg := normalizePhrase(raw)
	if errMsg != "" {
		if b.privately(c, errMsg, nil) {
			return nil
		}
		return b.ephemeral(c, errMsg)
	}
	if err := b.st.SetPlayerPhrase(p.ID, phrase); err != nil {
		return b.ephemeral(c, "Не удалось сохранить фразу.")
	}
	msg := fmt.Sprintf("💬 Фраза сохранена: <b>«%s»</b>\nБудет появляться под твоими победами.", esc(phrase))
	if b.privately(c, msg, nil) {
		return nil
	}
	return b.ephemeral(c, msg)
}

func (b *Bot) onAdminInfo(c tele.Context) error {
	u := realSender(c)
	if u == nil || !b.isOwner(u.ID) {
		return b.ephemeral(c, "Команда доступна только владельцу бота.")
	}
	if !b.cfg.AdminEnabled {
		return b.ephemeral(c, "Веб-админка выключена. Задай <code>ADMIN_PASSWORD</code> в <code>.env</code> и перезапусти контейнер.")
	}
	urlHint := "локальный порт контейнера (по умолчанию <code>127.0.0.1:8080</code>)"
	if b.cfg.AdminPublicURL != "" {
		urlHint = esc(b.cfg.AdminPublicURL)
	}
	text := fmt.Sprintf("🛠 <b>Веб-админка активна</b>\nАдрес: %s\nСборка: <code>%s</code>", urlHint, esc(b.cfg.Commit))
	if c.Chat().Type == tele.ChatPrivate {
		return c.Send(text, tele.NoPreview)
	}
	return b.ephemeral(c, text)
}
