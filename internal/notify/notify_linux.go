//go:build linux

package notify

import (
	"sync"

	"github.com/godbus/dbus/v5"
)

var (
	busOnce  sync.Once
	busConn  *dbus.Conn
	hasActs  bool
	capsOnce sync.Once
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

// actionsSupported reports whether the daemon advertises the "actions" cap.
func actionsSupported() bool {
	capsOnce.Do(func() {
		o, ok := obj()
		if !ok {
			return
		}
		var caps []string
		if o.Call("org.freedesktop.Notifications.GetCapabilities", 0).Store(&caps) != nil {
			return
		}
		for _, c := range caps {
			if c == "actions" {
				hasActs = true
				return
			}
		}
	})
	return hasActs
}

// show posts (replaces_id=id) or updates a notification and returns its id.
// timeoutMS: 0 = progress toast (stays up); >0 = final toast (expires).
func show(id uint32, summary, body string, timeoutMS int32, actions []Action) uint32 {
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

	var acts []string
	if actionsSupported() {
		for _, a := range actions {
			acts = append(acts, a.Key, a.Label)
		}
	}

	call := o.Call("org.freedesktop.Notifications.Notify", 0,
		"qr-clip", id, "", summary, body, acts, hints, timeoutMS)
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

// watch subscribes once to NotificationClosed + ActionInvoked and drives
// p.markClosed() / p.fireAction() for p's current id. Best effort.
func watch(p *Progress) {
	c := bus()
	if c == nil {
		return
	}
	for _, member := range []string{"NotificationClosed", "ActionInvoked"} {
		if err := c.AddMatchSignal(
			dbus.WithMatchObjectPath("/org/freedesktop/Notifications"),
			dbus.WithMatchInterface("org.freedesktop.Notifications"),
			dbus.WithMatchMember(member),
		); err != nil {
			return
		}
	}
	ch := make(chan *dbus.Signal, 16)
	c.Signal(ch)
	go func() {
		for sig := range ch {
			if len(sig.Body) < 1 {
				continue
			}
			nid, _ := sig.Body[0].(uint32)
			if nid == 0 || nid != p.currentID() {
				continue
			}
			switch sig.Name {
			case "org.freedesktop.Notifications.ActionInvoked":
				if len(sig.Body) >= 2 {
					if key, _ := sig.Body[1].(string); key != "" {
						// the daemon closes the toast on a click; forget the id
						// so the next Show() creates a fresh one
						p.setID(0)
						p.fireAction(key)
					}
				}
			case "org.freedesktop.Notifications.NotificationClosed":
				if len(sig.Body) >= 2 {
					if reason, _ := sig.Body[1].(uint32); reason == 2 {
						p.markClosed()
						return
					}
				}
			}
		}
	}()
}
