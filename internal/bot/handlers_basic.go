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
	if _, ok := b.requireGroup(c); !ok {
		return nil
	}
	return b.sendWelcome(c.Chat().ID)
}

func (b *Bot) onAddedToGroup(c tele.Context) error {
	if !b.isGroup(c) {
		return nil
	}
	_, _ = b.st.EnsureChat(c.Chat().ID, c.Chat().Title)
	return b.sendWelcome(c.Chat().ID)
}

func (b *Bot) sendWelcome(chatID int64) error {
	text := "♟ <b>Шахматная лига команды</b>\n\n" +
		"1. Привяжи ник на Lichess: <code>/setnick ТвойНик</code>\n" +
		"2. Нажми <code>/play</code> — открытый вызов, случайный коллега или выбор соперника в 1 тап\n" +
		"3. Играете на Lichess — бот сам фиксирует итог, считает ELO, Корону 👑 и Пояс 🥋\n\n" +
		"Офисные партии на доске: <code>/result</code> · импорт с Lichess: <code>/game ссылка</code>"
	_, err := b.quiet(chatID, text)
	return err
}

func (b *Bot) onHelp(c tele.Context) error {
	text := "♟ <b>Справка</b>\n\n" +
		"<b>Играть</b>\n" +
		"• <code>/setnick ник</code> — привязать свой Lichess (регистрирует в лиге)\n" +
		"• <code>/play</code> — 1-tap хаб: открытый вызов, случайный соперник или конкретный коллега\n" +
		"• <code>/play 10+0 @user</code> — мгновенный вызов (или ответь <code>/play</code> на сообщение)\n" +
		"• <code>/random [контроль]</code> — вызвать случайного коллегу\n" +
		"• <code>/game ссылка</code> — записать партию, сыгранную напрямую на Lichess\n" +
		"• <code>/result</code> — записать живую партию в офисе\n\n" +
		"<b>Рейтинг и фан</b>\n" +
		"• <code>/rating</code> — лестница ELO, Корона 👑 и Пояс 🥋 (+ кнопка графика)\n" +
		"• <code>/stats</code> — рейтинг, профили с личкой H2H и история\n" +
		"• <code>/me</code> — твой профиль и личный счёт против коллег\n" +
		"• <code>/phrase текст</code> — твой девиз под победным постом (<code>/phrase -</code> убрать)\n" +
		"• <code>/weekly</code> — итоги недели\n" +
		"• <code>/players</code> — список участников и ники Lichess"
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

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	profile, err := b.lc.ValidateUser(ctx, nick)
	if errors.Is(err, lichess.ErrUserNotFound) {
		return b.ephemeral(c, fmt.Sprintf("Аккаунт <code>%s</code> на Lichess не найден. Проверь написание.", esc(nick)))
	}
	if err != nil {
		log.Printf("validate lichess user %q: %v", nick, err)
		return b.ephemeral(c, "Lichess сейчас не ответил, попробуй через пару секунд.")
	}

	var p *storage.Player
	if customName != "" {
		p, err = b.st.UpsertPlayerByTgWithName(chat.ChatID, u.ID, u.Username, customName, profile.Username)
	} else {
		p, err = b.st.UpsertPlayerByTg(chat.ChatID, u.ID, u.Username, userDisplayName(u), profile.Username)
	}
	if errors.Is(err, storage.ErrNickTaken) {
		return b.ephemeral(c, fmt.Sprintf("Ник <code>%s</code> уже привязан к другому участнику чата.", esc(profile.Username)))
	}
	if err != nil {
		log.Printf("upsert player: %v", err)
		return b.ephemeral(c, "Не удалось сохранить ник.")
	}

	extra := ""
	if profile.BlitzRating > 0 || profile.RapidRating > 0 {
		var parts []string
		if profile.BlitzRating > 0 {
			parts = append(parts, fmt.Sprintf("Блиц %d", profile.BlitzRating))
		}
		if profile.RapidRating > 0 {
			parts = append(parts, fmt.Sprintf("Рапид %d", profile.RapidRating))
		}
		extra = fmt.Sprintf("\nLichess: %s", strings.Join(parts, " · "))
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
			eloStr = fmt.Sprintf("ELO %d", r)
		}
		fmt.Fprintf(&sb, "• <b>%s</b>%s · %s · %s\n", esc(p.DisplayName), badges, nick, eloStr)
	}
	_, err = b.quiet(chat.ChatID, sb.String())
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
