package screens

import (
	"strings"
	"testing"
)

func TestNotificationsLifecycle(t *testing.T) {
	n := NewNotifications()
	if n.Unread() != 0 {
		t.Fatalf("expected 0 unread initially, got %d", n.Unread())
	}
	if !strings.Contains(n.View.GetText(true), "No notifications yet") {
		t.Fatalf("expected empty placeholder text, got %q", n.View.GetText(true))
	}

	n.Add("New chapter released: one-piece — Chapter 1101")
	if n.Unread() != 1 {
		t.Fatalf("expected 1 unread after Add, got %d", n.Unread())
	}
	text := n.View.GetText(true)
	if strings.Contains(text, "No notifications yet") {
		t.Fatalf("expected placeholder to be cleared after first notification, got %q", text)
	}
	if !strings.Contains(text, "one-piece") || !strings.Contains(text, "1101") {
		t.Fatalf("expected notification content in view, got %q", text)
	}

	n.Add("New chapter released: naruto — Chapter 701")
	if n.Unread() != 2 {
		t.Fatalf("expected 2 unread, got %d", n.Unread())
	}

	n.ClearUnread()
	if n.Unread() != 0 {
		t.Fatalf("expected 0 unread after ClearUnread, got %d", n.Unread())
	}

	n.Reset()
	if n.Unread() != 0 {
		t.Fatalf("expected 0 unread after Reset, got %d", n.Unread())
	}
	if !strings.Contains(n.View.GetText(true), "No notifications yet") {
		t.Fatalf("expected placeholder restored after Reset, got %q", n.View.GetText(true))
	}
	if n.IsSubscribed() {
		t.Fatalf("expected unsubscribed after Reset")
	}

	n.SetSubscribed(true)
	if !n.IsSubscribed() {
		t.Fatalf("expected subscribed after SetSubscribed(true)")
	}
	n.Reset()
	if n.IsSubscribed() {
		t.Fatalf("expected unsubscribed after Reset")
	}
}
