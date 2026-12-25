package ui

import (
	"os"
	"os/signal"
	"sync"
)

// WatchInterrupt records a request to exit while a probe or a confirmed
// configuration change finishes. Keep the scope outside interactive commands.
func (u *UI) WatchInterrupt() func() {
	signals := make(chan os.Signal, 1)
	done := make(chan struct{})
	signal.Notify(signals, os.Interrupt)
	go func() {
		defer close(done)
		for range signals {
			u.requestExit()
		}
	}()
	return sync.OnceFunc(func() {
		// Drain any queued interrupt before the caller can start another action.
		signal.Stop(signals)
		close(signals)
		<-done
	})
}
