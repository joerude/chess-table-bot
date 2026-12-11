package bot

import (
	"encoding/json"

	tele "gopkg.in/telebot.v3"
)

// Bot API 10.x ephemeral messages + reactions via tb.Raw.

type ephemeralParams struct {
	ReceiverUserID  int64  `json:"receiver_user_id"`
	CallbackQueryID string `json:"callback_query_id,omitempty"`
}

type ephemeralReply struct {
	EphemeralMessageID int `json:"ephemeral_message_id"`
}

var noPreview = map[string]bool{"is_disabled": true}

func rawMarkup(markup *tele.ReplyMarkup) *tele.ReplyMarkup {
	out := *markup
	out.InlineKeyboard = make([][]tele.InlineButton, len(markup.InlineKeyboard))
	for i, row := range markup.InlineKeyboard {
		out.InlineKeyboard[i] = make([]tele.InlineButton, len(row))
		for j, btn := range row {
			switch {
			case btn.Unique != "" && btn.Data != "":
				btn.Data = "\f" + btn.Unique + "|" + btn.Data
			case btn.Unique != "":
				btn.Data = "\f" + btn.Unique
			}
			out.InlineKeyboard[i][j] = btn
		}
	}
	return &out
}

func sendEphemeralParams(chatID, receiverID int64, threadID int, cbID string, replyEphemeralID int, text string, markup *tele.ReplyMarkup) map[string]any {
	p := map[string]any{
		"chat_id":                      chatID,
		"text":                         text,
		"parse_mode":                   tele.ModeHTML,
		"link_preview_options":         noPreview,
		"ephemeral_message_parameters": ephemeralParams{ReceiverUserID: receiverID, CallbackQueryID: cbID},
	}
	if threadID != 0 {
		p["message_thread_id"] = threadID
	}
	if replyEphemeralID != 0 {
		p["reply_parameters"] = ephemeralReply{EphemeralMessageID: replyEphemeralID}
	}
	if markup != nil {
		p["reply_markup"] = rawMarkup(markup)
	}
	return p
}

func editEphemeralTextParams(chatID, receiverID int64, ephemeralID int, text string, markup *tele.ReplyMarkup) map[string]any {
	p := map[string]any{
		"chat_id":              chatID,
		"receiver_user_id":     receiverID,
		"ephemeral_message_id": ephemeralID,
		"text":                 text,
		"parse_mode":           tele.ModeHTML,
		"link_preview_options": noPreview,
	}
	if markup != nil {
		p["reply_markup"] = rawMarkup(markup)
	}
	return p
}

func (b *Bot) sendEphemeral(chatID, receiverID int64, threadID int, cbID string, replyEphemeralID int, text string, markup *tele.ReplyMarkup) (int, error) {
	data, err := b.tb.Raw("sendMessage", sendEphemeralParams(chatID, receiverID, threadID, cbID, replyEphemeralID, text, markup))
	if err != nil {
		return 0, err
	}
	var resp struct {
		Result tele.Message `json:"result"`
	}
	if json.Unmarshal(data, &resp) != nil {
		return 0, nil
	}
	return resp.Result.EphemeralMessageID, nil
}

func (b *Bot) editEphemeralText(chatID, receiverID int64, ephemeralID int, text string, markup *tele.ReplyMarkup) error {
	_, err := b.tb.Raw("editEphemeralMessageText", editEphemeralTextParams(chatID, receiverID, ephemeralID, text, markup))
	return err
}

func (b *Bot) react(chatID int64, msgID int, emoji string) {
	if b.tb == nil || msgID == 0 || emoji == "" {
		return
	}
	_, _ = b.tb.Raw("setMessageReaction", map[string]any{
		"chat_id":    chatID,
		"message_id": msgID,
		"reaction":   []map[string]string{{"type": "emoji", "emoji": emoji}},
	})
}

const (
	stylePrimary = "primary"
	styleSuccess = "success"
	styleDanger  = "danger"
)

func styled(btn tele.Btn, style string) tele.Btn {
	btn.Style = style
	return btn
}

func disabled(btn tele.Btn) tele.Btn {
	btn.Disabled = &struct{}{}
	return btn
}
