package main

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"log"
	"net"
	"sort"
	"sync"
	"time"
)

const (
	pollInterval  = 15 * time.Minute
	retryInterval = 15 * time.Second
	checkInterval = 5 * time.Second // how often to look for clock jumps
	maxJump       = 50 * time.Millisecond
	staleAfter    = time.Hour
	ntpUnixDelta  = 2208988800 // seconds from 1900 to 1970
)

var ntpServers = []string{
	"time.cloudflare.com",
	"0.pool.ntp.org",
	"1.pool.ntp.org",
	"2.pool.ntp.org",
}

type sample struct {
	server string
	offset time.Duration // true time minus system clock
	delay  time.Duration // network round trip
}

// Clock is the system clock corrected by the offset measured over NTP.
type Clock struct {
	mu       sync.RWMutex
	best     sample
	syncedAt time.Time // zero until the first sync
	// syncedWall is syncedAt without its monotonic reading. If the two disagree
	// on how long ago that was, the system clock was changed in between.
	syncedWall time.Time
}

func (c *Clock) set(s sample, at time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.best, c.syncedAt, c.syncedWall = s, at, at.Round(0)
}

func (c *Clock) Read() (now time.Time, s sample, synced bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	now = time.Now()
	synced = !c.syncedAt.IsZero() && !c.jumped(now) && now.Sub(c.syncedAt) < staleAfter
	return now.Add(c.best.offset), c.best, synced
}

// jumped reports whether the system clock was stepped since the last sync, as
// happens after sleep. The measured offset is useless from then on.
func (c *Clock) jumped(now time.Time) bool {
	return (now.Sub(c.syncedWall) - now.Sub(c.syncedAt)).Abs() > maxJump
}

// needsSync reports whether it is time to ask the servers again.
func (c *Clock) needsSync(now time.Time) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.syncedAt.IsZero() || c.jumped(now) || now.Sub(c.syncedAt) >= pollInterval
}

func (c *Clock) Run() {
	for {
		if !c.needsSync(time.Now()) {
			time.Sleep(checkInterval)
			continue
		}
		s, err := measure()
		if err != nil {
			log.Printf("ntp: %v", err)
			time.Sleep(retryInterval)
			continue
		}
		c.set(s, time.Now())
		log.Printf("ntp: synced with %s, system clock is off by %v", s.server, -s.offset)
	}
}

// measure asks all servers and returns the median, so one bad server can't
// pull the clock away.
func measure() (sample, error) {
	results := make(chan *sample, len(ntpServers))
	for _, server := range ntpServers {
		go func() {
			s, err := query(server)
			if err != nil {
				log.Printf("ntp: %s: %v", server, err)
				results <- nil
				return
			}
			results <- &s
		}()
	}
	var good []sample
	for range ntpServers {
		if s := <-results; s != nil {
			good = append(good, *s)
		}
	}
	if len(good) == 0 {
		return sample{}, errors.New("no server answered")
	}
	return median(good), nil
}

func median(s []sample) sample {
	sort.Slice(s, func(i, j int) bool { return s[i].offset < s[j].offset })
	return s[len(s)/2]
}

func query(server string) (sample, error) {
	conn, err := net.DialTimeout("udp", net.JoinHostPort(server, "123"), 3*time.Second)
	if err != nil {
		return sample{}, err
	}
	defer conn.Close()

	req := make([]byte, 48)
	req[0] = 4<<3 | 3 // version 4, client mode
	// A random transmit timestamp lets us match the reply to this request.
	if _, err := rand.Read(req[40:48]); err != nil {
		return sample{}, err
	}
	resp := make([]byte, 512)
	conn.SetDeadline(time.Now().Add(3 * time.Second))
	sent := time.Now()
	if _, err := conn.Write(req); err != nil {
		return sample{}, err
	}
	n, err := conn.Read(resp)
	received := time.Now()
	if err != nil {
		return sample{}, err
	}
	s, err := parseReply(req, resp[:n], sent, received)
	s.server = server
	return s, err
}

func parseReply(req, resp []byte, sent, received time.Time) (sample, error) {
	if len(resp) < 48 {
		return sample{}, errors.New("short reply")
	}
	if string(resp[24:32]) != string(req[40:48]) {
		return sample{}, errors.New("reply does not match request")
	}
	leap, mode, stratum := resp[0]>>6, resp[0]&7, resp[1]
	if mode != 4 || leap == 3 || stratum == 0 || stratum > 15 {
		return sample{}, errors.New("server is not synchronized")
	}
	serverRecv, serverSend := ntpTime(resp[32:40]), ntpTime(resp[40:48])
	return sample{
		offset: (serverRecv.Sub(sent) + serverSend.Sub(received)) / 2,
		delay:  max(0, received.Sub(sent)-serverSend.Sub(serverRecv)),
	}, nil
}

func ntpTime(b []byte) time.Time {
	secs := int64(binary.BigEndian.Uint32(b))
	if secs < ntpUnixDelta {
		secs += 1 << 32 // the 32-bit counter wraps in 2036
	}
	nanos := int64(binary.BigEndian.Uint32(b[4:])) * 1e9 >> 32
	return time.Unix(secs-ntpUnixDelta, nanos)
}
