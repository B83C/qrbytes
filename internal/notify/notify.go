// Package notify sends a desktop notification (org.freedesktop.Notifications).
// No-op if there is no session bus or notification daemon.
package notify

// Send posts a notification. urgent bumps it to critical (stays until dismissed
// in most daemons). Best effort — errors are swallowed.
func Send(summary, body string, urgent bool) { send(summary, body, urgent) }
