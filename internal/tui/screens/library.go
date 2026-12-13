package screens

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"mangahub/internal/tui/api"
)

type LibraryScreen struct {
	Root         tview.Primitive
	deps         Deps
	table        *tview.Table
	form         *tview.Form
	selectedLbl  *tview.TextView
	chapterField *tview.InputField
	entries      []api.LibraryEntry
	selectedID   string
}

func NewLibrary(deps Deps) *LibraryScreen {
	s := &LibraryScreen{deps: deps}

	s.table = tview.NewTable().
		SetBorders(false).
		SetSelectable(true, false).
		SetFixed(1, 0)
	s.table.SetBorder(true).
		SetTitle(" My Library (Enter: Edit Progress | r: Refresh | Tab: Form) ")

	s.table.SetSelectionChangedFunc(func(row, _ int) {
		s.selectRow(row)
	})

	s.table.SetSelectedFunc(func(row, _ int) {
		s.selectRow(row)
		if s.selectedID != "" {
			s.deps.App.SetFocus(s.chapterField)
		}
	})

	s.table.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		switch {
		case event.Key() == tcell.KeyTab:
			s.deps.App.SetFocus(s.form)
			return nil
		case event.Rune() == 'r':
			s.Load()
			return nil
		}
		return event
	})

	s.selectedLbl = tview.NewTextView().
		SetDynamicColors(true).
		SetText("[gray]Select a manga from your library to update reading progress.[-]")

	s.chapterField = tview.NewInputField().
		SetLabel("Current Chapter: ").
		SetFieldWidth(10).
		SetAcceptanceFunc(tview.InputFieldInteger)

	s.chapterField.SetDoneFunc(func(key tcell.Key) {
		switch key {
		case tcell.KeyEnter:
			s.handleUpdateProgress()
		case tcell.KeyEscape:
			s.deps.App.SetFocus(s.table)
		}
	})

	s.form = tview.NewForm().
		AddFormItem(s.chapterField).
		AddButton("Update Progress", s.handleUpdateProgress).
		AddButton("View Details", s.handleViewDetails).
		AddButton("Refresh", s.Load).
		AddButton("Back to Table", func() { s.deps.App.SetFocus(s.table) })

	controls := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(s.selectedLbl, 1, 0, false).
		AddItem(s.form, 7, 0, false)
	controls.SetBorder(true).SetTitle(" Progress ")

	s.renderHeaders()

	s.Root = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(s.table, 0, 1, true).
		AddItem(controls, 10, 0, false)

	return s
}

func (s *LibraryScreen) Focus() {
	s.deps.App.SetFocus(s.table)
}

func (s *LibraryScreen) Load() {
	s.deps.SetStatus("[yellow]Loading library...[-]")
	go func() {
		entries, err := s.deps.Client.Library()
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
			s.entries = entries
			s.renderRows()
			if len(entries) == 0 {
				s.selectedID = ""
				s.selectedLbl.SetText("[gray]Your library is empty. Open Browser (F1) to add manga.[-]")
				s.chapterField.SetText("")
				s.deps.SetStatus("[yellow]Library is empty[-]")
			} else {
				s.table.Select(1, 0)
				s.selectRow(1)
				s.deps.SetStatus(fmt.Sprintf("[green]Loaded %d library entries[-]", len(entries)))
			}
			s.deps.App.SetFocus(s.table)
		})
	}()
}

func (s *LibraryScreen) selectRow(row int) {
	idx := row - 1
	if idx < 0 || idx >= len(s.entries) {
		return
	}
	e := s.entries[idx]
	s.selectedID = e.MangaID
	s.selectedLbl.SetText(fmt.Sprintf("[yellow]Selected:[-] [aqua]%s[-] (%s, v%d)", e.MangaID, e.Status, e.Version))
	s.chapterField.SetText(strconv.Itoa(e.CurrentChapter))
}

func (s *LibraryScreen) handleUpdateProgress() {
	if s.selectedID == "" {
		s.deps.SetStatus("[red]Select a manga first[-]")
		return
	}
	raw := strings.TrimSpace(s.chapterField.GetText())
	ch, err := strconv.Atoi(raw)
	if err != nil || ch < 0 {
		s.deps.SetStatus("[red]Enter a valid non-negative chapter number[-]")
		return
	}

	mangaID := s.selectedID
	s.deps.SetStatus(fmt.Sprintf("[yellow]Updating %s to chapter %d...[-]", mangaID, ch))
	go func() {
		updated, err := s.deps.Client.UpdateProgress(mangaID, ch)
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
			for i := range s.entries {
				if s.entries[i].MangaID == updated.MangaID {
					s.entries[i] = *updated
					break
				}
			}
			s.renderRows()
			s.selectedLbl.SetText(fmt.Sprintf("[yellow]Selected:[-] [aqua]%s[-] (%s, v%d)", updated.MangaID, updated.Status, updated.Version))
			s.deps.SetStatus(fmt.Sprintf("[green]Updated %s to chapter %d (v%d)[-]", updated.MangaID, updated.CurrentChapter, updated.Version))
			s.deps.App.SetFocus(s.table)
		})
	}()
}

func (s *LibraryScreen) handleViewDetails() {
	if s.selectedID == "" {
		s.deps.SetStatus("[red]Select a manga first[-]")
		return
	}
	s.deps.OpenDetails(s.selectedID)
}

// ApplyProgressUpdate updates a matching entry in place when a TCP progress_updated event arrives.
// Must be called inside app.QueueUpdateDraw.
func (s *LibraryScreen) ApplyProgressUpdate(mangaID string, chapter, version int) {
	found := false
	for i := range s.entries {
		if s.entries[i].MangaID == mangaID {
			s.entries[i].CurrentChapter = chapter
			s.entries[i].Version = version
			s.entries[i].UpdatedAt = time.Now()
			found = true
			if s.selectedID == mangaID {
				s.chapterField.SetText(strconv.Itoa(chapter))
				s.selectedLbl.SetText(fmt.Sprintf("[yellow]Selected:[-] [aqua]%s[-] (%s, v%d)", mangaID, s.entries[i].Status, version))
			}
			break
		}
	}
	if found {
		s.renderRows()
	} else {
		s.Load()
	}
}

func (s *LibraryScreen) renderHeaders() {
	headers := []string{"Manga ID", "Status", "Chapter", "Version", "Updated"}
	for col, h := range headers {
		cell := tview.NewTableCell(h).
			SetTextColor(tcell.ColorYellow).
			SetSelectable(false).
			SetAttributes(tcell.AttrBold)
		s.table.SetCell(0, col, cell)
	}
}

func (s *LibraryScreen) renderRows() {
	s.table.Clear()
	s.renderHeaders()
	for i, e := range s.entries {
		row := i + 1
		updated := "-"
		if !e.UpdatedAt.IsZero() {
			updated = e.UpdatedAt.Local().Format("2006-01-02 15:04:05")
		}
		s.table.SetCell(row, 0, tview.NewTableCell(e.MangaID).SetTextColor(tcell.ColorAqua).SetExpansion(2))
		s.table.SetCell(row, 1, tview.NewTableCell(e.Status).SetExpansion(1))
		s.table.SetCell(row, 2, tview.NewTableCell(strconv.Itoa(e.CurrentChapter)).SetAlign(tview.AlignRight))
		s.table.SetCell(row, 3, tview.NewTableCell(fmt.Sprintf("v%d", e.Version)).SetAlign(tview.AlignRight))
		s.table.SetCell(row, 4, tview.NewTableCell(updated).SetExpansion(1))
	}
}
