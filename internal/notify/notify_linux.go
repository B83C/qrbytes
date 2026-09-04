//go:build linux

package notify

import "github.com/godbus/dbus/v5"

func send(summary, body string, urgent bool) {
	conn, err := dbus.SessionBus()
	if err != nil {
		return
	}
	// normal urgency even for failures: a "critical" toast is configured to
	// stay until dismissed on many servers (mako/dunst), and we want it to
	// disappear on its own.
	hints := map[string]dbus.Variant{"urgency": dbus.MakeVariant(byte(1))}
	timeout := int32(5000)
	if urgent {
		timeout = 8000
	}
	obj := conn.Object("org.freedesktop.Notifications", "/org/freedesktop/Notifications")
	obj.Call("org.freedesktop.Notifications.Notify", 0,
		"qr-clip", uint32(0), "", summary, body, []string{}, hints, timeout)
}
