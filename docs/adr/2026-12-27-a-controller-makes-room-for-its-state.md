# A controller makes room for its state on a disk that its jobs filled

- Date: 2026-12-27

## Status

Accepted.

## Context

The state is on the disk where the jobs write, unless an operator gives it another. To open a store
that others may use at the same time, SQLite makes two files beside it and fills one of them, also
to read. So on a disk with no byte or no file left
[the state](2026-12-26-the-state-is-one-file-that-grows-by-forms.md) does not open. The room is in
what ended runners left, which a controller removes once it has read in its state how each of them
stands.

## Decision

- **When the disk has no room for the state, a controller removes the runners of its instance that
  do not run,** and opens the state once more. It does so once in each start.
- **The folder is held all the while,** and
  [the instance too](2026-12-27-one-controller-of-an-instance-on-a-machine.md). So nobody comes
  between the two tries, and with another controller of the instance nothing is removed.
- **The state is read whole before anything is removed,** the file with its log, through files that
  take no change and with the index of the log in memory. So nothing is made beside it, and a state
  that is damaged, foreign, newer or may not be written loses nothing: it stays closed whatever the
  room. SQLite takes those files for ones that it may write, since it reads less of a state that it
  may not: no rule of a table, and not that the first page asks for a later SQLite.
- **The file alone is no proof of damage.** SQLite takes the log into it from the first page on. So a
  controller that ended on a full disk may leave a file that is shorter than it says, and the rest is
  in the log.
- **A runner stays while one of its containers runs,** but for its gateway, which goes on when the
  job is over. It stays too when the engine could not say all that there is, and its capsule is not
  in the answer. A cache volume always stays, and so does what is of no runner.
- **The disk is asked, and not guessed.** SQLite has one error for a disk that is full, one that
  fails and a permission. So a controller writes 1 MiB in the folder and gives it back, and only the
  system's own word for no room counts.
- **With any other failure nothing is removed,** and a first start removes nothing either: what is on
  the machine is of other instances.
- **All the runners are removed at the same time,** and the engine has 5 minutes. So one that does not
  leave keeps no other, and a start beside an engine that hangs ends.
- **Each runner that is removed is a line of the log,** with its exit code and its end if it ran.

## Consequences

- **How a runner that was removed so ended is in the log alone.** Its job is not in the history.
- **With the state on a disk of its own, what is removed may give it no room.** The start is refused
  all the same, and what is lost is how ended runners ended. By the numbers that the system gives of
  a disk nobody can say that two folders share their room, and a controller that took them for apart
  would never start.
- **No lock is taken as the state is read this way.** What a command writes in that very moment may be
  read halfway and look like damage. That start is refused, and the next one reads it again.
- **A job that runs and fills the disk keeps its controller from starting until it ends.** Docker
  starts the controller again, and each start tries.

## Alternatives considered

| Form | Why not |
| --- | --- |
| A file that keeps some room, and is deleted when it is needed | It serves once. A job that writes on takes that room too, and then nothing makes the file again |
| To serve with the index of the log in memory | SQLite does it only for a program that lets no other in, so no command could read the state while the controller works |
| To read the state by a connection that may write, and lets no other in | As it ends, SQLite takes the log into the file, also of a state that is damaged, foreign or newer. And a command that reads would keep it out |
| To let go of the folder, clean, and begin again | Another controller could come in between, and lose what it has just made |
| To remove everything of the instance | A job that runs would end for a disk that others filled |
| To leave it to the operator | No job is taken until somebody comes, for what a controller does by itself once its state is open |
