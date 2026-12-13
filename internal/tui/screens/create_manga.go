package screens

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"mangahub/internal/tui/api"
)

var mangaStatuses = []string{"ongoing", "completed", "hiatus"}

type CreateMangaScreen struct {
	Root        tview.Primitive
	deps        Deps
	form        *tview.Form
	idFld       *tview.InputField
	titleFld    *tview.InputField
	authorFld   *tview.InputField
	genresFld   *tview.InputField
	statusDrop  *tview.DropDown
	chaptersFld *tview.InputField
	descFld     *tview.InputField
}

func NewCreateManga(deps Deps) *CreateMangaScreen {
	s := &CreateMangaScreen{deps: deps}

	s.idFld = tview.NewInputField().SetLabel("ID: ").SetFieldWidth(30).SetPlaceholder("e.g. solo-leveling")
	s.titleFld = tview.NewInputField().SetLabel("Title: ").SetFieldWidth(40)
	s.authorFld = tview.NewInputField().SetLabel("Author: ").SetFieldWidth(40)
	s.genresFld = tview.NewInputField().SetLabel("Genres: ").SetFieldWidth(40).SetPlaceholder("Action, Fantasy")
	s.statusDrop = tview.NewDropDown().SetLabel("Status: ").SetOptions(mangaStatuses, nil).SetCurrentOption(0)
	s.chaptersFld = tview.NewInputField().
		SetLabel("Total Chapters: ").
		SetFieldWidth(10).
		SetText("0").
		SetAcceptanceFunc(tview.InputFieldInteger)
	s.descFld = tview.NewInputField().SetLabel("Description: ").SetFieldWidth(50)

	s.form = tview.NewForm().
		AddFormItem(s.idFld).
		AddFormItem(s.titleFld).
		AddFormItem(s.authorFld).
		AddFormItem(s.genresFld).
		AddFormItem(s.statusDrop).
		AddFormItem(s.chaptersFld).
		AddFormItem(s.descFld).
		AddButton("Create", s.handleCreate).
		AddButton("Cancel", func() { s.deps.ShowPage(PageBrowser) })

	s.form.SetBorder(true).SetTitle(" Create Manga (Esc: Back) ")
	s.form.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyEscape {
			s.deps.ShowPage(PageBrowser)
			return nil
		}
		return event
	})

	box := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(nil, 0, 1, false).
		AddItem(s.form, 20, 0, true).
		AddItem(nil, 0, 1, false)

	s.Root = tview.NewFlex().SetDirection(tview.FlexColumn).
		AddItem(nil, 0, 1, false).
		AddItem(box, 76, 0, true).
		AddItem(nil, 0, 1, false)

	return s
}

func (s *CreateMangaScreen) Focus() {
	s.deps.App.SetFocus(s.idFld)
}

func (s *CreateMangaScreen) Reset() {
	s.idFld.SetText("")
	s.titleFld.SetText("")
	s.authorFld.SetText("")
	s.genresFld.SetText("")
	s.statusDrop.SetCurrentOption(0)
	s.chaptersFld.SetText("0")
	s.descFld.SetText("")
}

func (s *CreateMangaScreen) handleCreate() {
	id := strings.TrimSpace(s.idFld.GetText())
	title := strings.TrimSpace(s.titleFld.GetText())
	if id == "" || title == "" {
		s.deps.SetStatus("[red]ID and Title are required[-]")
		return
	}

	var genres []string
	for _, g := range strings.Split(s.genresFld.GetText(), ",") {
		if trimmed := strings.TrimSpace(g); trimmed != "" {
			genres = append(genres, trimmed)
		}
	}
	if len(genres) == 0 {
		s.deps.SetStatus("[red]At least one genre is required[-]")
		return
	}

	chapters := 0
	if raw := strings.TrimSpace(s.chaptersFld.GetText()); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			s.deps.SetStatus("[red]Total chapters must be a non-negative integer[-]")
			return
		}
		chapters = n
	}

	_, status := s.statusDrop.GetCurrentOption()
	if status == "" {
		status = "ongoing"
	}

	req := api.CreateMangaRequest{
		ID:            id,
		Title:         title,
		Author:        strings.TrimSpace(s.authorFld.GetText()),
		Genres:        genres,
		Status:        status,
		TotalChapters: int32(chapters),
		Description:   strings.TrimSpace(s.descFld.GetText()),
	}

	s.deps.SetStatus("[yellow]Creating manga...[-]")
	go func() {
		created, err := s.deps.Client.AdminCreateManga(req)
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
			s.Reset()
			s.deps.SetStatus(fmt.Sprintf("[green]Created manga %s (%s)[-]", created.Title, created.ID))
			s.deps.ShowPage(PageBrowser)
		})
	}()
}
