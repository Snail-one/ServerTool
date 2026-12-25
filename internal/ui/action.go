package ui

import (
	"errors"

	"snail_tool/internal/log"
	"snail_tool/internal/system"
)

func RunAction(view *UI, failureMessage string, action func() error) {
	if view.InputEnded() {
		return
	}
	if err := action(); err != nil {
		if errors.Is(err, ErrInterrupted) || system.IsInterrupted(err) {
			view.requestExit()
			return
		}
		if view.InputEnded() || errors.Is(err, ErrReturnToMenu) || errors.Is(err, ErrCancelAction) {
			return
		}
		log.Error(err)
		log.Error(failureMessage)
	}
	view.Pause()
}
