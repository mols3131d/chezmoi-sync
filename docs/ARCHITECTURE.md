# `chezmoi-sync` Architecture

## Overview

The target architecture separates command handling, synchronization, and recovery.

```mermaid
flowchart TD
	CLI -->|calls| Syncer
	CLI -->|calls| Recoverer
	Syncer -->|depends on| Recoverer
```

The Recoverer must not depend on the Syncer.

## CLI

Parses arguments, routes commands, and reports results and exit codes.

## Syncer

Handles `status`, `update`, and `sync`. It plans, applies, and verifies changes. Before writing, it asks the Recoverer to preserve the state needed for recovery.

## Recoverer

Manages snapshots, restores previous states, and reconciles interrupted writes. Its internal `Journal` records each write before it starts and tracks it through final verification.
