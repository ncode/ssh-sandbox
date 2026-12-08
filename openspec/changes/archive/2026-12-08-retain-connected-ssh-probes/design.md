## Context

A guest that writes its banner one second after accept can miss a two-second boot deadline because every short read timeout opens another connection and restarts the delay.

## Decisions

Use short bounded attempts to establish the local socket. Once connected to the guest, keep the same buffered reader until it sees the SSH prefix, encounters a real protocol or transport error, or observes shutdown. Preserve every byte peeked for the client and close the socket to interrupt a blocked read on worker exit or context cancellation.

## Verification

- **Slow healthy endpoint.** When a connected endpoint sends its banner after one second within a two-second boot budget, the original connection becomes ready and the relay reads the complete banner exactly once.
- **Early close.** When an endpoint closes without a valid prefix and the next endpoint is ready, the service retries and relays the replacement connection.
- **Silent endpoint.** When a connected endpoint stays silent until cancellation, worker exit, or the boot deadline, the service closes the probe and returns the corresponding cause.
