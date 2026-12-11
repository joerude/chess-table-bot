package bot

import (
	"context"
	"log"
	"sync"
	"time"

	tele "gopkg.in/telebot.v3"

	"github.com/joerude/chess-table-bot/internal/lichess"
	"github.com/joerude/chess-table-bot/internal/storage"
)

// Config holds runtime options for the Telegram bot.
type Config struct {
	Token          string
	OwnerTgID      int64
	AdminEnabled   bool
	AdminPublicURL string
	Commit         string
}

// Bot wires Telegram updates, SQLite storage, Lichess API, and background watchers.
type Bot struct {
	tb      *tele.Bot
	st      *storage.Store
	lc      *lichess.Client
	cfg     Config
	stopCh  chan struct{}
	stopMu  sync.Mutex
	stopped bool

	botAdmins botAdminCache

	watchMu sync.Mutex
	watched map[int64]context.CancelFunc
}

// Callback unique IDs.
const (
	cbPlayHub    = "phub"   // switch TC or expand extra TCs in /play
	cbPlayOpen   = "popen"  // create open challenge
	cbPlayRand   = "prand"  // challenge random active teammate
	cbPlayTarget = "ptarg"  // challenge specific teammate
	cbAccept     = "acc"    // accept open or targeted challenge
	cbDecline    = "dec"    // decline/cancel challenge
	cbFinish     = "fin"    // 1-tap finish button on active match card (white/draw/black)
	cbRematch    = "rem"    // 1-tap rematch with flipped colors
	cbDeleteGame = "delg"   // soft-delete completed game
	cbUndoGame   = "undog"  // restore soft-deleted game
	cbStatsTab   = "stab"   // switch /stats tab or player profile
	cbEloChart   = "echart" // send ELO trajectory PNG
	cbH2HView    = "h2hv"   // view detailed head-to-head between two players
	cbResPick    = "rpick"  // manual /result picker steps
	cbSetting    = "cset"   // toggle chat settings
	cbQuickPlay  = "qplay"  // welcome quick button -> /play hub
	cbQuickRate  = "qrate"  // welcome quick button -> /rating
)

// New constructs the Bot and registers all routes & Telegram command menus.
func New(st *storage.Store, lc *lichess.Client, cfg Config) (*Bot, error) {
	tb, err := tele.NewBot(tele.Settings{
		Token:     cfg.Token,
		Poller:    &tele.LongPoller{Timeout: 15 * time.Second},
		ParseMode: tele.ModeHTML,
	})
	if err != nil {
		return nil, err
	}
	b := &Bot{
		tb:      tb,
		st:      st,
		lc:      lc,
		cfg:     cfg,
		stopCh:  make(chan struct{}),
		watched: make(map[int64]context.CancelFunc),
	}
	b.registerRoutes()
	b.registerMenus()
	return b, nil
}

// Start begins background watchers and long-polling (blocking).
func (b *Bot) Start() {
	b.resumeWatches()
	go b.backgroundLoop()
	log.Printf("bot started (@%s)", b.tb.Me.Username)
	b.tb.Start()
}

// Stop gracefully shuts down watchers and Telegram polling.
func (b *Bot) Stop() {
	b.stopMu.Lock()
	if !b.stopped {
		b.stopped = true
		close(b.stopCh)
	}
	b.stopMu.Unlock()

	b.watchMu.Lock()
	for id, cancel := range b.watched {
		cancel()
		delete(b.watched, id)
	}
	b.watchMu.Unlock()

	if b.tb != nil {
		b.tb.Stop()
	}
}

func (b *Bot) registerRoutes() {
	// Basic & onboarding.
	b.tb.Handle("/start", b.onStart)
	b.tb.Handle("/help", b.onHelp)
	b.tb.Handle("/setnick", b.onSetNick)
	b.tb.Handle("/players", b.onPlayers)
	b.tb.Handle("/phrase", b.onPhrase)
	b.tb.Handle("/admin", b.onAdminInfo)

	// Playing & recording.
	b.tb.Handle("/play", b.onPlay)
	b.tb.Handle("/random", b.onRandom)
	b.tb.Handle("/game", b.onImportGame)
	b.tb.Handle("/result", b.onResult)

	// Stats & leaderboard.
	b.tb.Handle("/stats", b.onStats)
	b.tb.Handle("/rating", b.onRating)
	b.tb.Handle("/me", b.onMe)
	b.tb.Handle("/profile", b.onProfile)
	b.tb.Handle("/h2h", b.onH2H)
	b.tb.Handle("/history", b.onHistory)
	b.tb.Handle("/weekly", b.onWeekly)

	// Admin & backup.
	b.tb.Handle("/settopic", b.onSetTopic)
	b.tb.Handle("/settings", b.onSettings)
	b.tb.Handle("/removeplayer", b.onRemovePlayer)
	b.tb.Handle("/backup", b.onBackup)
	b.tb.Handle(tele.OnDocument, b.onDocument)
	b.tb.Handle(tele.OnAddedToGroup, b.onAddedToGroup)

	// Callbacks.
	b.tb.Handle(&tele.Btn{Unique: cbPlayHub}, b.onPlayHubCB)
	b.tb.Handle(&tele.Btn{Unique: cbPlayOpen}, b.onPlayOpenCB)
	b.tb.Handle(&tele.Btn{Unique: cbPlayRand}, b.onPlayRandCB)
	b.tb.Handle(&tele.Btn{Unique: cbPlayTarget}, b.onPlayTargetCB)
	b.tb.Handle(&tele.Btn{Unique: cbAccept}, b.onAcceptCB)
	b.tb.Handle(&tele.Btn{Unique: cbDecline}, b.onDeclineCB)
	b.tb.Handle(&tele.Btn{Unique: cbFinish}, b.onFinishMatchCB)
	b.tb.Handle(&tele.Btn{Unique: cbRematch}, b.onRematchCB)
	b.tb.Handle(&tele.Btn{Unique: cbDeleteGame}, b.onDeleteGameCB)
	b.tb.Handle(&tele.Btn{Unique: cbUndoGame}, b.onUndoGameCB)
	b.tb.Handle(&tele.Btn{Unique: cbStatsTab}, b.onStatsTabCB)
	b.tb.Handle(&tele.Btn{Unique: cbEloChart}, b.onEloChartCB)
	b.tb.Handle(&tele.Btn{Unique: cbH2HView}, b.onH2HViewCB)
	b.tb.Handle(&tele.Btn{Unique: cbResPick}, b.onResultPickCB)
	b.tb.Handle(&tele.Btn{Unique: cbSetting}, b.onSettingCB)
	b.tb.Handle(&tele.Btn{Unique: cbQuickPlay}, b.onQuickPlayCB)
	b.tb.Handle(&tele.Btn{Unique: cbQuickRate}, b.onQuickRateCB)
}

func (b *Bot) registerMenus() {
	groupCmds := []tele.Command{
		{Text: "play", Description: "Сыграть: открытый вызов, случайный или коллега"},
		{Text: "random", Description: "Вызвать случайного коллегу"},
		{Text: "rating", Description: "Рейтинг ELO, корона и пояс"},
		{Text: "players", Description: "Участники лиги и переход в профили"},
		{Text: "profile", Description: "Профиль игрока (/profile имя или реплай)"},
		{Text: "h2h", Description: "Личный счёт кто с кем (/h2h имя)"},
		{Text: "stats", Description: "Таблица, профили и история"},
		{Text: "me", Description: "Мой профиль и H2H", IsEphemeral: true},
		{Text: "result", Description: "Записать живую/офисную партию"},
		{Text: "setnick", Description: "Привязать ник на Lichess", IsEphemeral: true},
		{Text: "phrase", Description: "Задать фразу победителя", IsEphemeral: true},
		{Text: "help", Description: "Команды бота", IsEphemeral: true},
	}
	adminCmds := append(append([]tele.Command(nil), groupCmds...),
		tele.Command{Text: "settopic", Description: "Привязать бота к этому топику (off — снять)"},
		tele.Command{Text: "settings", Description: "Настройки чата"},
		tele.Command{Text: "removeplayer", Description: "Скрыть игрока"},
		tele.Command{Text: "backup", Description: "Скачать базу SQLite"},
	)
	dmCmds := []tele.Command{
		{Text: "help", Description: "Справка"},
		{Text: "admin", Description: "Веб-админка"},
		{Text: "backup", Description: "Бэкап базы (владелец)"},
	}

	_ = b.tb.SetCommands(groupCmds, tele.CommandScope{Type: tele.CommandScopeAllGroupChats})
	_ = b.tb.SetCommands(adminCmds, tele.CommandScope{Type: tele.CommandScopeAllChatAdmin})
	_ = b.tb.SetCommands(dmCmds, tele.CommandScope{Type: tele.CommandScopeAllPrivateChats})
}

func (b *Bot) isGroup(c tele.Context) bool {
	ch := c.Chat()
	return ch != nil && (ch.Type == tele.ChatGroup || ch.Type == tele.ChatSuperGroup)
}

func incomingThreadID(c tele.Context) int {
	if m := c.Message(); m != nil {
		return m.ThreadID
	}
	return 0
}

func (b *Bot) requireGroup(c tele.Context) (*storage.Chat, bool) {
	if !b.isGroup(c) {
		_ = c.Send("Бот работает в групповом чате команды. Добавь меня в группу и напиши /start.", tele.NoPreview)
		return nil, false
	}
	chat, err := b.st.EnsureChat(c.Chat().ID, c.Chat().Title)
	if err != nil {
		log.Printf("ensureChat: %v", err)
		_ = b.ephemeral(c, "Ошибка базы данных, попробуй ещё раз.")
		return nil, false
	}
	if chat.ThreadID != 0 && incomingThreadID(c) != chat.ThreadID {
		if c.Callback() != nil {
			_ = c.Respond()
		}
		return nil, false
	}
	return chat, true
}

func (b *Bot) isOwner(tgID int64) bool {
	return b.cfg.OwnerTgID != 0 && tgID == b.cfg.OwnerTgID
}

func (b *Bot) isAdminOrOwner(c tele.Context) bool {
	u := realSender(c)
	if u == nil {
		return false
	}
	if b.isOwner(u.ID) {
		return true
	}
	if !b.isGroup(c) {
		return false
	}
	m, err := b.tb.ChatMemberOf(c.Chat(), u)
	if err != nil {
		return false
	}
	return m.Role == tele.Creator || m.Role == tele.Administrator
}

func (b *Bot) chatThreadID(chatID int64) int {
	if b.st == nil {
		return 0
	}
	ch, err := b.st.GetChat(chatID)
	if err != nil {
		return 0
	}
	return ch.ThreadID
}

// send routes a group message into the chat's bound Forum topic (if set), preserving HTML ParseMode.
func (b *Bot) send(chatID int64, what any, opts ...any) (*tele.Message, error) {
	return b.sendInThread(chatID, b.chatThreadID(chatID), what, opts...)
}

func (b *Bot) sendInThread(chatID int64, threadID int, what any, opts ...any) (*tele.Message, error) {
	if threadID != 0 {
		// Prepend SendOptions with ParseMode so subsequent tele.NoPreview/Silent/ReplyMarkup merge onto it.
		base := &tele.SendOptions{ParseMode: tele.ModeHTML, ThreadID: threadID}
		opts = append([]any{base}, opts...)
	}
	return b.tb.Send(tele.ChatID(chatID), what, opts...)
}

func (b *Bot) quiet(chatID int64, text string, opts ...any) (*tele.Message, error) {
	sendOpts := append([]any{tele.Silent, tele.NoPreview}, opts...)
	return b.send(chatID, text, sendOpts...)
}

func userDisplayName(u *tele.User) string {
	if u == nil {
		return "Игрок"
	}
	if u.FirstName != "" && u.LastName != "" {
		return u.FirstName + " " + u.LastName
	}
	if u.FirstName != "" {
		return u.FirstName
	}
	if u.Username != "" {
		return u.Username
	}
	return "Игрок"
}
