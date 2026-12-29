// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package capsule makes what a job runs in and stays with it to its end: a closed network,
// the gateway that is its one way out, and a container of the job's own image that holds
// the runner and a Docker of its own. It keeps nothing between two calls. What is there is
// what the engine says.
package capsule

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"time"

	"github.com/rhobuild/runpool/v2/internal/egress"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/gateway"
	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

const (
	// CacheFolder is where a job finds what the jobs before it left.
	CacheFolder = "/cache"
	// DockerFolder is where the Docker inside keeps all that it has. It cannot be a layer of
	// a container, on which its own layers would not mount.
	DockerFolder = "/var/lib/docker"
	// readyTime is how long both containers have to say that they are ready. A capsule that tries
	// the inside of a job has protocol.TryTime more.
	readyTime = 3 * time.Minute
	// findTime is how long the engine has to say what a runner has on the machine.
	findTime = 30 * time.Second
	// patience is how many seconds a capsule waits for its credential before it ends by itself.
	patience = 5 * 60
)

// ofGateway is what a gateway takes of the room of its job. The packets of a job are carried
// by the kernel, so its program has little to do once it is ready.
var ofGateway = engine.Limits{Processors: 500_000_000, Memory: 128 << 20, Processes: 128, Log: 1 << 20}

// Least gives the least room that a job may have, its gateway included. Beside that one, the
// runner and the Docker inside get half a processor, 512 MiB and 256 processes. No run has
// measured what they need. A number that proves too high may be lowered later, and none may
// be raised: a file that was accepted would be refused.
func Least() engine.Limits {
	return engine.Limits{
		Processors: ofGateway.Processors + engine.Processor/2, Memory: ofGateway.Memory + 512<<20, Processes: ofGateway.Processes + 256,
	}
}

// Gateway gives what the gateway takes of the room of its job, and the job does not get.
func Gateway() engine.Limits { return ofGateway }

// Engine is what a capsule needs of the engine.
type Engine interface {
	OpenJobNetwork(ctx context.Context, uplink engine.Network, gateway engine.Container) (engine.JobNetwork, error)
	Create(ctx context.Context, c engine.Container) (id string, err error)
	Copy(ctx context.Context, id string, plainTar io.Reader) error
	Start(ctx context.Context, id string) error
	Input(ctx context.Context, id, line string) error
	Output(ctx context.Context, id string, since time.Time, b engine.Bound, each func(line []byte)) (dropped int64, err error)
	State(ctx context.Context, id string) (engine.State, error)
	Wait(ctx context.Context, id string) (engine.State, error)
	Stop(ctx context.Context, id string) error
	Owned(ctx context.Context, of engine.Owner) ([]engine.Object, error)
	Remove(ctx context.Context, o engine.Object) error
	Run(ctx context.Context, gateway string, program []string, input []byte, limit int) (code int, output []byte, dropped int64, err error)
}

// Maker makes the capsules of one controller.
type Maker struct {
	Engine       Engine
	Image        string // the controller's own, from which each gateway starts
	Files        fs.FS  // the root of that image
	Architecture string // of the machine, in the words of Go
}

// Job is what a capsule is made for.
type Job struct {
	Instance, Runner string
	Image            engine.Image // which engine.Obtain gives
	Wall             engine.Wall
	Limits           engine.Limits // of the capsule and its gateway together
	Cache            string        // the volume that outlives the job, or none
	Uplink           engine.Network
	Reach            egress.Reach // what the job may reach
	// Variables are those of its profile, each as NAME=value. One of them wins over the
	// one of the image with its name.
	Variables []secret.Text
	Files     []File // of its profile
	// Try has the capsule do what a job does with Docker before it is ready, or say what it could
	// not. Such a one gets no credential, since a job would find what is left of it.
	Try bool
}

// Tell is what is told while a capsule lives. Both may be called at any moment, by more
// than one goroutine, and neither may wait.
type Tell struct {
	Busy    func()          // the runner has a job; it is said again each minute
	Trouble func(err error) // something that ends nothing. It has no word of the job
}

// Credential gives what lets the runner take one job, for the version of the runner that
// the image has. It is asked last, once the capsule waits for it, and whoever gives it
// writes down before that the capsule may have it.
type Credential func(ctx context.Context, runner string) (secret.Text, error)

// Run makes the capsule of a job and gives how it ended. With an error the job never began,
// or nobody knows how it ended. Whatever the answer is, its containers are still there, and
// Remove takes them away.
func (m Maker) Run(ctx context.Context, j Job, ask Credential, tell Tell) (engine.State, error) {
	if j.Image.Architecture != m.Architecture {
		return engine.State{}, fmt.Errorf("the image of the job is for %s, and this machine is %s: it would run by emulation, and say nothing", j.Image.Architecture, m.Architecture)
	}
	ctx, end := context.WithCancel(ctx) // What is heard ends with this call, and not with the time to be ready.
	defer end()
	limit := readyTime
	if j.Try {
		limit += protocol.TryTime
	}
	soon, late := context.WithTimeoutCause(ctx, limit, fmt.Errorf("it was not ready in %s", limit))
	defer late()

	network, err := m.Engine.OpenJobNetwork(soon, j.Uplink, m.gateway(j))
	if err != nil {
		return engine.State{}, fmt.Errorf("the network of the job: %w", err)
	}
	// Both get ready at the same time. The first that cannot ends the wait for the other.
	type ready struct {
		capsule voice
		runner  string
		err     error
	}
	both, stop := context.WithCancelCause(soon)
	defer stop(nil)
	inside := make(chan ready, 1)
	go func() {
		var r ready
		if r.capsule, r.runner, r.err = m.capsule(ctx, soon, both, j, network, tell); r.err != nil {
			stop(r.err)
		}
		inside <- r
	}()
	guide, err := m.route(ctx, both, j, network, tell)
	if err != nil {
		stop(err)
	}
	r := <-inside
	if each := errors.Join(err, r.err); each != nil && soon.Err() != nil {
		return engine.State{}, each // The time was over, and this names the one that was not ready.
	}
	if err := context.Cause(both); err != nil {
		return engine.State{}, err
	}
	// The first that was ready may have ended while the other was not.
	if err := errors.Join(guide.gone(), r.capsule.gone()); err != nil {
		return engine.State{}, err
	}
	credential, err := ask(ctx, r.runner)
	if err != nil {
		return engine.State{}, fmt.Errorf("the credential of the runner: %w", err)
	}
	go m.watch(ctx, guide, tell)
	return m.give(ctx, r.capsule, credential, tell)
}

// Stay takes up the capsule of a runner that may have its credential already, as when a
// controller starts again beside it, and gives how it ended.
func (m Maker) Stay(ctx context.Context, instance, runner string, tell Tell) (engine.State, error) {
	ctx, end := context.WithCancel(ctx) // What is heard ends with this call.
	defer end()
	soon, late := context.WithTimeoutCause(ctx, findTime, fmt.Errorf("the engine did not answer in %s", findTime))
	defer late()
	all, err := m.Engine.Owned(soon, engine.Owner{Instance: instance, Runner: runner})
	var id string
	for _, one := range all {
		switch {
		case one.Kind != engine.KindContainer || one.Owner.Runner != runner:
		case one.Owner.Part == engine.PartCapsule:
			id = one.ID
		case one.Owner.Part == engine.PartGateway:
			go m.watch(ctx, m.listen(ctx, one.ID, theGateway, true, tell), tell)
		}
	}
	if id == "" {
		if err == nil { // An engine that could not say all does not say that it is gone.
			err = engine.ErrNotFound
		}
		return engine.State{}, fmt.Errorf("the capsule of %s: %w", runner, err)
	}
	if err != nil {
		tell.Trouble(fmt.Errorf("what there is of %s: %w", runner, err))
	}
	return m.listen(ctx, id, theCapsule, true, tell).end()
}

// Stop asks the capsule of a runner to end, and the engine ends it when the time of its
// limits is over. Run or Stay gives how it ended. One that is not there is no error.
func (m Maker) Stop(ctx context.Context, instance, runner string) error {
	all, err := m.Engine.Owned(ctx, engine.Owner{Instance: instance, Part: engine.PartCapsule, Runner: runner})
	for _, one := range all {
		if one.Kind == engine.KindContainer && one.Owner.Part == engine.PartCapsule && one.Owner.Runner == runner {
			return m.Engine.Stop(ctx, one.ID)
		}
	}
	return err
}

// Remove takes away all that a runner has on the machine. After an error it is asked again,
// and once more a while after an engine that was lost or had no time to answer: what it
// made then may come later.
func (m Maker) Remove(ctx context.Context, instance, runner string) error {
	if runner == "" {
		return errors.New("remove what is of a runner: it has no name, and what has none is of all")
	}
	all, err := m.Engine.Owned(ctx, engine.Owner{Instance: instance, Runner: runner})
	var its []engine.Object
	for _, one := range all {
		if one.Owner.Runner == runner {
			its = append(its, one)
		}
	}
	return errors.Join(err, engine.RemoveAll(ctx, m.Engine, its))
}

func (j Job) name(part engine.Part) string {
	return "runpool-" + j.Instance + "-" + j.Runner + "-" + string(part)
}

func (j Job) owner(part engine.Part) engine.Owner {
	return engine.Owner{Instance: j.Instance, Part: part, Runner: j.Runner}
}

func (m Maker) gateway(j Job) engine.Container {
	limits := ofGateway
	limits.Stop, limits.Parent = j.Limits.Stop, j.Limits.Parent
	return engine.Container{
		Name: j.name(engine.PartGateway), Owner: j.owner(engine.PartGateway), Image: m.Image,
		Program: []string{Helper, "gateway"}, Rights: engine.RightsGateway,
		Settings: gateway.Settings(), ReadOnly: true, Input: true, Limits: limits,
	}
}

// route gives the gateway its policy, and comes back once the rules of it are in force.
func (m Maker) route(life, soon context.Context, j Job, network engine.JobNetwork, tell Tell) (said voice, err error) {
	policy, err := policyOf(gateway.First, network.Range, j.Uplink, j.Reach)
	if err != nil {
		return voice{}, err
	}
	said = m.listen(life, network.Gateway, theGateway, false, tell)
	given := m.Engine.Input(soon, network.Gateway, string(policy))
	if given != nil {
		given = fmt.Errorf("give the gateway its policy: %w", given)
		if state, err := m.Engine.State(soon, network.Gateway); err != nil || state.Running {
			return voice{}, given
		}
		// It ended before it took the policy, and what it said is the reason.
	}
	if _, err := said.ready(soon); err != nil {
		return voice{}, errors.Join(fmt.Errorf("%s: %w", theGateway, err), given)
	}
	return said, given
}

// watch tells that a gateway ended before its job. The job goes on, with no way out.
func (m Maker) watch(ctx context.Context, gateway voice, tell Tell) {
	<-gateway.ended
	if ctx.Err() == nil {
		tell.Trouble(fmt.Errorf("the job goes on and reaches nothing: %w", gateway.gone()))
	}
}

// capsule makes the container of the job, gives it all that it needs before it starts, and
// comes back once it waits for its credential. runner is the version that its image has.
// both ends before soon when the gateway failed. A container that is being made is waited
// for all the same, since an engine goes on with it and Remove would come too early.
func (m Maker) capsule(life, soon, both context.Context, j Job, network engine.JobNetwork, tell Tell) (said voice, runner string, err error) {
	order := protocol.Order{
		Version: protocol.Version, Gateway: network.Address, User: j.Image.User, Folder: j.Image.Folder, Variables: j.Image.Variables,
		Overrides: j.Variables, Files: orders(j.Files), Try: j.Try,
		Runner: []string{path.Join(j.Image.Folder, "run.sh")}, Listener: path.Join(j.Image.Folder, "bin", protocol.ListenerName), Wait: patience,
	}
	if order.User == "" {
		order.User = "root"
	}
	volumes := map[string]string{DockerFolder: ""}
	if j.Cache != "" || j.Try { // A try has an empty one of its own, since what its profile names may be there.
		order.Cache, volumes[CacheFolder] = CacheFolder, j.Cache
	}
	limits := j.Limits
	limits.Processors -= ofGateway.Processors
	limits.Memory -= ofGateway.Memory
	limits.Processes -= ofGateway.Processes
	limits.Log -= ofGateway.Log
	id, err := m.Engine.Create(soon, engine.Container{
		Name: j.name(engine.PartCapsule), Owner: j.owner(engine.PartCapsule), Image: j.Image.ID,
		Program: []string{protocol.HelperPath, "capsule"}, Network: network.ID, Rights: engine.RightsJob, Wall: j.Wall,
		Volumes: volumes, Input: true, Limits: limits,
	})
	if err != nil {
		return voice{}, "", err
	}
	if err := m.fill(both, id, order, j.Files); err != nil {
		return voice{}, "", fmt.Errorf("give the capsule its files: %w", err)
	}
	if err := m.Engine.Start(both, id); err != nil {
		return voice{}, "", err
	}
	said = m.listen(life, id, theCapsule, false, tell)
	word, err := said.ready(both)
	switch {
	case err == nil:
		return said, word.Runner, nil
	case word.Word != "":
		return voice{}, "", fmt.Errorf("%w: %w", ErrUnready, err)
	}
	return voice{}, "", fmt.Errorf("%s: %w", theCapsule, err)
}

// fill copies into a container what it is given before it starts. The programs are never
// whole in memory: they go as the engine takes them.
func (m Maker) fill(ctx context.Context, id string, order protocol.Order, given []File) error {
	from, to := io.Pipe()
	packed := make(chan error, 1)
	go func() {
		err := pack(to, m.Files, order, given)
		packed <- errors.Join(err, to.CloseWithError(err))
	}()
	err := m.Engine.Copy(ctx, id, from)
	// With the reader closed the writer ends, whatever the engine left unread.
	closed := from.Close()
	if failed := <-packed; failed != nil && !errors.Is(failed, io.ErrClosedPipe) {
		return failed
	}
	return errors.Join(err, closed)
}

// give sends the credential, and stays until the capsule ends.
func (m Maker) give(ctx context.Context, said voice, credential secret.Text, tell Tell) (engine.State, error) {
	if err := m.Engine.Input(ctx, said.id, credential.Reveal()); err != nil {
		// It may have arrived all the same, and then a job runs. If not, the capsule ends by
		// itself once it has waited enough.
		tell.Trouble(fmt.Errorf("the credential may not have reached the capsule: %w", err))
	}
	return said.end()
}
