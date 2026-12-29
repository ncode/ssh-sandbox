## Context

The test fills a bounded queue while the first write blocks on an unread pipe. Before writing, the consumer swaps the pending count to zero and attaches it to the event.

## Goals / Non-Goals

Detect overflow regardless of when the writer runs. Preserve the denial, diagnostic and event checks without changing the audit writer.

## Decisions

Read `total` after the producer loop. Each overflow increments it synchronously. A sleep or retry cannot recover a pending count that the writer has already consumed.

## Risks / Trade-offs

- The total includes write failures. Both ends of the pipe stay open and no reader starts until after the assertion, so only overflow can contribute here.
- The total alone cannot prove delivery. Keep checking the first two events for a positive drop count.
