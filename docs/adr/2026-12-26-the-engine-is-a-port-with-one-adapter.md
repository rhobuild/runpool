# The engine is a port with one adapter

- Date: 2026-12-26

## Status

Accepted.

## Context

Runpool makes containers, networks and volumes through a container engine, by an API that has every
right on the machine. A wrong call can leave out a limit or a label, leave an object that nobody
finds again, or take one end of a job for another. That a client of that API compiles does not show
what the engine does with a call.

Three answers decide whether a job is over or is held for a person: that a container is not there,
that a name is taken, and that the engine does not answer. A real engine gives each one only when it
is so, and not at the step of a job where a test wants to see it.

Each engine closes a network in a way of its own, and numbers its versions on a scale of its own.

## Decision

### The port

- **`internal/engine` is the engine as Runpool needs it:** what may be asked, and what each answer
  means. It has no client and reaches nothing.
- **Its interface, `Engine`, asks for a property and never names a driver, a runtime or an option.**
  It asks for a network that reaches its own containers alone, and the adapter alone knows how its
  engine gives one.
- **Whoever uses an engine declares the few calls that he needs,** so a fake can answer them. The
  adapter has them all and knows of none of its users.
- **A caller acts on the meaning of an error:** `ErrNotFound`, `ErrAlreadyExists`, `ErrUnavailable`
  and `ErrForeignResource`. What is not there has ended, and what cannot be asked is not decided.
  Any other error is a failure, with the text of the engine.
- **A label proves whose an object is, and a name never does.** The labels are on what is there
  already, and a controller finds by them what the one before it made. So no key or value changes,
  and tests hold each one as a literal. Neither version takes what the other made.

### The adapter

- **In the program, `internal/engine/docker` alone knows Docker's library,**
  `github.com/moby/moby/client` with `github.com/moby/moby/api`: modules with versions of their own,
  which `go.mod` pins. No type of theirs leaves it. No test holds that, so whoever reviews a change
  reads its imports.
- **It agrees with the daemon on the version of the API,** writes and reads the labels, gives each
  error its meaning, and translates what is asked into the options of Docker.

### What an engine has to show

- **One suite accepts an engine.** `enginetest.Suite` holds it to what the port says, and the fake
  of the other tests passes the same cases as a real Docker. `enginetest.RealSuite` has what only an
  engine with a kernel under it can break.
- **It is judged by what it shows, and not by a number that is compared with Docker's.** The adapter
  says which versions of its own engine are supported.
- **It gives a job a network that reaches its own containers alone,** and nothing of the machine. The
  promise that a job has no way out but its gateway rests on that.
- **It passes real input to a program in a container.** The credential of a runner goes in that way,
  so the engine keeps it nowhere. One without it would need a place for the credential, and that
  place would last.

## Consequences

- What only a refusal reaches is tested with no Docker: the fake goes away, loses an answer after
  the work was done, or refuses a call.
- The fake is a second engine to keep. The suite is what keeps it equal to the real one.
- A new version of the library is a change of this border. It lands once the job `docker` of `CI`
  has passed on each machine of `tools/cell`, where the suites of the engine run.
- What a release says of an engine comes from a run on it, and not from the version of a module.
- A second adapter is possible and is not implied. The port earns its place with one engine, that of
  [Docker Engine 29 is the one engine of 2.0.0](2026-12-25-docker-engine-29-is-the-one-engine.md).

## Alternatives considered

- **The types of the library in each package that needs an engine.** The words of one engine would
  be in the whole program, and what a refusal decides could be tried on a live daemon alone.
- **A floor of versions for every engine.** Docker's number says when Docker got a property, and
  nothing of when another engine did.
