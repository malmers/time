package main

import (
	"encoding/binary"
	"testing"
	"time"
)

func putTime(b []byte, t time.Time) {
	binary.BigEndian.PutUint32(b, uint32(t.Unix()+ntpUnixDelta))
	binary.BigEndian.PutUint32(b[4:], uint32(int64(t.Nanosecond())<<32/1e9))
}

func reply(recv, send time.Time) (req, resp []byte) {
	req, resp = make([]byte, 48), make([]byte, 48)
	copy(req[40:], "cookie!!")
	copy(resp[24:], "cookie!!")
	resp[0], resp[1] = 4<<3|4, 2
	putTime(resp[32:], recv)
	putTime(resp[40:], send)
	return
}

func near(a, b time.Duration) bool { return (a - b).Abs() < time.Microsecond }

func TestParseReply(t *testing.T) {
	// The second start is past the 2036 rollover of the NTP counter.
	for _, start := range []time.Time{time.Unix(1_700_000_000, 0), time.Unix(2_200_000_000, 0)} {
		// Clock is 5s slow, 20ms each way, 10ms spent in the server.
		req, resp := reply(start.Add(5020*time.Millisecond), start.Add(5030*time.Millisecond))
		s, err := parseReply(req, resp, start, start.Add(50*time.Millisecond))
		if err != nil {
			t.Fatal(err)
		}
		if !near(s.offset, 5*time.Second) || !near(s.delay, 40*time.Millisecond) {
			t.Errorf("start %v: offset %v, delay %v", start, s.offset, s.delay)
		}
	}
}

func TestParseReplyRejects(t *testing.T) {
	start := time.Unix(1_700_000_000, 0)
	for name, breakIt := range map[string]func([]byte){
		"wrong cookie":   func(b []byte) { b[24]++ },
		"kiss of death":  func(b []byte) { b[1] = 0 },
		"unsynchronized": func(b []byte) { b[0] |= 3 << 6 },
	} {
		req, resp := reply(start, start)
		breakIt(resp)
		if _, err := parseReply(req, resp, start, start); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestMedianIgnoresOutlier(t *testing.T) {
	got := median([]sample{{offset: time.Hour}, {offset: 2}, {offset: 1}})
	if got.offset != 2 {
		t.Errorf("got %v", got.offset)
	}
}

func TestNeedsSync(t *testing.T) {
	start := time.Now()
	c := &Clock{}
	if _, _, synced := c.Read(); synced || !c.needsSync(start) {
		t.Error("a new clock should be unsynced and want a sync")
	}
	c.set(sample{}, start)
	if _, _, synced := c.Read(); !synced || c.needsSync(start.Add(pollInterval-time.Second)) {
		t.Error("should stay synced until the next poll")
	}
	if !c.needsSync(start.Add(pollInterval)) {
		t.Error("should sync when the poll is due")
	}
	for _, jump := range []time.Duration{-time.Hour, time.Hour} {
		c.set(sample{}, start)
		c.syncedWall = c.syncedWall.Add(-jump) // as if the system clock moved by jump
		if _, _, synced := c.Read(); synced || !c.needsSync(start) {
			t.Errorf("jump of %v not noticed", jump)
		}
	}
}
