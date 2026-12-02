// Package notice defines the reminder delivered by a desktop notifier.
package notice

import "time"

type Message struct {
	Title, Body, Detail    string
	ActionLabel, ActionURL string
	Expires                time.Time
}
