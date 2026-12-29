# FAQ

Common questions about installing, using, and trusting Ekken.

## Do I need an account or cloud service?

No. Ekken runs locally on your computer as a single binary — no account, no cloud, and no extra software required.

## Where is my data stored?

By default, Ekken stores its data locally in `~/.ekken`:
- Database: `~/.ekken/db/ekken.db` (SQLite)
- Plugins: `~/.ekken/plugins`

On macOS and Linux, the `db` folder permissions are restricted to your user account only (`0700`).

## Can I access Ekken from another device on my network?

No. By design, Ekken only binds to `localhost` or a loopback IP address (`http://localhost:11245` by default), and API requests from outside trusted local origins are blocked.

## How are my credentials protected?

Credentials (such as API keys, tokens, and passwords) are stored locally in your database and encrypted with **AES-256-GCM** using a unique 32-byte key generated automatically on your machine (`app_secrets`). You reference them in workflows using `{{ cred.<key> }}`.

Because the encryption key is stored in the same local database file, make sure your computer account and `~/.ekken/db/ekken.db` file remain protected.

## Can I lock Ekken with a PIN?

Yes. Ekken includes an **App Lock** feature that protects access with a PIN hashed using `bcrypt`. If you forget your PIN, you can reset it using the security question and answer you set (also hashed with `bcrypt`).

## Is it safe to install plugins from Plugin Hub?

Yes. Plugins in Plugin Hub come from Ekken's curated catalog (`ekken-plugins`). Any plugins submitted by contributors are strictly reviewed and filtered before being listed.

Downloads are also restricted to **HTTPS** (including redirects) with strict file size and archive limits, and installed plugins are stored locally in `~/.ekken/plugins`.

## Which browsers are supported?

**Google Chrome** is currently the only supported browser.

## macOS says the file can't be opened (unidentified developer)

Make sure you ran `chmod +x` on the downloaded binary first. If macOS still blocks it, go to **System Settings → Privacy & Security**, scroll down, and click **Open Anyway**.

## Windows SmartScreen warns about an unrecognized app

Click **More info → Run anyway** to start Ekken.

## Can I change the default port or data folder?

Yes. You can customize them with environment variables:
- `EKKENAPI_PORT` — API port (between `1` and `65535`, default `11245`)
- `EKKENDATA_DIR` — custom data directory (default `~/.ekken`)
- `EKKENPLUGIN_DIR` — custom plugin directory (default `~/.ekken/plugins`)

## What license does Ekken use?

Ekken is licensed under the [Apache License 2.0](../LICENSE).
