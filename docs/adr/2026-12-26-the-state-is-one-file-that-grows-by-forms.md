# The state is one file that grows by forms

- Date: 2026-12-26

## Status

Accepted. It replaces [SQLite driver: modernc.org/sqlite](https://github.com/rhobuild/runpool/blob/v1.3.0/docs/adrs/2026-08-11-sqlite-driver.md) in version 2.

## Context

The state is the only part of Runpool that has to last. A controller may be killed at any moment,
the jobs may fill the disk, and a later version may need other tables. SQLite has to survive four
things, and the tests of `internal/state` hold it to them:

- **a kill:** all that was told as done is there, and no change is cut in half;
- **several processes that write at once:** one waits for another, and each change is kept once;
- **a full disk:** a change that fails leaves nothing, and with room again the next one is kept;
- **a copy while others have the store open:** it also has what is only in the log of SQLite.

## Decision

- **The state is one file of SQLite, `state.db`, in the state volume.** The driver is
  `modernc.org/sqlite`, SQLite carried over to Go: the programs stay static, and no architecture
  needs a C compiler. It and `modernc.org/libc` are one dependency: they change together, and those
  tests judge each change. No package of version 2 outside `internal/state` knows the driver.
- **What a connection asks for is in the address of the file,** so none is ever without it. The log
  (`wal`) with `synchronous=full` keeps what was told as done through a kill and a power cut. A
  change waits before it reads, and not after, when what it read may be old. Foreign keys are
  judged. What SQLite sorts, or may have to undo, stays in memory: a container whose root is
  read-only may have no folder for temporary files, or one that is smaller than the store.
- **A program has one connection,** and every read and every write is in a transaction. A wait for
  another writer ends after 5 seconds, and each transaction has the same limit.
- **One controller holds the folder,** by a lock that the kernel lets go of when the program ends.
  The volume is of one host, since the log of SQLite does not work between two.
- **The file says whose it is and which form it has,** by its `application_id` and `user_version`.
  Both are read before anything is opened for writing. A file with another mark is not changed.
- **A form is a file of SQL, and its number is its place.** The first makes the tables, and each
  later one changes what the one before it made. A new store runs them all.
- **A form that a release had never changes,** since a store says its form by a number alone.
  `TestAPublishedFormKeepsItsBytes` asks for the digest of the forms of each release that the
  changelog names. Until the first candidate of 2.0.0 the first form may still change.
- **All the forms that a store lacks, and the new number, are one transaction.** So the file has at
  each moment the whole form of one version. With one for each form, a failure between two would
  leave a file that neither version serves.
- **The keys are off while the forms run, and are judged at the end.** SQLite makes a table again by
  dropping it, and with the keys on that would empty or delete what points at it. This is the order
  that [SQLite's page](https://www.sqlite.org/lang_altertable.html#otheralter) gives.
- **Only the controller moves a store,** at its start and with the lock held. A command that meets a
  former form says so and changes nothing. One of the former version that asks for no lock may be open
  meanwhile, so each transaction asks for the form again, and is refused when it is another. The move
  has no limit of time: with one, a store that is large for its disk could never move.
- **Before a move to form N the store is copied to `before-form-N.db`,** beside it. `VACUUM INTO`
  writes it while the move holds the lock for writing, so it has all that was told as done. It gets
  that name, and the store moves, once its form is right, SQLite finds it sound and the disk has it.
- **Each try writes the copy again, and one stays.** After a move that failed the former version may
  serve for a week, which an old copy would lack. A move that ends takes away the copy before its
  own, and one that is refused, its own. The copy of a newer form is left alone.
- **Nothing moves a store back.** To go back is to give the copy the name of the store, and to
  delete the log too, which belongs to the file that leaves. What was done since the copy is lost.
  The former version refuses a store that moved, and gives these steps when it can open the copy.
- **`uninstall` deletes the copies first and `state.db` last,** so one that was cut finds the store
  again and ends. The file of the lock stays: without it two programs could hold two of one name.

## Consequences

- A move needs room for the copy and for all that the forms write, in the log and then in the file.
  When they make every table again, that is almost three times the store, beside it.
- A form that changes every row takes memory of about twice the store.
- The tests cut no power: they see that the program waits for the disk at the right moments.

## Alternatives considered

- **`mattn/go-sqlite3`.** It needs a C compiler for each architecture.
- **`ncruces/go-sqlite3`.** It needs none either. It is the way out if this driver fails those
  tests.
- **A library for migrations.** After a failure `golang-migrate` needs a person to
  [force its version](https://github.com/golang-migrate/migrate/blob/master/FAQ.md). `goose` keeps
  the version in a table, and here it is read before anything is opened for writing. Neither makes
  the copy, and what they would save is a loop.
- **Forms that go back.** One that drops a column cannot give back what was in it.
- **To keep every copy.** Each is the whole store, on the disk that the caches of the jobs fill.
- **The backup API of SQLite.** It also copies what was deleted, in steps of no use to this move.
