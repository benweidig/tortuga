package git

import "time"

// SetNetworkTimeout changes the timeout and returns a function that restores it.
func SetNetworkTimeout(d time.Duration) (restore func()) {
	old := networkTimeout
	networkTimeout = d
	return func() { networkTimeout = old }
}
