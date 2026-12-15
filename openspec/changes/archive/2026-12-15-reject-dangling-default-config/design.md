## Context

Stat follows links and reports the same missing-file error for an absent entry and a missing target. The current loop skips both.

## Goals / Non-Goals

Keep discovery priority and existing directory handling. Leave explicit paths and worker initialization unchanged.

## Decisions

Use Lstat for the candidate and only follow links after observing an entry. Skip absence only at the first lookup. Wrap target errors with discovery context. This keeps one lookup for ordinary files and avoids changing Viper extension order.

## Risks / Trade-offs

A previously ignored stale link now blocks startup. Operators can repair it, remove it or specify a file. Concurrent replacement can still fail when opening the selected file and must not trigger fallback.
