package screens

import (
	"errors"
	"net/http"

	"github.com/rivo/tview"

	"mangahub/internal/tui/api"
	"mangahub/internal/tui/session"
)

const (
	PageLogin         = "login"
	PageBrowser       = "browser"
	PageDetails       = "details"
	PageCreateManga   = "createmanga"
	PageLibrary       = "library"
	PageChat          = "chat"
	PageStatus        = "status"
	PageNotifications = "notifications"
)

// Deps bundles shared dependencies and navigation callbacks passed to every screen.
type Deps struct {
	App         *tview.Application
	Session     *session.Session
	Client      *api.Client
	SetStatus   func(msg string)
	ShowPage    func(name string)
	OpenDetails func(mangaID string)
	OnLogin     func()
	OnLogout    func()
}

func IsUnauthorized(err error) bool {
	var ae *api.APIError
	return errors.As(err, &ae) && ae.Status == http.StatusUnauthorized
}
