package tui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"mangahub/internal/backend/model"
)

type App struct {
	tv      *tview.Application
	root    *tview.Pages
	tabs    *tview.Pages
	header  *tview.TextView
	status  *tview.TextView
	api     *APIClient
	tcpAddr string
	udpAddr string

	username string
	tcp      *TCPClient
	udp      *UDPClient
	ws       *WSClient

	tcpConnected  bool
	udpSubscribed bool
	wsRoom        string

	// Browser widgets/state
	mangaResults []model.Manga
	selectedID   string
	mangaList    *tview.List
	mangaDetail  *tview.TextView

	// Library widgets/state
	library      []model.LibraryEntry
	libList      *tview.List
	libMangaIn   *tview.InputField
	libChapterIn *tview.InputField

	// Chat widgets
	chatRoomIn *tview.InputField
	chatLog    *tview.TextView
	chatMsgIn  *tview.InputField

	// Notifications widgets
	notifLog *tview.TextView

	// Status/Help widget
	infoView *tview.TextView
}

func NewApp(httpURL, tcpAddr, udpAddr string) *App {
	a := &App{
		tv:      tview.NewApplication(),
		root:    tview.NewPages(),
		tabs:    tview.NewPages(),
		api:     NewAPIClient(httpURL),
		tcpAddr: tcpAddr,
		udpAddr: udpAddr,
	}
	a.buildUI()
	return a
}

func (a *App) Run() error {
	defer a.cleanup()
	return a.tv.SetRoot(a.root, true).EnableMouse(true).Run()
}

func (a *App) cleanup() {
	if a.tcp != nil {
		a.tcp.Close()
	}
	if a.udp != nil {
		_ = a.udp.Unsubscribe()
		a.udp.Close()
	}
	if a.ws != nil {
		a.ws.Close()
	}
}

func (a *App) setStatus(msg string) {
	a.status.SetText(fmt.Sprintf(" [%s] %s", time.Now().Format("15:04:05"), msg))
}

func (a *App) updateHeader(active string) {
	nav := []struct {
		key, name, label string
	}{
		{"F1", "browser", "Browser"},
		{"F2", "library", "My Library"},
		{"F3", "chat", "Discussion"},
		{"F4", "notif", "Notifications"},
		{"F5", "help", "Status/Help"},
	}
	var parts []string
	for _, item := range nav {
		if item.name == active {
			parts = append(parts, fmt.Sprintf("[black:yellow] %s:%s [-:-]", item.key, item.label))
		} else {
			parts = append(parts, fmt.Sprintf("[yellow]%s[-]:%s", item.key, item.label))
		}
	}
	userBadge := "[gray]not logged in[-]"
	if a.username != "" {
		userBadge = fmt.Sprintf("[green]%s[-]", a.username)
	}
	a.header.SetText(fmt.Sprintf(" MangaHub (%s) | %s | [red]Ctrl+Q[-]:Quit", userBadge, strings.Join(parts, "  ")))
}

func (a *App) buildUI() {
	a.header = tview.NewTextView().SetDynamicColors(true)
	a.status = tview.NewTextView().SetDynamicColors(true)
	a.setStatus("Please log in or register.")

	loginPage := a.buildLoginPage()
	a.root.AddPage("login", loginPage, true, true)

	a.tabs.AddPage("browser", a.buildBrowserPage(), true, true)
	a.tabs.AddPage("library", a.buildLibraryPage(), true, false)
	a.tabs.AddPage("chat", a.buildChatPage(), true, false)
	a.tabs.AddPage("notif", a.buildNotifPage(), true, false)
	a.tabs.AddPage("help", a.buildHelpPage(), true, false)

	mainLayout := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(a.header, 1, 0, false).
		AddItem(a.tabs, 0, 1, true).
		AddItem(a.status, 1, 0, false)
	a.root.AddPage("main", mainLayout, true, false)

	a.tv.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyCtrlQ {
			a.tv.Stop()
			return nil
		}
		if a.username == "" {
			return event
		}
		switch event.Key() {
		case tcell.KeyF1:
			a.switchTab("browser")
			return nil
		case tcell.KeyF2:
			a.switchTab("library")
			a.refreshLibraryAsync()
			return nil
		case tcell.KeyF3:
			a.switchTab("chat")
			return nil
		case tcell.KeyF4:
			a.switchTab("notif")
			return nil
		case tcell.KeyF5:
			a.refreshInfoView()
			a.switchTab("help")
			return nil
		}
		return event
	})
}

func (a *App) switchTab(name string) {
	a.tabs.SwitchToPage(name)
	a.updateHeader(name)
}

func (a *App) buildLoginPage() tview.Primitive {
	msgView := tview.NewTextView().SetDynamicColors(true).SetText("Enter credentials to connect to " + a.api.BaseURL())
	form := tview.NewForm()

	form.AddInputField("Username", "", 28, nil, nil)
	form.AddPasswordField("Password", "", 28, '*', nil)
	userField := form.GetFormItem(0).(*tview.InputField)
	pwField := form.GetFormItem(1).(*tview.InputField)

	form.AddButton("Login", func() {
		u := strings.TrimSpace(userField.GetText())
		p := pwField.GetText()
		msgView.SetText("[yellow]Logging in...[-]")
		go func() {
			_, err := a.api.Login(u, p)
			a.tv.QueueUpdateDraw(func() {
				if err != nil {
					msgView.SetText("[red]" + tview.Escape(err.Error()) + "[-]")
					return
				}
				a.onLoggedIn(u)
			})
		}()
	})

	form.AddButton("Register", func() {
		u := strings.TrimSpace(userField.GetText())
		p := pwField.GetText()
		msgView.SetText("[yellow]Registering...[-]")
		go func() {
			err := a.api.Register(u, p)
			a.tv.QueueUpdateDraw(func() {
				if err != nil {
					msgView.SetText("[red]" + tview.Escape(err.Error()) + "[-]")
					return
				}
				msgView.SetText("[green]Registered! Click Login to continue.[-]")
			})
		}()
	})

	form.AddButton("Quit", func() { a.tv.Stop() })
	form.SetBorder(true).SetTitle(" MangaHub — Login / Register ")

	box := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(nil, 0, 1, false).
		AddItem(tview.NewFlex().
			AddItem(nil, 0, 1, false).
			AddItem(tview.NewFlex().SetDirection(tview.FlexRow).
				AddItem(form, 11, 0, true).
				AddItem(msgView, 3, 0, false), 52, 0, true).
			AddItem(nil, 0, 1, false), 14, 0, true).
		AddItem(nil, 0, 1, false)

	return box
}

func (a *App) onLoggedIn(username string) {
	a.username = username
	a.updateHeader("browser")
	a.root.SwitchToPage("main")
	a.setStatus("Logged in as " + username)

	// Connect TCP progress hub
	go func() {
		tc, err := ConnectTCP(a.tcpAddr, a.api.Token(),
			func(ev ProgressEvent) {
				a.tv.QueueUpdateDraw(func() {
					a.applyProgressEvent(ev)
				})
			},
			func(err error) {
				a.tv.QueueUpdateDraw(func() {
					a.tcpConnected = false
					a.setStatus("TCP disconnected")
					a.refreshInfoView()
				})
			},
		)
		a.tv.QueueUpdateDraw(func() {
			if err != nil {
				a.tcpConnected = false
				a.setStatus("TCP connect failed: " + err.Error())
			} else {
				a.tcp = tc
				a.tcpConnected = true
				a.setStatus("Connected to TCP progress hub")
			}
			a.refreshInfoView()
		})
	}()

	// Start UDP listener
	go func() {
		uc, err := StartUDP(a.udpAddr,
			func(ev ChapterEvent) {
				a.tv.QueueUpdateDraw(func() {
					line := fmt.Sprintf("[%s] [yellow]NEW CHAPTER[-] %s -> Chapter %d\n",
						time.Now().Format("15:04:05"), tview.Escape(ev.MangaID), ev.Chapter)
					fmt.Fprint(a.notifLog, line)
					a.setStatus(fmt.Sprintf("UDP alert: %s ch.%d!", ev.MangaID, ev.Chapter))
				})
			},
			func(err error) {
				a.tv.QueueUpdateDraw(func() {
					a.setStatus("UDP error: " + err.Error())
				})
			},
		)
		a.tv.QueueUpdateDraw(func() {
			if err != nil {
				a.setStatus("UDP init failed: " + err.Error())
				return
			}
			a.udp = uc
			a.refreshInfoView()
		})
	}()

	a.searchMangaAsync("")
	a.refreshLibraryAsync()
}

func newButton(label string, onClick func()) *tview.Button {
	return tview.NewButton(label).SetSelectedFunc(onClick)
}

func (a *App) buildBrowserPage() tview.Primitive {
	searchIn := tview.NewInputField().SetLabel("Search: ").SetFieldWidth(30)
	searchIn.SetDoneFunc(func(key tcell.Key) {
		if key == tcell.KeyEnter {
			a.searchMangaAsync(strings.TrimSpace(searchIn.GetText()))
		}
	})

	a.mangaList = tview.NewList().ShowSecondaryText(false)
	a.mangaList.SetBorder(true).SetTitle(" Catalog ")
	a.mangaList.SetChangedFunc(func(idx int, _, _ string, _ rune) {
		if idx >= 0 && idx < len(a.mangaResults) {
			a.selectManga(a.mangaResults[idx].ID)
		}
	})

	a.mangaDetail = tview.NewTextView().SetDynamicColors(true).SetWordWrap(true)
	a.mangaDetail.SetBorder(true).SetTitle(" Manga Details ")

	statusDrop := tview.NewDropDown().
		SetLabel("Status: ").
		SetOptions([]string{"plan-to-read", "reading", "completed"}, nil).
		SetCurrentOption(1)

	addBtn := newButton("Add to Library", func() {
		if a.selectedID == "" {
			a.setStatus("Select a manga first")
			return
		}
		_, chosenStatus := statusDrop.GetCurrentOption()
		id := a.selectedID
		go func() {
			_, err := a.api.AddToLibrary(id, chosenStatus)
			a.tv.QueueUpdateDraw(func() {
				if err != nil {
					a.setStatus("Add failed: " + err.Error())
					return
				}
				a.setStatus(fmt.Sprintf("Added %s (%s) to library", id, chosenStatus))
				a.refreshLibraryAsync()
			})
		}()
	})

	rightPane := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(a.mangaDetail, 0, 1, false).
		AddItem(tview.NewFlex().
			AddItem(statusDrop, 26, 0, true).
			AddItem(addBtn, 18, 0, true), 1, 0, true)

	body := tview.NewFlex().
		AddItem(a.mangaList, 0, 1, true).
		AddItem(rightPane, 0, 2, false)

	return tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(searchIn, 1, 0, true).
		AddItem(body, 0, 1, true)
}

func (a *App) searchMangaAsync(query string) {
	a.setStatus("Searching catalog...")
	go func() {
		items, err := a.api.SearchManga(query)
		a.tv.QueueUpdateDraw(func() {
			if err != nil {
				a.setStatus("Search error: " + err.Error())
				return
			}
			a.mangaResults = items
			a.mangaList.Clear()
			if len(items) == 0 {
				a.selectedID = ""
				a.mangaDetail.SetText("[yellow]No manga found.[-]")
				a.setStatus("0 results")
				return
			}
			for _, m := range items {
				a.mangaList.AddItem(m.Title, "", 0, nil)
			}
			a.selectManga(items[0].ID)
			a.setStatus(fmt.Sprintf("Found %d manga", len(items)))
		})
	}()
}

func (a *App) selectManga(id string) {
	a.selectedID = id
	go func() {
		m, err := a.api.GetManga(id)
		a.tv.QueueUpdateDraw(func() {
			if err != nil {
				a.mangaDetail.SetText("[red]" + tview.Escape(err.Error()) + "[-]")
				return
			}
			text := fmt.Sprintf(
				"[yellow]Title:[-] %s\n[yellow]ID:[-] %s\n[yellow]Author:[-] %s\n[yellow]Genres:[-] %s\n[yellow]Status:[-] %s\n[yellow]Total Chapters:[-] %d\n\n%s",
				tview.Escape(m.Title),
				tview.Escape(m.ID),
				tview.Escape(m.Author),
				tview.Escape(strings.Join(m.Genres, ", ")),
				tview.Escape(m.Status),
				m.TotalChapters,
				tview.Escape(m.Description),
			)
			a.mangaDetail.SetText(text)
		})
	}()
}

func (a *App) buildLibraryPage() tview.Primitive {
	a.libList = tview.NewList().ShowSecondaryText(false)
	a.libList.SetBorder(true).SetTitle(" My Library (TCP Live Sync) ")
	a.libList.SetChangedFunc(func(idx int, _, _ string, _ rune) {
		if idx >= 0 && idx < len(a.library) {
			e := a.library[idx]
			a.libMangaIn.SetText(e.MangaID)
			a.libChapterIn.SetText(strconv.Itoa(e.CurrentChapter))
		}
	})

	a.libMangaIn = tview.NewInputField().SetLabel("Manga ID: ").SetFieldWidth(24)
	a.libChapterIn = tview.NewInputField().SetLabel("Chapter: ").SetFieldWidth(8)

	saveBtn := newButton("Update Chapter", func() {
		id := strings.TrimSpace(a.libMangaIn.GetText())
		ch, err := strconv.Atoi(strings.TrimSpace(a.libChapterIn.GetText()))
		if id == "" || err != nil {
			a.setStatus("Enter valid Manga ID and integer chapter")
			return
		}
		go func() {
			updated, err := a.api.UpdateProgress(id, ch)
			a.tv.QueueUpdateDraw(func() {
				if err != nil {
					a.setStatus("Update failed: " + err.Error())
					return
				}
				a.setStatus(fmt.Sprintf("Saved %s -> Ch.%d (v%d)", updated.MangaID, updated.CurrentChapter, updated.Version))
				a.refreshLibraryAsync()
			})
		}()
	})

	refreshBtn := newButton("Refresh", func() { a.refreshLibraryAsync() })

	controls := tview.NewFlex().
		AddItem(a.libMangaIn, 36, 0, true).
		AddItem(a.libChapterIn, 18, 0, true).
		AddItem(saveBtn, 18, 0, true).
		AddItem(refreshBtn, 12, 0, true)

	return tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(a.libList, 0, 1, true).
		AddItem(controls, 1, 0, true)
}

func (a *App) refreshLibraryAsync() {
	go func() {
		entries, err := a.api.ListLibrary()
		a.tv.QueueUpdateDraw(func() {
			if err != nil {
				a.setStatus("Library error: " + err.Error())
				return
			}
			a.library = entries
			a.renderLibraryList()
		})
	}()
}

func (a *App) renderLibraryList() {
	idx := a.libList.GetCurrentItem()
	a.libList.Clear()
	for _, e := range a.library {
		line := fmt.Sprintf("%-24s | %-12s | Ch.%-4d | v%d", e.MangaID, e.Status, e.CurrentChapter, e.Version)
		a.libList.AddItem(line, "", 0, nil)
	}
	if idx >= 0 && idx < len(a.library) {
		a.libList.SetCurrentItem(idx)
	}
}

func (a *App) applyProgressEvent(ev ProgressEvent) {
	updated := false
	for i := range a.library {
		if a.library[i].MangaID == ev.MangaID {
			a.library[i].CurrentChapter = ev.Chapter
			a.library[i].Version = ev.Version
			updated = true
			break
		}
	}
	if updated {
		a.renderLibraryList()
	} else {
		a.refreshLibraryAsync()
	}
	a.setStatus(fmt.Sprintf("TCP sync: %s -> Ch.%d (v%d)", ev.MangaID, ev.Chapter, ev.Version))
}

func (a *App) buildChatPage() tview.Primitive {
	a.chatRoomIn = tview.NewInputField().SetLabel("Room: ").SetText("general").SetFieldWidth(20)
	joinBtn := newButton("Join", func() {
		room := strings.TrimSpace(a.chatRoomIn.GetText())
		if room == "" {
			room = "general"
		}
		a.joinChatRoom(room)
	})
	leaveBtn := newButton("Leave", func() {
		if a.ws != nil {
			a.ws.Close()
			a.ws = nil
			a.wsRoom = ""
			a.setStatus("Left chat room")
			a.refreshInfoView()
		}
	})

	a.chatLog = tview.NewTextView().SetDynamicColors(true).SetScrollable(true)
	a.chatLog.SetBorder(true).SetTitle(" WebSocket Discussion ")

	a.chatMsgIn = tview.NewInputField().SetLabel("Message: ")
	a.chatMsgIn.SetDoneFunc(func(key tcell.Key) {
		if key != tcell.KeyEnter {
			return
		}
		text := strings.TrimSpace(a.chatMsgIn.GetText())
		if text == "" || a.ws == nil {
			return
		}
		if err := a.ws.Send(text); err != nil {
			a.setStatus("WS send failed: " + err.Error())
			return
		}
		a.chatMsgIn.SetText("")
	})

	top := tview.NewFlex().
		AddItem(a.chatRoomIn, 28, 0, true).
		AddItem(joinBtn, 10, 0, true).
		AddItem(leaveBtn, 10, 0, true)

	return tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(top, 1, 0, true).
		AddItem(a.chatLog, 0, 1, false).
		AddItem(a.chatMsgIn, 1, 0, true)
}

func (a *App) joinChatRoom(room string) {
	if a.ws != nil {
		a.ws.Close()
		a.ws = nil
	}
	wsURL := a.api.WSURL(room)
	a.setStatus("Connecting WS room " + room + "...")
	go func() {
		wc, err := ConnectWS(wsURL, a.api.Token(),
			func(msg ChatMessage) {
				a.tv.QueueUpdateDraw(func() {
					fmt.Fprintln(a.chatLog, FormatChatLine(msg))
				})
			},
			func(err error) {
				a.tv.QueueUpdateDraw(func() {
					a.ws = nil
					a.wsRoom = ""
					a.setStatus("WebSocket disconnected")
					a.refreshInfoView()
				})
			},
		)
		a.tv.QueueUpdateDraw(func() {
			if err != nil {
				a.setStatus("WS connect failed: " + err.Error())
				return
			}
			a.ws = wc
			a.wsRoom = room
			fmt.Fprintf(a.chatLog, "[gray]-- Joined room %s --[-]\n", tview.Escape(room))
			a.setStatus("Joined WS room: " + room)
			a.refreshInfoView()
		})
	}()
}

func (a *App) buildNotifPage() tview.Primitive {
	subBtn := newButton("Subscribe UDP", func() {
		if a.udp == nil {
			a.setStatus("UDP client not ready")
			return
		}
		if err := a.udp.Subscribe(); err != nil {
			a.setStatus("UDP subscribe failed: " + err.Error())
			return
		}
		a.udpSubscribed = true
		a.setStatus("Subscribed to UDP chapter alerts")
		a.refreshInfoView()
	})
	unsubBtn := newButton("Unsubscribe UDP", func() {
		if a.udp == nil {
			return
		}
		if err := a.udp.Unsubscribe(); err != nil {
			a.setStatus("UDP unsubscribe failed: " + err.Error())
			return
		}
		a.udpSubscribed = false
		a.setStatus("Unsubscribed from UDP chapter alerts")
		a.refreshInfoView()
	})

	a.notifLog = tview.NewTextView().SetDynamicColors(true).SetScrollable(true)
	a.notifLog.SetBorder(true).SetTitle(" UDP Chapter Notifications ")

	relID := tview.NewInputField().SetLabel("Manga ID: ").SetFieldWidth(20)
	relCh := tview.NewInputField().SetLabel("New Total: ").SetFieldWidth(8)
	relBtn := newButton("Admin Release", func() {
		id := strings.TrimSpace(relID.GetText())
		ch, err := strconv.Atoi(strings.TrimSpace(relCh.GetText()))
		if id == "" || err != nil {
			a.setStatus("Enter manga ID and integer total chapters")
			return
		}
		go func() {
			m, err := a.api.ReleaseChapter(id, int32(ch))
			a.tv.QueueUpdateDraw(func() {
				if err != nil {
					a.setStatus("Release failed: " + err.Error())
					return
				}
				a.setStatus(fmt.Sprintf("Released %s ch.%d", m.ID, m.TotalChapters))
			})
		}()
	})

	top := tview.NewFlex().
		AddItem(subBtn, 18, 0, true).
		AddItem(unsubBtn, 20, 0, true)

	adminBar := tview.NewFlex().
		AddItem(relID, 32, 0, true).
		AddItem(relCh, 20, 0, true).
		AddItem(relBtn, 16, 0, true)

	return tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(top, 1, 0, true).
		AddItem(a.notifLog, 0, 1, false).
		AddItem(adminBar, 1, 0, true)
}

func (a *App) buildHelpPage() tview.Primitive {
	a.infoView = tview.NewTextView().SetDynamicColors(true)
	a.infoView.SetBorder(true).SetTitle(" Connection Status & Help ")
	a.refreshInfoView()
	return a.infoView
}

func (a *App) refreshInfoView() {
	if a.infoView == nil {
		return
	}
	wsState := "disconnected"
	if a.wsRoom != "" {
		wsState = "connected (room: " + a.wsRoom + ")"
	}
	a.infoView.SetText(fmt.Sprintf(
		"[yellow]User:[-] %s\n[yellow]HTTP API:[-] %s\n[yellow]TCP Hub (%s):[-] connected=%v\n[yellow]UDP Alerts (%s):[-] subscribed=%v\n[yellow]WebSocket:[-] %s\n\n[yellow]Shortcuts:[-]\n  F1  Manga Browser & Details\n  F2  My Library & Chapter Progress\n  F3  Live Discussion (WebSocket)\n  F4  Chapter Notifications (UDP)\n  F5  Status & Help\n  Ctrl+Q  Quit",
		a.username, a.api.BaseURL(), a.tcpAddr, a.tcpConnected, a.udpAddr, a.udpSubscribed, wsState,
	))
}
