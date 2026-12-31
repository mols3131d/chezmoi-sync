# Implementation Rules

## Before changing code

Paths are relative to the repository root.

- Change feature scope: read `docs/INTENT.md`.
- Change component boundaries or dependencies: read `docs/ARCHITECTURE.md`.
- Change writes or recovery: inspect the relevant snapshot, restore, or recovery tests in `tests/e2e`.

## Implementation

- Fix the cause in the component that owns it rather than adding caller workarounds.
- Keep deployment and configuration simple. Make failures easy to detect, diagnose, and recover from.
- Enforce invariants with types when possible. Otherwise validate them at the owning API boundary.
- Handle errors explicitly. Report what failed and how to recover when known.
- Use idiomatic Go names that fit their scope.
- Reserve comments for rationale the code cannot express.

## Verification

- Test behavior, invariants, and required order, not implementation details.
- After code changes, run the short suite. For test commands and suite selection, see `CONTRIBUTING.md`.
