package approval

import "horizon/applications/approval/port"

type remotePeriod struct {
	Seconds *int64 `json:"new_duration"`
}
type remoteAttendance struct {
	Period remotePeriod `json:"date_range"`
	Slices struct {
		Seconds *int64 `json:"duration"`
	} `json:"slice_info"`
}
type remoteControl struct {
	ID      string
	Hidden  int
	Control string
	Value   struct {
		Period     remotePeriod `json:"date_range"`
		Attendance remoteAttendance
		Vacation   struct{ Attendance remoteAttendance }
		Children   []struct{ List []remoteControl }
	}
}

func controlState(contents []remoteControl) map[string]port.FormState {
	out := map[string]port.FormState{}
	for _, ctrl := range contents {
		state := port.FormState{Hidden: ctrl.Hidden == 1}
		if !state.Hidden {
			switch ctrl.Control {
			case "Table":
				for _, row := range ctrl.Value.Children {
					state.Rows = append(state.Rows, controlState(row.List))
				}
			case "DateRange":
				state.Seconds = ctrl.Value.Period.Seconds
			case "Vacation", "Attendance":
				a := ctrl.Value.Attendance
				if ctrl.Control == "Vacation" {
					a = ctrl.Value.Vacation.Attendance
				}
				state.Seconds = a.Period.Seconds
				if a.Slices.Seconds != nil {
					state.Seconds = a.Slices.Seconds
				}
			}
		}
		if state.Hidden || state.Seconds != nil || len(state.Rows) != 0 {
			out[ctrl.ID] = state
		}
	}
	return out
}
