//go:build linux

package notify

import "github.com/godbus/dbus/v5"

func send(summary, body string, urgent bool) {
	conn, err := dbus.SessionBus()
	if err != nil {
		return
	}
	urgency := byte(1) // normal
	if urgent {
		urgency = 2 // critical
	}
	hints := map[string]dbus.Variant{"urgency": dbus.MakeVariant(urgency)}
	timeout := int32(5000)
	if urgent {
		timeout = 0 // until dismissed
	}
	obj := conn.Object("org.freedesktop.Notifications", "/org/freedesktop/Notifications")
	obj.Call("org.freedesktop.Notifications.Notify", 0,
		"qr-clip", uint32(0), "", summary, body, []string{}, hints, timeout)
}
