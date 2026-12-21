## Context

A partial download of the example ARM64 kernel retains its Linux magic and can pass startup. Clients then connect to a service with an unusable kernel.

## Decisions

Read the PE offset from the existing 64-byte header of an EFI-stub Image. Read the COFF header and walk its fixed-size section records through the already-open descriptor. Compare raw offsets and lengths using widened arithmetic. A section can occupy more space in memory than it does on disk. Linux Image runtime size includes zero-filled memory and cannot serve as a file length.

## Compatibility and failure handling

Plain ARM64 Images keep the magic and payload checks. Architecture selection continues to send x86-64 ELF kernels to PVH validation. The parser needs only metadata and does not read section payloads.
