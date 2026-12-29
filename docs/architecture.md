# Architecture

This page says what the programs of Runpool are made of. The decisions behind it, with
their reasons, are in the [records](adr/README.md).

## The shape

```text
cmd/runpool                            the controller and the commands of an operator
    -> internal/command                one tree of commands, with their options and exit codes
        -> internal/config             the configuration, which is read whole or refused
        -> internal/migration          what an older version left, and the way from it
        -> internal/controller         joins the parts of the program that serves
            -> internal/runners        how many runners there are, and the life of each one
            -> internal/scalesets      the scale sets that GitHub has to hold
            -> internal/runnerimage    the image in which the next runner of a profile begins
            -> internal/capsule        the network, the gateway and the container of one job
            -> internal/isolation      the check that the machine keeps a job in
            -> internal/disk           how much is free where jobs write
            -> internal/hostnet        the networks, addresses and links of a machine
            -> internal/state          what stays from one start to the next, in SQLite
            -> internal/githubactions  the calls to GitHub
            -> internal/engine         the port of the container engine
                -> internal/engine/docker
                                       its one adapter
        -> internal/doctor             what would keep a controller from serving
        -> internal/status             the document of an instance, and its page
        -> internal/uninstall          takes away what an instance made
    -> internal/version                the version and the commit of the program

cmd/runpool-helper                     pid 1 in the container of a job and in its gateway,
                                       for Linux alone
    -> internal/helper                 the life of a capsule, from its order to its end
        -> internal/helper/protocol    what the controller and the helper say to each other
    -> internal/gateway                the one neighbour of a capsule: its rules and its names
        -> internal/egress             what a job may reach
    -> internal/isolation/probe        tries from inside what a job must not reach
        -> internal/isolation/witness  which numbers reached a machine, and who sends them
        -> internal/hostnet
    -> internal/netroute               by which way a container sends, and whom it asks for names
```

The small packages that several of these share are not in the tree. The comment of each
package says what it is for.

`internal/controller` is the one place that joins what decides to what acts.
`internal/runners` and `internal/scalesets` decide over the runners and the scale sets, and
know neither SQLite, nor Docker, nor the client of GitHub: the arrow never points from them
to one of those. Of the product, `internal/githubactions` alone imports the client of
GitHub, and `internal/engine/docker` alone that of Docker.

The interface `Engine` of `internal/engine`, with the types in the files beside it, is everything
that Runpool may ask of an engine, by its property and never by the name of a driver. `engine.go`
has a second vocabulary. Of that one the programs use the errors, the kinds of an object and the
short form of an id, and nothing calls the rest, the `Client` of `internal/engine/docker` that
speaks it, or `internal/assignment`.

Tests alone import four packages: `internal/githubactions/simulator`, which answers over
HTTP as GitHub does, `internal/engine/enginetest`, which is an engine in memory,
`internal/gateway/gatewaytest`, which has the gateways of that engine, and
`internal/state/statetest`, whose store is a real one that fails when a test asks for it.
They stay out of the product: a server that accepts a known token, or a store that loses
what it was told, has no place in a release.

The programs of the repository itself are in `tools/`, each in a folder: those
that check and build it, the one that writes `docs/cli.md`, and the pins of the
programs of other authors. Of the product they use `internal/atomicfile` and
the words of `internal/helper/protocol` alone, but for `tools/reference`, which
asks `internal/command` for the texts of that page. `Dockerfile`, at the root, is
the recipe of the image. `tools/check` and `tools/retry` are tools of
`go.mod`, since `go tool` keeps the code that a program ends with and the signals
that it gets. `tools/cell/install` is compiled before it runs, as root, and the
others run through `go run`.

## The life of a job

1. **GitHub gives a job to a scale set, and to no runner yet.** `internal/controller/listen` has a
   session for each set. It announces how many jobs the set may have, and hears how many it has.
2. **`internal/runners` holds that number against the runners of the set.** When one is missing and
   fits beside those that are there, it writes a runner down in the state. It pairs none with a job,
   since GitHub gives any job to any idle runner of the set.
3. **`internal/capsule` makes what the job runs in:** a closed network, its gateway and the container,
   with the helper already in it. The helper prepares the container and says when it is ready.
4. **Only then is GitHub asked for a credential,** which serves for that one runner. It goes in by the
   standard input, once the state has that the runner is registered.
5. **When the runner ends, or its time is over,** the state gets how it finished, and the runner is
   removed from the machine and from GitHub. Its place is free once the state has that the machine
   does not hold it any more.

**A job outlives its controller.** The next one reads the rows and leads each runner on from where its
row stands. One that never got its credential has no job to lose, and is taken away. So is what the
machine has of a runner that no row knows.

## Further reading

- [Threat model](threat-model.md): what is protected, from whom, and what nothing stops.
- [Records](adr/README.md): each decision that limits the code, with its reason.
- [Operations](operations.md): every procedure of an operator.
