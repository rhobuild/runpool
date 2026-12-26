// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package simulator

import "net/http"

// Route names a kind of call, for a test that breaks it or looks for it.
type Route string

const (
	// Everything is each call that has no fault of its own.
	Everything Route = "everything"
	// Exchange is each of the calls that turn a credential into the token
	// of the Actions service.
	Exchange     Route = "exchange"
	Group        Route = "group"
	Find         Route = "find"
	Create       Route = "create"
	Update       Route = "update"
	Delete       Route = "delete"
	JIT          Route = "jit"
	Open         Route = "open"
	Refresh      Route = "refresh"
	Close        Route = "close"
	Poll         Route = "poll"
	Acknowledge  Route = "acknowledge"
	FindRunner   Route = "find-runner"
	RemoveRunner Route = "remove-runner"
	// Unknown is a call that no other one names.
	Unknown Route = "unknown"
)

const (
	broker     = "broker.actions.githubusercontent.com"
	service    = "/rest/_apis"
	sets       = service + "/runtime/runnerscalesets"
	oneSet     = sets + "/{set}"
	oneSession = oneSet + "/sessions/{session}"
	runners    = service + "/distributedtask/pools/0/agents"
	queue      = "/scalesets/message"
)

var (
	// api is where the REST calls of GitHub are: a host of its own for
	// github.com, and a path of any other host.
	api = []string{"api.github.com", "/api/v3"}
	// actions is the host of the Actions service, which GitHub names in
	// its answer to the registration.
	actions = []string{broker}
)

// routes are the calls that have an answer. The queue has its own path at the
// host of the service, and its token says whose queue it is.
var routes = []struct {
	route        Route
	hosts        []string
	method, path string
	handle       handler
}{
	{Exchange, api, http.MethodPost, "/app/installations/{installation}/access_tokens", locked((*GitHub).installationToken)},
	{Exchange, api, http.MethodPost, "/repos/{owner}/{repository}/actions/runners/registration-token", locked((*GitHub).registrationToken)},
	{Exchange, api, http.MethodPost, "/orgs/{owner}/actions/runners/registration-token", locked((*GitHub).registrationToken)},
	{Exchange, api, http.MethodPost, "/enterprises/{enterprise}/actions/runners/registration-token", locked((*GitHub).registrationToken)},
	{Exchange, api, http.MethodPost, "/actions/runner-registration", locked((*GitHub).register)},

	{Group, actions, http.MethodGet, service + "/runtime/runnergroups/{$}", locked((*GitHub).findGroup)},
	{Find, actions, http.MethodGet, sets, locked((*GitHub).findSets)},
	{Create, actions, http.MethodPost, sets, locked((*GitHub).createSet)},
	{Find, actions, http.MethodGet, oneSet, locked((*GitHub).readSet)},
	{Update, actions, http.MethodPatch, oneSet, locked((*GitHub).updateSet)},
	{Delete, actions, http.MethodDelete, oneSet, locked((*GitHub).deleteSet)},
	{JIT, actions, http.MethodPost, oneSet + "/generatejitconfig", locked((*GitHub).configureRunner)},

	{Open, actions, http.MethodPost, oneSet + "/sessions", locked((*GitHub).openSession)},
	{Refresh, actions, http.MethodPatch, oneSession, locked((*GitHub).refreshSession)},
	{Close, actions, http.MethodDelete, oneSession, locked((*GitHub).closeSession)},
	{Poll, actions, http.MethodGet, queue, (*GitHub).poll},
	{Acknowledge, actions, http.MethodDelete, queue + "/{message}", locked((*GitHub).acknowledge)},

	{FindRunner, actions, http.MethodGet, runners, locked((*GitHub).findRunner)},
	{RemoveRunner, actions, http.MethodDelete, runners + "/{runner}", locked((*GitHub).removeRunner)},
}
