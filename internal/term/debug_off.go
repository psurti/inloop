//go:build !inloopdebug

package term

import (
	"github.com/gdamore/tcell/v3"

	"github.com/psurti/inloop/internal/view"
)

// debug does nothing in the real program. See debug_on.go.
type debug struct{}

func (debug) event(tcell.Event) {}
func (debug) drawn(*view.Frame) {}
