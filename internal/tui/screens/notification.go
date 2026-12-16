package screens

import (
	"fmt"
	"time"

	"github.com/rivo/tview"
)

const notificationsEmptyText = "[gray]No notifications yet. New chapter releases will appear here live.[-]"

type Notifications struct {
	Root       tview.Primitive
	View       *tview.TextView
	statusText *tview.TextView
	toggleBtn  *tview.Button
	onToggle   func()
	subscribed bool
	unread     int
	hasMsg     bool
}

func NewNotifications() *Notifications {
	n := &Notifications{}

	n.statusText = tview.NewTextView().
		SetDynamicColors(true)

	n.toggleBtn = tview.NewButton("Subscribe to UDP Alerts").SetSelectedFunc(func() {
		if n.onToggle != nil {
			n.onToggle()
		}
	})

	bar := tview.NewFlex().SetDirection(tview.FlexColumn).
		AddItem(n.toggleBtn, 27, 0, true).
		AddItem(nil, 2, 0, false).
		AddItem(n.statusText, 0, 1, false)
	bar.SetBorder(true).SetTitle(" UDP Alert Subscription (Enter / Click to Toggle) ")

	tv := tview.NewTextView().
		SetDynamicColors(true).
		SetScrollable(true).
		SetText(notificationsEmptyText)
	tv.SetBorder(true).SetTitle(" Notifications (Live Chapter Releases) ")
	n.View = tv

	n.Root = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(bar, 3, 0, true).
		AddItem(tv, 0, 1, false)

	n.SetSubscribed(false)
	return n
}

func (n *Notifications) SetToggleHandler(fn func()) {
	n.onToggle = fn
}

func (n *Notifications) SetSubscribed(subscribed bool) {
	n.subscribed = subscribed
	if subscribed {
		n.toggleBtn.SetLabel("Unsubscribe")
		n.statusText.SetText("[green::b]Subscribed[::-] — receiving live UDP new-chapter alerts")
	} else {
		n.toggleBtn.SetLabel("Subscribe to UDP Alerts")
		n.statusText.SetText("[red::b]Unsubscribed[::-] — press Enter or click to subscribe")
	}
}

func (n *Notifications) IsSubscribed() bool { return n.subscribed }

func (n *Notifications) Focus(app *tview.Application) {
	if app != nil {
		app.SetFocus(n.toggleBtn)
	}
}

// Add must be called inside app.QueueUpdateDraw (the UDP callback already does).
func (n *Notifications) Add(msg string) {
	if !n.hasMsg {
		n.View.Clear()
		n.hasMsg = true
	}
	n.unread++
	fmt.Fprintf(n.View, "[gray]%s[white]  %s\n", time.Now().Format("15:04:05"), msg)
	n.View.ScrollToEnd()
}

func (n *Notifications) ClearUnread() { n.unread = 0 }
func (n *Notifications) Unread() int  { return n.unread }

func (n *Notifications) Reset() {
	n.unread = 0
	n.hasMsg = false
	n.View.SetText(notificationsEmptyText)
	n.SetSubscribed(false)
}
