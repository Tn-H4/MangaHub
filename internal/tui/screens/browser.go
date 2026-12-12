package screens

import (
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"mangahub/internal/tui/api"
)

type BrowserScreen struct {
	Root        tview.Primitive
	deps        Deps
	searchBar   *tview.Flex
	searchInput *tview.InputField
	searchBtn   *tview.Button
	clearBtn    *tview.Button
	createBtn   *tview.Button
	table       *tview.Table
	items       []api.Manga
}

func NewBrowser(deps Deps) *BrowserScreen {
	s := &BrowserScreen{deps: deps}

	s.searchInput = tview.NewInputField().
		SetLabel(" Search: ").
		SetPlaceholder("Title, author, or genre (Enter to search, Tab to results)").
		SetFieldWidth(0)

	s.searchInput.SetDoneFunc(func(key tcell.Key) {
		switch key {
		case tcell.KeyEnter:
			s.Search(s.searchInput.GetText())
		case tcell.KeyTab:
			s.deps.App.SetFocus(s.table)
		}
	})

	s.searchBtn = tview.NewButton("Search").SetSelectedFunc(func() {
		s.Search(s.searchInput.GetText())
	})
	s.clearBtn = tview.NewButton("Clear").SetSelectedFunc(func() {
		s.searchInput.SetText("")
		s.Search("")
	})
	s.createBtn = tview.NewButton("Create Manga").SetSelectedFunc(func() {
		s.deps.ShowPage(PageCreateManga)
	})

	s.searchBar = tview.NewFlex().SetDirection(tview.FlexColumn)
	s.searchBar.SetBorder(true).SetTitle(" Manga Catalog ")
	s.refreshSearchBar()

	s.table = tview.NewTable().
		SetBorders(false).
		SetSelectable(true, false).
		SetFixed(1, 0)
	s.table.SetBorder(true).
		SetTitle(" Results (Enter: Details | /: Search | r: Refresh) ")

	s.table.SetSelectedFunc(func(row, _ int) {
		idx := row - 1
		if idx >= 0 && idx < len(s.items) {
			s.deps.OpenDetails(s.items[idx].ID)
		}
	})

	s.table.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		switch {
		case event.Key() == tcell.KeyTab || event.Rune() == '/':
			s.deps.App.SetFocus(s.searchInput)
			return nil
		case event.Rune() == 'r':
			s.Search(s.searchInput.GetText())
			return nil
		}
		return event
	})

	s.renderHeaders()

	s.Root = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(s.searchBar, 3, 0, false).
		AddItem(s.table, 0, 1, true)

	return s
}

func (s *BrowserScreen) refreshSearchBar() {
	s.searchBar.Clear()
	s.searchBar.
		AddItem(s.searchInput, 0, 1, true).
		AddItem(nil, 1, 0, false).
		AddItem(s.searchBtn, 10, 0, false).
		AddItem(nil, 1, 0, false).
		AddItem(s.clearBtn, 9, 0, false)
	if s.deps.Session.IsAdmin() {
		s.searchBar.
			AddItem(nil, 1, 0, false).
			AddItem(s.createBtn, 14, 0, false)
	}
}

// HasCreateButton reports whether the admin Create Manga button is currently shown.
func (s *BrowserScreen) HasCreateButton() bool {
	for i := 0; i < s.searchBar.GetItemCount(); i++ {
		if s.searchBar.GetItem(i) == s.createBtn {
			return true
		}
	}
	return false
}

func (s *BrowserScreen) Focus() {
	if len(s.items) == 0 {
		s.deps.App.SetFocus(s.searchInput)
	} else {
		s.deps.App.SetFocus(s.table)
	}
}

func (s *BrowserScreen) Load() {
	s.refreshSearchBar()
	s.Search(s.searchInput.GetText())
}

func (s *BrowserScreen) Search(query string) {
	s.deps.SetStatus("[yellow]Searching catalog...[-]")
	go func() {
		items, err := s.deps.Client.Search(query)
		s.deps.App.QueueUpdateDraw(func() {
			if err != nil {
				if IsUnauthorized(err) {
					s.deps.OnLogout()
					s.deps.SetStatus("[red]Please log in again[-]")
					return
				}
				s.deps.SetStatus("[red]" + api.FriendlyError(err) + "[-]")
				return
			}
			s.items = items
			s.renderRows()
			if len(items) == 0 {
				s.deps.SetStatus("[yellow]No manga matched your search[-]")
			} else {
				s.deps.SetStatus(fmt.Sprintf("[green]Loaded %d manga[-]", len(items)))
				s.table.Select(1, 0)
				s.deps.App.SetFocus(s.table)
			}
		})
	}()
}

func (s *BrowserScreen) renderHeaders() {
	headers := []string{"ID", "Title", "Author", "Status", "Chapters", "Genres"}
	for col, h := range headers {
		cell := tview.NewTableCell(h).
			SetTextColor(tcell.ColorYellow).
			SetSelectable(false).
			SetAttributes(tcell.AttrBold)
		s.table.SetCell(0, col, cell)
	}
}

func (s *BrowserScreen) renderRows() {
	s.table.Clear()
	s.renderHeaders()
	for i, m := range s.items {
		row := i + 1
		s.table.SetCell(row, 0, tview.NewTableCell(m.ID).SetTextColor(tcell.ColorAqua))
		s.table.SetCell(row, 1, tview.NewTableCell(m.Title).SetExpansion(2))
		s.table.SetCell(row, 2, tview.NewTableCell(m.Author).SetExpansion(1))
		s.table.SetCell(row, 3, tview.NewTableCell(m.Status))
		s.table.SetCell(row, 4, tview.NewTableCell(fmt.Sprintf("%d", m.TotalChapters)).SetAlign(tview.AlignRight))
		s.table.SetCell(row, 5, tview.NewTableCell(strings.Join(m.Genres, ", ")).SetExpansion(1))
	}
}
