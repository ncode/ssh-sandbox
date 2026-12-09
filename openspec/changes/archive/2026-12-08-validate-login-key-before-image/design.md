## Context

A missing or invalid login key can cause a whole image download and cache publication before startup reports the configuration error. A registry outage can mask the error altogether.

## Decisions

Separate public-key acquisition from initramfs creation. Perform the existing bounded regular-file and single-record checks once. Keep the validated key in memory across image preparation and use it to create the boot archive. Defer host identity creation until image preparation succeeds.

## Operational considerations

Preserve diagnostics for invalid input and support for valid key files including symlinks. Earlier kernel and backend checks retain their precedence. No new cache format or configuration setting is required.

## Verification

Add packaged checks for key errors and registry request counts, with a valid-key control. Verify authentication uses the selected key across file replacement and run the existing input and package tests.
