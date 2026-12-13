package session

import (
	"strings"
	"sync"
)

// Session holds the shared TUI connection and auth state.
type Session struct {
	mu       sync.RWMutex
	BaseURL  string
	Token    string
	Username string
}

func New(baseURL string) *Session {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		baseURL = "http://localhost:8080"
	}
	return &Session{BaseURL: baseURL}
}

func (s *Session) GetBaseURL() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.BaseURL
}

func (s *Session) GetToken() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.Token
}

func (s *Session) GetUsername() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.Username
}

func (s *Session) SetAuth(token, username string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Token = token
	s.Username = username
}

func (s *Session) Clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Token = ""
	s.Username = ""
}

func (s *Session) IsLoggedIn() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.Token != ""
}

func (s *Session) IsAdmin() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.Username == "admin"
}
