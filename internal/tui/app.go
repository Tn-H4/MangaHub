package tui

import (
	"fmt"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"mangahub/internal/tui/api"
	"mangahub/internal/tui/screens"
	"mangahub/internal/tui/session"
)

type App struct {
	app         *tview.Application
	pages       *tview.Pages
	headerBar   *tview.TextView
	statusBar   *tview.TextView
	session     *session.Session
	client      *api.Client
	currentPage string

	login   *screens.LoginScreen
	browser *screens.BrowserScreen
	details *screens.DetailsScreen
	library *screens.LibraryScreen
	chat    *screens.ChatScreen
	status  *screens.StatusScreen
}

func NewApp(sess *session.Session, client *api.Client) *App {
	a := &App{
		app:         tview.NewApplication(),
		pages:       tview.NewPages(),
		headerBar:   tview.NewTextView().SetDynamicColors(true),
		statusBar:   tview.NewTextView().SetDynamicColors(true),
		session:     sess,
		client:      client,
		currentPage: screens.PageLogin,
	}

	a.headerBar.SetRegions(true).SetBackgroundColor(tcell.ColorDarkBlue)
	a.headerBar.SetHighlightedFunc(func(added, removed, remaining []string) {
		if len(added) == 0 {
			return
		}
		target := added[0]
		a.headerBar.Highlight()
		switch target {
		case "quit":
			a.chat.Disconnect()
			a.app.Stop()
		case screens.PageBrowser, screens.PageLibrary, screens.PageChat, screens.PageStatus:
			if a.session.IsLoggedIn() {
				a.ShowPage(target)
			}
		}
	})
	a.statusBar.SetBackgroundColor(tcell.ColorDarkSlateGray)
	a.updateHeader()
	a.SetStatus("Ready — sign in to connect to " + sess.GetBaseURL())

	deps := screens.Deps{
		App:         a.app,
		Session:     sess,
		Client:      client,
		SetStatus:   a.SetStatus,
		ShowPage:    a.ShowPage,
		OpenDetails: a.OpenDetails,
		OnLogin:     a.onLogin,
		OnLogout:    a.onLogout,
	}

	a.login = screens.NewLogin(deps)
	a.browser = screens.NewBrowser(deps)
	a.details = screens.NewDetails(deps)
	a.library = screens.NewLibrary(deps)
	a.chat = screens.NewChat(deps)
	a.status = screens.NewStatus(deps)

	a.pages.AddPage(screens.PageLogin, a.login.Root, true, true)
	a.pages.AddPage(screens.PageBrowser, a.browser.Root, true, false)
	a.pages.AddPage(screens.PageDetails, a.details.Root, true, false)
	a.pages.AddPage(screens.PageLibrary, a.library.Root, true, false)
	a.pages.AddPage(screens.PageChat, a.chat.Root, true, false)
	a.pages.AddPage(screens.PageStatus, a.status.Root, true, false)

	root := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(a.headerBar, 1, 0, false).
		AddItem(a.pages, 0, 1, true).
		AddItem(a.statusBar, 1, 0, false)

	a.app.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyCtrlQ {
			a.chat.Disconnect()
			a.app.Stop()
			return nil
		}
		if !a.session.IsLoggedIn() {
			return event
		}
		switch event.Key() {
		case tcell.KeyF1:
			a.ShowPage(screens.PageBrowser)
			return nil
		case tcell.KeyF2:
			a.ShowPage(screens.PageLibrary)
			return nil
		case tcell.KeyF3:
			a.ShowPage(screens.PageChat)
			return nil
		case tcell.KeyF4:
			a.ShowPage(screens.PageStatus)
			return nil
		}
		return event
	})

	a.app.SetRoot(root, true).EnableMouse(true)
	return a
}

func (a *App) Run() error {
	defer a.chat.Disconnect()
	return a.app.Run()
}

func (a *App) SetStatus(msg string) {
	a.statusBar.SetText(" " + msg)
}

func (a *App) ShowPage(name string) {
	if a.currentPage == screens.PageChat && name != screens.PageChat {
		a.chat.Disconnect()
	}

	a.currentPage = name
	a.pages.SwitchToPage(name)
	a.updateHeader()

	switch name {
	case screens.PageLogin:
		a.login.Focus()
	case screens.PageBrowser:
		a.browser.Load()
	case screens.PageDetails:
		a.details.Focus()
	case screens.PageLibrary:
		a.library.Load()
	case screens.PageChat:
		a.chat.Enter()
	case screens.PageStatus:
		a.status.Refresh()
		a.status.Focus()
	}
}

func (a *App) OpenDetails(mangaID string) {
	if a.currentPage == screens.PageChat {
		a.chat.Disconnect()
	}
	a.currentPage = screens.PageDetails
	a.pages.SwitchToPage(screens.PageDetails)
	a.updateHeader()
	a.details.LoadManga(mangaID)
	a.details.Focus()
}

func (a *App) onLogin() {
	a.updateHeader()
	a.ShowPage(screens.PageBrowser)
}

func (a *App) onLogout() {
	a.chat.Disconnect()
	a.session.Clear()
	a.updateHeader()
	a.currentPage = screens.PageLogin
	a.pages.SwitchToPage(screens.PageLogin)
	a.login.Focus()
}

func (a *App) updateHeader() {
	if !a.session.IsLoggedIn() {
		a.headerBar.SetText(` [white::b]MangaHub TUI[::-]  |  [gray]Sign in to browse manga, track library, and chat[-]  |  ["quit"][yellow]Ctrl+Q[-] Quit[""]`)
		return
	}

	user := a.session.GetUsername()
	if a.session.IsAdmin() {
		user += " (admin)"
	}

	nav := func(page, key, label string) string {
		if a.currentPage == page {
			return fmt.Sprintf(`["%s"][black:yellow] %s %s [-:-][""]`, page, key, label)
		}
		return fmt.Sprintf(`["%s"] [yellow]%s[-] %s [""]`, page, key, label)
	}

	a.headerBar.SetText(fmt.Sprintf(
		` [white::b]MangaHub[::-] %s %s %s %s | [aqua]%s[-] | ["quit"][yellow]Ctrl+Q[-] Quit[""]`,
		nav(screens.PageBrowser, "F1", "Browser"),
		nav(screens.PageLibrary, "F2", "Library"),
		nav(screens.PageChat, "F3", "Chat"),
		nav(screens.PageStatus, "F4", "Status"),
		tview.Escape(user),
	))
}
