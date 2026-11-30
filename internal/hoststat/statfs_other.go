//go:build !linux

package hoststat

import "errors"

// statfsDefault has no counterpart outside Linux: the capacities are left out
// of the frame.
func statfsDefault(string) (fsStats, error) {
	return fsStats{}, errors.New("disk capacities can only be read on Linux")
}
