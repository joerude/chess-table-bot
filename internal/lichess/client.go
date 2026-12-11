package lichess

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const defaultBaseURL = "https://lichess.org"

var (
	ErrUserNotFound = errors.New("lichess: user not found")
	ErrGameNotFound = errors.New("lichess: game not found")
	ErrRateLimited  = errors.New("lichess: rate limited")
)

// Client talks to the public Lichess HTTP API.
// No OAuth token is required for user validation, open challenges, or game export.
type Client struct {
	BaseURL string
	Token   string // optional: enables cancelling open challenges if needed
	Offline bool   // true: skip all outbound Lichess API calls (corporate/air-gapped networks)
	HTTP    *http.Client
}

// NewClient constructs a Lichess API client with optional token, dedicated proxy URL, and offline mode.
func NewClient(token string, opts ...ClientOption) *Client {
	c := &Client{
		BaseURL: defaultBaseURL,
		Token:   strings.TrimSpace(token),
		HTTP:    &http.Client{Timeout: 8 * time.Second},
	}
	for _, opt := range opts {
		if opt != nil {
			opt(c)
		}
	}
	return c
}

// ClientOption configures NewClient.
type ClientOption func(*Client)

// WithProxy routes only Lichess API requests through proxyURL (http/https/socks5).
func WithProxy(proxyURL string) ClientOption {
	return func(c *Client) {
		raw := strings.TrimSpace(proxyURL)
		if raw == "" {
			return
		}
		u, err := url.Parse(raw)
		if err != nil {
			return
		}
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.Proxy = http.ProxyURL(u)
		c.HTTP = &http.Client{Timeout: 10 * time.Second, Transport: tr}
	}
}

// WithOffline disables all outbound Lichess API calls so the bot runs cleanly behind strict firewalls.
func WithOffline(offline bool) ClientOption {
	return func(c *Client) {
		c.Offline = offline
	}
}

// FriendChallengeURL returns the official Lichess App Link / Universal Link for the opponent's profile
// (https://lichess.org/@/<username>), which opens natively inside the Lichess Android/iOS app when installed.
func FriendChallengeURL(opponentNick string) string {
	n := strings.TrimSpace(opponentNick)
	if n == "" {
		return defaultBaseURL
	}
	return defaultBaseURL + "/@/" + url.PathEscape(n)
}

func (c *Client) base() string {
	if c.BaseURL != "" {
		return strings.TrimRight(c.BaseURL, "/")
	}
	return defaultBaseURL
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

// UserProfile holds minimal public info returned by GET /api/user/{username}.
type UserProfile struct {
	ID          string
	Username    string
	BlitzRating int
	RapidRating int
	Disabled    bool
}

// ValidateUser checks that a Lichess username exists and returns its canonical casing.
func (c *Client) ValidateUser(ctx context.Context, nick string) (*UserProfile, error) {
	nick = strings.TrimSpace(nick)
	if nick == "" {
		return nil, ErrUserNotFound
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base()+"/api/user/"+url.PathEscape(nick), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	c.addAuth(req)

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusNotFound:
		return nil, ErrUserNotFound
	case http.StatusTooManyRequests:
		return nil, ErrRateLimited
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("lichess user status %d", resp.StatusCode)
	}

	var raw struct {
		ID       string `json:"id"`
		Username string `json:"username"`
		Disabled bool   `json:"disabled"`
		Perfs    struct {
			Blitz struct {
				Rating int `json:"rating"`
			} `json:"blitz"`
			Rapid struct {
				Rating int `json:"rating"`
			} `json:"rapid"`
		} `json:"perfs"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, err
	}
	if raw.Username == "" || raw.Disabled {
		return nil, ErrUserNotFound
	}
	return &UserProfile{
		ID:          raw.ID,
		Username:    raw.Username,
		BlitzRating: raw.Perfs.Blitz.Rating,
		RapidRating: raw.Perfs.Rapid.Rating,
		Disabled:    raw.Disabled,
	}, nil
}

// ChallengeRequest configures POST /api/challenge/open.
type ChallengeRequest struct {
	LimitSecs int    // 0 = unlimited
	IncSecs   int    // increment in seconds
	Rated     bool   // false = casual (recommended default)
	WhiteNick string // optional: restrict & assign White
	BlackNick string // optional: restrict & assign Black
	Name      string // optional display name
}

// OpenChallenge is the created Lichess challenge link.
type OpenChallenge struct {
	ID       string
	URL      string
	URLWhite string
	URLBlack string
}

// CreateOpenChallenge creates a Lichess open challenge (optionally locked to two specific users).
func (c *Client) CreateOpenChallenge(ctx context.Context, in ChallengeRequest) (*OpenChallenge, error) {
	form := url.Values{}
	if in.Rated {
		form.Set("rated", "true")
	} else {
		form.Set("rated", "false")
	}
	if in.LimitSecs > 0 {
		form.Set("clock.limit", strconv.Itoa(in.LimitSecs))
		form.Set("clock.increment", strconv.Itoa(in.IncSecs))
	}
	if in.WhiteNick != "" && in.BlackNick != "" {
		form.Set("users", in.WhiteNick+","+in.BlackNick)
	}
	if in.Name != "" {
		form.Set("name", in.Name)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base()+"/api/challenge/open", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	c.addAuth(req)

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, ErrRateLimited
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("lichess challenge/open status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var raw struct {
		Challenge struct {
			ID  string `json:"id"`
			URL string `json:"url"`
		} `json:"challenge"`
		ID       string `json:"id"`
		URL      string `json:"url"`
		URLWhite string `json:"urlWhite"`
		URLBlack string `json:"urlBlack"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, err
	}
	id := raw.ID
	u := raw.URL
	if id == "" {
		id = raw.Challenge.ID
	}
	if u == "" {
		u = raw.Challenge.URL
	}
	if id == "" {
		return nil, errors.New("lichess challenge/open: missing id in response")
	}
	if u == "" {
		u = c.base() + "/" + id
	}
	return &OpenChallenge{
		ID:       id,
		URL:      u,
		URLWhite: raw.URLWhite,
		URLBlack: raw.URLBlack,
	}, nil
}

// GameExport holds parsed game metadata and outcome from GET /game/export/{id}.
type GameExport struct {
	ID             string
	Status         string // created, started, aborted, mate, resign, stalemate, timeout, draw, outoftime, cheat, noStart, unknownFinish, variantEnd
	Winner         string // "white", "black", or ""
	WhiteNick      string
	BlackNick      string
	Rated          bool
	Speed          string
	ClockInitial   int // seconds
	ClockIncrement int // seconds
	Opening        string
	MovesCount     int // full moves
	CreatedAt      time.Time
	LastMoveAt     time.Time
}

// IsFinished returns true when the game is no longer in progress.
func (g *GameExport) IsFinished() bool {
	switch g.Status {
	case "", "created", "started":
		return false
	default:
		return true
	}
}

// IsAborted returns true when the game ended without a valid chess result.
func (g *GameExport) IsAborted() bool {
	switch g.Status {
	case "aborted", "noStart":
		return true
	default:
		return false
	}
}

// DomainResult maps Lichess status + winner into "white", "black", "draw", or "".
func (g *GameExport) DomainResult() string {
	if !g.IsFinished() || g.IsAborted() {
		return ""
	}
	switch g.Winner {
	case "white":
		return "white"
	case "black":
		return "black"
	}
	switch g.Status {
	case "draw", "stalemate", "outoftime", "timeout":
		// Lichess leaves winner empty on draw by agreement, stalemate, or insufficient material timeout.
		return "draw"
	default:
		return ""
	}
}

// TimeControlCode formats the clock as "M+I" or "unlimited".
func (g *GameExport) TimeControlCode() string {
	if g.ClockInitial <= 0 {
		return "unlimited"
	}
	return fmt.Sprintf("%d+%d", g.ClockInitial/60, g.ClockIncrement)
}

// GetGame fetches a game's state from Lichess.
// Note: an open challenge that hasn't started yet returns 404 (ErrGameNotFound).
func (c *Client) GetGame(ctx context.Context, gameID string) (*GameExport, error) {
	gameID = ParseGameID(gameID)
	if gameID == "" {
		return nil, ErrGameNotFound
	}
	u := fmt.Sprintf("%s/game/export/%s?opening=true&moves=true&pgnInJson=false", c.base(), url.PathEscape(gameID))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	c.addAuth(req)

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusNotFound:
		return nil, ErrGameNotFound
	case http.StatusTooManyRequests:
		return nil, ErrRateLimited
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("lichess game export status %d", resp.StatusCode)
	}

	var raw struct {
		ID         string `json:"id"`
		Rated      bool   `json:"rated"`
		Speed      string `json:"speed"`
		Status     string `json:"status"`
		Winner     string `json:"winner"`
		CreatedAt  int64  `json:"createdAt"`
		LastMoveAt int64  `json:"lastMoveAt"`
		Moves      string `json:"moves"`
		Opening    *struct {
			Name string `json:"name"`
		} `json:"opening"`
		Clock *struct {
			Initial   int `json:"initial"`
			Increment int `json:"increment"`
		} `json:"clock"`
		Players struct {
			White struct {
				User *struct {
					Name string `json:"name"`
					ID   string `json:"id"`
				} `json:"user"`
			} `json:"white"`
			Black struct {
				User *struct {
					Name string `json:"name"`
					ID   string `json:"id"`
				} `json:"user"`
			} `json:"black"`
		} `json:"players"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, err
	}

	out := &GameExport{
		ID:     raw.ID,
		Status: raw.Status,
		Winner: raw.Winner,
		Rated:  raw.Rated,
		Speed:  raw.Speed,
	}
	if out.ID == "" {
		out.ID = gameID
	}
	if raw.CreatedAt > 0 {
		out.CreatedAt = time.UnixMilli(raw.CreatedAt).UTC()
	}
	if raw.LastMoveAt > 0 {
		out.LastMoveAt = time.UnixMilli(raw.LastMoveAt).UTC()
	}
	if raw.Opening != nil {
		out.Opening = raw.Opening.Name
	}
	if raw.Clock != nil {
		out.ClockInitial = raw.Clock.Initial
		out.ClockIncrement = raw.Clock.Increment
	}
	if raw.Players.White.User != nil {
		out.WhiteNick = raw.Players.White.User.Name
		if out.WhiteNick == "" {
			out.WhiteNick = raw.Players.White.User.ID
		}
	}
	if raw.Players.Black.User != nil {
		out.BlackNick = raw.Players.Black.User.Name
		if out.BlackNick == "" {
			out.BlackNick = raw.Players.Black.User.ID
		}
	}
	if plies := len(strings.Fields(raw.Moves)); plies > 0 {
		out.MovesCount = (plies + 1) / 2
	}
	return out, nil
}

func (c *Client) addAuth(req *http.Request) {
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
}

var (
	gameURLRe = regexp.MustCompile(`(?i)lichess\.org/(?:game/export/)?([a-z0-9]{8})(?:[a-z0-9]{4})?(?:[/?#]|$)`)
	rawIDRe   = regexp.MustCompile(`^[a-zA-Z0-9]{8}([a-zA-Z0-9]{4})?$`)
)

// ParseGameID extracts the 8-character Lichess game ID from a URL or raw ID.
// Handles 12-character player-specific IDs (e.g. "abcd1234efgh") by taking the first 8 chars.
func ParseGameID(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if m := gameURLRe.FindStringSubmatch(s); len(m) == 2 {
		return m[1]
	}
	if rawIDRe.MatchString(s) {
		return s[:8]
	}
	return ""
}
