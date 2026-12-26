# Architecture decision records

A record says one decision that limits what the code may do, and why. The name of its file,
`<date>-<title>.md`, has the day of the decision and its title.

- **Its sections** are Status, Context, Decision and Consequences, and Alternatives considered where
  options were weighed.
- **Its status** is Accepted, or Superseded with a link to the record that took its place. Only the
  status ever changes, and a link to what moved.
- **Accepted does not say that the code has it.** What a record of version 2 rules and the code does
  not do yet is owed.
- **A decision that changes in any part gets a new record,** which holds the whole of it.
- **A record leaves with what it ruled,** once no other record rests on it. Git keeps it.
- **The records of version 1 keep their own words of status,** such as `implemented` and `amended`,
  until they leave with its code.
