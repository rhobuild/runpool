// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
)

// TestDockerRestartsDuringAJob: with live-restore the job goes on, and so does the controller. Without it
// Docker stops both, before it goes or once it is back from a kill, and the store says how the job ended.
// Either way another job begins.
func TestDockerRestartsDuringAJob(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ outlives, killed bool }{
		"with live-restore": {outlives: true}, "stopped without it": {}, "killed without it": {killed: true},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				s = s.beside(tc.outlives)
				f, code, told := s.asked(), 0, false
				p := s.run(s.parts(f))
				run := s.runs(10*time.Minute, "linux")
				s.pass(5 * time.Minute)
				up := s.engine.Down(tc.killed)
				if !tc.outlives && !tc.killed {
					p.leaves()
				}
				s.pass(2 * time.Minute)
				up()
				if !tc.outlives {
					if tc.killed {
						p.leaves()
					}
					code, p = stopped, s.run(s.parts(f))
				}
				another := s.runs(time.Minute, "linux")
				s.pass(5 * time.Minute)
				for _, r := range s.rows() {
					told = told || r.Name == s.github.Job(run).Runner && r.ExitCode != nil && *r.ExitCode == code
				}
				if !told || !s.succeeded(another) {
					s.Errorf("another job is %+v, the runners are %+v, and the log says\n%s", s.github.Job(another), s.rows(), s.logged())
				}
				s.pass(20 * time.Minute) // GitHub keeps a runner that went without a word for ten, and is asked ever less often.
				p.leaves()
				s.quiet()
			})
		})
	}
}

// TestTwoMachinesShareOneAddress: each has the jobs that it has room for, and leaves alone what is of the
// other. When one of them goes, the other has all the jobs that come.
func TestTwoMachinesShareOneAddress(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		other := s.beside(true)
		parts := other.parts(other.asked())
		stays, goes := s.run(s.parts(s.asked())), other.run(parts)
		s.pass(time.Minute)
		var jobs []simulator.Run
		for range 6 {
			jobs = append(jobs, s.runs(10*time.Minute, "linux"))
		}
		s.pass(time.Minute)
		if one, two := s.alive(), other.alive(); one != 6 || two != 6 {
			s.Errorf("the machines have %d and %d containers; want on each those of three jobs and of their gateways", one, two)
		}
		goes.leaves()
		for range 3 {
			jobs = append(jobs, s.runs(time.Minute, "linux"))
		}
		s.pass(20 * time.Minute)
		for _, run := range jobs {
			if !s.succeeded(run) {
				s.Errorf("a job is %+v", s.github.Job(run))
			}
		}
		stays.leaves()
		back := other.run(parts)
		s.pass(time.Minute)
		back.leaves()
		s.quiet()
		other.quiet()
	})
}
