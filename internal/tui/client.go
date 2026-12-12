package tui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"mangahub/internal/backend/model"
)

// APIClient wraps HTTP JSON calls to the MangaHub Gin backend.
type APIClient struct {
	baseURL string
	http    *http.Client
	token   string
}

func NewAPIClient(baseURL string) *APIClient {
	baseURL = strings.TrimRight(baseURL, "/")
	if !strings.HasPrefix(baseURL, "http://") && !strings.HasPrefix(baseURL, "https://") {
		baseURL = "http://" + baseURL
	}
	return &APIClient{
		baseURL: baseURL,
		http:    &http.Client{Timeout: 8 * time.Second},
	}
}

func (c *APIClient) BaseURL() string { return c.baseURL }
func (c *APIClient) Token() string   { return c.token }

func (c *APIClient) WSURL(room string) string {
	wsBase := strings.Replace(c.baseURL, "https://", "wss://", 1)
	wsBase = strings.Replace(wsBase, "http://", "ws://", 1)
	return fmt.Sprintf("%s/ws?room=%s", wsBase, url.QueryEscape(room))
}

func (c *APIClient) Register(username, password string) error {
	body := map[string]string{"username": username, "password": password}
	return c.doJSON(http.MethodPost, "/api/auth/register", body, nil)
}

func (c *APIClient) Login(username, password string) (string, error) {
	body := map[string]string{"username": username, "password": password}
	var resp struct {
		Token string `json:"token"`
	}
	if err := c.doJSON(http.MethodPost, "/api/auth/login", body, &resp); err != nil {
		return "", err
	}
	c.token = resp.Token
	return resp.Token, nil
}

func (c *APIClient) SearchManga(query string) ([]model.Manga, error) {
	path := "/api/manga?q=" + url.QueryEscape(query)
	var resp struct {
		Items []model.Manga `json:"items"`
	}
	if err := c.doJSON(http.MethodGet, path, nil, &resp); err != nil {
		return nil, err
	}
	return resp.Items, nil
}

func (c *APIClient) GetManga(id string) (*model.Manga, error) {
	var m model.Manga
	if err := c.doJSON(http.MethodGet, "/api/manga/"+url.PathEscape(id), nil, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

func (c *APIClient) ListLibrary() ([]model.LibraryEntry, error) {
	var resp struct {
		Items []model.LibraryEntry `json:"items"`
	}
	if err := c.doJSON(http.MethodGet, "/api/library", nil, &resp); err != nil {
		return nil, err
	}
	return resp.Items, nil
}

func (c *APIClient) AddToLibrary(mangaID, status string) (*model.LibraryEntry, error) {
	body := map[string]string{"manga_id": mangaID, "status": status}
	var entry model.LibraryEntry
	if err := c.doJSON(http.MethodPost, "/api/library", body, &entry); err != nil {
		return nil, err
	}
	return &entry, nil
}

func (c *APIClient) UpdateProgress(mangaID string, chapter int) (*model.LibraryEntry, error) {
	body := map[string]int{"chapter": chapter}
	var entry model.LibraryEntry
	path := "/api/library/" + url.PathEscape(mangaID) + "/progress"
	if err := c.doJSON(http.MethodPut, path, body, &entry); err != nil {
		return nil, err
	}
	return &entry, nil
}

func (c *APIClient) ReleaseChapter(mangaID string, totalChapters int32) (*model.Manga, error) {
	body := map[string]int32{"total_chapters": totalChapters}
	var m model.Manga
	path := "/api/admin/manga/" + url.PathEscape(mangaID) + "/release"
	if err := c.doJSON(http.MethodPost, path, body, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

func (c *APIClient) Health() error {
	return c.doJSON(http.MethodGet, "/api/health", nil, nil)
}

func (c *APIClient) doJSON(method, path string, reqBody any, out any) error {
	var bodyReader io.Reader
	if reqBody != nil {
		raw, err := json.Marshal(reqBody)
		if err != nil {
			return err
		}
		bodyReader = bytes.NewReader(raw)
	}

	req, err := http.NewRequest(method, c.baseURL+path, bodyReader)
	if err != nil {
		return err
	}
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	rawResp, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}

	if resp.StatusCode >= 400 {
		var errPayload struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(rawResp, &errPayload) == nil && errPayload.Error != "" {
			return fmt.Errorf("HTTP %d: %s", resp.StatusCode, errPayload.Error)
		}
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(rawResp)))
	}

	if out != nil && len(rawResp) > 0 {
		return json.Unmarshal(rawResp, out)
	}
	return nil
}
