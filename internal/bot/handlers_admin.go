package bot

import (
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	tele "gopkg.in/telebot.v3"

	"github.com/joerude/chess-table-bot/internal/storage"
)

// onSetTopic locks the bot to the current Telegram Forum topic (or unlocks with "/settopic off").
func (b *Bot) onSetTopic(c tele.Context) error {
	if !b.isGroup(c) {
		return c.Send("Команда работает в групповом чате с топиками.", tele.NoPreview)
	}
	if !b.isAdminOrOwner(c) {
		return b.ephemeral(c, "Привязывать топик может только админ группы или владелец бота.")
	}
	chat, err := b.st.EnsureChat(c.Chat().ID, c.Chat().Title)
	if err != nil {
		return b.ephemeral(c, "Ошибка базы данных.")
	}

	arg := strings.ToLower(strings.TrimSpace(c.Message().Payload))
	if arg == "off" || arg == "reset" || arg == "0" {
		chat.ThreadID = 0
		if err := b.st.UpdateChat(*chat); err != nil {
			return b.ephemeral(c, "Не удалось обновить настройку топика.")
		}
		_, err = b.sendInThread(chat.ChatID, incomingThreadID(c), "✅ Привязка к топику снята — бот снова отвечает во всей группе.", tele.Silent, tele.NoPreview)
		return err
	}

	tid := incomingThreadID(c)
	if arg != "" {
		if parsed, parseErr := strconv.Atoi(arg); parseErr == nil && parsed > 0 {
			tid = parsed
		}
	}
	if tid == 0 {
		return b.ephemeral(c, "Отправь <code>/settopic</code> прямо внутри нужного топика (не в General), либо укажи ID: <code>/settopic 123</code>.")
	}

	chat.ThreadID = tid
	if err := b.st.UpdateChat(*chat); err != nil {
		log.Printf("settopic chat=%d tid=%d: %v", chat.ChatID, tid, err)
		return b.ephemeral(c, "Не удалось сохранить топик.")
	}
	log.Printf("chat %d bound to topic %d", chat.ChatID, tid)
	_, err = b.sendInThread(chat.ChatID, tid, fmt.Sprintf("✅ Бот привязан к этому топику (<code>%d</code>). В остальных ветках чата команды игнорируются.", tid), tele.Silent, tele.NoPreview)
	if err != nil {
		log.Printf("settopic reply chat=%d tid=%d: %v", chat.ChatID, tid, err)
	}
	return err
}

func (b *Bot) onSettings(c tele.Context) error {
	chat, ok := b.requireGroup(c)
	if !ok {
		return nil
	}
	text, mk := b.buildSettingsView(chat, b.isAdminOrOwner(c))
	_, err := b.quiet(chat.ChatID, text, mk)
	return err
}

func (b *Bot) buildSettingsView(chat *storage.Chat, canEdit bool) (string, *tele.ReplyMarkup) {
	ratedTxt := "Товарищеские (Casual)"
	if chat.RatedDefault {
		ratedTxt = "Рейтинговые на Lichess (Rated)"
	}
	cardsTxt := "Вкл"
	if !chat.CardsEnabled {
		cardsTxt = "Выкл"
	}
	weeklyTxt := "Вкл (пн 09:30)"
	if !chat.WeeklyDigest {
		weeklyTxt = "Выкл"
	}

	topicTxt := "Вся группа"
	if chat.ThreadID != 0 {
		topicTxt = fmt.Sprintf("Топик <code>%d</code> (снять: <code>/settopic off</code>)", chat.ThreadID)
	}

	text := fmt.Sprintf("⚙️ <b>Настройки чата</b>\n\n"+
		"• Дефолт контроль: <b>%s</b>\n"+
		"• Lichess режим: <b>%s</b>\n"+
		"• PNG-карточки: <b>%s</b>\n"+
		"• Дайджест недели: <b>%s</b>\n"+
		"• Топик: %s\n"+
		"• Часовой пояс: <code>%s</code>",
		esc(tcDisplay(chat.DefaultTC)), ratedTxt, cardsTxt, weeklyTxt, topicTxt, esc(chat.TZ))

	if !canEdit {
		return text, nil
	}
	mk := &tele.ReplyMarkup{}
	mk.Inline(
		mk.Row(
			mk.Data("Lichess: Casual/Rated", cbSetting, "rated"),
			mk.Data("PNG: Вкл/Выкл", cbSetting, "cards"),
		),
		mk.Row(
			mk.Data("Дайджест: Вкл/Выкл", cbSetting, "weekly"),
			mk.Data("Контроль: 3+2 / 5+0 / 10+0", cbSetting, "tc"),
		),
	)
	return text, mk
}

func (b *Bot) onSettingCB(c tele.Context) error {
	chat, ok := b.requireGroup(c)
	if !ok {
		return c.Respond()
	}
	if !b.isAdminOrOwner(c) {
		return b.ephemeral(c, "Менять настройки может только админ группы или владелец бота.")
	}
	switch c.Data() {
	case "rated":
		chat.RatedDefault = !chat.RatedDefault
	case "cards":
		chat.CardsEnabled = !chat.CardsEnabled
	case "weekly":
		chat.WeeklyDigest = !chat.WeeklyDigest
	case "tc":
		order := []string{"3+2", "5+0", "10+0"}
		next := order[0]
		for i, code := range order {
			if code == chat.DefaultTC {
				next = order[(i+1)%len(order)]
				break
			}
		}
		chat.DefaultTC = next
	}
	if err := b.st.UpdateChat(*chat); err != nil {
		return b.ephemeral(c, "Не удалось сохранить настройки.")
	}
	text, mk := b.buildSettingsView(chat, true)
	_ = c.Edit(text, mk, tele.NoPreview)
	return c.Respond(&tele.CallbackResponse{Text: "Сохранено"})
}

func (b *Bot) onRemovePlayer(c tele.Context) error {
	chat, ok := b.requireGroup(c)
	if !ok {
		return nil
	}
	if !b.isAdminOrOwner(c) {
		return b.ephemeral(c, "Скрывать игроков может только админ группы.")
	}
	query := strings.TrimSpace(c.Message().Payload)
	if query == "" {
		return b.ephemeral(c, "Укажи игрока: <code>/removeplayer Имя</code> (прошлые партии сохраняются).")
	}
	p, err := b.st.PlayerByUsernameOrName(chat.ChatID, query)
	if err != nil {
		return b.ephemeral(c, fmt.Sprintf("Игрок <code>%s</code> не найден.", esc(query)))
	}
	if err := b.st.SetPlayerActive(p.ID, false); err != nil {
		return b.ephemeral(c, "Ошибка обновления игрока.")
	}
	_, err = b.quiet(chat.ChatID, fmt.Sprintf("👋 <b>%s</b> скрыт из активного состава (история партий сохранена). Вернуть можно через <code>/setnick</code> или веб-админку.", esc(p.DisplayName)))
	return err
}

func (b *Bot) onBackup(c tele.Context) error {
	u := realSender(c)
	if u == nil {
		return nil
	}
	allowed := b.isOwner(u.ID) || (b.isGroup(c) && b.isAdminOrOwner(c))
	if !allowed {
		return b.ephemeral(c, "Бэкап доступен только владельцу бота или админам группы.")
	}
	tmp := filepath.Join(os.TempDir(), fmt.Sprintf("chess-backup-%s.db", time.Now().Format("2006-01-02-150405")))
	if err := b.st.BackupTo(tmp); err != nil {
		log.Printf("backup: %v", err)
		return b.ephemeral(c, "Не удалось сделать бэкап базы.")
	}
	defer os.Remove(tmp)

	doc := &tele.Document{
		File:     tele.FromDisk(tmp),
		FileName: filepath.Base(tmp),
		Caption:  fmt.Sprintf("💾 Бэкап базы chess-table-bot (%s)", time.Now().Format("2006-01-02 15:04")),
	}
	if b.isGroup(c) {
		_, err := b.send(c.Chat().ID, doc, tele.Silent)
		return err
	}
	_, err := b.tb.Send(c.Recipient(), doc, tele.Silent)
	return err
}

func (b *Bot) onDocument(c tele.Context) error {
	msg := c.Message()
	if msg == nil || msg.Document == nil {
		return nil
	}
	if strings.TrimSpace(msg.Caption) != "/restore" {
		return nil
	}
	u := realSender(c)
	if u == nil || !b.isOwner(u.ID) {
		return b.ephemeral(c, "Восстановление базы доступно только владельцу бота (OWNER_TG_ID).")
	}
	if b.st.Path() == ":memory:" {
		return b.ephemeral(c, "Восстановление недоступно для in-memory базы.")
	}

	tmp := filepath.Join(os.TempDir(), fmt.Sprintf("chess-restore-%d.db", time.Now().UnixNano()))
	rc, err := b.tb.File(&msg.Document.File)
	if err != nil {
		return b.ephemeral(c, "Не удалось скачать файл.")
	}
	f, err := os.Create(tmp)
	if err != nil {
		rc.Close()
		return b.ephemeral(c, "Ошибка создания временного файла.")
	}
	_, copyErr := io.Copy(f, rc)
	rc.Close()
	f.Close()
	if copyErr != nil {
		os.Remove(tmp)
		return b.ephemeral(c, "Ошибка записи файла.")
	}
	defer os.Remove(tmp)

	// Validate SQLite integrity by opening it with our Store before swapping.
	checkSt, err := storage.Open(tmp)
	if err != nil {
		return b.ephemeral(c, "Файл не является корректной базой chess-table-bot.")
	}
	checkSt.Close()

	// Backup current DB before overwrite, close handle, and remove stale WAL/SHM sidecars.
	_ = b.st.BackupTo(b.st.Path() + ".pre-restore.bak")

	data, err := os.ReadFile(tmp)
	if err != nil {
		return b.ephemeral(c, "Не удалось прочитать проверенный файл.")
	}
	dbPath := b.st.Path()
	_ = b.st.Close()
	_ = os.Remove(dbPath + "-wal")
	_ = os.Remove(dbPath + "-shm")
	if err := os.WriteFile(dbPath, data, 0o644); err != nil {
		return b.ephemeral(c, "Ошибка перезаписи базы.")
	}
	_ = c.Send("✅ Файл базы заменён. Перезапускаю процесс, чтобы переоткрыть соединение…", tele.NoPreview)
	// Clean exit lets Docker restart: unless-stopped cleanly reopen the new DB.
	go func() {
		time.Sleep(500 * time.Millisecond)
		os.Exit(0)
	}()
	return nil
}
