package screens

import (
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"mangahub/internal/tui/api"
)

type LoginScreen struct {
	Root     tview.Primitive
	deps     Deps
	form     *tview.Form
	userFld  *tview.InputField
	passFld  *tview.InputField
	infoView *tview.TextView
}

func NewLogin(deps Deps) *LoginScreen {
	s := &LoginScreen{deps: deps}

	s.infoView = tview.NewTextView().
		SetDynamicColors(true).
		SetTextAlign(tview.AlignCenter)
	s.infoView.SetText(fmt.Sprintf(
		"[::b]MangaHub TUI[::-]\n[gray]Backend: %s[-]\n[gray]Tip: Register a new account or log in (username \"admin\" has admin access)[-]",
		deps.Session.GetBaseURL(),
	))

	s.userFld = tview.NewInputField().
		SetLabel("Username: ").
		SetFieldWidth(30)
	s.passFld = tview.NewInputField().
		SetLabel("Password: ").
		SetFieldWidth(30).
		SetMaskCharacter('*')

	s.form = tview.NewForm().
		AddFormItem(s.userFld).
		AddFormItem(s.passFld).
		AddButton("Login", s.handleLogin).
		AddButton("Register", s.handleRegister).
		AddButton("Health Check", s.handleHealth).
		AddButton("Quit", func() { deps.App.Stop() })

	s.form.SetBorder(true).
		SetTitle(" Sign In ").
		SetTitleAlign(tview.AlignCenter)
	s.form.SetButtonsAlign(tview.AlignCenter)

	s.passFld.SetDoneFunc(func(key tcell.Key) {
		if key == tcell.KeyEnter {
			s.handleLogin()
		}
	})

	box := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(nil, 0, 1, false).
		AddItem(s.infoView, 4, 0, false).
		AddItem(s.form, 11, 0, true).
		AddItem(nil, 0, 1, false)

	s.Root = tview.NewFlex().SetDirection(tview.FlexColumn).
		AddItem(nil, 0, 1, false).
		AddItem(box, 64, 0, true).
		AddItem(nil, 0, 1, false)

	return s
}

func (s *LoginScreen) Focus() {
	s.passFld.SetText("")
	s.deps.App.SetFocus(s.userFld)
}

func (s *LoginScreen) handleLogin() {
	user := strings.TrimSpace(s.userFld.GetText())
	pass := s.passFld.GetText()
	if user == "" || pass == "" {
		s.deps.SetStatus("[red]Username and password are required[-]")
		return
	}

	s.deps.SetStatus("[yellow]Logging in...[-]")
	go func() {
		err := s.deps.Client.Login(user, pass)
		s.deps.App.QueueUpdateDraw(func() {
			if err != nil {
				s.deps.SetStatus("[red]" + api.FriendlyError(err) + "[-]")
				return
			}
			s.passFld.SetText("")
			s.deps.SetStatus(fmt.Sprintf("[green]Logged in as %s[-]", user))
			s.deps.OnLogin()
		})
	}()
}

func (s *LoginScreen) handleRegister() {
	user := strings.TrimSpace(s.userFld.GetText())
	pass := s.passFld.GetText()
	if user == "" || len(pass) < 4 {
		s.deps.SetStatus("[red]Username required and password must be at least 4 characters[-]")
		return
	}

	s.deps.SetStatus("[yellow]Registering...[-]")
	go func() {
		err := s.deps.Client.Register(user, pass)
		s.deps.App.QueueUpdateDraw(func() {
			if err != nil {
				s.deps.SetStatus("[red]" + api.FriendlyError(err) + "[-]")
				return
			}
			s.deps.SetStatus(fmt.Sprintf("[green]Registered %s! Press Login to continue.[-]", user))
		})
	}()
}

func (s *LoginScreen) handleHealth() {
	s.deps.SetStatus("[yellow]Checking backend health...[-]")
	go func() {
		status, err := s.deps.Client.Health()
		s.deps.App.QueueUpdateDraw(func() {
			if err != nil {
				s.deps.SetStatus("[red]" + api.FriendlyError(err) + "[-]")
				return
			}
			s.deps.SetStatus(fmt.Sprintf("[green]Backend health: %s[-]", status))
		})
	}()
}
