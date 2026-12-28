# A command takes the place of the controller, and changes nothing before it has it

- Date: 2026-12-28

## Status

Accepted.

## Context

An uninstall removes what an instance made, so it needs [the state](2026-12-26-the-state-is-one-file-that-grows-by-forms.md)
as a controller has it: to write in it, and at the end to delete it. A controller that started
meanwhile, on the same folder or on a copy of it, would make what the command has just removed, or
remove what it still judges. And whoever types such a command may be on the wrong folder, or on a
state that no controller serves any more.

## Decision

- **Such a command has all that keeps a second controller out:** the lock of the folder, and
  [the name of the instance](2026-12-27-one-controller-of-an-instance-on-a-machine.md) on the network
  of its machine. It has both until it closes the state, and the kernel takes them back when it is
  killed. A controller and a command refuse each other in the same words, whoever came first.
- **It makes no state and moves none forward.** A folder with no state, and a state of an older or of
  a newer version, are refused. The way on from an older one is a start of the controller.
- **It names its instance, and is refused on the state of another one.** Whoever typed it may be on
  the wrong folder, and what was changed last there may be in the log alone. So the two are compared
  before the name is taken and before SQLite may write.
- **It has the name before SQLite may write in the state.** As SQLite closes a state that it may
  write, it takes the log into the file, and it leaves two files beside one that it only reads. So
  the command reads whose the state is through files that take no change, as
  [a controller on a full disk](2026-12-27-a-controller-makes-room-for-its-state.md) does. A controller
  has the name before it moves a state forward, so a copy on which it is refused keeps its form.
- **A command that does not get the state leaves the folder as it was.** All that may keep it out
  comes before SQLite may write, and the last of it is a question to the disk, by writing 1 MiB and
  giving it back: SQLite may change a state before it finds that the disk is full. Only the empty file
  of the lock may be new.
- **It undoes no change that was cut.** A state that was a copy until now has a journal beside it,
  where others have a log, and a kill may leave a change there to undo. SQLite undoes it before it
  reads anything, so to know whose that state is would change it. The command is refused, and the way
  on is a start of the controller.
- **It makes no room.** On a disk that is full it says so, and removes nothing. Only a controller
  makes room: how a runner ended is in what it would remove, and the command has not yet judged
  whether it may go on.
- **A damaged state opens as long as it says its instance.** To give an instance up needs no repair
  first, and what it made can be found by its labels. The state says that it is damaged to whoever
  asks, and a command that acts on what is in it asks before it acts: SQLite may answer with fewer
  rows than there were, and with no error. A state that does not say its instance is refused.

## Consequences

- While the command works, a controller that Docker starts again is refused each time.
- Once it has the state, a command may still refuse to go on, as when jobs run. What the state says is
  the same then, and what was in its log is in the file.
- An uninstall on a full disk needs a start of the controller first, which makes the room.
- The state is read before any lock of SQLite is taken. What another command writes in that very
  moment may be read halfway, and look like damage or like a change that was cut. The command is
  refused then, and reads it again the next time.
- When others fill the disk between the question and the opening, the command is refused late. SQLite
  may have made its files beside the state by then, and what the state says is the same.
- A program that has the same state open to read closes it first. The system takes from a program all
  the locks that it has on a file as soon as it closes that file once.

## Alternatives considered

| Form | Why not |
| --- | --- |
| The lock of the folder alone | It says nothing of a copy of the folder, whose controller has the same containers and the same scale sets |
| To open the state and take the name after | A command that is refused has then changed the folder that it was refused for |
| To compare the instance once the state is open | The folder of the other instance has changed by then |
| To undo a change that was cut, and take the name after | The same, and that folder may be the copy of an instance that another program serves |
| To make room as a controller does | It would remove things before the command knows whether it may touch anything |
| To refuse each state that is damaged | What the instance made would have to be found and removed by hand |
| To open a damaged state and say so in the log alone | The command goes on by rows that may be too few, and what they lack is left with no owner |
