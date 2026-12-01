---
status: accepted
date: 2026-10-24
---

# Deleting an application deletes what it owns, and its secret values after

Deleting an application used to fail as soon as the application had been deployed, on a foreign key from its live-version records. An application never deployed could be deleted, but its versions, deploys and secrets stayed behind with no application. We decided that deleting an application deletes everything it owns: its deploys with their steps, logs and satellite jobs, what is live where, its versions and their artifacts, its open values and its application-scoped secrets. It happens in one transaction under the application's row lock, after the If-Match check, and is refused while a deploy of it has not finished.

What it owned outside the database is removed **after** the transaction commits: the values Launchbay stored for its managed secrets, and its artifacts' objects in storage. A failure there is logged and does not undo the delete.

This reverses the order deleting a single secret uses, which removes the stored value first so that a failure leaves a secret the user can still see and delete again. Removing values first here would mean that a delete refused afterwards — a stale ETag, or a deploy that has not finished — had already destroyed the values of secrets that still exist. Of the two failures, a stored value nothing points at is the safer one: it is unreachable through the API, and it holds nothing a live secret needs.

## Considered options

- **Refuse to delete an application with history.** Rejected: nothing would let anyone get rid of a used application.
- **Archive instead of delete.** A larger change, touching every query that lists applications. It may still come; it is not what delete means today.
- **Cascading foreign keys.** Rejected for now: secret values and artifact objects live outside the database and need the cleanup anyway, and an explicit delete in the repository says what goes in one place.

## Consequences

- A deleted application's deploy history is gone for good. The confirmation in the GUI and the `delete_application` description say so.
- A backend an operator has since removed keeps its values, as when a single secret is deleted.
- Organization- and application-group-scoped secrets are never touched, even when only this application used them.
