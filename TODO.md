# TODO — Google OAuth & Official Google Nodes

## 1. Core Generic OAuth2 Foundation (Target branch: `main`)

Build a provider-agnostic OAuth2 connector flow so any OAuth2 provider (Google, GitHub, Notion, Slack, etc.) can plug in without node-specific hardcoding.

- [ ] Extend `ConnectionTypeOAuth` in `internal/features/credential/connector.go` to support generic OAuth2 metadata (authorization/token endpoints, default/custom client credentials, scopes, PKCE, loopback callback handling).
- [ ] Implement local OAuth2 loopback callback (`127.0.0.1` / local HTTP endpoint) + encrypted token storage (`access_token`, `refresh_token`, `expiry`, `scopes`) and transparent token auto-refresh in `internal/features/credential/`.
- [ ] Enable `oauth` connectors in `ui/src/features/credentials/components/CredentialDialog.vue` (1-click Connect flow + optional "Advanced: Custom Client ID / Secret or JSON import" for BYO OAuth).
- [x] Generalize connector deletion cleanup hooks (per-provider `ConnectorHooks` instead of singleton `DeleteConnectorHook`).

## 2. Google Connector & Initial Non-CASA Nodes (Target branch: `nodes`)

Start with high-impact, free-to-verify (non-CASA) scopes so non-technical users get 1-click Google Sign-In.

- [ ] Register shared `google` OAuth connector (1 Google connection reusable across all Google nodes; supports default Ekken Desktop OAuth Client ID and optional BYO override).
- [ ] **Batch 1 (Initial verification & demo lineup)**:
  - [ ] **Google Sheets** (`spreadsheets`) — read, append, update rows, create sheet.
  - [ ] **Google Drive** (`drive.file` only — avoid full `drive` to stay CASA-free) — upload, create folder, share, manage app-created files.
  - [ ] **Google Calendar** (`calendar.events`) — list, create/update events (with Google Meet links), reminders.
  - [ ] **Google Docs** (`documents`) — read and generate documents/templates.
- [ ] **Batch 2 (Incremental verification after Batch 1 approval)**:
  - [ ] **Google Forms** (`forms.responses.readonly`) — pull form submissions.
  - [ ] **Google Slides** (`presentations`) — generate slides/certificates from templates.
  - [ ] **Google Tasks** (`tasks`) — manage to-do items.
  - [ ] **Google Contacts** (`contacts`) — search and sync contacts.
  - [ ] **YouTube** (`youtube.upload`, `youtube.readonly`, `youtube.force-ssl`) — upload videos, manage metadata/comments.
  - [ ] **Google Search Console / Analytics** — automated traffic/SEO reports.
- [ ] Keep **Gmail** on existing `nodes/gmail` (browser automation) and `nodes/email` (SMTP/IMAP + App Password) until CASA Tier 2 verification is warranted (or allow BYO OAuth for power users).

## 3. Google OAuth Verification Checklist (Rp0 Setup via Firebase Hosting)

- [ ] Deploy public **Homepage**, **Privacy Policy** (including *Google API Services User Data Policy — Limited Use* disclosure and local-first storage explanation), and **Terms of Service** on Firebase Hosting (`*.web.app`, upgradeable to custom domain later).
- [ ] Verify site ownership in **Google Search Console** (URL-prefix verification via HTML file/meta tag on Firebase Hosting).
- [ ] Configure **Google Auth Platform** (Branding, Authorized Domain, Desktop App OAuth Client ID, Batch 1 scopes only, publish app).
- [ ] Record an **Unlisted YouTube demo video** (English) clearly showing:
  - Clicking Connect in Ekken.
  - Full browser address bar with `client_id` and `scope` parameters during consent.
  - Real end-to-end execution of every requested scope in Ekken.
- [ ] Submit for verification in **Google Auth Platform → Verification Center** with scope justifications and respond to review feedback.

---

## 4. Telegram App Connector & Workflow Nodes (`gotd/td`)

Connect Telegram user accounts via MTProto. Use the same **Credentials → App Connector → scan QR → Create** flow as WhatsApp. The existing BotFather nodes continue to serve bot-token workflows.

- [ ] Register Ekken's Telegram application to obtain its `api_id` and `api_hash`.
- [ ] Set `EKKEN_TELEGRAM_API_ID` and `EKKEN_TELEGRAM_API_HASH` as repository Actions secrets for the release build.
- [x] Load the app credentials from backend configuration and authorize each account separately.
- [x] Register `telegram` as a `qr_code` provider in the credential connector registry. Reuse the existing connector list, QR modal, status polling, and provider-specific cancellation. Refresh the QR image when its token rotates, and prompt for the Telegram 2FA password when required during pairing.
- [x] Store a separate encrypted gotd session per account. Save only its `session_id` as the App Connector credential reference. Share one client per account across sends and listeners. If Telegram revokes the session, prompt the user to reconnect from Credentials.
- [x] Use the per-provider deletion hooks from Section 1 to clean up Telegram sessions when their credentials are deleted. Verify that WhatsApp still cancels pairing and cleans up its own sessions.
- [x] Add **Telegram → Send Message** with a Telegram credential picker, destination (`@username`, public `t.me` link, or known chat), and text. Resolve peers through gotd and return `chat_id` and `message_id`.
- [x] Add **Telegram → On Message** for incoming DM, group, or channel messages, with an optional chat filter. Ignore outgoing messages from the connected account and return `chat_id`, `message_id`, `sender_id`, and `text`.
- [ ] Verify with a real Telegram account. Cover QR expiry, 2FA, pairing cancellation, session reuse after restart, message sending, stopping a waiting trigger, and duplicate update handling after reconnect.
