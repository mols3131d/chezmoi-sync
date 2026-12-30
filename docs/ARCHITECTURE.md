# `chezmoi-sync` Architecture

## Overview

The target architecture has three components. The CLI calls the Syncer and the Recoverer. The Syncer depends on the Recoverer, never the reverse.

## CLI

Parses arguments, routes commands, and reports results and exit codes.

## Syncer

Handles `status`, `update`, and `sync`. It plans, applies, and verifies changes. Before writing, it asks the Recoverer to preserve the state needed for recovery.

## Recoverer

Manages snapshots, restores previous states, and reconciles interrupted writes. Its internal `Journal` records each write before it starts and tracks it through final verification.
