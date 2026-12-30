package host

import "errors"

type process struct {
	parent string
	claude bool
}

// ofClaude says whether a process is a session of Claude, or something that one started. An error: nobody knows.
func ofClaude(pid string, find func(pid string) (process, bool)) (bool, error) {
	unknown := errors.New("could not tell which program is connected")
	if _, there := find(pid); !there {
		return false, unknown
	}
	for range 100 {
		p, there := find(pid)
		if !there {
			return false, nil
		} else if p.claude {
			return true, nil
		}
		pid = p.parent
	}
	return false, unknown
}
