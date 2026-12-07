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
	searchInput *tview.InputField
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

	searchBtn := tview.NewButton("Search").SetSelectedFunc(func() {
		s.Search(s.searchInput.GetText())
	})
	clearBtn := tview.NewButton("Clear").SetSelectedFunc(func() {
		s.searchInput.SetText("")
		s.Search("")
	})

	searchBar := tview.NewFlex().SetDirection(tview.FlexColumn).
		AddItem(s.searchInput, 0, 1, true).
		AddItem(nil, 1, 0, false).
		AddItem(searchBtn, 10, 0, false).
		AddItem(nil, 1, 0, false).
		AddItem(clearBtn, 9, 0, false)
	searchBar.SetBorder(true).SetTitle(" Manga Catalog ")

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
		AddItem(searchBar, 3, 0, false).
		AddItem(s.table, 0, 1, true)

	return s
}

func (s *BrowserScreen) Focus() {
	if len(s.items) == 0 {
		s.deps.App.SetFocus(s.searchInput)
	} else {
		s.deps.App.SetFocus(s.table)
	}
}

func (s *BrowserScreen) Load() {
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
