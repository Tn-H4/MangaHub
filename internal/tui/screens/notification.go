package screens

import (
	"fmt"
	"time"

	"github.com/rivo/tview"
)

const notificationsEmptyText = "[gray]No notifications yet. New chapter releases will appear here live.[-]"

type Notifications struct {
	View   *tview.TextView
	unread int
	hasMsg bool
}

func NewNotifications() *Notifications {
	tv := tview.NewTextView().
		SetDynamicColors(true).
		SetScrollable(true).
		SetText(notificationsEmptyText)
	tv.SetBorder(true).SetTitle(" Notifications (Live Chapter Releases) ")
	return &Notifications{View: tv}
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
}
