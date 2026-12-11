package bot

import (
	"log"
	"sync"
	"time"

	tele "gopkg.in/telebot.v3"
)

const ephemeralTTL = 20 * time.Second

type ephemeralRoute int

const (
	routeLegacy ephemeralRoute = iota
	routeCallback
	routeReply
	routeAdmin
)

func pickEphemeralRoute(callback bool, incomingEphemeralID int, botAdmin func() bool) ephemeralRoute {
	switch {
	case callback:
		return routeCallback
	case incomingEphemeralID != 0:
		return routeReply
	case botAdmin():
		return routeAdmin
	}
	return routeLegacy
}

func realSender(c tele.Context) *tele.User {
	if cb := c.Callback(); cb != nil && cb.Sender != nil {
		return cb.Sender
	}
	return c.Sender()
}

func incomingEphemeral(c tele.Context) int {
	if c.Callback() != nil {
		return 0
	}
	if m := c.Message(); m != nil {
		return m.EphemeralMessageID
	}
	return 0
}

func (b *Bot) ephemeral(c tele.Context, text string, opts ...any) error {
	if b.sendPrivately(c, text, markupOf(opts)) {
		return nil
	}
	sendOpts := append([]any{tele.NoPreview}, opts...)
	var msg *tele.Message
	var err error
	if ch := c.Chat(); ch != nil && (ch.Type == tele.ChatGroup || ch.Type == tele.ChatSuperGroup) {
		tid := b.chatThreadID(ch.ID)
		if tid == 0 {
			tid = incomingThreadID(c)
		}
		msg, err = b.sendInThread(ch.ID, tid, text, sendOpts...)
	} else {
		msg, err = b.tb.Send(c.Recipient(), text, sendOpts...)
	}
	if err != nil {
		return err
	}
	var userCmd *tele.Message
	if m := c.Message(); c.Callback() == nil && m != nil && m.ID != 0 {
		userCmd = m
	}
	b.scheduleDelete(ephemeralTTL, msg, userCmd)
	return nil
}

func (b *Bot) sendPrivately(c tele.Context, text string, markup *tele.ReplyMarkup) bool {
	chat, u := c.Chat(), realSender(c)
	if chat == nil || u == nil || b.tb == nil {
		return false
	}
	if chat.Type == tele.ChatPrivate {
		return false
	}
	cbID, replyID := "", 0
	if cb := c.Callback(); cb != nil {
		cbID = cb.ID
	} else if m := c.Message(); m != nil {
		replyID = m.EphemeralMessageID
	}
	route := pickEphemeralRoute(cbID != "", replyID, func() bool { return b.botIsAdmin(chat) })
	if route == routeLegacy {
		return false
	}
	tid := b.chatThreadID(chat.ID)
	if tid == 0 {
		tid = incomingThreadID(c)
	}
	if _, err := b.sendEphemeral(chat.ID, u.ID, tid, cbID, replyID, text, markup); err != nil {
		log.Printf("ephemeral send (route %d): %v", route, err)
		return false
	}
	switch route {
	case routeCallback:
		_ = c.Respond()
	case routeAdmin:
		b.scheduleDelete(ephemeralTTL, c.Message())
	}
	return true
}

func (b *Bot) privately(c tele.Context, text string, markup *tele.ReplyMarkup) bool {
	if incomingEphemeral(c) == 0 {
		return false
	}
	return b.sendPrivately(c, text, markup)
}

func (b *Bot) editCallbackMessage(c tele.Context, text string, markup *tele.ReplyMarkup) error {
	cb, m := c.Callback(), c.Message()
	if cb != nil && m != nil && m.EphemeralMessageID != 0 && m.Chat != nil && cb.Sender != nil {
		return b.editEphemeralText(m.Chat.ID, cb.Sender.ID, m.EphemeralMessageID, text, markup)
	}
	return c.Edit(text, markup, tele.NoPreview)
}

func (b *Bot) scheduleDelete(d time.Duration, msgs ...*tele.Message) {
	if b.tb == nil {
		return
	}
	time.AfterFunc(d, func() {
		for _, m := range msgs {
			if m != nil && m.ID != 0 {
				_ = b.tb.Delete(m)
			}
		}
	})
}

func markupOf(opts []any) *tele.ReplyMarkup {
	for _, o := range opts {
		if m, ok := o.(*tele.ReplyMarkup); ok {
			return m
		}
	}
	return nil
}

const botAdminTTL = 10 * time.Minute

type botAdminCache struct {
	mu sync.Mutex
	m  map[int64]botAdminEntry
}

type botAdminEntry struct {
	admin bool
	at    time.Time
}

func (bc *botAdminCache) get(chatID int64, now time.Time, fetch func() (bool, error)) bool {
	bc.mu.Lock()
	e, ok := bc.m[chatID]
	bc.mu.Unlock()
	if ok && now.Sub(e.at) < botAdminTTL {
		return e.admin
	}
	admin, err := fetch()
	if err != nil {
		return false
	}
	bc.mu.Lock()
	if bc.m == nil {
		bc.m = map[int64]botAdminEntry{}
	}
	bc.m[chatID] = botAdminEntry{admin: admin, at: now}
	bc.mu.Unlock()
	return admin
}

func (b *Bot) botIsAdmin(chat *tele.Chat) bool {
	if chat == nil || chat.Type == tele.ChatPrivate || b.tb == nil || b.tb.Me == nil {
		return false
	}
	return b.botAdmins.get(chat.ID, time.Now(), func() (bool, error) {
		m, err := b.tb.ChatMemberOf(chat, b.tb.Me)
		if err != nil {
			return false, err
		}
		return m.Role == tele.Creator || m.Role == tele.Administrator, nil
	})
}
