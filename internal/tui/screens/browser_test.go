package screens

import (
	"testing"

	"github.com/rivo/tview"

	"mangahub/internal/tui/api"
	"mangahub/internal/tui/session"
)

func TestBrowserCreateButtonAdminOnly(t *testing.T) {
	sess := session.New("http://127.0.0.1:0")
	app := tview.NewApplication()
	deps := Deps{
		App:       app,
		Session:   sess,
		Client:    api.New(sess),
		SetStatus: func(string) {},
		ShowPage:  func(string) {},
	}

	b := NewBrowser(deps)
	if b.HasCreateButton() {
		t.Fatalf("expected Create Manga button to be hidden before login")
	}

	sess.SetAuth("tok", "alice")
	b.refreshSearchBar()
	if b.HasCreateButton() {
		t.Fatalf("expected Create Manga button to be hidden for non-admin user")
	}

	sess.SetAuth("tok", "admin")
	b.refreshSearchBar()
	if !b.HasCreateButton() {
		t.Fatalf("expected Create Manga button to be shown for admin user")
	}

	sess.Clear()
	b.refreshSearchBar()
	if b.HasCreateButton() {
		t.Fatalf("expected Create Manga button to be hidden after logout")
	}
}
