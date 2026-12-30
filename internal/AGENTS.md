# Implementation Rules

## Design Principles

- **Prioritize operability:** Design for easy deployment, configuration, monitoring, debugging, and recovery.
- **Prefer structural solutions:** Use appropriate data structures, algorithms, and abstractions over ad hoc workarounds.

## Implementation Priorities

1. **Enforce invariants:** Prefer compile-time guarantees, runtime validation, and explicit error handling.
2. **Test contracts:** Verify behavior, invariants, and required execution order, not implementation details.
3. **Use idiomatic names:** Prefer clear, concise Go names appropriate to their scope.

## General Rules

- **Prefer code over comments**: Encode constraints in types, APIs, and tests. Reserve comments for rationale that code cannot express.
- **Run tests:** Run `mise run test` after code changes.

## References

- Feature scope: [Intent](../docs/INTENT.md)
- Dependency changes: [Architecture](../docs/ARCHITECTURE.md)
- Write or recovery changes: [Snapshots](../docs/PRE_SYNC_SNAPSHOTS.md)
- Tests: [Development](../docs/DEVELOPMENT.md#build-and-test)
