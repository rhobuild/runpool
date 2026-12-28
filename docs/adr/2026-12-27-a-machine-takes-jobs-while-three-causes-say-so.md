# A machine takes jobs while three causes say so

- Date: 2026-12-27

## Status

Accepted.

## Context

A job is started on a machine that has room on its disks, whose own networks are known, so that they
are closed to the job, and that was seen to keep a job in. Each of the three is looked at by a part of
the controller of its own, at its own times, and each can fail, or stand still while the others go on.
The state says to an operator whether jobs start and why not, and it may refuse a change when a disk
is full or hangs.

GitHub gives a job to a machine that announces room, and takes it back when no runner comes. So a
machine that opens and closes costs the jobs that come in between.

## Decision

- **One judge has the word of each cause: the disk, the networks and the isolation.** No job starts
  before each of them has said yes to this controller, and a single no closes the machine. Runners
  that are there go on.
- **A no closes the machine in memory at once, and is written after.** The machine opens only once the
  state has that it is open. So while the state says that no job starts, none does but one whose start
  had begun as the no came. One loop alone writes, and asks a state that refused again after five
  seconds.
- **A yes holds for a time that its cause gives with it,** from the moment of its question and by a clock
  that nobody sets. After it the cause counts as one that says no. So a loop that stands still closes
  the machine, and nobody has to notice it. The answer to an older question undoes no newer one.
- **The state shows the first cause that says no, in a fixed order:** the disk, the networks, the
  isolation. The moment is that of the code that is shown. The log has each of them, also one that is
  behind another, and each code once until the machine takes jobs again.
- **Another start asks each cause again.** A yes of the last one holds nothing. A no is shown until
  its cause has spoken, so its moment is not lost in a controller that starts again and again. The
  log says that it is of the last one, and then has what this one finds. While none says no and one
  has not spoken yet, the code is `starting`, which is no fault.
- **A stop closes the machine through the judge, and for good.** What goes on until the end of the
  stop may still say yes. The state says `stopping`, unless a cause says no.
- **The disks are measured each 30 seconds:** the one of the images and the one of the state, which is
  that of the volumes. A disk has 10 seconds to answer. What answers later is as old as its question,
  so it is no measure, and the disk is asked again. When one disk is low and another does not answer,
  the low one is told.
- **One look that fails says nothing, and the second in a row is a no.** What was found before still
  holds, and the state has why the look failed. A measure is old after three looks, which only a loop
  that stands still comes to.
- **A disk that was low has to have some more before jobs start again.** Under `reserve.freeDisk` none
  starts. They start again with a twentieth more, or with 1 GiB more when that is less, or once the
  disk was not under its reserve for ten minutes. So a disk that stays about its reserve does not open
  and close the machine at each look, and one that never has much more than its reserve serves again.
- **A disk also has a floor of inodes,** which no field sets: 100,000, or a tenth of all in a smaller
  disk. Jobs start again with a twentieth more, or after the same ten minutes. Without an inode free no
  file is made, however many bytes are left. A file system that counts none has no such floor.

## Consequences

- What frees a disk once no job starts is the end of the jobs that run. Images and the volumes of
  caches stay. So whoever collects them goes on while the machine is closed, or it may stay closed for
  ever.
- A disk that an operator gives to the state alone has to keep the reserve free too. One that is
  smaller than the reserve never lets a job start, and the state says which disk it is and how much it
  has.
- A new controller judges a disk by the reserve alone at its first look, since it has seen no disk
  that was low.
- A disk may give no answer for 70 seconds before the machine closes, and jobs start meanwhile.
- A controller that was killed leaves the state as it was, also as open. Whoever reads it looks at the
  signs of life of the controller too.
- When the state refuses for a while, the moment that it shows is when it took the change, and the
  machine was closed before that.
- A measure tells of now, and not of what the jobs that run will still write. They may fill the disk.

## Alternatives considered

| Form | Why not |
| --- | --- |
| Each cause writes its own answer in the state | Two that write one row undo each other, and none knows whether the others have spoken |
| To show the cause that spoke last, or the one that began first | What is shown would change with the order in which the loops happen to pass |
| To start with what the last controller found | A disk may have filled and a network may have come since |
| To compare the moment of the last measure with the time of day | A clock that is put right makes a fresh measure old, or an old one fresh |
| To close at the first look that fails | A disk that answers each second look would open and close the machine each time |
| To wait after each low disk, with no second limit | It holds a machine back that has just freed all its disk |
| The second limit alone, held to what the disk can have | Nobody knows how much that is: some file systems keep a part for root, and what is no job lives there too |
| A field for the second limit, and one for the inodes | Two more numbers that few would know how to choose. What is shown says each limit |
