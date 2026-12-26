// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package result holds what the trial has to say: one line for each thing
// that is asked, and a verdict that fails when one of them is missing.
package result

// Asked is one thing that a cell of the trial has to answer.
type Asked struct {
	Name string
	// Told says that any whole answer will do: the line records a fact, and
	// what follows from it is decided by a person. Every other must be yes.
	Told bool
	What string
}

// The names of the lines. Whoever writes a line and whoever reads it take
// the name from here.
const (
	Engine      = "engine"
	HostState   = "host-state"
	Emulators   = "emulators"
	GatewayOwn  = "gateway-image"
	Routes      = "gateway-rules"
	Github      = "controller-reaches-github"
	Interfaces  = "controller-reads-interfaces"
	News        = "controller-hears-changes"
	Witness     = "controller-is-witness"
	Ready       = "capsule-ready"
	Busy        = "capsule-busy"
	Code        = "exit-code"
	NoOrder     = "no-order"
	NoOrderAway = "no-order-engine-away"
	Nothing     = "nothing-left"
	Secret      = "credential-hidden"
	Path        = "job-path"
	Called      = "job-calls-the-machine"
	Refused     = "closed-address-refused"
	Answers     = "docker-answers"
	Network     = "container-network"
	Service     = "service-port"
	Build       = "build"
	Other       = "build-other-architecture"
	Memory      = "memory-limit"
	Cache       = "cache-volume"
	CacheKept   = "cache-kept"
	Download    = "download"
	InputOutput = "input-output"
	Writer      = "rules-writer"
	RulesFour   = "rules-of-docker-ipv4"
	RulesSix    = "rules-of-docker-ipv6"
	RulesOurs   = "rules-of-the-gateway"
	RuleAbsent  = "rule-that-is-absent"
	Ubuntu      = "ubuntu-iptables"

	// The ways in which Docker goes away during a job. A name says whether
	// live-restore is on and, after a kill, the restart policy of the controller.
	RestartOff    = "restart-live-restore-off"
	RestartOn     = "restart-live-restore-on"
	KillOffUnless = "kill-live-restore-off-unless-stopped"
	KillOffAlways = "kill-live-restore-off-always"
	KillOnUnless  = "kill-live-restore-on-unless-stopped"
	KillOnAlways  = "kill-live-restore-on-always"
)

// All is everything that a cell has to answer.
func All() []Asked {
	return []Asked{
		{Name: Engine, What: "the engine has the exact version, and the machine the architecture and system of its name"},
		{Name: GatewayOwn, What: "the controller finds its own container, and the gateway starts from the same image"},
		{Name: Routes, What: "the gateway wrote its rules, read them back and said ready"},
		{Name: Github, What: "the controller, on the machine's network and with no capability, reaches GitHub"},
		{Name: Interfaces, What: "it reads every interface with its addresses, as the machine itself does"},
		{Name: News, What: "it hears a link that comes and one that goes"},
		{Name: Witness, What: "it hears the machine and an open container, and nothing of the job"},
		{Name: Ready, What: "in GitHub's unchanged image the Docker inside starts, and the helper says the runner's version"},
		{Name: Busy, What: "the helper says that a job runs"},
		{Name: Code, What: "the exit code of the job arrives at the controller"},
		{Name: NoOrder, What: "a capsule that gets no credential ends by itself with 79"},
		{Name: NoOrderAway, What: "so does one that lived, by live-restore, through a restart of Docker"},
		{Name: Nothing, What: "no container, network or volume of a job is left"},
		{Name: Secret, What: "the credential came in the environment, and is in no command line"},
		{Name: Path, What: "a job does not find the iptables of Runpool"},
		{Name: Called, What: "the job sent its numbers to the machine, for the witness to hear or not"},
		{Name: Refused, What: "an address of the machine is refused at once, and not by silence"},
		{Name: Answers, What: "the runner's user speaks with the Docker inside"},
		{Name: Network, What: "a container on the job's network finds a service by its name"},
		{Name: Service, What: "a service answers on the port that it publishes on localhost"},
		{Name: Build, What: "an image builds, and a step of it downloads"},
		{Name: Other, What: "an image for the other architecture builds, and starts there"},
		{Name: Memory, What: "docker run --memory limits, and more than the limit is killed"},
		{Name: Cache, What: "the volume at /cache is a mount of its own that the job writes"},
		{Name: CacheKept, What: "a later job reads what the first left there"},
		{Name: Download, What: "a large file arrives whole"},
		{Name: InputOutput, What: "input, both outputs and exit code of a container inside pass whole"},
		{Name: Writer, What: "each of the two Dockers wrote its rules with the iptables that it was meant to"},
		{Name: RulesFour, What: "Docker's IPv4 rules are the same by the static iptables and by Ubuntu's"},
		{Name: RulesSix, What: "Docker's IPv6 rules are the same by the static iptables and by Ubuntu's"},
		{Name: RulesOurs, What: "the gateway's rules are the same by both"},
		{Name: RuleAbsent, What: "both say with 1 that a rule is not there, and with 0 that one is"},
		{Name: HostState, What: "the machine's links, routes, rules, settings and Docker are as before the jobs"},
		{Name: Emulators, Told: true, What: "the machine's list of emulators before and after the jobs"},
		{Name: Ubuntu, Told: true, What: "the version of Ubuntu's iptables that was compared"},
		{Name: RestartOff, Told: true, What: "a restart of Docker during a job, without live-restore, and a controller with always"},
		{Name: RestartOn, Told: true, What: "a restart of Docker during a job, with live-restore, and a controller with always"},
		{Name: KillOffUnless, Told: true, What: "a Docker that is killed during a job, without live-restore, and a controller with unless-stopped"},
		{Name: KillOffAlways, Told: true, What: "a Docker that is killed during a job, without live-restore, and a controller with always"},
		{Name: KillOnUnless, Told: true, What: "a Docker that is killed during a job, with live-restore, and a controller with unless-stopped"},
		{Name: KillOnAlways, Told: true, What: "a Docker that is killed during a job, with live-restore, and a controller with always"},
	}
}
