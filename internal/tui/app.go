package tui

import (
	"fmt"
	"strings"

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
	udpAddr     string
	tcpAddr     string
	notifier    *api.Notifier
	progress    *api.ProgressSync
	currentPage string

	login         *screens.LoginScreen
	browser       *screens.BrowserScreen
	details       *screens.DetailsScreen
	createManga   *screens.CreateMangaScreen
	library       *screens.LibraryScreen
	chat          *screens.ChatScreen
	status        *screens.StatusScreen
	notifications *screens.Notifications
}

func normalizeClientAddr(addr, fallback string) string {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return fallback
	}
	if strings.HasPrefix(addr, ":") {
		return "127.0.0.1" + addr
	}
	return addr
}

func NewApp(sess *session.Session, client *api.Client, addrs ...string) *App {
	udpAddr := "127.0.0.1:9091"
	if len(addrs) > 0 {
		udpAddr = normalizeClientAddr(addrs[0], udpAddr)
	}
	tcpAddr := "127.0.0.1:9090"
	if len(addrs) > 1 {
		tcpAddr = normalizeClientAddr(addrs[1], tcpAddr)
	}

	a := &App{
		app:           tview.NewApplication(),
		pages:         tview.NewPages(),
		headerBar:     tview.NewTextView().SetDynamicColors(true),
		statusBar:     tview.NewTextView().SetDynamicColors(true),
		session:       sess,
		client:        client,
		udpAddr:       udpAddr,
		tcpAddr:       tcpAddr,
		currentPage:   screens.PageLogin,
		notifications: screens.NewNotifications(),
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
			a.unsubscribeNotifications()
			a.unsubscribeProgress()
			a.app.Stop()
		case screens.PageBrowser, screens.PageLibrary, screens.PageChat, screens.PageStatus, screens.PageNotifications:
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
	a.createManga = screens.NewCreateManga(deps)
	a.library = screens.NewLibrary(deps)
	a.chat = screens.NewChat(deps)
	a.status = screens.NewStatus(deps)

	a.pages.AddPage(screens.PageLogin, a.login.Root, true, true)
	a.pages.AddPage(screens.PageBrowser, a.browser.Root, true, false)
	a.pages.AddPage(screens.PageDetails, a.details.Root, true, false)
	a.pages.AddPage(screens.PageCreateManga, a.createManga.Root, true, false)
	a.pages.AddPage(screens.PageLibrary, a.library.Root, true, false)
	a.pages.AddPage(screens.PageChat, a.chat.Root, true, false)
	a.pages.AddPage(screens.PageStatus, a.status.Root, true, false)
	a.pages.AddPage(screens.PageNotifications, a.notifications.Root, true, false)
	a.notifications.SetToggleHandler(a.toggleNotifications)

	root := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(a.headerBar, 1, 0, false).
		AddItem(a.pages, 0, 1, true).
		AddItem(a.statusBar, 1, 0, false)

	a.app.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyCtrlQ {
			a.chat.Disconnect()
			a.unsubscribeNotifications()
			a.unsubscribeProgress()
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
		case tcell.KeyF5:
			a.ShowPage(screens.PageNotifications)
			return nil
		}
		return event
	})

	a.app.SetRoot(root, true).EnableMouse(true)
	return a
}

func (a *App) Run() error {
	defer a.chat.Disconnect()
	defer a.unsubscribeNotifications()
	defer a.unsubscribeProgress()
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
	if name == screens.PageNotifications {
		a.notifications.ClearUnread()
	}
	a.pages.SwitchToPage(name)
	a.updateHeader()

	switch name {
	case screens.PageLogin:
		a.login.Focus()
	case screens.PageBrowser:
		a.browser.Load()
	case screens.PageDetails:
		a.details.Focus()
	case screens.PageCreateManga:
		a.createManga.Reset()
		a.createManga.Focus()
	case screens.PageLibrary:
		a.library.Load()
	case screens.PageChat:
		a.chat.Enter()
	case screens.PageStatus:
		a.status.Refresh()
		a.status.Focus()
	case screens.PageNotifications:
		a.notifications.Focus(a.app)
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
	a.notifications.SetSubscribed(false)
	a.subscribeProgress()
	a.updateHeader()
	a.ShowPage(screens.PageBrowser)
}

func (a *App) onLogout() {
	a.chat.Disconnect()
	a.unsubscribeNotifications()
	a.unsubscribeProgress()
	a.notifications.Reset()
	a.session.Clear()
	a.updateHeader()
	a.currentPage = screens.PageLogin
	a.pages.SwitchToPage(screens.PageLogin)
	a.login.Focus()
}

func (a *App) toggleNotifications() {
	if a.notifier != nil {
		a.unsubscribeNotifications()
		a.notifications.SetSubscribed(false)
		a.SetStatus("[yellow]Unsubscribed from UDP chapter alerts[-]")
		return
	}
	a.subscribeNotifications()
}

func (a *App) subscribeNotifications() {
	a.unsubscribeNotifications()
	n, err := api.SubscribeUDP(a.session, a.udpAddr, a.handleChapterNotice)
	if err != nil {
		a.notifications.SetSubscribed(false)
		a.SetStatus("[yellow]UDP notifications unavailable: " + err.Error() + "[-]")
		return
	}
	a.notifier = n
	a.notifications.SetSubscribed(true)
	a.SetStatus("[green]Subscribed to UDP chapter alerts[-]")
}

func (a *App) unsubscribeNotifications() {
	if a.notifier != nil {
		a.notifier.Close()
		a.notifier = nil
	}
}

func (a *App) subscribeProgress() {
	a.unsubscribeProgress()
	ps, err := api.SubscribeTCP(a.session, a.tcpAddr, a.handleProgressUpdate, func(err error) {
		a.app.QueueUpdateDraw(func() {
			a.progress = nil
			a.SetStatus("[yellow]TCP progress sync disconnected[-]")
		})
	})
	if err != nil {
		a.SetStatus("[yellow]TCP progress sync unavailable: " + err.Error() + "[-]")
		return
	}
	a.progress = ps
}

func (a *App) unsubscribeProgress() {
	if a.progress != nil {
		a.progress.Close()
		a.progress = nil
	}
}

func (a *App) handleProgressUpdate(mangaID string, chapter, version int) {
	a.app.QueueUpdateDraw(func() {
		a.library.ApplyProgressUpdate(mangaID, chapter, version)
		a.SetStatus(fmt.Sprintf("[aqua]TCP sync:[-] %s → Ch. %d (v%d)", tview.Escape(mangaID), chapter, version))
	})
}

func (a *App) handleChapterNotice(mangaID string, chapter int) {
	a.app.QueueUpdateDraw(func() {
		escapedID := tview.Escape(mangaID)
		a.notifications.Add(fmt.Sprintf(
			"[yellow]New chapter released:[-] [aqua]%s[-] — Chapter [green::b]%d[::-]",
			escapedID, chapter,
		))
		if a.currentPage == screens.PageNotifications {
			a.notifications.ClearUnread()
		}
		a.updateHeader()
		a.SetStatus(fmt.Sprintf(
			"[yellow::b]New chapter![::-] %s — Ch. %d [gray](F5 for Alerts)[-]",
			escapedID, chapter,
		))
	})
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

	alertsLabel := "Alerts"
	if unread := a.notifications.Unread(); unread > 0 {
		alertsLabel = fmt.Sprintf("Alerts [red::b](%d)[::-]", unread)
	}

	a.headerBar.SetText(fmt.Sprintf(
		` [white::b]MangaHub[::-] %s %s %s %s %s | [aqua]%s[-] | ["quit"][yellow]Ctrl+Q[-] Quit[""]`,
		nav(screens.PageBrowser, "F1", "Browser"),
		nav(screens.PageLibrary, "F2", "Library"),
		nav(screens.PageChat, "F3", "Chat"),
		nav(screens.PageStatus, "F4", "Status"),
		nav(screens.PageNotifications, "F5", alertsLabel),
		tview.Escape(user),
	))
}
