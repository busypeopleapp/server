package callcontrol

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Meter measures how busy a node is, for its [Load].
type Meter struct {
	// sent gives the media bytes sent since the node started.
	sent func() uint64

	mu    sync.Mutex
	at    time.Time
	bytes uint64
	busy  uint64
	total uint64
}

// NewMeter creates a meter: sent gives the bytes sent since the node
// started.
func NewMeter(sent func() uint64) *Meter {
	m := &Meter{sent: sent, at: time.Now(), bytes: sent()}
	m.busy, m.total = cpuTimes()
	return m
}

// Read gives the bandwidth out, in bits per second, and the processors'
// use, in percent of the machine, since the last read. The latter is only
// known on Linux: 0 elsewhere.
func (m *Meter) Read() (int64, float64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now, bytes := time.Now(), m.sent()
	busy, total := cpuTimes()
	var bandwidth int64
	if elapsed := now.Sub(m.at).Seconds(); elapsed > 0 && bytes > m.bytes {
		bandwidth = int64(float64(bytes-m.bytes) * 8 / elapsed)
	}
	var cpu float64
	if total > m.total && busy >= m.busy {
		cpu = min(100, 100*float64(busy-m.busy)/float64(total-m.total))
	}
	m.at, m.bytes, m.busy, m.total = now, bytes, busy, total
	return bandwidth, cpu
}

// cpuTimes are the time the machine's processors worked, and in all, since
// it started; 0 where the system does not tell.
func cpuTimes() (uint64, uint64) {
	f, err := os.Open("/proc/stat")
	if err != nil {
		return 0, 0
	}
	defer func() { _ = f.Close() }()
	line, err := bufio.NewReader(f).ReadString('\n')
	if err != nil {
		return 0, 0
	}
	return parseCPU(line)
}

// parseCPU reads the first line of /proc/stat: `cpu`, then the time spent in
// user, nice, system, idle, iowait, irq, softirq and steal. The guests' time
// that follows is part of user already.
func parseCPU(line string) (uint64, uint64) {
	const idle, iowait, last = 3, 4, 8
	fields := strings.Fields(line)
	if len(fields) <= iowait+1 || fields[0] != "cpu" {
		return 0, 0
	}
	var busy, total uint64
	for n, field := range fields[1:min(len(fields), last+1)] {
		v, err := strconv.ParseUint(field, 10, 64)
		if err != nil {
			return 0, 0
		}
		total += v
		if n != idle && n != iowait {
			busy += v
		}
	}
	return busy, total
}
