package screens

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"mangahub/internal/tui/api"
)

var libraryStatuses = []string{"plan-to-read", "reading", "completed"}

type DetailsScreen struct {
	Root         tview.Primitive
	deps         Deps
	detailView   *tview.TextView
	addForm      *tview.Form
	statusDrop   *tview.DropDown
	releaseField *tview.InputField
	currentID    string
	currentManga *api.Manga
}

func NewDetails(deps Deps) *DetailsScreen {
	s := &DetailsScreen{deps: deps}

	s.detailView = tview.NewTextView().
		SetDynamicColors(true).
		SetWordWrap(true)
	s.detailView.SetBorder(true).SetTitle(" Manga Details (Esc: Back) ")

	s.statusDrop = tview.NewDropDown().
		SetLabel("Library Status: ").
		SetOptions(libraryStatuses, nil).
		SetCurrentOption(1)

	s.releaseField = tview.NewInputField().
		SetLabel("Admin Release Total Chapters: ").
		SetFieldWidth(10).
		SetAcceptanceFunc(tview.InputFieldInteger)

	s.addForm = tview.NewForm().
		AddFormItem(s.statusDrop).
		AddButton("Add to Library", s.handleAddToLibrary).
		AddFormItem(s.releaseField).
		AddButton("Admin Release", s.handleAdminRelease).
		AddButton("Back", func() { s.deps.ShowPage(PageBrowser) })

	s.addForm.SetBorder(true).SetTitle(" Actions ")

	flex := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(s.detailView, 0, 2, false).
		AddItem(s.addForm, 11, 0, true)

	flex.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyEscape {
			s.deps.ShowPage(PageBrowser)
			return nil
		}
		return event
	})

	s.Root = flex
	return s
}

func (s *DetailsScreen) Focus() {
	s.deps.App.SetFocus(s.addForm)
}

func (s *DetailsScreen) LoadManga(id string) {
	s.currentID = id
	s.currentManga = nil
	s.detailView.SetText("[yellow]Loading manga details...[-]")
	s.deps.SetStatus("[yellow]Loading manga " + id + "...[-]")

	go func() {
		manga, err := s.deps.Client.GetManga(id)
		s.deps.App.QueueUpdateDraw(func() {
			if err != nil {
				if IsUnauthorized(err) {
					s.deps.OnLogout()
					s.deps.SetStatus("[red]Please log in again[-]")
					return
				}
				s.detailView.SetText("[red]" + api.FriendlyError(err) + "[-]")
				s.deps.SetStatus("[red]" + api.FriendlyError(err) + "[-]")
				return
			}
			s.currentManga = manga
			s.renderManga(manga)
			s.releaseField.SetText(fmt.Sprintf("%d", manga.TotalChapters+1))
			s.deps.SetStatus("[green]Loaded " + manga.Title + "[-]")
		})
	}()
}

func (s *DetailsScreen) renderManga(m *api.Manga) {
	genres := strings.Join(m.Genres, ", ")
	if genres == "" {
		genres = "-"
	}
	desc := strings.TrimSpace(m.Description)
	if desc == "" {
		desc = "No description available."
	}

	s.detailView.SetText(fmt.Sprintf(
		"[yellow::b]%s[::-]\n\n"+
			"[aqua]ID:[-]             %s\n"+
			"[aqua]Author:[-]         %s\n"+
			"[aqua]Status:[-]         %s\n"+
			"[aqua]Total Chapters:[-] %d\n"+
			"[aqua]Genres:[-]         %s\n\n"+
			"[aqua]Description:[-]\n%s",
		m.Title, m.ID, m.Author, m.Status, m.TotalChapters, genres, desc,
	))
}

func (s *DetailsScreen) handleAddToLibrary() {
	if s.currentID == "" {
		return
	}
	_, status := s.statusDrop.GetCurrentOption()
	if status == "" {
		status = "reading"
	}

	s.deps.SetStatus("[yellow]Adding to library...[-]")
	id := s.currentID
	go func() {
		entry, err := s.deps.Client.AddToLibrary(id, status)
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
			s.deps.SetStatus(fmt.Sprintf("[green]Added %s to library (%s)[-]", entry.MangaID, entry.Status))
		})
	}()
}

func (s *DetailsScreen) handleAdminRelease() {
	if s.currentID == "" {
		return
	}
	raw := strings.TrimSpace(s.releaseField.GetText())
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		s.deps.SetStatus("[red]Enter a valid non-negative chapter count[-]")
		return
	}

	s.deps.SetStatus("[yellow]Publishing chapter release...[-]")
	id := s.currentID
	go func() {
		updated, err := s.deps.Client.AdminRelease(id, int32(n))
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
			s.currentManga = updated
			s.renderManga(updated)
			s.releaseField.SetText(fmt.Sprintf("%d", updated.TotalChapters+1))
			s.deps.SetStatus(fmt.Sprintf("[green]Updated %s to %d total chapters[-]", updated.Title, updated.TotalChapters))
		})
	}()
}
