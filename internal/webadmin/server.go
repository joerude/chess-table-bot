package webadmin

import (
	"context"
	"crypto/subtle"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/joerude/chess-table-bot/internal/domain"
	"github.com/joerude/chess-table-bot/internal/lichess"
	"github.com/joerude/chess-table-bot/internal/storage"
)

//go:embed templates/*.html
var tplFS embed.FS

// Config configures the embedded HTTP web admin panel.
type Config struct {
	Addr     string
	Username string
	Password string
	Commit   string
}

// Server serves the minimalist built-in Web Admin panel.
type Server struct {
	st   *storage.Store
	lc   *lichess.Client
	cfg  Config
	tpl  *template.Template
	http *http.Server
}

// New constructs the embedded web admin HTTP handler.
func New(st *storage.Store, lc *lichess.Client, cfg Config) (*Server, error) {
	if cfg.Addr == "" {
		cfg.Addr = ":8080"
	}
	if cfg.Username == "" {
		cfg.Username = "admin"
	}
	tpl, err := template.ParseFS(tplFS, "templates/*.html")
	if err != nil {
		return nil, err
	}
	s := &Server{st: st, lc: lc, cfg: cfg, tpl: tpl}
	s.http = &http.Server{
		Addr:              cfg.Addr,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	return s, nil
}

// Handler returns the HTTP handler (exposed for httptest).
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("/", s.withAuth(s.handleDashboard))
	mux.HandleFunc("/players", s.withAuth(s.handlePlayers))
	mux.HandleFunc("/players/create", s.withAuth(s.handlePlayerCreate))
	mux.HandleFunc("/players/update", s.withAuth(s.handlePlayerUpdate))
	mux.HandleFunc("/games", s.withAuth(s.handleGames))
	mux.HandleFunc("/games/create", s.withAuth(s.handleGameCreate))
	mux.HandleFunc("/games/import", s.withAuth(s.handleGameImport))
	mux.HandleFunc("/games/update", s.withAuth(s.handleGameUpdate))
	mux.HandleFunc("/games/delete", s.withAuth(s.handleGameDelete))
	mux.HandleFunc("/settings", s.withAuth(s.handleSettings))
	return mux
}

// Start begins listening until Shutdown is called.
func (s *Server) Start() error {
	err := s.http.ListenAndServe()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// Shutdown gracefully closes the web server.
func (s *Server) Shutdown(ctx context.Context) error {
	return s.http.Shutdown(ctx)
}

func (s *Server) withAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, p, ok := r.BasicAuth()
		uOK := subtle.ConstantTimeCompare([]byte(u), []byte(s.cfg.Username)) == 1
		pOK := subtle.ConstantTimeCompare([]byte(p), []byte(s.cfg.Password)) == 1
		if !ok || !uOK || !pOK {
			w.Header().Set("WWW-Authenticate", `Basic realm="Chess Table Admin"`)
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

type ladderRow struct {
	Rank     int
	Name     string
	Nick     string
	Rating   int
	Wins     int
	Draws    int
	Losses   int
	Streak   int
	HasCrown bool
	HasBelt  bool
}

type gameRow struct {
	ID          int64
	WhiteID     int64
	BlackID     int64
	WhiteName   string
	BlackName   string
	Status      string
	Result      string
	Score       string
	Termination string
	TimeControl string
	Opening     string
	Source      string
	LichessURL  string
	When        string
	Deleted     bool
}

type speedTab struct {
	Code   string
	Label  string
	Active bool
}

type pageData struct {
	Section     string
	Commit      string
	Chats       []storage.Chat
	CurrentChat *storage.Chat
	ChatID      int64
	Flash       string
	FlashErr    string
	Players     []storage.Player
	Ladder      []ladderRow
	SpeedTabs   []speedTab
	SpeedLabel  string
	Games       []gameRow
	TotalGames  int
	ActiveCount int
	CrownName   string
	BeltName    string
	BeltDefs    int
	TimePresets []domain.TimeControl
}

func (s *Server) baseData(r *http.Request, section string) pageData {
	chats, _ := s.st.ListChats()
	var selected *storage.Chat
	reqChat, _ := strconv.ParseInt(r.URL.Query().Get("chat"), 10, 64)
	for i := range chats {
		if reqChat != 0 && chats[i].ChatID == reqChat {
			selected = &chats[i]
			break
		}
	}
	if selected == nil && len(chats) > 0 {
		selected = &chats[0]
	}
	var chatID int64
	if selected != nil {
		chatID = selected.ChatID
	}
	return pageData{
		Section:     section,
		Commit:      s.cfg.Commit,
		Chats:       chats,
		CurrentChat: selected,
		ChatID:      chatID,
		Flash:       r.URL.Query().Get("msg"),
		FlashErr:    r.URL.Query().Get("err"),
		TimePresets: domain.AllTimeControls(),
	}
}

func (s *Server) render(w http.ResponseWriter, d pageData) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := s.tpl.ExecuteTemplate(w, "admin.html", d); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func redirectWith(w http.ResponseWriter, r *http.Request, path string, chatID int64, msg, errMsg string) {
	q := url.Values{}
	if chatID != 0 {
		q.Set("chat", strconv.FormatInt(chatID, 10))
	}
	if msg != "" {
		q.Set("msg", msg)
	}
	if errMsg != "" {
		q.Set("err", errMsg)
	}
	target := path
	if enc := q.Encode(); enc != "" {
		target += "?" + enc
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	d := s.baseData(r, "dashboard")
	speed := domain.SpeedAll
	if parsed, ok := domain.ParseSpeedCategory(r.URL.Query().Get("speed")); ok {
		speed = parsed
	}
	d.SpeedLabel = speed.Label()
	for _, sc := range append([]domain.SpeedCategory{domain.SpeedAll}, domain.AllSpeedCategories...) {
		d.SpeedTabs = append(d.SpeedTabs, speedTab{Code: string(sc), Label: sc.Label(), Active: sc == speed})
	}
	if d.ChatID != 0 {
		pm, active, _ := s.st.PlayerMap(d.ChatID)
		allGames, _ := s.st.CompletedDomainGames(d.ChatID)
		rsAll := domain.ComputeRatings(allGames, active)
		rs := domain.ComputeRatingsBySpeed(allGames, active, speed)
		belt := domain.ComputeBelt(allGames, active)

		d.TotalGames = len(allGames)
		d.ActiveCount = len(active)
		if rsAll.CrownID != 0 {
			d.CrownName = pm[rsAll.CrownID].DisplayName
		}
		if belt.HolderID != 0 {
			d.BeltName = pm[belt.HolderID].DisplayName
			d.BeltDefs = belt.Defenses
		}
		for i, pr := range rs.Ladder {
			p := pm[pr.PlayerID]
			d.Ladder = append(d.Ladder, ladderRow{
				Rank: i + 1, Name: p.DisplayName, Nick: p.LichessNick,
				Rating: pr.Rating, Wins: pr.Wins, Draws: pr.Draws, Losses: pr.Losses,
				Streak: pr.Streak, HasCrown: rs.CrownID == pr.PlayerID, HasBelt: belt.HolderID == pr.PlayerID,
			})
		}
		recent, _ := s.st.ListGames(d.ChatID, false, 10)
		d.Games = mapGameRows(recent, pm)
	}
	s.render(w, d)
}

func (s *Server) handlePlayers(w http.ResponseWriter, r *http.Request) {
	d := s.baseData(r, "players")
	if d.ChatID != 0 {
		d.Players, _ = s.st.ListPlayers(d.ChatID, false)
	}
	s.render(w, d)
}

func (s *Server) handlePlayerCreate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	chatID, _ := strconv.ParseInt(r.FormValue("chat_id"), 10, 64)
	name := strings.TrimSpace(r.FormValue("display_name"))
	nick := strings.TrimSpace(r.FormValue("lichess_nick"))
	username := strings.TrimSpace(r.FormValue("username"))
	if chatID == 0 || (name == "" && nick == "") {
		redirectWith(w, r, "/players", chatID, "", "Укажи имя или ник Lichess")
		return
	}
	if _, err := s.st.CreateAdminPlayer(chatID, name, nick, username); err != nil {
		if errors.Is(err, storage.ErrNickTaken) {
			redirectWith(w, r, "/players", chatID, "", "Этот ник Lichess уже занят")
			return
		}
		redirectWith(w, r, "/players", chatID, "", "Ошибка создания: "+err.Error())
		return
	}
	redirectWith(w, r, "/players", chatID, "Игрок добавлен", "")
}

func (s *Server) handlePlayerUpdate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	chatID, _ := strconv.ParseInt(r.FormValue("chat_id"), 10, 64)
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	name := strings.TrimSpace(r.FormValue("display_name"))
	nick := strings.TrimSpace(r.FormValue("lichess_nick"))
	username := strings.TrimSpace(r.FormValue("username"))
	phrase := strings.TrimSpace(r.FormValue("phrase"))
	active := r.FormValue("active") == "1"
	if err := s.st.UpdatePlayer(id, name, nick, phrase, active, username); err != nil {
		if errors.Is(err, storage.ErrNickTaken) {
			redirectWith(w, r, "/players", chatID, "", "Этот ник Lichess уже занят")
			return
		}
		redirectWith(w, r, "/players", chatID, "", "Ошибка обновления: "+err.Error())
		return
	}
	redirectWith(w, r, "/players", chatID, "Игрок обновлён", "")
}

func (s *Server) handleGames(w http.ResponseWriter, r *http.Request) {
	d := s.baseData(r, "games")
	if d.ChatID != 0 {
		d.Players, _ = s.st.ListPlayers(d.ChatID, false)
		pm, _, _ := s.st.PlayerMap(d.ChatID)
		all, _ := s.st.ListGames(d.ChatID, true, 100)
		d.Games = mapGameRows(all, pm)
	}
	s.render(w, d)
}

func (s *Server) handleGameCreate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	chatID, _ := strconv.ParseInt(r.FormValue("chat_id"), 10, 64)
	whiteID, _ := strconv.ParseInt(r.FormValue("white_id"), 10, 64)
	blackID, _ := strconv.ParseInt(r.FormValue("black_id"), 10, 64)
	result := r.FormValue("result")
	tc := strings.TrimSpace(r.FormValue("time_control"))
	if tc == "" {
		tc = "OTB"
	}
	opening := strings.TrimSpace(r.FormValue("opening"))

	if chatID == 0 || whiteID == 0 || blackID == 0 || whiteID == blackID {
		redirectWith(w, r, "/games", chatID, "", "Выбери двух разных игроков")
		return
	}
	if result != domain.ResultWhite && result != domain.ResultBlack && result != domain.ResultDraw {
		redirectWith(w, r, "/games", chatID, "", "Некорректный результат")
		return
	}
	_, err := s.st.CreateGame(storage.Game{
		ChatID: chatID, WhiteID: whiteID, BlackID: blackID,
		Status: storage.StatusCompleted, Result: result, Termination: "manual",
		TimeControl: tc, Source: "admin", Opening: opening, CompletedAt: time.Now().UTC(),
	})
	if err != nil {
		redirectWith(w, r, "/games", chatID, "", "Ошибка сохранения: "+err.Error())
		return
	}
	redirectWith(w, r, "/games", chatID, "Партия записана, ELO пересчитан", "")
}

func (s *Server) handleGameImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	chatID, _ := strconv.ParseInt(r.FormValue("chat_id"), 10, 64)
	raw := strings.TrimSpace(r.FormValue("lichess_url"))
	gid := lichess.ParseGameID(raw)
	if gid == "" {
		redirectWith(w, r, "/games", chatID, "", "Не удалось распознать ссылку/ID Lichess")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	exp, err := s.lc.GetGame(ctx, gid)
	if err != nil {
		redirectWith(w, r, "/games", chatID, "", "Lichess API: "+err.Error())
		return
	}
	res := exp.DomainResult()
	if res == "" {
		redirectWith(w, r, "/games", chatID, "", "Партия не завершена или отменена на Lichess")
		return
	}
	white, errW := s.st.PlayerByLichessNick(chatID, exp.WhiteNick)
	black, errB := s.st.PlayerByLichessNick(chatID, exp.BlackNick)
	if errW != nil || errB != nil {
		redirectWith(w, r, "/games", chatID, "", fmt.Sprintf("Не найдены ники: %s / %s", exp.WhiteNick, exp.BlackNick))
		return
	}
	completed := exp.LastMoveAt
	if completed.IsZero() {
		completed = time.Now().UTC()
	}
	_, err = s.st.CreateGame(storage.Game{
		ChatID: chatID, WhiteID: white.ID, BlackID: black.ID,
		Status: storage.StatusCompleted, Result: res, Termination: exp.Status,
		TimeControl: exp.TimeControlCode(), Rated: exp.Rated, Source: "import",
		LichessID: exp.ID, LichessURL: "https://lichess.org/" + exp.ID,
		Opening: exp.Opening, MovesCount: exp.MovesCount, CreatedAt: exp.CreatedAt, CompletedAt: completed,
	})
	if errors.Is(err, storage.ErrDuplicate) {
		redirectWith(w, r, "/games", chatID, "", "Эта партия уже импортирована")
		return
	}
	if err != nil {
		redirectWith(w, r, "/games", chatID, "", "Ошибка импорта: "+err.Error())
		return
	}
	redirectWith(w, r, "/games", chatID, "Партия импортирована с Lichess", "")
}

func (s *Server) handleGameUpdate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	chatID, _ := strconv.ParseInt(r.FormValue("chat_id"), 10, 64)
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	g, err := s.st.GameByID(id)
	if err != nil {
		redirectWith(w, r, "/games", chatID, "", "Партия не найдена")
		return
	}
	result := r.FormValue("result")
	tc := strings.TrimSpace(r.FormValue("time_control"))
	opening := strings.TrimSpace(r.FormValue("opening"))
	if result != domain.ResultWhite && result != domain.ResultBlack && result != domain.ResultDraw {
		redirectWith(w, r, "/games", chatID, "", "Некорректный исход")
		return
	}
	if err := s.st.UpdateGameAdmin(id, g.WhiteID, g.BlackID, result, g.Termination, tc, opening); err != nil {
		redirectWith(w, r, "/games", chatID, "", "Ошибка правки: "+err.Error())
		return
	}
	redirectWith(w, r, "/games", chatID, fmt.Sprintf("Партия #%d обновлена, ELO пересчитан", id), "")
}

func (s *Server) handleGameDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	chatID, _ := strconv.ParseInt(r.FormValue("chat_id"), 10, 64)
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	del := r.FormValue("deleted") == "1"
	if err := s.st.SetGameDeleted(id, del); err != nil {
		redirectWith(w, r, "/games", chatID, "", "Ошибка: "+err.Error())
		return
	}
	msg := fmt.Sprintf("Партия #%d восстановлена", id)
	if del {
		msg = fmt.Sprintf("Партия #%d удалена (ELO пересчитан)", id)
	}
	redirectWith(w, r, "/games", chatID, msg, "")
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		chatID, _ := strconv.ParseInt(r.FormValue("chat_id"), 10, 64)
		ch, err := s.st.GetChat(chatID)
		if err != nil {
			redirectWith(w, r, "/settings", chatID, "", "Чат не найден")
			return
		}
		ch.DefaultTC = strings.TrimSpace(r.FormValue("default_tc"))
		ch.TZ = strings.TrimSpace(r.FormValue("tz"))
		if ch.TZ == "" {
			ch.TZ = "Asia/Bishkek"
		}
		ch.RatedDefault = r.FormValue("rated_default") == "1"
		ch.CardsEnabled = r.FormValue("cards_enabled") == "1"
		ch.WeeklyDigest = r.FormValue("weekly_digest") == "1"
		if rawTid := strings.TrimSpace(r.FormValue("thread_id")); rawTid != "" {
			if tid, err := strconv.Atoi(rawTid); err == nil && tid >= 0 {
				ch.ThreadID = tid
			}
		} else {
			ch.ThreadID = 0
		}
		if err := s.st.UpdateChat(*ch); err != nil {
			redirectWith(w, r, "/settings", chatID, "", "Ошибка сохранения")
			return
		}
		redirectWith(w, r, "/settings", chatID, "Настройки сохранены", "")
		return
	}
	d := s.baseData(r, "settings")
	s.render(w, d)
}

func mapGameRows(games []storage.Game, pm map[int64]storage.Player) []gameRow {
	out := make([]gameRow, 0, len(games))
	for _, g := range games {
		score := "—"
		switch g.Result {
		case domain.ResultWhite:
			score = "1:0"
		case domain.ResultBlack:
			score = "0:1"
		case domain.ResultDraw:
			score = "½:½"
		}
		when := g.CreatedAt.Format("02.01 15:04")
		if !g.CompletedAt.IsZero() {
			when = g.CompletedAt.Format("02.01 15:04")
		}
		out = append(out, gameRow{
			ID: g.ID, WhiteID: g.WhiteID, BlackID: g.BlackID,
			WhiteName: pm[g.WhiteID].DisplayName, BlackName: pm[g.BlackID].DisplayName,
			Status: g.Status, Result: g.Result, Score: score, Termination: g.Termination,
			TimeControl: g.TimeControl, Opening: g.Opening, Source: g.Source,
			LichessURL: g.LichessURL, When: when, Deleted: g.Deleted,
		})
	}
	return out
}
