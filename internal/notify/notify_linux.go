//go:build linux

package notify

import "github.com/godbus/dbus/v5"

func obj() (dbus.BusObject, bool) {
	conn, err := dbus.SessionBus()
	if err != nil {
		return nil, false
	}
	return conn.Object("org.freedesktop.Notifications", "/org/freedesktop/Notifications"), true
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
