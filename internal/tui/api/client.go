package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"mangahub/internal/tui/session"
)

type Manga struct {
	ID            string   `json:"id"`
	Title         string   `json:"title"`
	Author        string   `json:"author"`
	Genres        []string `json:"genres"`
	Status        string   `json:"status"`
	TotalChapters int32    `json:"total_chapters"`
	Description   string   `json:"description"`
}

type LibraryEntry struct {
	UserID         int64     `json:"user_id"`
	MangaID        string    `json:"manga_id"`
	Status         string    `json:"status"`
	CurrentChapter int       `json:"current_chapter"`
	UpdatedAt      time.Time `json:"updated_at"`
	Version        int       `json:"version"`
}

// APIError carries the backend's HTTP status and {"error": "..."} message.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("%d: %s", e.Status, e.Message)
	}
	return fmt.Sprintf("HTTP %d", e.Status)
}

// FriendlyError converts API and network errors into concise status bar messages.
func FriendlyError(err error) string {
	if err == nil {
		return ""
	}
	var ae *APIError
	if errors.As(err, &ae) {
		switch ae.Status {
		case http.StatusBadRequest:
			if ae.Message != "" {
				return "Invalid input: " + ae.Message
			}
			return "Invalid input"
		case http.StatusUnauthorized:
			if ae.Message != "" {
				return "Unauthorized: " + ae.Message
			}
			return "Please log in again"
		case http.StatusForbidden:
			return "Admin access required"
		case http.StatusNotFound:
			if ae.Message != "" {
				return "Not found: " + ae.Message
			}
			return "Not found"
		case http.StatusConflict:
			if ae.Message != "" {
				return "Conflict: " + ae.Message
			}
			return "Already exists"
		case http.StatusServiceUnavailable:
			return "Catalog service unavailable"
		default:
			if ae.Message != "" {
				return ae.Message
			}
			return fmt.Sprintf("Server error (%d)", ae.Status)
		}
	}
	return err.Error()
}

type Client struct {
	s    *session.Session
	http *http.Client
}

func New(s *session.Session) *Client {
	return &Client{
		s:    s,
		http: &http.Client{Timeout: 5 * time.Second},
	}
}

func (c *Client) do(method, path string, body, out any) error {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(b)
	}

	req, err := http.NewRequest(method, c.s.GetBaseURL()+path, rdr)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if tok := c.s.GetToken(); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("backend unreachable: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&e)
		return &APIError{Status: resp.StatusCode, Message: strings.TrimSpace(e.Error)}
	}

	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			return fmt.Errorf("invalid response from backend: %w", err)
		}
	}
	return nil
}

func (c *Client) Health() (string, error) {
	var out struct {
		Status string `json:"status"`
	}
	if err := c.do(http.MethodGet, "/api/health", nil, &out); err != nil {
		return "", err
	}
	return out.Status, nil
}

func (c *Client) Register(username, password string) error {
	return c.do(http.MethodPost, "/api/auth/register", map[string]string{
		"username": strings.TrimSpace(username),
		"password": password,
	}, nil)
}

func (c *Client) Login(username, password string) error {
	username = strings.TrimSpace(username)
	var out struct {
		Token string `json:"token"`
	}
	err := c.do(http.MethodPost, "/api/auth/login", map[string]string{
		"username": username,
		"password": password,
	}, &out)
	if err != nil {
		return err
	}
	c.s.SetAuth(out.Token, username)
	return nil
}

func (c *Client) Search(query string) ([]Manga, error) {
	var out struct {
		Items []Manga `json:"items"`
	}
	path := "/api/manga?q=" + url.QueryEscape(strings.TrimSpace(query))
	if err := c.do(http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

func (c *Client) GetManga(id string) (*Manga, error) {
	var out Manga
	if err := c.do(http.MethodGet, "/api/manga/"+url.PathEscape(id), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) Library() ([]LibraryEntry, error) {
	var out struct {
		Items []LibraryEntry `json:"items"`
	}
	if err := c.do(http.MethodGet, "/api/library", nil, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

func (c *Client) AddToLibrary(mangaID, status string) (*LibraryEntry, error) {
	var out LibraryEntry
	err := c.do(http.MethodPost, "/api/library", map[string]string{
		"manga_id": mangaID,
		"status":   status,
	}, &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) UpdateProgress(mangaID string, chapter int) (*LibraryEntry, error) {
	var out LibraryEntry
	err := c.do(http.MethodPut, "/api/library/"+url.PathEscape(mangaID)+"/progress", map[string]int{
		"chapter": chapter,
	}, &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

type CreateMangaRequest struct {
	ID            string   `json:"id"`
	Title         string   `json:"title"`
	Author        string   `json:"author"`
	Genres        []string `json:"genres"`
	Status        string   `json:"status"`
	TotalChapters int32    `json:"total_chapters"`
	Description   string   `json:"description"`
}

func (c *Client) AdminRelease(mangaID string, totalChapters int32) (*Manga, error) {
	var out Manga
	err := c.do(http.MethodPost, "/api/admin/manga/"+url.PathEscape(mangaID)+"/release", map[string]int32{
		"total_chapters": totalChapters,
	}, &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) AdminCreateManga(req CreateMangaRequest) (*Manga, error) {
	var out Manga
	if err := c.do(http.MethodPost, "/api/admin/createmanga", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
