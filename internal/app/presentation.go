package app

import (
	"fmt"
	"time"
)

type activity uint8

const (
	activityReady activity = iota
	activityRunning
	activityStoppingTask
	activityLoadingHistory
	activityStoppingHistory
	activityBrowsing
	activityExiting
)

type presentation struct {
	activity    activity
	label       string
	hint        string
	titleMarker string
	browser     bool
	background  string
}

func (m Model) presentationState() presentation {
	p := m.basePresentation()
	switch {
	case m.goalRequestInFlight():
		p.background = "goal checking " + elapsedText(m.goal.elapsed)
	case m.suggestionInFlight():
		p.background = "suggesting " + elapsedText(m.suggestion.elapsed)
	}
	return p
}

func (m Model) basePresentation() presentation {
	if m.exiting() {
		return presentation{
			activity:    activityExiting,
			label:       "exiting",
			hint:        "waiting for child processes to exit…",
			titleMarker: "[exiting]",
			browser:     m.browser.open(),
		}
	}
	if m.browser.open() {
		hint := "esc close"
		if m.browserSelectable() {
			hint = "↑/↓ move · enter resume · esc close"
		}
		return presentation{
			activity:    activityBrowsing,
			label:       "browsing sessions",
			hint:        hint,
			titleMarker: "[browsing]",
			browser:     true,
		}
	}
	switch {
	case m.runActive():
		label := "Working"
		if m.thinking {
			label = "Thinking"
		}
		return presentation{
			activity:    activityRunning,
			label:       label + " " + elapsedText(time.Since(m.runStarted)),
			hint:        "Ctrl+C cancel · Ctrl+N new session",
			titleMarker: m.spin.View(),
		}
	case m.runOp.draining():
		return presentation{
			activity:    activityStoppingTask,
			label:       "stopping task",
			hint:        "Ctrl+N new session",
			titleMarker: "[stopping]",
		}
	case m.serveStopping():
		return presentation{
			activity:    activityStoppingTask,
			label:       "stopping session",
			hint:        "Ctrl+C exit",
			titleMarker: "[stopping]",
		}
	case m.replay.phase() == replayLoading:
		return presentation{
			activity:    activityLoadingHistory,
			label:       "loading history",
			hint:        "Ctrl+C exit · Ctrl+N new session",
			titleMarker: "[loading]",
		}
	case m.replay.phase() == replayDraining:
		return presentation{
			activity:    activityStoppingHistory,
			label:       "stopping history",
			hint:        "Ctrl+C exit · Ctrl+N new session",
			titleMarker: "[stopping]",
		}
	case m.suggestionActive():
		return presentation{
			activity: activityReady,
			hint:     "Ctrl+S insert suggestion · type to hide",
		}
	default:
		return presentation{
			activity: activityReady,
			hint:     "Ctrl+S send · Enter newline",
		}
	}
}

func elapsedText(d time.Duration) string {
	secs := int64(d / time.Second)
	if secs < 0 {
		secs = 0
	}
	switch {
	case secs < 60:
		return fmt.Sprintf("%ds", secs)
	case secs < 3600:
		return fmt.Sprintf("%dm%02ds", secs/60, secs%60)
	default:
		return fmt.Sprintf("%dh%02dm%02ds", secs/3600, (secs/60)%60, secs%60)
	}
}
