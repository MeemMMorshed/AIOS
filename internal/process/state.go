// Package process owns in-memory agent records and lifecycle transitions.
package process

// State is the execution state of one run attempt.
type State string

const (
	Created   State = "Created"
	Ready     State = "Ready"
	Running   State = "Running"
	Waiting   State = "Waiting"
	Suspended State = "Suspended"
	Completed State = "Completed"
	Failed    State = "Failed"
	Cancelled State = "Cancelled"
)

func (s State) Terminal() bool { return s == Completed || s == Failed || s == Cancelled }

// CanTransition is the complete lifecycle table. Self-transitions are not allowed.
// Control requests may emit events without changing state.
func CanTransition(from, to State) bool {
	switch from {
	case Created:
		return to == Ready || to == Failed || to == Cancelled
	case Ready:
		return to == Running || to == Suspended || to == Failed || to == Cancelled
	case Running:
		return to == Ready || to == Waiting || to == Suspended || to == Completed || to == Failed || to == Cancelled
	case Waiting:
		return to == Ready || to == Suspended || to == Failed || to == Cancelled
	case Suspended:
		return to == Ready || to == Failed || to == Cancelled
	default:
		return false
	}
}
