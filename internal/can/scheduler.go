package can

import (
	"sync"
	"time"
)

// Scheduler runs the cyclic transmissions of one interface from a single
// goroutine. Deadlines are absolute, so a late wake-up does not shift the
// following periods and the mean period stays at nominal.
type Scheduler struct {
	send   func(Frame) error
	result func(key string, f Frame, err error)

	mu   sync.Mutex
	jobs map[string]*job
	wake chan struct{}
	stop chan struct{}
	done chan struct{}
}

type job struct {
	frame    Frame
	interval time.Duration
	next     time.Time
}

// NewScheduler starts a scheduler. send transmits a frame; result, if not
// nil, is called after every attempt.
func NewScheduler(send func(Frame) error, result func(key string, f Frame, err error)) *Scheduler {
	s := &Scheduler{
		send:   send,
		result: result,
		jobs:   map[string]*job{},
		wake:   make(chan struct{}, 1),
		stop:   make(chan struct{}),
		done:   make(chan struct{}),
	}
	go s.loop()
	return s
}

// Set registers a cyclic transmission or updates an existing one. A new job
// transmits immediately. Updating keeps the existing phase.
func (s *Scheduler) Set(key string, f Frame, interval time.Duration) {
	f.Data = append([]byte(nil), f.Data...)
	s.mu.Lock()
	if j, ok := s.jobs[key]; ok {
		j.frame = f
		j.interval = interval
	} else {
		s.jobs[key] = &job{frame: f, interval: interval, next: time.Now()}
	}
	s.mu.Unlock()
	s.poke()
}

// UpdateData replaces the payload of a registered job without disturbing its
// period. The new bytes go out at the next scheduled transmission.
func (s *Scheduler) UpdateData(key string, data []byte) {
	s.mu.Lock()
	if j, ok := s.jobs[key]; ok {
		j.frame.Data = append([]byte(nil), data...)
	}
	s.mu.Unlock()
}

// Remove stops a cyclic transmission.
func (s *Scheduler) Remove(key string) {
	s.mu.Lock()
	delete(s.jobs, key)
	s.mu.Unlock()
}

// Close stops every transmission. It returns once the scheduler goroutine has
// exited, so nothing is sent after Close returns.
func (s *Scheduler) Close() {
	select {
	case <-s.stop:
	default:
		close(s.stop)
	}
	<-s.done
}

func (s *Scheduler) poke() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Scheduler) loop() {
	defer close(s.done)
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	var due []string
	for {
		now := time.Now()
		due = due[:0]
		var earliest time.Time
		s.mu.Lock()
		for key, j := range s.jobs {
			if !j.next.After(now) {
				due = append(due, key)
				j.next = j.next.Add(j.interval)
				if !j.next.After(now) { // fell behind by a whole period: resynchronise
					j.next = now.Add(j.interval)
				}
			}
			if earliest.IsZero() || j.next.Before(earliest) {
				earliest = j.next
			}
		}
		s.mu.Unlock()

		for _, key := range due {
			select {
			case <-s.stop:
				return
			default:
			}
			// Re-check under the lock: the job may have been removed or its
			// payload changed since it came due.
			s.mu.Lock()
			j, ok := s.jobs[key]
			var f Frame
			if ok {
				f = j.frame
			}
			s.mu.Unlock()
			if !ok {
				continue
			}
			err := s.send(f)
			if s.result != nil {
				s.result(key, f, err)
			}
		}

		wait := time.Hour
		if !earliest.IsZero() {
			wait = time.Until(earliest)
			if wait < 0 {
				wait = 0
			}
		}
		timer.Reset(wait)
		select {
		case <-s.stop:
			return
		case <-s.wake:
		case <-timer.C:
		}
	}
}
