//go:build linux

package notify

import (
	"sync"

	"github.com/godbus/dbus/v5"
)

var (
	busOnce sync.Once
	busConn *dbus.Conn
)

func bus() *dbus.Conn {
	busOnce.Do(func() {
		if c, err := dbus.SessionBus(); err == nil {
			busConn = c
		}
	})
	return busConn
}

func obj() (dbus.BusObject, bool) {
	c := bus()
	if c == nil {
		return nil, false
	}
	return c.Object("org.freedesktop.Notifications", "/org/freedesktop/Notifications"), true
}

// show posts (replaces_id=id) or updates a notification and returns its id.
// timeoutMS: 0 = the progress toast (stays up, refreshed by the caller);
// >0 = the final toast (expires on its own). Normal urgency so no daemon pins
// it open; only the final one is marked transient / history-skippable.
func show(id uint32, summary, body string, urgent bool, timeoutMS int32) uint32 {
	o, ok := obj()
	if !ok {
		return id
	}
	hints := map[string]dbus.Variant{
		"urgency":                         dbus.MakeVariant(byte(1)),
		"suppress-sound":                  dbus.MakeVariant(true),
		"x-canonical-private-synchronous": dbus.MakeVariant("qr-clip"),
	}
	if timeoutMS > 0 {
		hints["transient"] = dbus.MakeVariant(true)
	}
	call := o.Call("org.freedesktop.Notifications.Notify", 0,
		"qr-clip", id, "", summary, body, []string{}, hints, timeoutMS)
	if call.Err != nil {
		return id
	}
	var newID uint32
	if call.Store(&newID) == nil && newID != 0 {
		return newID
	}
	return id
}

func closeID(id uint32) {
	if o, ok := obj(); ok {
		o.Call("org.freedesktop.Notifications.CloseNotification", 0, id)
	}
}

// watchClosed subscribes once to the NotificationClosed signal and fires
// p.markClosed() when the daemon reports p's *current* id was dismissed by the
// user (reason 2). Best effort — silent if it can't subscribe.
func watchClosed(p *Progress) {
	c := bus()
	if c == nil {
		return
	}
	if err := c.AddMatchSignal(
		dbus.WithMatchObjectPath("/org/freedesktop/Notifications"),
		dbus.WithMatchInterface("org.freedesktop.Notifications"),
		dbus.WithMatchMember("NotificationClosed"),
	); err != nil {
		return
	}
	ch := make(chan *dbus.Signal, 8)
	c.Signal(ch)
	go func() {
		for sig := range ch {
			if sig.Name != "org.freedesktop.Notifications.NotificationClosed" || len(sig.Body) < 2 {
				continue
			}
			nid, _ := sig.Body[0].(uint32)
			reason, _ := sig.Body[1].(uint32)
			// 1 = expired, 2 = dismissed by user, 3 = CloseNotification (us).
			// Only a user dismissal of the live toast means "stop".
			if reason == 2 && nid != 0 && nid == p.currentID() {
				p.markClosed()
				return
			}
		}
	}()
}
