package codex

import "time"

// SetToolTurnWait shortens toolTurnWait for a test and returns a function that
// restores it.
func SetToolTurnWait(d time.Duration) func() {
	old := toolTurnWait
	toolTurnWait = d
	return func() { toolTurnWait = old }
}
