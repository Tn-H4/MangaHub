package screens

import (
	"fmt"

	"github.com/rivo/tview"

	"mangahub/internal/tui/api"
)

type StatusScreen struct {
	Root     tview.Primitive
	deps     Deps
	infoView *tview.TextView
	helpView *tview.TextView
	actions  *tview.Form
	health   string
}

func NewStatus(deps Deps) *StatusScreen {
	s := &StatusScreen{
		deps:   deps,
		health: "unknown",
	}

	s.infoView = tview.NewTextView().
		SetDynamicColors(true).
		SetWordWrap(true)
	s.infoView.SetBorder(true).SetTitle(" Session & Backend Status ")

	s.helpView = tview.NewTextView().
		SetDynamicColors(true).
		SetWordWrap(true).
		SetText(
			"[yellow::b]Global Navigation[::-]\n" +
				"  [aqua]F1[-]       Manga Browser (search catalog)\n" +
				"  [aqua]F2[-]       My Library (track reading progress)\n" +
				"  [aqua]F3[-]       Live Chat (WebSocket rooms)\n" +
				"  [aqua]F4[-]       Status & Help\n" +
				"  [aqua]F5[-]       Alerts (live chapter release notifications)\n" +
				"  [aqua]Ctrl+Q[-]   Quit application\n\n" +
				"[yellow::b]Screen Shortcuts[::-]\n" +
				"  [aqua]Browser:[-] Enter opens details, / focuses search, Tab switches focus, r refreshes\n" +
				"  [aqua]Details:[-] Esc returns to Browser; username \"admin\" can release chapters\n" +
				"  [aqua]Library:[-] Enter edits selected chapter, r refreshes, Tab switches to form\n" +
				"  [aqua]Chat:[-]    Enter sends message, Tab switches between Room and Message input",
		)
	s.helpView.SetBorder(true).SetTitle(" Keybindings & Help ")

	s.actions = tview.NewForm().
		AddButton("Check Health", s.CheckHealth).
		AddButton("Logout", func() {
			s.deps.OnLogout()
			s.deps.SetStatus("[yellow]Logged out[-]")
		}).
		AddButton("Quit", func() {
			s.deps.App.Stop()
		})
	s.actions.SetBorder(true).SetTitle(" Actions ")

	s.Root = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(s.infoView, 8, 0, false).
		AddItem(s.helpView, 0, 1, false).
		AddItem(s.actions, 5, 0, true)

	return s
}

func (s *StatusScreen) Focus() {
	s.deps.App.SetFocus(s.actions)
}

func (s *StatusScreen) Refresh() {
	s.renderInfo()
	s.CheckHealth()
}

func (s *StatusScreen) CheckHealth() {
	s.deps.SetStatus("[yellow]Checking backend health...[-]")
	go func() {
		status, err := s.deps.Client.Health()
		s.deps.App.QueueUpdateDraw(func() {
			if err != nil {
				s.health = "[red]" + api.FriendlyError(err) + "[-]"
				s.renderInfo()
				s.deps.SetStatus("[red]" + api.FriendlyError(err) + "[-]")
				return
			}
			s.health = "[green]" + status + "[-]"
			s.renderInfo()
			s.deps.SetStatus("[green]Backend health: " + status + "[-]")
		})
	}()
}

func (s *StatusScreen) renderInfo() {
	user := s.deps.Session.GetUsername()
	if user == "" {
		user = "(not logged in)"
	}
	role := "user"
	if s.deps.Session.IsAdmin() {
		role = "admin"
	}
	s.infoView.SetText(fmt.Sprintf(
		"[aqua]Backend URL:[-]    %s\n"+
			"[aqua]Logged in as:[-]   %s\n"+
			"[aqua]Role:[-]           %s\n"+
			"[aqua]Backend Health:[-] %s",
		s.deps.Session.GetBaseURL(), user, role, s.health,
	))
}
