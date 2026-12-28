// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package simulator

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"time"
)

// firstMessage is the number of the first message of each queue.
const firstMessage = 100000001

// message is one that a set was given and has not acknowledged.
type message struct {
	id   int
	body string
	// wakes answers the poll in progress, and after is how many polls had
	// come when the message was made.
	wakes bool
	after int
}

// event is what one message says of one job.
type event struct {
	Type       string    `json:"messageType"`
	RequestID  int64     `json:"runnerRequestId"`
	Repository string    `json:"repositoryName"`
	Owner      string    `json:"ownerName"`
	JobID      string    `json:"jobId"`
	Workflow   string    `json:"jobWorkflowRef"`
	Name       string    `json:"jobDisplayName"`
	Run        Run       `json:"workflowRunId"`
	EventName  string    `json:"eventName"`
	Labels     []string  `json:"requestLabels"`
	Queued     time.Time `json:"queueTime"`
	Assigned   time.Time `json:"scaleSetAssignTime"`
	Started    time.Time `json:"runnerAssignTime"`
	Ended      time.Time `json:"finishTime"`
	RunnerID   int       `json:"runnerId"`
	RunnerName string    `json:"runnerName"`
	Result     string    `json:"result"`
}

// send puts one message in the queue of a set.
func (s *scaleSet) send(how Notice, events ...event) {
	if how == Untold {
		return
	}
	body, err := json.Marshal(events)
	if err != nil {
		panic("simulator: " + err.Error())
	}
	s.lastMessage++
	s.messages = append(s.messages, message{id: s.lastMessage, body: string(body), wakes: how == AtOnce, after: s.polls})
}

// statistics are the numbers that a set is told.
type statistics struct {
	Available  int `json:"totalAvailableJobs"`
	Acquired   int `json:"totalAcquiredJobs"`
	Assigned   int `json:"totalAssignedJobs"`
	Running    int `json:"totalRunningJobs"`
	Registered int `json:"totalRegisteredRunners"`
	Busy       int `json:"totalBusyRunners"`
	Idle       int `json:"totalIdleRunners"`
}

func (g *GitHub) statistics(s *scaleSet) statistics {
	n := statistics{Assigned: g.assignedTo(s)}
	for _, r := range g.runners {
		if r.set != s {
			continue
		}
		n.Registered++
		switch r.state {
		case busy:
			n.Busy++
			n.Running++
		case idle:
			n.Idle++
		case registered, connecting, silent, gone:
			// It counts as registered alone, and one that is gone is in no
			// list.
		}
	}
	return n
}

// queueOf is the session whose queue a call may use.
func (g *GitHub) queueOf(c *call) (*session, bool) {
	k, ok := g.presented(c, "Bearer", forQueue)
	return k.session, ok
}

// poll takes the number that the set announces, and holds the call until there
// is a message for it or the time of a poll is over. The number stays when the
// poll ends, whatever ended it.
func (g *GitHub) poll(c *call) answer {
	number, err := strconv.Atoi(c.Header.Get("X-ScaleSetMaxCapacity"))
	if err != nil {
		return refuse(http.StatusBadRequest, "", "a poll announces a number: %v", err)
	}
	last := 0
	if q := c.URL.Query(); q.Has("lastMessageId") {
		if last, err = strconv.Atoi(q.Get("lastMessageId")); err != nil {
			return refuse(http.StatusBadRequest, "", "the last message is no number: %v", err)
		}
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	s, ok := g.queueOf(c)
	if !ok {
		return refuse(http.StatusUnauthorized, "", "the token of the queue serves no more")
	}
	if s.set.session == s {
		s.set.announced = number
	}
	s.set.polls++
	mine := s.set.polls
	s.held++
	defer func() {
		s.held--
		g.hear(s)
		g.observe()
	}()
	g.settle()

	end := time.NewTimer(g.behavior.Hold)
	defer end.Stop()
	for {
		// A set that announces zero hears nothing, and neither does a
		// session that another one replaced.
		if m, ok := s.set.first(last, mine); ok && number > 0 && s.set.session == s {
			return reply(http.StatusOK, map[string]any{"messageId": m.id, "messageType": "RunnerScaleSetJobMessages",
				"body": m.body, "statistics": g.statistics(s.set)})
		}
		changed := g.changed
		g.mu.Unlock()
		over, left := false, false
		select {
		case <-changed:
		case <-end.C:
			over = true
		case <-c.Context().Done():
			left = true
		}
		g.mu.Lock()
		switch {
		case left:
			// The server hears of it a moment before the client has closed its
			// connection, and an answer would still be read.
			return answer{form: none}
		case over:
			return answer{status: http.StatusAccepted}
		}
	}
}

// first is the first message after the last one that the set names, if there is
// one that answers this poll.
func (s *scaleSet) first(last, poll int) (message, bool) {
	var found *message
	for i, m := range s.messages {
		if m.id <= last {
			continue
		}
		if found == nil {
			found = &s.messages[i]
		}
		if m.wakes || m.after < poll {
			return *found, true
		}
	}
	return message{}, false
}

// acknowledge forgets a message, which until then comes again. One that is not
// there is as good as forgotten.
func (g *GitHub) acknowledge(c *call) answer {
	s, ok := g.queueOf(c)
	if !ok {
		return refuse(http.StatusUnauthorized, "", "the token of the queue serves no more")
	}
	s.set.messages = slices.DeleteFunc(s.set.messages, func(m message) bool {
		return strconv.Itoa(m.id) == c.PathValue("message")
	})
	return answer{status: http.StatusNoContent}
}
