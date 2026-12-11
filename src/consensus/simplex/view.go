package simplex

import (
	"log"
	"sync"
	"time"
)

// View tracks the local view number and the timer associated with that view.
type View struct {
	inner         int
	durationBound int
	ViewTimer     *time.Timer
	sync.RWMutex
}

// ViewDeltaInfo describes from which view a new Delta value takes effect.
type ViewDeltaInfo struct {
	Delta          int
	TransitionView int
}

// Init sets the initial timer length for the view manager.
func (view *View) Init(durationBound int) {
	view.Lock()
	defer view.Unlock()
	view.inner = 1
	view.durationBound = durationBound
}

// Load returns the current view number.
func (view *View) Load() int {
	view.RLock()
	defer view.RUnlock()
	return view.inner
}

// StartFirstView starts the timer for the first view.
func (view *View) StartFirstView(engine *Simplex_Engine, firstView int) {
	view.Lock()
	defer view.Unlock()
	view.inner = firstView
	view.ViewTimer = time.AfterFunc(time.Duration(view.durationBound)*time.Millisecond, func() {
		engine.OnViewTimerExpire(firstView)
	})
}

// Increment advances to the next view and restarts the view timer with the active Delta.
func (view *View) Increment(engine *Simplex_Engine) {
	view.Lock()
	defer view.Unlock()

	if view.ViewTimer != nil {
		view.ViewTimer.Stop()
	}

	view.inner++
	for i := 0; i < len(engine.ViewDeltas); i++ {
		if view.inner < engine.ViewDeltas[i].TransitionView {
			break
		}
		if view.inner == engine.ViewDeltas[i].TransitionView {
			engine.Delta = engine.ViewDeltas[i].Delta
			view.durationBound = engine.Delta * 3
			log.Printf("Change Delta to %d ms, view duration bound to %d ms", engine.Delta, view.durationBound)
			break
		}
	}

	currentView := view.inner
	view.ViewTimer = time.AfterFunc(time.Duration(view.durationBound)*time.Millisecond, func() {
		engine.OnViewTimerExpire(currentView)
	})
}
