Fixes the `linux/arm64` container image of 0.2.0, which contained the `amd64` program and did not start on ARM computers (such as a Raspberry Pi or an ARM server). Nothing else changes.

If you run the tracker on an ARM computer, use `ghcr.io/jsp-it/document-expiry-tracker:0.2.1` (or `:0.2`). On `amd64` and with the release binaries, 0.2.0 works as before; updating is still recommended.

Check the downloads with `sha256sum -c SHA256SUMS --ignore-missing`.
