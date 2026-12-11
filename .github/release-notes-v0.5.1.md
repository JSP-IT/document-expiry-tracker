Document Expiry Tracker 0.5.1 is a security update. No other changes.

## Security

- **Go 1.27.5**: the tracker is built with the Go release that fixes six vulnerabilities in the Go standard library reaching its code, among them excessive memory use when parsing forms and uploads (GO-2026-7037, GO-2026-7038, GO-2026-7039, GO-2026-7049, GO-2026-7051, GO-2026-7052). Updating is recommended for every installation.

## Upgrading

No settings or database changes. Replace the binary or the image and restart.

Use `ghcr.io/jsp-it/document-expiry-tracker:0.5.1` (or `:0.5`). Check the downloads with `sha256sum -c SHA256SUMS --ignore-missing`.
