// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"math/rand/v2"
	"testing"
	"time"
)

// comes makes the jobs of a set come by themselves: one in so many seconds, and
// each as long as said, both drawn.
func (m *model) comes(id int64, draw *rand.Rand, every, lasts float64) {
	s := m.set(id)
	seconds := func(n float64) time.Duration { return time.Duration(n*1000) * time.Millisecond }
	s.arrivals = func() (time.Duration, time.Duration) {
		return seconds(draw.ExpFloat64() * every), seconds(max(20, draw.ExpFloat64()*lasts))
	}
	s.next = &modelJob{queued: m.now}
	s.arrive()
}

// Days of work on four machines: GitHub never ends a job for want of a runner,
// and each set runs its jobs.
func TestTheModel(t *testing.T) {
	type set struct {
		cores        int64
		every, lasts float64
	}
	light := make([]set, 10)
	for i := range light {
		light[i] = set{4, 3000, 300}
	}
	for _, c := range []struct {
		name  string
		cores int64
		days  time.Duration
		sets  []set
		// used is the least part of the machine that has to be at work.
		used float64
	}{
		{"one_place_long_jobs", 4, 2, []set{{4, 1500, 1800}, {4, 6000, 1800}, {4, 20000, 900}}, 0.95},
		{"the_whole_machine", 16, 1, []set{{4, 100, 380}, {4, 400, 380}, {16, 7200, 1200}}, 0.78},
		{"one_busy_three_quiet", 8, 1, []set{{4, 200, 400}, {4, 3600, 400}, {4, 7200, 300}, {4, 20000, 300}}, 0.80},
		{"ten_light", 12, 1, light, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			for _, seed := range []uint64{7, 11, 23} {
				for _, front := range []bool{true, false} {
					for _, tells := range []bool{true, false} {
						m := newModel(t, c.cores)
						m.backInFront, m.tells, m.seen = front, tells, 3*time.Second
						for i, set := range c.sets {
							m.add(set.cores)
							m.comes(int64(i+1), rand.New(rand.NewPCG(seed, uint64(i))), set.every, set.lasts)
						}
						m.run(c.days * 24 * time.Hour)
						used := m.used / (c.days * 24 * time.Hour).Seconds()
						t.Logf("seed %d, back in front %t, ends told %t: %.3f used, a set served %d times before another",
							seed, front, tells, used, m.overtaken)
						if used < c.used {
							t.Errorf("%.3f of the machine was used, and at least %.2f was expected", used, c.used)
						}
						for _, s := range m.sets {
							t.Logf("  set %d: %d done, %d went back, %d ended, %d runners for nothing, %s the longest wait",
								s.id, s.done, s.misses, s.lost, s.empty, s.longest.Round(time.Second))
							if s.lost > 0 {
								t.Errorf("GitHub ended %d jobs of set %d", s.lost, s.id)
							}
							if s.done == 0 {
								t.Errorf("set %d ran no job", s.id)
							}
						}
					}
				}
			}
		})
	}
}

// Machines, sets and work that are drawn, half of them with sessions that close,
// sets that are held and restarts. No step has a runner more than the machine
// has room for, nor two answers for one state. While a job of a set waits, no
// other set is served without end: it gets at most the places of the machine and
// a turn for each set. When no more jobs come none is left, and GitHub has ended
// next to none for want of a runner.
func TestADrawnMachineServesEverybody(t *testing.T) {
	var done, lost, calmly, ended int
	for seed := range uint64(80) {
		draw := rand.New(rand.NewPCG(seed, 24))
		calm := seed%2 == 0
		whole := int64(2 + draw.IntN(15))
		m := newModel(t, whole)
		m.strict, m.backInFront, m.tells = true, draw.IntN(2) == 0, draw.IntN(2) == 0
		m.behind, m.seen = time.Duration(draw.IntN(30))*time.Second, time.Duration(seed%9)*time.Second
		for i := range 2 + draw.IntN(6) {
			m.add(1 + draw.Int64N(whole))
			m.comes(int64(i+1), draw, 30+3000*draw.Float64()*draw.Float64(), 20+900*draw.Float64())
		}
		for range 12 {
			m.run(m.now.Sub(at(0)) + time.Duration(1+draw.IntN(1200))*time.Second)
			s := m.sets[draw.IntN(len(m.sets))]
			switch what := draw.IntN(4); {
			case calm:
			case what == 0:
				s.closed = !s.closed
				clear(s.passed)
			case what == 1:
				s.held = !s.held
				clear(s.passed)
			case what == 2:
				m.seats = Seats{}
			}
		}
		for _, s := range m.sets {
			s.closed, s.held, s.next = false, false, nil
		}
		m.run(m.now.Sub(at(0)) + 200*time.Hour)

		most := int(whole) + len(m.sets)
		if !calm || !m.tells {
			most *= 2 // the last job of a set may hide the next one for a minute
		}
		if m.overtaken > most {
			t.Errorf("machine %d: a set was served %d times while a job of another one waited, and at most %d were expected",
				seed, m.overtaken, most)
		}
		for _, s := range m.sets {
			if s.unserved() || len(s.jobs)+len(s.boots) > 0 {
				t.Errorf("machine %d: set %d has %d jobs at GitHub, %d here and %d runners at the end",
					seed, s.id, len(s.queue), len(s.assigned), len(s.jobs)+len(s.boots))
			}
			if calm {
				calmly, ended = calmly+s.done, ended+s.lost
			}
			done, lost = done+s.done, lost+s.lost
		}
	}
	t.Logf("%d jobs ran, and GitHub ended %d; with nothing else going on, %d and %d", done, lost, calmly, ended)
	// A job of a large size is heard by going back once, and one of many has that
	// luck three times.
	if ended*1000 > calmly {
		t.Errorf("GitHub ended %d jobs beside %d that ran, and one in a thousand is the most", ended, calmly)
	}
}
