package bot

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	tele "gopkg.in/telebot.v3"

	"github.com/joerude/chess-table-bot/internal/lichess"
	"github.com/joerude/chess-table-bot/internal/storage"
)

const (
	watchPollEvery       = 8 * time.Second
	watchUnstartedExpire = 90 * time.Minute
	challengeTTL         = 45 * time.Minute
)

func (b *Bot) resumeWatches() {
	games, err := b.st.ActiveWatchedGames()
	if err != nil {
		log.Printf("resumeWatches: %v", err)
		return
	}
	for _, g := range games {
		b.startWatch(g.ID)
	}
	if len(games) > 0 {
		log.Printf("resumed %d active Lichess watch(es)", len(games))
	}
}

func (b *Bot) startWatch(gameID int64) {
	b.watchMu.Lock()
	if _, exists := b.watched[gameID]; exists {
		b.watchMu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	b.watched[gameID] = cancel
	b.watchMu.Unlock()

	go b.watchGame(ctx, gameID)
}

func (b *Bot) stopWatch(gameID int64) {
	b.watchMu.Lock()
	if cancel, ok := b.watched[gameID]; ok {
		cancel()
		delete(b.watched, gameID)
	}
	b.watchMu.Unlock()
}

func (b *Bot) watchGame(ctx context.Context, gameID int64) {
	defer b.stopWatch(gameID)

	ticker := time.NewTicker(watchPollEvery)
	defer ticker.Stop()

	notifiedPlaying := false

	for {
		select {
		case <-ctx.Done():
			return
		case <-b.stopCh:
			return
		case <-ticker.C:
		}

		g, err := b.st.GameByID(gameID)
		if err != nil || g.Deleted || (g.Status != storage.StatusPending && g.Status != storage.StatusPlaying) || g.LichessID == "" {
			return
		}

		reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		exp, err := b.lc.GetGame(reqCtx, g.LichessID)
		cancel()

		if errors.Is(err, lichess.ErrGameNotFound) {
			// Still waiting for both players to join the open challenge.
			if time.Since(g.CreatedAt) > watchUnstartedExpire {
				_ = b.st.CancelOrAbortGame(g.ID, storage.StatusAborted)
				b.editGamePostQuietly(g, fmt.Sprintf("⏱ Матч #%d истёк — игроки не зашли на доску.", g.ID), nil)
				return
			}
			continue
		}
		if errors.Is(err, lichess.ErrRateLimited) {
			time.Sleep(15 * time.Second)
			continue
		}
		if err != nil {
			log.Printf("watchGame #%d (%s): %v", g.ID, g.LichessID, err)
			continue
		}

		if !exp.IsFinished() {
			if g.Status == storage.StatusPending && !notifiedPlaying {
				notifiedPlaying = true
				_ = b.st.MarkGamePlaying(g.ID)
				pm, _, _ := b.st.PlayerMap(g.ChatID)
				w, bl := pm[g.WhiteID], pm[g.BlackID]
				caption := fmt.Sprintf("⚡ <b>Матч #%d идёт!</b> · %s\n⬜ %s vs ⬛ %s",
					g.ID, esc(tcDisplay(g.TimeControl)), esc(w.DisplayName), esc(bl.DisplayName))
				var mk *tele.ReplyMarkup
				if g.LichessURL != "" {
					mk = &tele.ReplyMarkup{}
					mk.Inline(mk.Row(mk.URL("▶ Вернуться к партии", g.LichessURL)))
				}
				b.editGamePostQuietly(g, caption, mk)
			}
			continue
		}

		if exp.IsAborted() || exp.DomainResult() == "" {
			_ = b.st.CancelOrAbortGame(g.ID, storage.StatusAborted)
			b.editGamePostQuietly(g, fmt.Sprintf("⚪ Матч #%d отменён на Lichess (не в зачёт).", g.ID), nil)
			return
		}

		completedAt := exp.LastMoveAt
		if completedAt.IsZero() {
			completedAt = time.Now().UTC()
		}
		if err := b.st.CompleteGame(g.ID, exp.DomainResult(), exp.Status, exp.Opening, exp.MovesCount, completedAt); err != nil {
			log.Printf("watchGame #%d complete: %v", g.ID, err)
			return
		}
		g, err = b.st.GameByID(g.ID)
		if err == nil {
			b.postCompletedGame(g, true)
		}
		return
	}
}

// backgroundLoop handles expiring stale unaccepted challenges and Monday morning weekly digests.
func (b *Bot) backgroundLoop() {
	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()

	for {
		select {
		case <-b.stopCh:
			return
		case <-ticker.C:
			b.expireStaleChallenges()
			b.checkWeeklyDigests()
		}
	}
}

func (b *Bot) expireStaleChallenges() {
	stale, err := b.st.ExpireStaleChallenges(time.Now().UTC().Add(-challengeTTL))
	if err != nil {
		return
	}
	for i := range stale {
		b.editGamePostQuietly(&stale[i], "⏱ Вызов истёк.", nil)
	}
}

func (b *Bot) checkWeeklyDigests() {
	chats, err := b.st.ListChats()
	if err != nil {
		return
	}
	nowUTC := time.Now().UTC()
	for i := range chats {
		ch := &chats[i]
		if !ch.WeeklyDigest {
			continue
		}
		loc := loadTZ(ch.TZ)
		local := nowUTC.In(loc)
		// Fire on Monday at/after 09:30 local time, once per ISO week.
		if local.Weekday() != time.Monday || local.Hour() < 9 || (local.Hour() == 9 && local.Minute() < 30) {
			continue
		}
		yr, wk := local.ISOWeek()
		key := fmt.Sprintf("weekly:%d", ch.ChatID)
		marker := fmt.Sprintf("%d-W%02d", yr, wk)
		last, _ := b.st.GetState(key)
		if last == marker {
			continue
		}
		if err := b.st.SetState(key, marker); err != nil {
			continue
		}
		if err := b.postWeeklyDigest(ch, true); err != nil {
			log.Printf("weekly digest chat %d: %v", ch.ChatID, err)
		}
	}
}
