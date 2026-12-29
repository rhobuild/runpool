<!-- "go run ./tools/reference" writes this page. Its texts are those of internal/command: change them there. -->

# Command reference

This is what `runpool --help` and `runpool COMMAND --help` of version 2 print.

Run self-hosted runners of GitHub Actions on this machine. Each job gets a fresh one, which
is removed after it.

A command ends with 0 for a yes, with 1 for a no or when it failed, and with 2 when it was
typed wrongly.

```text
Usage:
  runpool [flags]
  runpool [command]

Available Commands:
  doctor      Judge the configuration, this machine and what GitHub answers before a controller serves
  migrate     Translate a configuration of Runpool 1.x
  serve       Run the controller
  status      Say how the controller of this machine is
  uninstall   Remove this instance of Runpool, or show what it has

Flags:
  -h, --help      help for runpool
      --version   print the version, the commit and the platform of this program

Use "docker compose run --rm runpool [command] --help" for more information about a command.
```

## doctor

Judge the configuration, with each file that it names, this machine and what GitHub has at
each address, as the controller does when it starts, and say what a person has to know
before it serves. It has to run in a container like that of the controller: with the same
mounts, network\_mode: host and the label io.runpool.controller=true, as "docker compose
run --rm" with the service of the controller gives it.

It asks GitHub by the credentials of the configuration, and changes nothing there. It says
which addresses they open, by which word a workflow gets each profile, and which scale
sets a controller would make, keep and take away.

While no controller runs it also checks that a job stays in its networks and in its
limits. For some minutes that starts containers which try to get out, and opens a port
of this machine. It removes all of them. Beside a controller it tells what the state says
of that one and of its check.

It ends with 0 when nothing that it looked at keeps a controller from serving all that
the configuration asks for, also with a warning, and with 1 when something does or could
not be looked at. It asks nothing of the registries of the images, so it does not know
whether they take the credentials, nor whether the jobs of each profile work in its image.

```text
Usage:
  runpool doctor [flags]

Flags:
      --config file   read the configuration from this file (default "/etc/runpool/config.yaml")
      --config-only   look at the configuration and its files alone, and not at this machine or at GitHub
  -h, --help          help for doctor
```

## migrate

Read a configuration of Runpool 1.x and write the one of version 2 on standard output,
for a machine as this one is. What a person has to look at goes to standard error, with
the lines of the old file, and so does each field that version 2 does not have. It
changes no file, and reads neither a secret nor any file that the configuration names.

Send its output to another file, and never over the old one, which the shell would empty
before it is read. This does nothing when config-2.yaml has something already, such as
your corrections:

    test ! -s config-2.yaml && docker compose run --rm -T runpool migrate > config-2.yaml

It ends with 0 when version 2 takes the new file as it is, and with 1 when a person has
to correct something in it first or when nothing could be translated.

```text
Usage:
  runpool migrate [flags]

Flags:
      --config file   read the configuration from this file (default "/etc/runpool/config.yaml")
  -h, --help          help for migrate
```

## serve

Run the controller, which gives this machine the jobs that its configuration asks for.

The first SIGTERM or SIGINT stops it in order, which takes up to 40s: whoever stops
its container has to give it more, since Docker by itself gives it ten seconds.
A second one ends it at once. The jobs that run go on after both, and the next
controller takes them up.

It ends with 0 after a stop in order, with 1 when it cannot start, cannot go on or cannot
stop in that time, and after a second signal with 128 and the number of that signal.

```text
Usage:
  runpool serve [flags]

Flags:
      --config file   read the configuration from this file (default "/etc/runpool/config.yaml")
  -h, --help          help for serve
```

## status

Say how Runpool is on this machine, from its state and its configuration alone. It asks
neither the container engine nor GitHub, so it answers also while they do not.

With no option it prints a page for a person: what needs one and what to do about it,
whether new jobs begin, the room of the machine, the addresses that it serves, the
runners, the images and the last jobs. It ends with 0 whatever that says. Its words may
change at any time, so a program asks with one of these.

--alive is for whatever starts the controller again: it ends with 1 only for what a new
start may mend, when the controller gives no sign of life. A start needs some minutes
before the first one.

--check is for whoever answers for the machine: it ends with 1 when something needs a
person, with one line for each thing, which begins with its code. With nothing to say it
prints nothing.

--json is for a program that shows how the machine is, or keeps it: one document with
all that is known, also of what needs a person, and of the cache volumes and the loops of
the controller, which the page leaves out. It ends with 0 whatever that says. Its fields
are in docs/status-v3.schema.json of the source of this version.

All but --alive have to run on the network of the machine, as the controller does, or
they take that one for stopped. Each ends with 1 when it cannot read the state, and says
why.

```text
Usage:
  runpool status [flags]

Flags:
      --alive         say whether the controller gives signs of life
      --check         name each thing that needs a person
      --config file   read the configuration from this file (default "/etc/runpool/config.yaml")
  -h, --help          help for status
      --json          print all that is known, as a document of JSON
```

## uninstall

Remove this instance of Runpool, or show what it has on this machine and at GitHub: its
runners, scale sets, cache volumes and images, and each container, network and volume
with its labels.

With no --confirm it shows all of it, with the command that removes it, and changes
nothing. That runs beside the controller. It ends with 1 when it could not read all.

With --confirm the controller has to be stopped. Everything is checked before anything
goes: that all is read, that GitHub says of each scale set whether it has it, and that
no runner has a job. When one of these fails nothing is touched.

Then all of it goes, and the state last. An image stays that this machine had before, that
somebody has given a name since, or that something else here needs. When something fails,
or the command is killed, the same command goes on from there.

```text
Usage:
  runpool uninstall [flags]

Flags:
      --config file              read the credentials that delete the scale sets from this file (default "/etc/runpool/config.yaml")
      --confirm name             remove the instance that has this name
  -h, --help                     help for uninstall
      --scale-sets delete|keep   delete the scale sets at GitHub, or keep them there, which needs no credential: delete|keep
      --stop-jobs                end the jobs that still run
```
