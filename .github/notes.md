## What's New

Initial alpha MVP release of **Ekken** — a lightweight, local-first workflow automation platform packaged as a single binary (Go + embedded Vue UI).

- **Single Binary & Local Storage**: Self-contained executable with embedded web UI and SQLite database, no external runtime dependencies required.
- **Visual Workflow Editor & Runtime**: Build, validate, and execute workflows with real-time execution updates via SSE.
- **Built-in Nodes**: Includes core nodes for HTTP, Webhook, Timer, Shell, Filesystem, Archive, JSON, String, Array, Math, Currency, If/Else, Delay, Chrome/ChromeDP, FFmpeg, Subtitle, and WhatsApp.
- **Plugin System & Plugin Hub**: Browse, install, reload, and manage external node plugins directly from the UI.
- **Credentials & Profile Security**: Encrypted key-value credential storage for nodes with PIN-protected profile locking.

## Notes

- This is an **alpha** release for early testing; APIs, node schemas, and database structure may change in upcoming releases.
- Prebuilt binaries are available for Linux (`amd64`), macOS (`amd64`, `arm64`), and Windows (`amd64`) along with `checksums.txt`.


