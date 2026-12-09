package accounts

import (
	"fmt"
)

// Remap maps a title's pre-global PIDs and names to the shared accounts they
// were merged into. Titles use it to re-key their saved data once.
type Remap struct {
	PIDs  map[uint32]uint32
	Names map[string]string
}

// PID returns the shared PID for a title PID. Data that names a PID the
// title's own account file never issued is refused rather than guessed: in
// the shared store that number may belong to someone else.
func (m Remap) PID(old uint32) (uint32, error) {
	pid, ok := m.PIDs[old]
	if !ok {
		return 0, fmt.Errorf("saved data refers to unknown PID %d", old)
	}
	return pid, nil
}

// List maps a list of PIDs in place.
func (m Remap) List(pids []uint32) error {
	for i, old := range pids {
		pid, err := m.PID(old)
		if err != nil {
			return err
		}
		pids[i] = pid
	}
	return nil
}

// Name returns an account's shared name (renamed accounts change).
func (m Remap) Name(old string) string {
	if name, ok := m.Names[old]; ok {
		return name
	}
	return old
}
