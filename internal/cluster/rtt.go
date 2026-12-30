package cluster

import "time"

type rttSample struct {
	at     time.Time
	micros uint32
}

func (s rttSample) millis(now time.Time) int {
	// Never carry an old reading across two missed heartbeat intervals.
	if age := now.Sub(s.at); age < 0 || age >= 20*time.Second || s.micros == 0 {
		return 0
	}
	d := time.Duration(s.micros) * time.Microsecond
	return max(1, int(d.Round(time.Millisecond).Milliseconds()))
}
