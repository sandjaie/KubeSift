# Project status and evidence

Use these records to resume work under the [implementation workflow](engineering/engineering.html#specification).

| Question | Authoritative document |
| --- | --- |
| What is current, blocked or next to execute? | [Tracked checkpoint](../.superpowers/sdd/status.md) |
| What is in scope and how will we know it works? | The approved [specification](superpowers/specs/index.html) and its acceptance criteria |
| Which criteria passed and which checks remain open? | The [validation report](superpowers/validation/index.html) linked from the checkpoint |
| Where are the tasks for work that has a separate plan? | Verified checkboxes in that [plan](superpowers/plans/README.html) |
| What is the intended scope, order and dependency structure? | [Roadmap](roadmap/roadmap.html) |
| Where are detailed local execution notes? | Ignored `.superpowers/sdd/` ledgers; not a portable source of completion evidence |

After verification, link the specification and results from the checkpoint. Record the next step and any blocker. If a plan exists, update its checkboxes with the related work. A fresh clone can resume from the checkpoint, specification and report without creating a plan or another progress ledger.

Update the roadmap only when scope, order, dependencies or phase exit criteria change. Do not put completed-task lists, test results, merge hashes, PR status, completion dates or moving “next/in progress/done” labels there. Documentation indexes may link to the checkpoint and evidence without becoming another progress ledger.

Historical validation reports retain their original evidence and limitations. A later status update must not silently turn an unrun check into a pass.
