package intake

import "time"

// SetPoll shortens the wait interval so tests do not sit on real time.
func (s *Service) SetPoll(d time.Duration) { s.poll = d }
