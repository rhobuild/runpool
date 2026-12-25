// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package simulator

import (
	"net/http"
	"time"
)

// session is what a set hears its messages by. A set has one at a time.
type session struct {
	id, owner string
	set       *scaleSet
	made      time.Time
	// held counts the polls in progress, and heard is when the last one
	// ended.
	held  int
	heard time.Time
}

// alive reports whether a session still keeps its set. One whose owner died
// does so until it has been silent for as long as GitHub waits.
func (g *GitHub) alive(s *session) bool {
	return s != nil && (s.held > 0 || time.Since(s.heard) < g.behavior.SessionLife)
}

// hear keeps that the owner of a session was heard now, and looks at the rules
// again when he has been silent for as long as his session lives.
func (g *GitHub) hear(s *session) {
	s.heard = time.Now()
	g.after(g.behavior.SessionLife, func() {})
}

func (g *GitHub) openSession(c *call) answer {
	return g.withSet(c, func(s *scaleSet) answer {
		var in struct{ OwnerName string }
		if err := c.read(&in); err != nil {
			return refuse(http.StatusBadRequest, "", "%v", err)
		}
		if g.alive(s.session) {
			return refuse(http.StatusConflict, "RunnerScaleSetSessionConflictException",
				"The runner scale set %s already has an active session for owner %s.", s.name, s.session.owner)
		}
		s.session = &session{id: g.uuid(), owner: in.OwnerName, set: s, made: time.Now()}
		g.hear(s.session)
		count := g.statistics(s)
		if g.behavior.OpensAtZero {
			count = statistics{}
		}
		return g.tell(s.session, count)
	})
}

// tell gives a session as its owner needs it, with a new token for its queue.
func (g *GitHub) tell(s *session, count statistics) answer {
	return reply(http.StatusOK, map[string]any{
		"sessionId":       s.id,
		"ownerName":       s.owner,
		"runnerScaleSet":  g.view(s.set),
		"messageQueueUrl": "https://" + broker + queue,
		"messageQueueAccessToken": g.secret(grant{purpose: forQueue, session: s,
			until: time.Now().Add(g.behavior.QueueTokenLife)}),
		"statistics": count,
	})
}

// withSession finds the session that a call names, which is the one that its
// set has now or none.
func (g *GitHub) withSession(c *call, do func(*session) answer) answer {
	return g.withSet(c, func(s *scaleSet) answer {
		if s.session == nil || s.session.id != c.PathValue("session") {
			return refuse(http.StatusBadRequest, "RunnerScaleSetSessionExpiredException",
				"The session identifier %s is not valid.", c.PathValue("session"))
		}
		return do(s.session)
	})
}

func (g *GitHub) refreshSession(c *call) answer {
	return g.withSession(c, func(s *session) answer {
		g.hear(s)
		return g.tell(s, g.statistics(s.set))
	})
}

func (g *GitHub) closeSession(c *call) answer {
	return g.withSession(c, func(s *session) answer {
		s.set.session = nil
		return answer{status: http.StatusNoContent}
	})
}
