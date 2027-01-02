# Lowtide architecture

This document is for people who want to understand, change, build or host Lowtide. The game
itself is described in [README.md](README.md), and a public server is running at
[lowtide.gg](https://lowtide.gg/).

- [Overview](#overview)
- [Repository layout](#repository-layout)
- [Dependencies](#dependencies)
- [Building](#building)
- [Running and configuration](#running-and-configuration)
- [Discord sign-in and sessions](#discord-sign-in-and-sessions)
- [Guests, linking and expiry](#guests-linking-and-expiry)
- [Persistence](#persistence)
- [Server-authoritative simulation](#server-authoritative-simulation)
- [Binary WebSocket protocol](#binary-websocket-protocol)
- [Movement: prediction, reconciliation and interpolation](#movement-prediction-reconciliation-and-interpolation)
- [Multiplayer](#multiplayer)
- [Battles](#battles)
- [World and content](#world-and-content)
- [Client: rendering, input and presentation](#client-rendering-input-and-presentation)
- [Assets](#assets)
- [Testing and diagnostics](#testing-and-diagnostics)
- [Deployment](#deployment)
- [Security](#security)
- [Performance](#performance)

## Overview

Lowtide is one Go server executable and one Go WebAssembly client. The server embeds the
compiled client, its web files and all game art, so a release is a single binary plus a
SQLite database file. No Node.js, Python or Go tooling is needed at runtime.

```mermaid
flowchart LR
    subgraph Browser
        Boot["index.html + boot.js<br/>(loads game.wasm)"]
        Client["Go WASM client<br/>Ebitengine canvas"]
    end
    subgraph Server["lowtide (single Go process)"]
        HTTP["Chi router<br/>sign-in, static files"]
        Socket["/play WebSocket<br/>per-connection reader/writer"]
        Sim["20 Hz simulation loop<br/>(one mutex)"]
        DB[(SQLite, WAL)]
    end
    Discord["Discord OAuth2<br/>(identify scope)"]

    Boot --> Client
    Client -- "HTTPS GET: assets, session" --> HTTP
    Client <-- "binary MessagePack" --> Socket
    Socket --> Sim
    Sim --> DB
    HTTP --> DB
    HTTP <-- "authorization code + PKCE" --> Discord
```

The server owns all gameplay state. Clients send small intents ("move left", "use move 2")
and render whatever the server decides. The client predicts its own walking so movement
feels immediate, and reconciles against the server's acknowledgments.

## Repository layout

| Path | Contents |
|---|---|
| `cmd/server` | Server entry point, flags, and the `players` and `link` admin commands |
| `cmd/client` | WASM entry point (`client.Run`) |
| `internal/game` | Rules and content: maps, collision, monsters, moves, combat, capture, progression, duels, the atlas, appearances. Shared by server and client. |
| `internal/game/roster.json`, `appearances.json` | Data for species 10–91 and the 24 rider looks |
| `internal/server` | HTTP routes, Discord OAuth2, sessions, WebSocket connections, simulation loop, replication, presence, duels, trades, logs and metrics |
| `internal/protocol` | Wire format: intents and server messages |
| `internal/storage` | SQLite schema, migrations, player load/save, sessions, duel records and statistics |
| `internal/client` | Ebitengine client: networking, prediction, rendering, UI, atlas, presentation, diagnostics, fonts |
| `internal/scenery` | Turns gameplay tiles into LPC sprites and layers. Visual only. |
| `internal/web` | Embeds `internal/web/dist` into the server and serves it with caching |
| `web/` | `index.html`, `boot.js` and `style.css` for the page that hosts the canvas |
| `art/` | Third-party LPC artwork, licenses, manifests and generated credits ([art/README.md](art/README.md)) |
| `tools/assetgen` | Pillow, SoX and LAME pipeline that produces every runtime sprite sheet, icon and sound |
| `tools/*.py` | Browser smoke tests and screenshot capture (Playwright) |
| `LICENSE` | MIT license for Lowtide's code |
| `tools/contentreport`, `tools/scenepreview`, `tools/layoutreport` | Go tools that print the roster, render whole maps and print where controls are drawn |
| `tools/docgen` | Go generator for `MONSTERS.md` and the `/docs` player guide |
| `MONSTERS.md` | Generated monster catalog. Don't edit by hand. |
| `assets/monsters` | Lowtide's original monster sprites, shipped by the game and shown in `MONSTERS.md`, drawn by `make monster-sprites` from `tools/assetgen/pixels` |
| `docs/` | Player guide source, plus screenshots shared with the README gallery |
| `Containerfile`, `.dockerignore` | Production container image ([Containers](#containers)) |
| `compose.example.yaml` | Example deployment of the published image |
| `.github/workflows/container.yml` | Tests, builds and publishes the image to GHCR for version tags |

## Dependencies

Go modules are pinned in `go.mod`:

| Module | Used for |
|---|---|
| `github.com/hajimehoshi/ebiten/v2` | Client rendering, input and text |
| `github.com/go-chi/chi/v5` | HTTP routing and middleware |
| `github.com/coder/websocket` | WebSockets on both server and WASM client |
| `github.com/vmihailenco/msgpack/v5` | Binary message encoding |
| `modernc.org/sqlite` | Pure-Go SQLite driver (no cgo) |
| `github.com/jmoiron/sqlx` | Scanning rows into structs and named parameters for player saves |
| `golang.org/x/oauth2` | Discord authorization code flow with PKCE |
| `golang.org/x/time/rate` | Sign-in rate limits |
| `github.com/joho/godotenv` | Optional `.env` file |
| `github.com/VictoriaMetrics/metrics` | Prometheus-format `/metrics` gauges (server only) |
| `golang.org/x/image` | Font loading for the client |
| `github.com/cespare/xxhash/v2` | Picking a guest's generated name from its ID (MIT) |
| `github.com/stretchr/testify` | Test assertions |

Asset generation uses Python 3 and Pillow (`tools/assetgen/requirements.txt`), and SoX and LAME
to convert the sound effects. Browser tests
add Playwright and msgpack.

## Building

Install **Go 1.26**, **GNU Make**, **gzip**, **Brotli** (`brotli`), **Python 3 with Pillow**, **SoX** with its
Ogg Vorbis format (`sox` on Fedora; `sox libsox-fmt-base` on Debian and Ubuntu) and the **LAME**
MP3 encoder (`lame`). If Pillow
isn't installed, use a virtual environment:

```sh
python3 -m venv .venv
. .venv/bin/activate
python -m pip install -r tools/assetgen/requirements.txt
make
```

| Command | What it does |
|---|---|
| `make` | Generates assets if needed, builds `internal/web/dist/game.wasm(.gz,.br)`, and builds `build/lowtide`. `BROTLI_QUALITY=5` skips the 30-second maximum Brotli compression for quicker local rebuilds |
| `make assets` | Regenerates `internal/web/dist/assets` from `art/` and `tools/assetgen` |
| `make run` | Builds and runs on `ADDR` (default `127.0.0.1:8080`) with `DB` (default `lowtide.db`) |
| `make test` | Builds everything, runs `make docs-check`, then runs `go test -race ./...` |
| `make docs` | Regenerates `MONSTERS.md` from the game content |
| `make monster-sprites` | Redraws `assets/monsters` from the pixel maps in `tools/assetgen/pixels` after changing a monster's drawing |
| `make docs-check` | Fails if the committed generated docs are out of date. Writes nothing. |
| `make clean` | Removes `build/` and `internal/web/dist/`. Saves are not touched. |

**Monster sprites** are hand-placed pixel art in `tools/assetgen/pixels`, one module per
type group (`starters.py`, `fire.py`, `water.py`, `grass.py`, `normal_ice.py`,
`electric_poison.py`, `flying.py`). Each holds `SPRITES = {species ID: (palette, map)}`: a
64×56 text map with one palette key per pixel and `.` for transparent, facing right, standing
on the ground shadow (rows 46–53) that the loader draws underneath. Palettes use hue-shifted
ramps per material, an outline tinted to the material, and light from the top left. Every
species in `game.Dex` must have exactly one map. To change one, edit its map, run `make
monster-sprites` to rewrite `assets/monsters/beast-N.png` (reproducibly, as exact-palette
PNGs), then `make docs`, and commit the sprites, `MONSTERS.md` and the map together.

The first build fetches pinned Go modules. It never downloads art or sound. Run `make`
before using `go test` or `go vet` directly, because the server embeds `internal/web/dist`.

## Running and configuration

### Environment variables

Configuration comes from the environment, or from `.env` (`-env path` reads another file).
Real environment variables win over the file. Copy `.env.example` to `.env`, which Git ignores.

| Variable | Required | Meaning |
|---|---|---|
| `PUBLIC_URL` | yes | The exact address players open: scheme, host and optional port, no path. |
| `DISCORD_CLIENT_ID` | yes | OAuth2 client ID from the Discord developer portal |
| `DISCORD_CLIENT_SECRET` | yes | OAuth2 client secret |
| `TRUSTED_PROXY` | no | Reverse proxies whose `X-Forwarded-For` should be trusted: IP addresses or CIDR ranges separated by commas, for example `127.0.0.1,::1`. See [Deployment](#deployment). |
| `PVP_XP_MULTIPLIER` | no | Duel XP as a fraction of the same knockout in a wild or trainer battle, from `0` (off) to `1`. Default `0.5`. |
| `STREAK_SNARE_DAY` | no | First streak day with a recurring daily Snare, integer `2` or higher. Default `2`. |
| `STREAK_XP_DAY` | no | First streak day with a recurring daily XP bonus, integer at least `STREAK_SNARE_DAY`. Default `4`. |
| `STREAK_XP_MULTIPLIER` | no | Recurring streak multiplier for monster XP, from `1` (off) to `10`. Default `2`. |
| `DISCORD_URL` | tests only | Replaces `https://discord.com` so tests can use a fake Discord |

The server refuses to start, explaining what is missing, if any required value is absent or
malformed. It logs the Discord redirect URI at startup.

`PUBLIC_URL` matters. The redirect URI is always `PUBLIC_URL/auth/discord/callback`. It is
never derived from request headers. Browser `Origin` checks for the WebSocket, logout,
Play Now and the linking choice only accept this address. Open the game only at that address: another host name or port
for the same computer won't keep you signed in. With an `https://` URL, cookies are marked
`Secure`. Link previews (Open Graph and X cards) name the page and its preview image by absolute
URLs under `PUBLIC_URL`, so a public server should use its `https://` address.

### Server flags

```text
lowtide [-addr host:port] [-db lowtide.db] [-env .env]
lowtide players [-db lowtide.db]
lowtide link -player ID -discord DISCORD_USER_ID [-db lowtide.db]
lowtide export -player ID [-db lowtide.db]
lowtide import -player ID [-db lowtide.db] < save.json
```

`export` prints a save as JSON; `import` replaces an offline player's save with that JSON.
The browser tests use `import` to set up riders.

The default address, `127.0.0.1:8080`, accepts connections from this computer only.

### Discord application

Anyone can play as a guest, but signing in and linking a guest need a Discord
application. It needs no bot, bot token, server installation or public web server.

1. Create an application at <https://discord.com/developers/applications>.
2. Open **OAuth2** in the application's settings.
3. Copy the **Client ID**. Select **Reset Secret** and copy the **Client Secret**.
4. Under **Redirects**, add the exact redirect URI `PUBLIC_URL/auth/discord/callback`. For
   `PUBLIC_URL=http://10.0.0.176` that is `http://10.0.0.176/auth/discord/callback`.
5. Fill in `.env`:

   ```sh
   PUBLIC_URL=http://10.0.0.176
   DISCORD_CLIENT_ID=<client ID>
   DISCORD_CLIENT_SECRET=<client secret>
   ```

6. Start Lowtide and open `PUBLIC_URL` on a phone or desktop browser.

### Local development

For a LAN address without a port, the server must listen on port 80. On Linux, allow the
binary to bind low ports once after each build rather than running it as root:

```sh
make
sudo setcap cap_net_bind_service=+ep build/lowtide
./build/lowtide -addr :80 -db lowtide.db
```

`make run ADDR=:80` also works if the binary hasn't been rebuilt since `setcap`.
Alternatively, put a port in `PUBLIC_URL` (for example `http://10.0.0.176:8080`, with the
matching redirect URI in Discord) and run `make run ADDR=:8080`. Allow the port through
the firewall if necessary.

## Discord sign-in and sessions

```mermaid
sequenceDiagram
    participant B as Browser
    participant S as Lowtide server
    participant D as Discord
    B->>S: GET /
    S-->>B: sign-in page (no session)
    B->>S: GET /auth/discord/login
    S-->>B: 302 to Discord, sets lowtide_oauth cookie (state); PKCE verifier stays in server memory
    B->>D: authorize (scope=identify)
    D-->>B: 302 /auth/discord/callback?code&state
    B->>S: GET /auth/discord/callback
    S->>S: check state against cookie (single use, 10 min)
    S->>D: exchange code + PKCE verifier (client secret in Basic auth)
    D-->>S: access token
    S->>D: GET /users/@me
    D-->>S: id, username, global_name
    S->>S: find or create player by Discord ID, store SHA-256 of a new session token
    S-->>B: 302 /, sets HttpOnly lowtide_session cookie
    B->>S: GET / (now serves the game)
    B->>S: WebSocket /play (cookie + Origin checked)
```

- Lowtide asks Discord only for the `identify` scope. It doesn't see e-mail addresses or
  servers. The access token is used once to read `/users/@me`, then discarded.
- A player belongs to the Discord user ID, which never changes. Renaming the Discord
  account, clearing cookies, switching devices or restarting the server keeps the same
  rider. A new rider starts with their Discord global display name (or username if
  absent or unusable), fitted to the game's font. In **Appearance**, riders can edit
  their nickname or reset it to the Discord name seen on their most recent sign-in.
  Nicknames need not be unique. Signing in refreshes the account data but never changes
  the nickname automatically. If neither Discord name fits, the game uses `Rider <id>`.
  Existing sessions work after migration, but to enable reset on a migrated rider
  who has not signed in since the upgrade, log out and sign in again: the old combined
  account label is not a verified Discord display name.
- Signing in creates a 30-day session. The browser keeps a random `HttpOnly`,
  `SameSite=Lax` cookie, and the database stores only its SHA-256 hash. Expired sessions
  are removed hourly, and any connection using an expired session is closed. Starting a
  sign-in is rate-limited per client address (one every 3 seconds, burst of 10).
- Without a session, `/` serves the sign-in page (`internal/server/login.html`): a single
  responsive `html/template`, parsed once, with no JavaScript and no WASM. It's sent with
  `Cache-Control: no-store` and shows "N players online" from the connected-player gauge
  only when at least three riders are connected. On wide screens a gameplay trailer and a
  battle screenshot stack in a column sized to the viewport height so both stay above the
  fold, beside the hero and a sign-in panel that stretches to match; narrower screens get one
  column with the trailer above the buttons. The panel's primary button is **Play Now**, a
  plain `<form method="post">` to `/auth/guest` (see [Guests](#guests-linking-and-expiry));
  **Sign in with Discord** is the smaller secondary link beside or below it, followed by a
  note that no account is needed (the landing page doesn't mention guest expiry). The trailer is a native `<video>` with a
  poster and `preload="none"`, so nothing of it downloads until it is played (the CSP allows
  `media-src 'self'`); the server serves it as `video/mp4` with byte ranges, which Safari
  requires, and never compresses it. Headings use the
  pixel fonts and descriptions a system sans-serif for legibility. Its scenery, icons, brand
  and device marks, and a strip of eight of the game's own monster sprites (with the species
  count from `game.Dex`) come from
  `tools/assetgen/landing.py` (original, code-drawn) and its screenshot, trailer and poster from
  `docs/screenshots/landing-*.{png,mp4}`; `make` copies them to `dist/landing`, and the server
  serves them at content-hashed, immutable `/landing/` URLs. For link previews the page's
  `<head>` carries Open Graph and `summary_large_image` X card tags (title, description,
  canonical URL and image with its size and alt text), all absolute URLs under `PUBLIC_URL`.
  Their image, `og.png`, is 1200×630 and has the permanent URL `/og/lowtide.png`, because
  previews keep the URL they were published with. It is served with a one-hour cache
  (`public, max-age=3600`), and so are the content-hashed `/landing/og.<hash>.png` URLs that
  earlier releases published, whatever their hash; other `/landing/` files still 404 any
  version but today's. The image is drawn by `landing.py` too: the `LOWTIDE` heading in
  Silkscreen, the trailer poster and battle screenshot in the page's frames, over its sky and
  coast at twice their pixel size. Public pages and files answer `HEAD` as well as `GET`, for
  crawlers and link checkers. Only `/landing/`, `/og/lowtide.png`, `/credits`, the `/docs` player
  guide with its monster sprites (`/assets/beast-N.png`), type emblems (`/assets/emblem-<type>.png`) and screenshots (`/guide-images/`), the sign-in fonts and the site
  icons (`/favicon.ico`, `/icon-192.png`, `/apple-touch-icon.png`) are public, and so are the versioned game files (`name.<content hash>.ext` and `/assets/<revision>/…`, see Loading and caching) so a CDN can cache them for everyone. Unversioned game files, `/auth/session` and `/play` return 401 without a session, guest or Discord.
- **Settings → Account → Log out** posts to `/auth/logout` (Origin-checked). That revokes the
  session, saves and closes that browser's connection, and clears the cookie. The rider is
  never deleted.
- Each rider has one active connection. A new connection for the same player sends the old
  one a `Replaced` message, closes it, waits for it to save, then loads the player. The old
  client shows **Play here** instead of reconnecting automatically, so two devices don't
  keep taking the rider from each other. A connection replaced before its own WebSocket
  handshake finished still gets `Replaced` once the handshake completes, so two tabs
  connecting at the same moment settle on one.

## Guests, linking and expiry

Guests are ordinary players whose `discord_id` is null. They use the same `players` row and
child tables, the same `sessions`, saves, simulation, replication and protocol as Discord
riders, so every map, gym, duel, trade, streak and fast-travel rule applies unchanged; only
the cookie identifies them. (The anonymous riders of schema version 1, removed by commit
7b90615, were similar: a random cookie token named the player. Guests reuse that idea but
keep the token hashed in `sessions` like Discord sessions, instead of as the player key.)

```mermaid
sequenceDiagram
    participant B as Browser
    participant S as Lowtide server
    participant D as Discord
    B->>S: POST /auth/guest (Play Now, Origin checked)
    S->>S: existing session? keep it. Else rate limit, create player + session in one transaction
    S-->>B: 303 /, sets lowtide_session (400 days)
    Note over B,S: later, Settings → Account → Link Discord
    B->>S: GET /auth/discord/login (guest session)
    S->>S: attempt remembers the guest's session hash and player ID
    S-->>B: 302 to Discord (state + PKCE as for sign-in)
    D-->>B: 302 /auth/discord/callback
    B->>S: callback (same state cookie, same session cookie)
    S->>S: LinkGuest: one transaction re-checks session and guest, sets discord_id, rotates session
    S-->>B: 303 / with the same rider, or the choice page if Discord already has a rider
```

- **Creating guests.** `POST /auth/guest` requires `Origin: PUBLIC_URL` and resumes any
  valid session the browser already has. Otherwise it creates a player with no stored name
  (see **Guest names** below) and a new 32-byte random session token (its SHA-256 stored, as for Discord) and sets the
  `HttpOnly`, `SameSite=Lax` (and `Secure` over HTTPS) `lowtide_session` cookie for 400
  days, the most browsers allow. A guest's session is renewed when it is past half its life
  and the guest opens the game, so only inactivity ends a guest. Creation is rate-limited
  per client address (one every 30 seconds, burst of 5) and overall (one every 3 seconds,
  burst of 30), using the trusted-proxy address resolution; refused requests get 429 and a
  landing page explaining it. Guests start with the same look and starter onboarding;
  **Appearance → Use Discord** is disabled until they link, and the server rejects it.
- **Guest names.** `game.DisplayName(id, guest, custom)` is the one name shown for a rider
  everywhere: in-memory `game.Player.Name` comes from it on load (nameplates, presence,
  invitations, duel titles and results, trades, logs' `nickname`), and SQL calls the same
  function as `rider_name(id, discord_id IS NULL, name)` (registered with SQLite in
  `internal/storage`) for the directory, profiles, rivals, history, duel details and
  `lowtide players`. A chosen name (`players.name` not empty) always wins. A player without
  Discord and without a chosen name gets `game.GuestName(id)`: entry
  `xxhash.Sum64String(strconv.FormatInt(id, 10)) % len(pool)` of a curated pool of 2,500
  two-word coastal names (`internal/game/guestnames.go`, 50 adjectives × 50 nouns, each name
  at most 14 characters and a valid nickname). The name is never stored: `CreateGuest` saves
  an empty name, saves leave the stored name alone when the player's name is their generated
  one, and choosing your own generated name as a nickname clears the chosen name. So a guest
  keeps the same name for the life of the account. Names may repeat; players are only ever
  looked up by ID. The pool is frozen: `TestGuestNamesV1AreFrozen` pins its length and
  SHA-256, so changing it means adding `guestNamesV2` and switching `guestNamesVersion`,
  which renames every guest without a chosen name. An empty pool falls back to `Rider <id>`.
  On linking, a guest that never chose a name takes its Discord name, as a new Discord
  rider does; a chosen name is kept. Trades snapshot the sender's shown name into
  `origin_name`, which may therefore hold a generated name.
- **Linking.** **Settings → Account** shows a guest "Guest in this browser", why to link
  (other devices, cleared cookies, 30-day expiry) and a primary **Link Discord** button
  that navigates the tab to `/auth/discord/login`. For a browser with a guest session
  that starts a sign-in in link mode: the attempt, keyed by the single-use `state` that
  must match the browser's `lowtide_oauth` cookie, stores the guest's session hash and
  player ID server-side. The callback links only if the browser's session cookie is still
  that same session, so a link started in one browser can't attach Discord to a rider in
  another (and login CSRF can't link a victim's guest to an attacker's Discord account
  without the victim's session cookie and state cookie together). `LinkGuest` then, in one
  transaction, checks the session still exists and the player is still an unlinked guest,
  sets `discord_id` and the verified names on that same row, and replaces the guest's
  session with a new 30-day one (session rotation). Player ID, monsters, bag,
  badges, position, streaks, records, duel history and trades are untouched because no
  gameplay row changes. The old connection is closed and the game reopens. After the first
  badge the client suggests linking once, with **Not Now** or **Account**; it's shown only
  on the 0→1 badge change in a live session, so it never needs storage and never repeats.
- **Conflicts.** If the Discord account already has a rider, nothing changes. The server
  keeps the verified identity in memory for 10 minutes under a random token in the
  `lowtide_link` cookie (path `/auth/discord/`) and shows `conflict.html`: both riders'
  names, badges, monsters and last play, and that Lowtide never merges riders. Its two
  buttons post `account=guest` or `account=discord` to `/auth/discord/choose`
  (Origin-checked). The choice is consumed before it is checked, and counts only with the
  same session and guest that linked. **Keep playing as guest** changes nothing.
  **Continue with my Discord rider** signs in to that rider exactly like a normal sign-in,
  revoking the guest session; the guest rider is left as it was and expires.
- **Signing in with Discord** from the landing page is unchanged: it is only shown without
  a session, and finds or creates the Discord account's rider. With a guest session the
  browser is in the game, where Discord is only reached through **Link Discord**.
- **Expiry.** A guest whose `last_seen` is more than 30 days old is deleted. `last_seen` is
  the existing activity time, written when a rider connects and disconnects (and at
  shutdown), never per tick; the hourly maintenance run also writes it for guests that are
  connected, so a crash can't leave a long session looking idle. The hourly `expire` job
  (which already removes expired sessions) runs `expireGuests` in one background goroutine,
  never in the tick: it pages through candidates (`discord_id IS NULL AND last_seen <
  cutoff`, 500 at a time) and, for each, takes the simulation lock, skips it if it is
  connected or in a duel, and calls `DeleteGuest`, which re-checks the same condition inside
  its transaction. It logs `expired guest accounts removed` with `count`. A guest's data is
  removed in one transaction: position, monsters, bag, badges, gym records, streak, visits,
  pending moves, sessions. Duels against other riders keep both sides, so the opponent's
  history and duel details still show the guest's name and team: the guest's row then stays
  as a tombstone (no position, no money, `last_seen` null) that is never listed, loaded or
  counted, and is deleted once no duel refers to it (when its guest opponents expire too). Completed trades already moved their
  monsters, so nothing of the other rider changes.
- **Race safety.** SQLite serializes `LinkGuest` and `DeleteGuest`; each re-checks
  `discord_id IS NULL` and the guest's session or staleness in its own transaction, so
  exactly one wins and a linked rider is never deleted
  (`TestLinkingAndExpiryNeverBothWin`). The WebSocket handler loads a guest only after
  checking its session again under the simulation lock that deletion holds, and a
  connected or dueling guest is skipped, so a connected rider is never deleted
  (`TestConnectingGuestsAreNeverExpired`). A deleted guest's session is gone, so its cookie
  just shows the landing page.
- **Visibility.** Guests appear to nearby riders and in the player directory and profiles
  like anyone else. Riders without Discord and without `last_seen` (legacy and tombstones)
  are not listed.

### Riders from before Discord sign-in

Schema version 2 rebuilt the `players` table with a unique `discord_id` and kept every
rider. Riders created with anonymous browser cookies have no `last_seen`, so they are
neither guests nor listed and can't be played until they are linked.
Stop the server, find the rider, and link it to your Discord user ID. (In Discord, turn on
**Developer Mode** under **Advanced**, then right-click or long-press your name and select
**Copy User ID**.)

```sh
./build/lowtide players -db lowtide.db
./build/lowtide link -db lowtide.db -player 4 -discord 80351110224678912
```

Linking only attaches a rider that has no Discord account. If the Discord account has
already signed in and got a new rider, linking still works as long as that rider hasn't
chosen a starter. The empty rider is unlinked, not deleted. Sign in again afterwards.

## Persistence

`internal/storage` uses one SQLite file with `journal_mode=WAL`, `synchronous=NORMAL`,
`busy_timeout=5000` and foreign keys, through a single connection and `sqlx` for every query.

That connection runs with `wal_autocheckpoint=0`. Saves happen inside the game tick while
the world is locked, and SQLite's automatic checkpoint ran inside whichever commit crossed
1000 WAL pages, so its fsyncs stalled the whole world for 10–60 ms every few seconds under
load. Instead `checkpoint.go` runs `PRAGMA wal_checkpoint(PASSIVE)` on a second, dedicated
connection from one goroutine. A passive checkpoint takes neither the write lock nor waits
for readers, so saves keep committing while it copies pages and syncs; checkpoints never
overlap or queue up. SQLite rewinds the WAL only when a transaction begins after every
frame has been copied, so the checkpointer repeats a pass, for up to a second, while frames
committed during the previous pass remain. The first commit after a rewind still syncs the
WAL header inside the tick, so the wait between checkpoints follows the write rate, aiming
at SQLite's 1000 pages per checkpoint, between 1 and 10 seconds. The WAL therefore holds at
most about ten seconds of writes. Durability is unchanged: commits still don't sync under
`synchronous=NORMAL`, and checkpoints sync as before. Never run a blocking checkpoint mode
or any other write on the second connection while the server runs: it would take the write
lock and make a save fail with `SQLITE_BUSY` or wait inside the tick. `Close` stops the
checkpointer, closes the writer, then runs a final `wal_checkpoint(TRUNCATE)` and reports
its error. `checkpoint_test.go` covers these.

### Tables

A player's state is one wide `players` row plus rows in child tables keyed by `player_id`.
Scalars stay on `players`; a separate table exists only for one-to-many data, plus one
deliberate one-to-one table for positions. Static content (species, moves, items, maps)
stays in the game definitions; tables store their IDs.

| Table | Key | Holds | Why it is separate |
|---|---|---|---|
| `players` | `id` | Discord ID (unique), account label, verified username and optional global display name, in-game nickname, look, `last_seen` (nullable Unix ms), money, next monster ID, action turn, respawn point and facing, earlier duel totals, `unseen_duel_id`, and the battle in progress as `battle_*` columns (title, wild, trainer, badge, rematch marker, prize, active monster, current opponent, log) | One row per rider. `battle_title` is null outside battles. |
| `player_positions` | `player_id` (rowid) | Map, x, y, facing | Walking changes it constantly. Small rowid-keyed rows are batched and don't rewrite the wider `players` row. |
| `player_monsters` | `(player_id, id)` | Species, level, XP, HP, battle stages and condition; `party_slot` or `storage_slot`; `battle_hit_order`; origin (`origin_kind`, `origin_map`, `origin_name`) | One-to-many. Exactly one slot is set; partial unique indexes keep slots unique. `battle_hit_order` marks party monsters that damaged the current opponent, in order, since they share its XP. The origin columns are `game.Origin`: null for monsters from before version 13 (shown as "Origin unknown"), `1` caught on map `origin_map`, `2` traded from `origin_name` (the sender's name when the trade completed) or `3` the starter chosen on map `origin_map`; CHECKs require exactly the columns each kind uses. |
| `battle_foes` | `(player_id, slot)` | The battle's opponents in send-out order: species, level, HP, PP of move slots 0–3 (`pp_0`–`pp_3`), battle stages and condition | One-to-many, and changed every turn. Opponents' moves follow from species and level, so only their PP is stored; saving refuses an opponent whose moves differ. |
| `monster_moves` | `(player_id, monster_id, move)` | `slot` 0–3 and PP; a null slot means the move waits in Menu → Moves | Up to four moves plus waiting lessons per monster. A partial unique index keeps slots unique. Its foreign key is deferred so a monster row can be replaced within a save. |
| `player_inventory` | `(player_id, item)` | Quantity (above 0) | Items held |
| `player_badges` | `(player_id, badge)` | Earned badges | |
| `player_collection` | `(player_id, species)` | Seen, and whether caught | |
| `player_discoveries` | `(player_id, map)` | Districts visited, for the Pocket Atlas | |
| `player_trainer_wins` | `(player_id, trainer_id)` | Victories over an ordinary trainer or gym rematch team (`game.Trainer.ID`) | No row until the first victory; rematch teams are derived from the count, never stored |
| `player_gym_records` | `(player_id, gym_id)` | Wins, losses, current and longest winning streaks, and the newest ten outcomes as JSON; win percentage is derived from wins and losses | One-to-many: a rider can have an independent persistent record for each gym. |
| `sessions` | `token_hash` | `player_id`, `expires` | Hashed session tokens of Discord riders and guests; indexed by player and expiry |
| `duels` | `id`; `match_key` unique | `started`, `finished` (Unix ms), `turns`, `reason` | One immutable row per completed duel |
| `duel_sides` | `(player_id, duel_id)` | `opponent_id`, `result` (1 win, 0 draw, −1 loss), `defeated`, `xp`, `team` | Each rider's view of a duel |

Child tables are `WITHOUT ROWID`, clustered by player, so loading a rider reads a few
contiguous ranges. JSON is used only for the immutable `duel_sides.team` snapshot and the
bounded `player_gym_records.recent_history` outcomes.

The battle in progress is ordinary columns and rows too. Its scalars sit on `players`
because every action already updates that row (`turn`), so they cost no extra write; its
log is the latest turn's messages, newline-separated, kept only for display. A battle
turn updates the `players` row, the active monster's row, one `monster_moves` row and the
current opponent's `battle_foes` row. Wild battles have no trainer (`battle_trainer` is
null); checks keep the battle columns consistent.

### Saving

`playerRow`, `monsterRow` and the other row types in `players.go` mirror the tables.
`toRecord` turns a `game.Player` into rows, and `toPlayer` turns them back, rejecting
unknown items, badges, moves or slots. A save compares old and new rows by key: rows that
disappeared are deleted, changed rows are updated in place and new rows are inserted. Only
a row that changes slot, such as when the party is reordered, is deleted and re-inserted,
so slots can be traded without breaking the unique indexes. Updates leave slot columns out
so SQLite doesn't rewrite those indexes.

- `Save(p)` reads the saved rows first. Logins, duels, `import` and migrations use it.
- `Update(saved, p)` diffs against a copy instead. The server keeps each online rider's
  last saved state and uses it for every action, so ordinary saves read nothing.
- `SavePositions` writes the positions of many riders in one transaction.

Every query names its columns; none uses a star projection, so adding a column never
changes what an existing query returns or breaks the struct `sqlx` scans it into.
`TestNoWildcardProjections` scans the source for star projections, and
`TestNewColumnsDontBreakQueries` adds a column to every table and runs every read.

`statements.go` prepares the player queries once when the database opens. The database
has a single connection, so every transaction reuses them through `tx.Stmtx` and
`tx.NamedStmt` instead of parsing SQL again, which was most of the cost of a save. They
are prepared up front because a transaction holds the only connection. Migrations run
before that and prepare their queries as they go.

When saves happen:

- Each important action (starter, catches, purchases, battle turns, badges, appearance,
  move lessons) is saved immediately with `Update`. If the write fails, the action is
  rolled back and the player sees an error.
- Movement only marks the rider dirty. Every 5 seconds, on disconnect and on graceful
  shutdown, the dirty riders' positions are saved together in one transaction. A first
  visit to a district, a step that starts an encounter, or the first qualifying step on
  a UTC date saves the whole rider at once.
- A finished duel saves both players, including the XP their monsters earned, in one
  transaction that also inserts its `duels` row and both `duel_sides` rows. The insert uses
  `ON CONFLICT(match_key) DO NOTHING`. If a retry finds the key already there, `SaveDuel`
  returns `ErrDuelRecorded` and the server reloads both players instead of applying the
  result twice.
- A completed trade saves both players in one transaction (`SaveTrade`), diffing each
  against its last saved state like `Update`. Either both monsters change owner or neither
  does. See [Trades](#trades).

### Daily gameplay streaks

The simulation evaluates the UTC date of each accepted action using the server clock.
Sign-in, resync, blocked steps, read-only interactions and duel offers or forfeits don't
qualify. The stored count is the run as of the last qualifying date; gaps are reflected
in the displayed count without a database write, and the next qualifying action after
a gap starts a new run at day 1. The longest run never resets. The legacy JSON
import/export format doesn't carry streaks; SQLite backups do.

The daily date, counters and Snare are committed atomically with the action. The prior
date is checked on write so a stale daily transition cannot commit twice. Earned Snares
may exceed 99; the purchase limit remains unchanged. First daily movement commits before
its acknowledgement, and subsequent ordinary steps use the existing position batch.

For knockouts, the streak multiplier is applied to each monster's usual rounded XP
share (and after the configured PvP fraction). In duels only a valid submitted move or
switch qualifies its author. Each pending choice keeps its own multiplier across midnight;
the other player's action and eventual settlement don't re-evaluate it. Duel XP, including
the recorded streak bonus, is still booked only once at settlement. Streak configuration
belongs to the server instance.

### Migrations

`PRAGMA user_version` holds the schema version. `migrations[i]` in `storage.go` upgrades
version `i` to `i+1` on open, in one transaction with foreign keys off; `PRAGMA
foreign_key_check` must pass before it commits. Released migrations are never edited.

| Version | Change |
|---|---|
| 1 | `players` keyed by an anonymous token |
| 2 | Discord accounts: rebuild `players` with `discord_id`, add `sessions` |
| 3 | `duel_results` |
| 4 | `duels` and `duel_sides`, index `duel_sides_rival(player_id, opponent_id, duel_id)`; drops `duel_results` |
| 5 | Player tables (`migrate.go`): every JSON save, including any battle in progress, is decoded and written through the same code as a normal save, then the `state` column is gone |
| 6 | Adds the persisted rematch marker for battles in progress and an initially empty `player_gym_records` table; no historical battles are fabricated |
| 7 | Adds nullable `players.last_seen` and a partial index over linked riders ordered by last seen and player ID |
| 8 | Adds initially empty `player_streaks(player_id, current_streak, longest_streak, last_date)`; no past play dates are inferred |
| 9 | Adds nullable `players.discord_username` and `players.discord_display_name`, populated only by a verified sign-in; existing presentation names are unchanged |
| 10 | Queues the new Flying lessons of Pip, Prick, Kite, Knack and Mottle as pending `monster_moves` rows for owned monsters already at or past each lesson's level |
| 11 | Rebuilds the `players_directory` partial index to also cover guests (`discord_id IS NOT NULL OR last_seen IS NOT NULL`); no table changes |
| 12 | Replaces the 45-second `player_trainer_rematches` cooldowns with `player_trainer_wins(player_id, trainer_id, wins)`: every saved cooldown proves one victory, so it becomes one win for the trainer that stood at that map and index; rows for other slots are dropped |
| 13 | Adds nullable `player_monsters.origin_kind`, `origin_map` and `origin_name`; existing monsters keep nulls, an unknown origin, since nothing recorded where they came from |
| 14 | Clears `players.name` for players without Discord whose name is exactly `Rider <id>`, the default guests used to be saved with, so they get their generated guest name; any other name, and every Discord account's, is kept |

Version 5 keeps every player ID, so sessions and duel records stay valid. It fills in what
old saves lacked: the current district as visited and party and storage species as caught.
Monsters whose moves were implied by their species get them written out; their moves don't
change. A rider waiting to see a duel's results gets `unseen_duel_id` pointing at their
latest duel. New monsters record their starting moves too.

**Duel records** (`internal/storage/duels.go`):

- `team` is a JSON snapshot (`[]game.TeamMember`) of each monster that entered the duel:
  species, level, moves, XP earned, level reached, whether it fought and whether it was
  knocked out. Old duels keep showing the teams as they were, whatever happens to the
  monsters later. Records hold internal player IDs only. Names and looks are read from
  the current `players` row, so renames and new looks apply to old duels too.
- `duel_sides` is `WITHOUT ROWID` with primary key `(player_id, duel_id)`, which serves a
  player's history newest first. `duel_sides_rival` serves rival lists and head-to-head
  history. All statistics are computed from these rows with plain SQL: totals and
  opponents by aggregation, streaks with a window query over consecutive results.
- Version 3 kept only a ledger and per-player counters (`Player.Duels`). Version 4 drops
  the ledger and leaves the counters in the save as `EarlierDuels`, frozen; since version 5
  they are the `players.earlier_duel_*` columns. Lifetime
  wins, losses and duel counts add them; streaks, rivals, duel XP and history come from
  recorded duels only, and the battle record says how many duels came before history.

Back up the database with SQLite's backup tooling, or copy it after stopping the server
cleanly.

## Server-authoritative simulation

`Server.Run` is a 20 Hz loop (50 ms ticks) holding one mutex for all world state. Each tick:

1. Expire duel turn deadlines and reconnect grace periods.
2. Process each connection's queued intents (`processQueue`).
3. Cancel invitations that expired or whose riders became unavailable.
4. Walk the patrolling NPCs (`game.Crowd.Advance`) and replicate positions to other
   riders and the NPCs' steps (`replicate`).
5. Send any beckoning NPC's emote that has fallen due (`game.Crowd.Beckoning`, `beckon`).

Each WebSocket has a reader goroutine that decodes intents and puts them on a bounded
queue (8). It drops the connection if a client exceeds 16 intents per second. A writer
goroutine drains a bounded outbound queue (24 messages). A slow client whose queue fills
is disconnected rather than blocking the world. The writer pings every 20 seconds.

A rider moves at most one tile every three ticks (150 ms, `game.StepInterval`). A movement
intent that arrives slightly early waits at the head of the queue for its tick instead of
being dropped. Later intents can't overtake it. All rules run on the server through
`game.Player.Act`: collision, encounters (19% per step in tall grass), NPC interactions,
shops, healing and battles. Up to 128 riders can be connected.

## Binary WebSocket protocol

Messages are MessagePack (`internal/protocol`).

**Client → server intents** are fixed arrays of non-negative integers, at most 32 bytes:

| Form | Meaning |
|---|---|
| `[op, arg, turn]` | Most actions. Battle turns and move lessons require a matching `Player.Turn` to reject stale or replayed choices. |
| `[ActMove, dir, turn, seq]` | Movement with a connection-local sequence number for acknowledgments |
| `[ActAttack/ActSwitch/ActFlee, arg, turn, match]` | Duel actions bound to a duel ID |

Opcodes are the `Act*` constants in `internal/game/player.go`, and their numbers are part of
the wire format. `ActRecords`, `ActHistory` (arg: rival ID, or 0 for all) and
`ActDuelDetail` (arg: duel ID) carry a `protocol.PageQuery` in place of the turn:
`page<<8 | size<<2 | option`, with size clamped to 1–12 and option the rival order
(recent, most duels, win rate) or result filter (all, wins, losses, draws). Opcode 17 is the diagnostics `Probe`, which the reader answers directly.
`ActBattle` (33) accepts an NPC trainer's battle; its arg is `map<<8 | npc` from the
`BattleOffer` that `ActTalk` returned, and its turn must match `Player.Turn`, so a repeated
confirm is rejected once the battle has started. Talking to a trainer only returns the offer
(name, role, greeting, team size and level range, whether it is a rematch, or why the battle
is unavailable) and changes nothing. The server keeps no pending challenge: at confirm time
it checks again that the rider is on that map beside that trainer, that the battle is still
available (badges, rematch eligibility), that no battle, duel or duel challenge is
in progress, and only then starts it. Older clients ignore `Offer` and show its text.
`ActItem` (6) in a battle takes `monster<<8 | item` (`game.ItemTarget`): a tonic goes to
the party monster with that ID, which needn't be the one out, and a monster of 0 (older
clients) means the one out. Snares take no monster. Outside a battle `ActItem` uses any
`Item.Usable` item (Tonic, Buff Tonic, Cordial) from the Bag's picker, the Party or a
profile; its turn must match `Player.Turn`. Older clients
never sent `ActItem` outside a battle (the server refused it), and their `ActUse` (9, arg:
monster ID) still means a Tonic, so no old action can spend a Buff Tonic or Cordial. `Player.Bag` has
one count per `game.Items` entry in item order; new items are appended so saved inventory
rows and JSON saves keep their indexes, and a missing count loads as 0. There's no protocol
build check for this: a page running an older client build is told to reload before it joins
(see Client builds below), so it never has to decode the longer `Bag`.
`ActTrade` (34) offers a nearby rider a trade (arg: rider ID) through the same invitation
path as `ActChallenge`; `ActAccept`, `ActDecline` and `ActCancelInvite` answer it. Inside a
trade, `ActTradeOffer` (35, arg: monster ID), `ActTradeConfirm` (36, arg: the trade's
`Rev`) and `ActTradeCancel` (37) carry the trade ID as their turn.
`ActEmote` (38, arg: an index into `game.Emotes`: Hi!, Follow me!, Let’s duel!, Nice!, Good game!)
shows a preset phrase over the rider. Only the index crosses the wire; new presets are appended.
The server rejects an index out of range ("Unknown emote."), a rider without a monster, and a
rider in a battle or duel (battles are private), with an `Error` and no broadcast. Otherwise it
sends an `Emote` message to every connected rider on the sender's map, the sender included. It
is allowed during a trade or a pending invite. There is no cooldown or history; the
connection's intent rate limit and bounded queues are the only limits.
`ActTravelMap` (29) uses an outdoor map ID; `ActTravelPlayer` (30) uses an online
rider ID. They use the normal intent queue and return a `State` result with `Travel`
on success, including same-map flights.
Anything malformed is rejected with an error message. Frames over the read limit close the
connection.

**Server → client messages** are maps with a `Kind`:

| Kind | Sent when | Contents |
|---|---|---|
| `State` | After actions, battle turns, resyncs | The player's own full state, and optional `Result` (text, speaker, sound, battle beats, and a trainer's battle `Offer`) |
| `World` | Replication, at most once per tick per client | Own position and facing, movement ack, other riders, the patrolling NPCs' steps (`NPCs`), online count |
| `Error` | Rejected action | Message text, and the speaker when an NPC refuses |
| `Invite` | Duel challenge or trade offer sent, received, canceled or expired | Challenger summary, invitation ID, time left, and `Trade` for a trade offer |
| `Trade` | A trade opens, an offer or confirmation changes, or it ends | A `TradeView` (trade ID, `Rev`, partner, whether this rider offered first, both offered monsters, both confirmations); nil with `Error` when it ends |
| `Emote` | A rider on the recipient's map emoted, or a beckoning NPC there showed its emote | An `EmoteBubble` array `[rider ID, emote index, map]` in `Emote`, or for an NPC `[NPC index, emote index, map]` in `NPCEmote` with no `Emote` |
| `Replaced` | The rider connected elsewhere | Nothing. The client pauses. |
| `UpdateRequired` | The page runs another client build than the server's | Nothing. It is the connection's only message; the page reloads. |
| `ProbeReply` | Diagnostics round trip | Probe ID |
| `OnlineList` | Tapping the top bar's online count | Name, look, badge count and map for each connected rider |
| `Interaction` | Tapping or talking to a nearby rider | Name, look, map and badge count |
| `TrainerProfile` | Viewing a nearby or directory rider's profile | Public progression, badges, collection counts, lifetime duel record, and the viewer's own record against them |
| `BattleRecord` | `ActRecords` | The rider's own `DuelRecord`, pre-history totals and a page of rivals |
| `DuelHistory` | `ActHistory` | A page of the rider's duels, all or against one rival, with the head-to-head record |
| `DuelDetail` | `ActDuelDetail` | One of the rider's duels with both teams |
| `PlayerDirectory` | `ActDirectory` | A bounded page of linked riders with appearance, map, online status and last-seen timestamp when known |
| `GameplayStreak` | Connect, first accepted daily gameplay, or UTC midnight | Private streak counts, today's qualification and reward notices, milestone settings, and server time and reset in epoch milliseconds |

Other riders are never sent another player's party, inventory, Discord ID or session.

```mermaid
sequenceDiagram
    participant C as Client
    participant R as Reader goroutine
    participant L as Simulation loop (20 Hz)
    participant W as Writer goroutine
    C->>R: [ActMove, left, turn, seq=41]
    R->>L: bounded queue
    Note over C: draws the step immediately (prediction)
    L->>L: wait for tick slot, validate collision, encounters, exits
    L->>W: World {Pos, Dir, Move{Seq:41, Rejected}}
    W->>C: binary frame
    Note over C: drops acknowledged inputs, replays the rest if needed
    L->>W: World {Steps:[{id,x,y,dir}]} to riders on the same map
```

## Movement: prediction, reconciliation and interpolation

**Local rider** (`internal/client/movement.go`):

- Holding a direction sends one move per step interval, and a held step asked for a frame
  late still starts on schedule so walking keeps its cadence. A new press always starts
  its step when pressed, so a tap shorter than a step takes exactly one. The client checks
  each step against its copy of the map's collision. If the step is legal, it starts
  walking immediately and remembers the input (at most four pending).
- `World` messages carry `Move{Seq, Rejected, ServerUS}`. Acknowledged inputs are dropped,
  and the remaining inputs are replayed from the server's position. A small difference is
  smoothed over half a step. A rejected step or a jump larger than one tile snaps
  immediately.
- Map exits, encounters and anything else that changes state are never predicted. The
  client waits for the server.
- The camera follows the interpolated position, so the rider and camera move together. It moves
  in whole artwork pixels, stops at the map's edges and centers maps smaller than the view.
- A rider standing still breathes: every 2.6 s the sheet's breathing frame (column 9) shows
  for one second. A finished step always returns to the standing frame first, so stopping
  and starting never pops. Town NPCs and riders who haven't moved use a phase hashed from
  their map and index or player ID, so a crowd never breathes in step. This is purely
  cosmetic and client-side.

**Other riders** (`internal/client/remote.go`):

- Each `World` message with avatar updates carries the server tick. The first update is
  scheduled 75 ms in the future. Later updates are spaced by the tick difference, clamped
  to between now and now + 125 ms. This small buffer absorbs ordinary jitter without
  adding much delay.
- Each remote rider keeps up to four queued steps and walks between tiles over one step
  interval using the LPC walk cycle. A jump of more than one tile, such as a map change,
  teleport or reconnect, resets the rider in place instead of animating. Queued steps are
  applied every frame as they fall due, and each one stirs tall grass and doors the same
  way the local rider's steps do (see Overworld animations below).

**Patrolling NPCs** (`internal/game/patrol.go`):

- Every outdoor NPC (the eight ordinary trainers and the 26 guides and townsfolk) walks a
  short authored loop (`game.Patrols`, keyed by map and NPC index): straight runs between
  stops, each with its own wait, and a pace per NPC (300–450 ms a step for trainers, a
  slower 440–680 ms stroll for townsfolk). Indoor trainers, gym leaders, nurses and shop
  clerks stay put. `TestPatrolsKeepClearOfPaths` (`patrolProblems`) keeps every route
  within four tiles of home, on passable tiles off roads, paths, doors and tall grass, a
  tile clear of exits, exit arrivals, landings, signs, other NPCs and other routes, and
  checks that no route cuts a map in two. Townsfolk who live on a plaza or dock may
  stroll there, but only on tiles a rider can step around (`sidestep`), so no one plugs
  a walkway.
- The server owns them. `game.Crowd` holds a copy of each patrolled map's NPCs; the
  simulation advances them once per tick without allocating and replicates a step only
  when an NPC moves or turns, as `World.NPCs` (`[npc index, x, y, dir]`) to riders on
  that map; a `Reset` lists every walker where it stands. An idle rider receives one
  ~56-byte message per step; in Del Mar, the busiest town with four walkers, that is
  about three a second (~160 B/s).
- An NPC waits (retrying each second, no pathfinding) while a rider stands on its next
  tile or faces it from an adjacent tile, while a rider battles it, and for 8 s after a
  rider talks to it, turned toward that rider (`Server.hold`, `Server.npcWait`). Riders
  can't walk through an NPC where it stands now, Interact, offers and battles use its
  current position, and fast travel never lands on it.
- The client keeps the same live positions (`walkers` in `remote.go`): it uses them for
  movement prediction and Interact, and walks each NPC between tiles at its pace with the
  same walk cycle as other riders. The Local map marks them where they stand.
- Server tests freeze the crowd (`startWorld`) so NPCs stay home unless a test sets
  them walking; `TestPatrollingTrainersAreSharedAndYieldToRiders` and
  `TestTalkingStopsWanderingTownsfolk` drive real WebSocket riders, and
  `challenge_smoke.py` checks the walk on screen and on the Local map.

## Multiplayer

Riders see everyone on the same map, including interiors, regardless of distance.

- On entering a map, joining or resyncing, the server sends a reset snapshot: full avatars
  (ID, name, look, position, facing, battling flag).
- After that, a rider whose name, look and battling flag haven't changed is sent as a
  compact `AvatarStep` array `[id, x, y, dir]`. Riders who left the map or disconnected are
  listed in `Left`.
- The online count is the number of connected riders (one connection per Discord
  account), sent on reset and when it changes.
- On a nickname change, one small name-and-ID delta reaches every connected rider.
  It updates avatars and open social/duel views even on other maps, without resending
  their pages or interrupting an animation. Stored duel teams and participants are not rewritten.
- Emotes (`ActEmote`, above) show over the sender's head for 5 seconds from receipt
  (`bubbles` in `internal/client/emote.go`, one per rider; a newer emote replaces the bubble
  and restarts the time). A bubble goes when it expires, when its rider is listed in `Left`,
  when the viewer changes map, and on reconnect. The bubble is drawn in the UI's small face
  above the rider's nameplate (above the head for your own rider) and kept inside the view
  (`bubbleGeometry`); it is hidden while its rider battles. **Emote** (or `T`) opens a modal
  menu of the presets above the button (`emoteMenuGeometry`); tapping outside it, `Esc` or `T`
  closes it without sending, and arrows, `Tab` and `Enter` pick a preset.
- Beckoning NPCs (`game.Beckons`, keyed by map and NPC index, valued with an emote index;
  only Coach Remy, with "Let’s duel!") show their emote every 4 s (`game.BeckonEvery`) of
  server time. There is no timer: `game.Crowd` keeps when each is next due, and the tick
  loop (`Server.beckon`) sends the due ones and schedules the next 4 s after that tick, so
  a late tick never sends two. It goes, as an `Emote` message with `NPCEmote`, to every
  connected rider with a monster on that map except, while it lasts, one in a battle or
  duel and one beside the NPC facing it, as when talking to it. Trainer battles are
  private, so the NPC keeps beckoning everyone else and reaches each rider again at the
  next beat after their talk or battle. Leaving the map, disconnecting or stopping the
  server stops it with nothing to clean up. `EmoteBubble` is encoded as an array, which an
  older client can't decode with an extra field, so NPCs use their own `Message` field,
  which older clients skip. The client keys an NPC's bubble by `-1 - index` in the same
  `bubbles` (so a map change and reconnect clear it too) and draws it just above the
  NPC's head, where it walks, but not while that NPC is talking to the rider.
- Riders don't block each other's movement. Collision only considers terrain, scenery and
  NPCs, so nobody can stand in a doorway and stop others.

**Presence and interaction** (`internal/server/presence.go`): the top bar's online count requests the
roster (at most once per second). Tapping a rider, selecting one under **Menu**, or pressing
**Interact** next to one sends `ActInteract`. **Interact** (`ActTalk` on the wire) only goes to a rider when no NPC or sign
is in front of you. The client enables **Interact** (and `E`) only when it would reach something
by these rules (`canTalk` in `internal/client/talk.go`): an NPC or sign by
`game.Player.Interacts`, the server's own check, on the map with NPCs where they walk, or a
rider within a tile. It doesn't know whether a rider has a monster, so it errs toward
enabling. Disabled, Interact sends nothing; `E` still reads on a pending notice. The server checks that the target is online, on the same map and
within five tiles before replying, and rate-limits these requests (250 ms).

The roster is the **Online** tab of the directory. **All Players** loads one page at a
time, ordered by most recent recorded activity, then by player ID. Linked accounts with
no recorded activity appear last. Pages reflect activity when requested; Refresh returns
to the newest page. The directory uses lightweight saved summaries, with live map and
presence from connected riders. Sign-in, accepted connections and disconnects (including
orderly shutdown) advance the timestamp, not gameplay actions. A crash can leave the
last connection time as the latest known activity. Directory profiles work independently
of proximity, but don't grant access to nearby interaction, challenges or others'
private duel histories.

**Duels** (`internal/server/duel.go`, `internal/game/duel.go`):

```mermaid
stateDiagram-v2
    [*] --> Invited: ActChallenge (same map, within 5 tiles, both idle)
    Invited --> [*]: decline / cancel / 22 s / rider unavailable
    Invited --> Turn: ActAccept (eligibility rechecked)
    Turn --> Turn: both chose (or mandatory switch) → resolve
    Turn --> Paused: a rider disconnects
    Paused --> Turn: rider reconnects (any device)
    Paused --> Finished: reconnect grace used up
    Turn --> Finished: knockout / forfeit / 30 s turn timer
    Finished --> [*]: XP and stats saved once, parties otherwise restored
```

- Invitations have unique IDs, last 22 seconds, and can be declined or canceled. A rider
  can send one challenge every 7 seconds. A rider can have only one pending invitation or
  duel. Accepting rechecks that both riders are online, on the same map, within five tiles,
  not battling, and have a conscious monster. Self-duels are rejected.
- A duel copies both parties as they are, including damage, used PP and fainted monsters.
  Battle-only stat changes are cleared, and each side's first conscious monster leads.
  Duels award no money, items, captures or badges.
- **Experience:** knocking out an opposing monster earns `PVP_XP_MULTIPLIER` (default 0.5)
  times its wild or trainer value, `game.DefeatXP` (14 + 8 × level), rounded to the nearest
  whole point. It is split exactly like battle XP: evenly, rounding up, between the active
  monster and the side's other conscious monsters that damaged the foe. Both sides earn
  XP for their own knockouts whoever wins. There is no bonus for winning, and forfeits,
  disconnects and timeouts earn nothing beyond knockouts already made.
- XP accumulates in `game.Duel.Earned` and doesn't touch the duel copies, so no monster
  levels up mid-duel. When the duel ends, `Duel.Settle` applies it to a clone of each
  rider's own party, which still holds the pre-duel HP, PP and status. Levels, the usual
  level-up HP, and moves are kept; a move that needs a free slot waits in **Menu → Moves**.
  The settled riders are saved in the duel's transaction before the in-memory riders are
  replaced, so a failed save changes nothing and its retry can't double the XP.
- The final state carries a `game.DuelSummary` (outcome, end reason, each monster's XP,
  levels and moves, and the updated head-to-head and lifetime records). The client plays
  the normal XP beats, then shows **Duel results** with a **Rematch** button that sends an
  ordinary challenge, and a **Rivalry** button.
- A rider who is away when the duel ends gets the same results screen later. The duel's
  transaction sets their `players.unseen_duel_id`, so it survives restarts. When they next
  connect, the server rebuilds the screen from the duel record (outcome, reason and each
  monster's XP, level and new moves from `team`), adds records read at that moment and
  clears the reference, so it's shown once on whichever device connects.
- **What counts:** knockouts, forfeits, disconnect losses and timeouts are recorded, once
  per duel. Declined, canceled or expired invitations and duels canceled by a restart are
  not. Turns count resolved rounds, not forced replacements.
- **Statistics:** win rate is wins ÷ all recorded duels, so a draw counts as a duel not
  won. A streak is the run of identical results ending with the latest duel (wins
  positive, losses negative); a draw ends it. The best streak is the longest run of wins.
- **History** (`internal/server/records.go`): the battle record, history pages and duel
  details are fetched on demand, never at login. Every query is scoped to the requesting
  rider's own `duel_sides` rows, so only participants can see a duel's details; other
  riders see only lifetime totals on profiles. Requests are rate-limited (200 ms), pages
  hold at most 12 rows and use offset paging.
- Each side submits a move or switch. Choices are held on the server and not revealed
  until both are in. Actions must carry the right duel ID and turn number. Items and
  captures aren't available.
- **Timeouts:** each turn has 30 seconds. If only one rider chose, that rider wins. If
  neither did, it's a draw. A rider who must replace a fainted monster and doesn't, loses.
- **Disconnects:** the clock pauses and the opponent is told. Each rider has up to
  12 seconds of reconnect grace per duel, used cumulatively. Reconnecting, including from
  another device, resumes the same duel with any submitted choice intact. If grace runs out
  the absent rider forfeits; if both are absent, it's a draw.
- Duels live in memory only. A server restart cancels them without changing either party
  or awarding XP.
- The duel result is saved as described in [Persistence](#persistence). If the save fails,
  the server keeps retrying every second rather than reporting an unsaved result.

### Trades

`internal/server/trade.go`, `internal/game/trade.go`, `storage.SaveTrade`. A trade is a
one-for-one exchange of monsters between two nearby riders.

```mermaid
stateDiagram-v2
    [*] --> Invited: ActTrade (same rules as a duel challenge)
    Invited --> [*]: decline / cancel / 22 s / rider unavailable
    Invited --> Picking: ActAccept (eligibility rechecked)
    Picking --> Answering: initiator offers (rev+1)
    Answering --> Review: partner offers (rev+1)
    Review --> Review: either rider changes their offer (rev+1, confirmations cleared)
    Review --> Confirmed: initiator confirms rev
    Confirmed --> Review: either rider changes their offer
    Confirmed --> Saved: partner confirms rev, both riders saved in one transaction
    Picking --> [*]: cancel / disconnect / 2 min idle
    Answering --> [*]: cancel / disconnect / 2 min idle
    Review --> [*]: cancel / disconnect / 2 min idle
    Confirmed --> [*]: cancel / disconnect / 2 min idle / save fails
    Saved --> [*]: both riders get their new state and "Traded X for Y!"
```

- Invitations reuse the duel invitation code (`invitation.trade`), with the same 22-second
  life, 7-second cooldown, proximity checks and IDs. Accepting starts a trade whose ID is
  the invitation ID. While it is open, both riders are held: the server rejects movement and
  every other action except resync and nickname changes, and other riders can't invite them.
- The trade lives in memory on both peers. It has a revision, `rev`, which every offer
  change increments, clearing both confirmations. `ActTradeConfirm` must carry the current
  `rev`, so a confirmation applies only to the exact pair the rider saw. A stale or repeated
  confirmation is rejected. Offers are rate-limited like other rider interactions
  (250 ms), and all trade intents must carry the trade's ID, so replays from a finished
  trade are rejected.
- The initiator offers first, and the partner can offer only after that. The initiator then
  confirms, and the partner confirms last. The partner's confirmation completes the trade
  on the simulation loop, so no other action for either rider can run in between.
- `game.CheckTrade` validates each offer and the final exchange. Neither rider may be in a
  battle or duel, each monster must still belong to its rider (in Party or Storage), and
  each rider must keep a conscious monster in their Party afterwards.
- `game.Trade` swaps the two monsters in place: each takes the other's slot in Party or
  Storage, so neither container grows and capacity can't overflow. A received monster gets
  its new owner's next monster ID (IDs are per rider) and keeps its species, level, XP, HP,
  PP, learned moves, pending lessons and status. Its origin becomes "traded from" the
  other rider's name at that moment, so later renames don't change it. Each rider's collection gains the received
  species, and caught bits are never cleared, so the species traded away stays collected.
- The exchange is applied to clones of both riders, then `SaveTrade` writes both in one
  SQLite transaction. Only after it commits does the server replace the in-memory riders,
  close the trade and send each rider their new state with a result notice. If the save
  fails, neither rider changes and both are told nothing was traded.
- Canceling, disconnecting, two minutes without a change, or a server restart end the trade
  without changing either rider.

## Battles

Battle rules live in `internal/game` and run only on the server. Wild battles, trainer
battles and duels use the same `strike`, turn-order and technique code.

- Faster monsters act first. Speed ties are random. Priority moves go before non-priority
  moves. Switching or using an item normally gives the opponent a turn. Choosing a
  replacement after a knockout is free. When no move has PP left, Struggle is available.
- NPCs choose the available move with the best expected damage after accuracy and type.
- Base damage is `2 + floor((8 + level) × power × attack / (35 × defense))`. A hit has an 8%
  chance to be critical, for `floor(base × 1.5)`. The element multiplier and an 85–100%
  roll are then applied, rounding down to at least 1.
- Fire beats Grass, Water beats Fire, Grass beats Water. Fire, Water and Grass also resist
  their own type and the element they beat. Normal is neutral.
- Move effects (`techniques.go`): burn (lower attack), poison (lose 1/12 max HP per action),
  sleep (skip one attack), attack/defense/speed/accuracy boosts, accuracy drops, healing,
  draining, recoil and priority. Poison and recoil never knock out their own monster.
- A knockout gives `14 + 8 × foe level` XP. It's shared evenly (rounded up) between the
  active monster and every other conscious party monster that damaged that foe. The next
  level needs `species curve × (2 × level + 4)` XP, with no level cap. A move learned
  with four moves already known becomes a pending lesson (**Menu → Moves**). Each
  monster stores its learned moves and PP.
- Capture chance is
  `clamp(5, 95, floor(catch score × (3 × max HP − 2 × current HP) × item modifier / (300 × max HP)))`
  percent. The modifier is 100 for a Snare and 150 for a Grip Snare. Every throw uses one
  item. With a full party, catches go to Storage (120 slots). The shop, overworld Bag,
  and battle Bag's **Item info** use descriptions from the same game item definitions.
- **Tonics and Cordials:** a Tonic heals 30 HP up to max HP; a Buff Tonic (`Item.Full`, $500)
  heals to max HP; a Cordial (`Item.Revive`, $1,000, `Items[4]`) sets a fainted monster's HP to
  `Item.ReviveHP`, `max(1, MaxHP/2)` (half, rounded down), and clears its battle boosts and
  condition. `Item.Heals`/`Item.Revives`/`Item.Usable` classify items from those fields and
  `Item.CanUse` is the single eligibility rule: a healing item needs an injured, conscious
  monster and a revival item a fainted one. The server (`useItem`) and every client picker
  use it, so new items with `Heal`, `Full` or `Revive` follow the same flow. The wild battle
  Bag (`bagCells`) puts Snare, Grip Snare and Tonic on the first row and Buff Tonic, Cordial
  and Item info on the second (three rows of two when either row's labels don't fit); trainer
  battles hide the snares, leaving a 2×2 grid. The battle Bag's usable items open a picker (`tonicGeometry`, reusing
  Party's `rosterGeometry` page and `rosterCard`s) of the whole Party in party order, with
  the chosen item's heading, count, icon and description; only monsters `Item.CanUse` accepts
  (`itemTargets`) are enabled, the rest dimmed. Back or Escape returns
  to the Bag and sends nothing. Choosing a card sends `ActItem` with that monster's ID and the item; the
  server checks it is in the Party and eligible before using the tonic, heals it in place
  (a benched monster stays benched; the battle HUD only animates a heal of the one out),
  then the opponent acts, and the party is saved with the action as usual. A refused target
  uses neither the tonic nor the turn. The log names the item ("Used a Buff Tonic on Pogo.").
  A Cordial in battle revives a fainted *benched* monster without sending it in and takes
  the turn. The one out is always conscious when items are allowed (a fainted lead forces a
  switch, which refuses every other action), so a Cordial on it is refused unspent and can't
  disturb the forced switch. Duels have no items.
- **Overworld Bag use:** the Bag (`itemListGeometry`, mode bag) gives each usable item a
  **Use** button (`itemRow.use`, reported as `bagUse`), disabled without stock or an
  eligible Party monster. It opens panel `"use"` (`tonicItem` holds the item), which draws the
  same picker as the battle Bag; `parentPanel` returns it to the Bag, so Back, Escape or a
  touch on Back spends nothing. Choosing a card sends `ActItem`; a successful `State` reply
  returns to the Bag with "Used a Cordial." as its notice, and a refusal keeps the picker
  open with the error. The item list tries row gaps 6, 2 and 0 before scrolling so five
  items fit at 768x1024.
- Nurses restore HP and PP for free and become the respawn point. They stand behind the
  counter inside each town's clinic, and clerks behind the shop counter; Interact reaches them
  across it (`Map.Reaches`). A wipe returns the player, healed, to the clinic floor across
  the counter from the last nurse who healed them (`Map.ServiceFront`), facing the counter, or to
  Del Mar's clinic (`game.Clinic`); the message names the clinic and its nurse ("You woke up
  in the Tahoe Clinic. Nurse Linnea healed your party."). Respawn points
  saved outdoors before the clinics had interiors are moved inside on load
  (`game.RelocateRespawn`). Each town's nurse, clerk and guide has their own name, look and line. Ordinary trainers can
  be fought again immediately and indefinitely (see progressive rematches below). Each gym leader awards a one-time badge; defeated
  leaders explain that rematches unlock after the campaign. With all seven badges, the gym
  leader offers its progressive six-monster rematch team (see progressive rematches below), repeatable without cooldown. Rematches use ordinary battle experience and currency
  and cannot award another badge. At battle completion, wins and losses, derived win
  percentage, current and longest winning streaks, and up to ten recent outcomes are saved
  per player and gym. The version-6 migration starts these records empty rather than
  inferring them from older battle history.
- **What progress is keyed by:** badges (`Player.Badges`) and gym records
  (`player_gym_records.gym_id`) are keyed by badge number, and rematch eligibility follows
  from the badges and the leader's `Trainer.Badge`, so none of them depends on where an NPC
  sits in a map's list. A battle in progress saves its own badge and prize. Victories over
  ordinary trainers and gym rematches (`Player.TrainerWins`, `player_trainer_wins`) are
  keyed by the explicit, never-reused `Trainer.ID` (1–17 and 25 for ordinary trainers, 18–24 for
  the `game.GymRematches` entries; gym leaders' first-time teams have 0), so moving or
  reordering NPCs can't move progress to another trainer.
- **Progressive trainer rematches** (`internal/game/rematch.go`): an ordinary trainer's first
  battle is its authored team and levels. Each victory saved for that rider and trainer adds
  one to `player_trainer_wins.wins` (the row is inserted on the first victory, in the same
  transaction as the battle's final turn). `Trainer.Rematch(playerID, wins)` derives the
  next team from that count alone: victory *k* draws a 3–5 level increase from
  `rand.New(rand.NewPCG(playerID, trainerID<<32 | k))` (`math/rand/v2`), the increases are
  summed while the lead stays below `game.MaxLevel` and the result is capped there, so
  levels only ever rise. The same generator for *k* = wins then refills each team slot
  with a different species of that slot's element, taken from `game.Dex` in species order
  without repeats, and shuffles the team. Team size and elemental specialisation are
  kept (a single-element trainer stays single-element; a mixed team keeps its mix), and
  monsters use the same moves as other rematch foes (`NewRematchMonster`). Nothing about
  the team is stored: the count changes only on victory, so losing, abandoning,
  reconnecting or restarting the server reproduces the same opponent, and a battle in
  progress saves its foes like any other. Every seed is XORed with the
  `rematchGeneration` constant (0), which would reroll every rider's rematches if
  changed.
- **The opening trainer:** new riders (`game.NewPlayer`, used by both the guest and the
  Discord sign-up paths) start with one Snare and three Tonics, and Coach Remy (Lowtide
  NPC 4, `Trainer.ID` 25) walks a short patrol on the lawn two rows below the spawn point
  (`game.Start`), never on or beside it. He is an ordinary trainer with a normal team of
  Kelp, Wisp and Drift (Grass, Fire and Water) at level 3, marked in `game.Openers`. Until
  the rider has beaten him (`TrainerWins[25] == 0`) his offer and battle use only the one
  species from that team that the rider's lead (first monster able to battle) hits hardest
  and that resists it most (`Player.easiest`, by `game.Effect`): Kelp for Smog, Wisp for
  Skim and Drift for Burr, each 200% dealt and 50% taken, at level 3 against the level 5
  starter. Nothing about it is stored: a loss leaves the next battle the same, and the
  first victory counts in `player_trainer_wins` like any other, after which he offers the
  usual progressive rematches of his whole team. His greeting is the welcome ("Welcome to
  Lowtide! Want to try a friendly duel?") shown by the normal Challenge prompt, and like
  every trainer he never starts a battle unasked. He also beckons with the "Let’s duel!"
  emote (see Multiplayer).
  Gym rematches use the same code and storage. A gym leader's first-time team and badge
  are unchanged, and rematches still unlock with all seven badges. The `GymRematches` entry
  for that gym supplies the ID, prize, team size (six) and starting level, and
  `Battle.Rematch` victories over that badge's leader count toward its ID (first-time
  victories don't, so a row appears only after the first rematch victory). Unlike ordinary
  trainers, every slot takes a species of the gym's element (`game.GymElement`, named by
  the badge), the team is drawn and shuffled even with no wins, and levels are not held at
  `game.MaxLevel` or any other cap. Stats and damage are plain `int` arithmetic, so the
  levels a rider can reach one battle at a time stay far inside integer range; on the
  foe's battle card a long name is shortened before its level is. Guests keep their wins when linked (same player row) and lose them with
  the rest of their rows when they expire.
- Private wild and trainer battles are part of the saved player and survive reconnects and
  restarts.
- Talking to a trainer never starts a battle. `ActTalk` returns a `game.BattleOffer`: the
  trainer's name, role from `game.TrainerRole` ("Grass Gym Leader", "Poison Gym Trainer" or
  "Trainer"), the `Greeting` stored with each `game.Trainers` and `game.GymRematches` entry,
  and the team's size and level range, or the existing reason it is unavailable. Only
  `ActBattle` starts the battle, after the server checks everything again (see the
  protocol). The trainer's original `NPC.Text` still opens the battle's intro.

**Presentation.** Each resolution produces `BattleBeat`s: strike, faint, send-out, heal,
capture and XP events, from the receiving player's perspective (side 0 is always "you").
The client applies the new state at once, but `internal/client/presentation.go` plays the
beats, scene fades and encounter transitions in order before showing that state. The
server never waits for animations or reading: rewards, captures, badges and recovery are
applied and saved before the result is sent (`battle_rewards_test.go`,
`TestDuelXPSettlesOnceAndPersists`), and a replayed action is refused by its turn number.

Battle messages are shown once their animation has played and the text is typed out
(`step.reads`). Routine messages (strike, faint, send-out and heal beats, the trainer's intro,
XP when the battle ends, "Your party fainted!" and the escape's "Got away safely!") read on
by themselves after 0.9 s plus 35 ms per character, up to 4 s and halved at 2× (`autoWait`).
Outcomes (`step.outcome`: capture beats, XP and level-ups mid-battle, the final victory or
capture text and the defeat recovery) wait for the player. The server folds the victory's
money, XP and level-ups into one line ("Victory! +$17. Smog gained 24 XP and reached level
6!", `shareXP`), and a successful run ends the battle at once (`OutcomeEscape`), so the
rider is back on the map with no input. One explicit input reads one page of either kind:
**Continue**, a tap or click on the dialogue box, or `Enter`/`Space`/`E`. While messages
play, the dialogue box grows over the battle menu's area into one panel (`transitionGeometry`)
with **Continue** in its top-right corner (`continueButton`), the one spot no later battle
control uses: `TestContinueClearsBattleActions` checks it misses every move, tab and swap
card at each viewport. Battle speed lives only in **Settings**. Fades and the
encounter flash play on their own. Each message re-arms the shared `guard` used by NPC
challenge prompts (`dialogue.go`): it ignores input for `promptArming` after the battle
action or result arrives or a routine message reads on by itself, and 150 ms after a page is
read with Continue, and a key held from before stays ignored until it is released. Touch and
mouse activate on release only for a button registered at press time, and a press starts
only on a button that was on screen at the end of the previous update as well as now
(`pressTarget`, `controls.shown`), so a press that lands in the same update as a screen
change can't pick a control the player never saw. Continue is
registered only while a message waits, and a press still down when its button goes away,
such as when a message reads on by itself, is forgotten (`forgetVanished`), so neither the tap that picked an action nor one meant for a routine
message can dismiss the outcome that follows. Long text pages to fit the box. A new state that arrives while messages are still unread is queued
behind them (`plan`/`queue`) rather than replacing them, so the battle closes only after the
final outcome is read. A reconnect also keeps unread messages; reloading the page loses
them, but never the saved rewards. **Settings → Battle text** is **Standard** by default; **Auto**
reads outcomes on after the same pause as routine messages.

In duels the server's 30-second turn timer stays the authority and each rider reads alone:
the opponent can choose while the other is still reading. The duel title in the dialogue
box shows the seconds left, and with 10 s or less (`duelRushSeconds`) a rider's unread
messages read on every 300 ms so the move menu returns in time. Battle speed,
**Continue** and Battle text only affect the client. Opening the game exposes
`window.lowtideDialogue()`, which reports the message on screen, whether it is shown and
armed, whether only Continue reads it on (`Manual`), the steps left, the pages read, the
battle menu's tab (`Menu`) and the overworld dialogue line (`Notice`), for `tools/battle_dialogue_smoke.py` and
`tools/interior_smoke.py`.

## World and content

- **Maps** are data in `internal/game/maps.go`: 44 maps (19 regional towns and routes,
  seven gym interiors, the Castillo and Tahoe lodge interiors, and a clinic and a shop
  inside each of the eight towns) indexed by stable map ID.
  The eight towns are Del Mar, Key Largo, Palmetto, Mesa Vista, Carmel, Sierra Vista,
  St. Augustine and Tahoe. IDs 0–21 are preserved; new gyms are IDs 22–25, the Castillo
  is 26 and the ski lodge is 27. Clinics and shops are IDs 28–43, a clinic then a shop
  per town in `game.Towns` order (`game.FirstRoom`, `game.RoomOf`). Saves, trainers and discoveries refer to these
  IDs, so append new maps instead of renumbering.
  Each map has an ASCII `layout`, one rune per tile in tile-constant order (the legend is
  `tileRunes`), parsed at start-up into `W`, `H` and `Tiles`; maps need not be square. A map
  also carries its name, NPCs, `Region` point on the Pocket Atlas, scenery `Theme` and
  battle `Backdrop`. Tiles define collision and encounters. The WASM client is built with
  the same `game.World`, so it draws and predicts from its own copy and never downloads
  maps; only their artwork loads as needed. The page and `game.wasm` come from the same
  server build, so they match. A tab left open across a server upgrade keeps its old client
  and maps (the server still validates every step); if the server places the rider on a map
  that client lacks, the page reloads to fetch the new build (`knownMap`).
- **Layout glyphs:** besides the original terrain runes (`.` lawn, `=`/`-` road lanes, `+`
  sidewalk, `,` sand, `~` water, `"` tall grass, `P`/`T` trees, `F` shrubs, `o` rocks, `*`
  flowers, `S` signpost, `#` border and `R`/`W`/`D` buildings), layouts paint `:` footpaths,
  `%` plazas and `b` boardwalks or piers, all walkable, and place authored decorations that
  block movement: `n` benches, `l` lamps, `u` fountains or wells, `c` crates and firewood,
  `m` market stalls, `h` rails and seawalls, `M` statues, `t` picnic tables, `B` moored boats,
  `v` planters and `H` clipped hedges. Wider pieces must appear whole (`nn`, `uu` over `uu`,
  `BBB`); `DecorSpan` and `DecorTall` in `props.go` give their sizes. The full legend is the
  comment above `tileRunes`.
- **Buildings:** every `R…`/`W…`/`D` block in a town's layout is described by an entry in
  `internal/game/buildings.json`, keyed by map ID: footprint (`x`, `y`, `w`, `h`), roof rows
  `r`, `kind` (`clinic`, `shop`, `gym`, `fortress` or `lodge`, which sets the sign), `roof` (`hip`, `flat`, `steep`, `gambrel` or the crenellated
  `fort`), roof `color`, `wall` material (brick, colonial sidings, adobe, stucco, plaster,
  arches, red brick, timber, logs, dressed stone and more), the drawn `door` column and a gym
  sign `tint`. `Map.checkBuildings` (run by the tests) requires each footprint to match its
  spec tile for tile, and `tools/assetgen` assembles `town-<id>.png` from the specs. Roof art
  rises `BuildingRise` rows above the footprint: the two rows above are always covered, and
  the third only under hip and steep roofs. Those rows stay walkable (riders pass behind the
  roof), but keep main paths clear of them so players aren't hidden for long. The footprint
  itself (roof and wall tiles) is solid apart from its `Door` tile. Towns draw only their
  gameplay buildings: a clinic, a shop and the building that leads to the town's gym (St.
  Augustine's fort and Tahoe's ski lodge lead to theirs through an interior; Del Mar has no
  gym). Open lawn, sand, snow or paving fills the rest, with a few scenic clusters beside the
  paths rather than in them. Keep two to three clear tiles in front of every clinic and shop.
- **Themes:** a map's `Theme` chooses its ground (lawn terrain, path surface, plaza paving,
  rail style) in `internal/scenery` and the procedural flora for `P`, `T`, `F`, `"`, `*` and
  borders in `game.Floras`. Themes 9 (Spanish colonial coast: pale stone lanes, terracotta
  squares and rock seawalls) and 10 (highland meadow: dry grass, grey ledges and pale cobbled
  terraces) dress St. Augustine and Sierra Vista; Carmel draws its beaches in white sand.
  Plaza paving is painted on the same half-tile-offset corner grid as the terrain, ranked
  between paths and lawns: lawns overlap its edge with their fringe as they do a route's path,
  and it meets paths, sand and dirt with rounded edges cut to the `Stone_Tan` transitions
  (`PAVING_SHAPE` in `tools/assetgen/lpc.py`). Doors and town streets beside a plaza are paved
  underneath, so no lawn shows between them. Boardwalks keep their square plank edges.
  Authored glyphs place specific objects; flora only fills plain terrain. Floras with
  `Frost` (Tahoe and Alpine Pass) swap every bush, including fence-line hedges, for its
  snow-capped copy (`PropBushSnow`, `PropBushSmallSnow`).
- **Scenery collision:** collision follows each object's ground footprint, not the art drawn
  above it. `props.go` picks the prop drawn on every tree, rock, fence, sign and map-edge
  tile (`Map.Prop`); almost all of them stand on tiles that are solid by kind (trees, fences,
  signs, rocks, planters, crates, benches, fountains, statues and the map edge), so a trunk,
  wall or rock base blocks while the canopy, roof or lamp head above it does not. Flowers,
  low plants and tall grass are walkable ground. `Footprints` lists the share of a rider's
  body each prop's art covers on nearby tiles, measured from `props.png`; `buildWorld` stores
  `Map.Footprint`, the walkable tiles on a prop's own row that its base mostly fills (the
  flanks of a big rock). `Passable` blocks non-walkable tiles, footprint tiles and NPCs, and
  the grid travels with the map JSON, so server moves, client prediction, landings and saved
  positions all use one rule and the same prop collides alike on every map. Town buildings
  are solid across their footprint except the door; the rows behind them are walkable and
  the roof is drawn over a rider there. `Map.Overhang` sums the art drawn over each tile
  (prop shades above plus roof profiles) for the `?collision` overlay and tests only. Tall art
  whose shade would fall on a street, sidewalk, door or map exit is still swapped for a low
  plant or rock, so those stay in view. `internal/scenery` draws `Map.Prop`'s choice and
  never decides collision itself. Prefer intuitive movement to exact collision: leave
  walkable ground reachable, and don't enclose visible nooks the player can't get into.
- **Connections:** `links` and `doorways` in `maps.go` are the single source of truth for
  walking between maps; `Map.Exits` is derived from them in both directions, so a connection can't be
  one-way by accident. A link `{A, Side, B}` puts B beyond A's north, south, east or west
  edge. The opening on each edge is its one run of passable border tiles; both runs must be
  the same length, and the offset along the run is kept, so walking off a two-lane road
  arrives in the same lane one tile inside the neighbour. A doorway joins two `Door` tiles
  and arrives on the door's one open neighbour. A map can have any number of exits. Signs
  read their directions from the links (`game.Directions`). To add a map, append it, draw
  its layout with openings on the right edges and add its links. St. Augustine's fort and
  Tahoe's ski lodge are explorable interiors; each is entered through a door on its bottom
  wall, matching the building's front door, so the rider arrives facing up and leaves onto
  the tile in front of the door facing down. Each gym lies beyond its north wall: a door in
  the top wall, straight up the hall from the front door, leads to the gym's bottom door, so
  riders keep walking up into the gym and come back out just inside it facing down. Every
  doorway keeps the way a rider walks, so the arrival continues in that direction.
- **Clinic and shop interiors** are defined in `internal/game/rooms.go`: one small ASCII
  plan (9–12 tiles wide) per room, a NPC slot `@` behind a counter and a door on the bottom
  wall. `withRooms` appends them as maps 28–43 with the town's NPC, `Theme` and `Backdrop`
  and adds a doorway from the town's clinic or shop `Door` to the room's door, so arriving
  inside puts the rider on the tile above the room door and leaving puts them on the
  doorstep, facing down. Room glyphs add `K` counters, `Y` shelves, `X` healing machines
  and `Z` beds (two-tile stacks) to the town decorations (`v` planters, `n` benches,
  `t` tables, `c` crates); all are solid. Like gym interiors, rooms have no `Region`, so
  they aren't outdoor: no weather, no fast-travel landing and no atlas point of their own.
  `internal/scenery` draws them from `rooms.png` (`tools/assetgen/rooms.py`), one row of
  floor, wall, counter, shelf, healer and bed tiles per room. Each town picks its own floor,
  wall and counter wood from the vendored LPC interior art (Tahoe logs and plank floors,
  Mesa Vista adobe and terracotta, St. Augustine dressed stone, Key Largo and Palmetto
  pastel tropical, and so on), and the plans vary the shelving and furnishings along the
  walls and sides while the door column runs straight up to the tile in front of the counter.
- **Validation:** `world_test.go` checks that every exit leads to an existing map and lands
  on a walkable tile that isn't another exit, that edge exits lead back where they came
  from, that no border tile is open without an exit, that every map is reachable from the
  start, that NPCs, signs and nurse respawn spots are reachable, that every map's exits,
  doors, arrivals, NPCs, nurse respawn spots and fast-travel landing connect on foot from its
  spawn, that prop bases and building footprints are solid while tiles only covered by
  canopies or roofs stay walkable (with sample tiles behind buildings in five towns), that
  each town has at least 15% more reachable ground than under the old rule that blocked
  every tile art hid, that no visible walkable tile on an outdoor map is out of reach, that
  each town draws exactly its clinic, shop and gym entrance, that each clinic and shop door
  leads to its room and back to the doorstep, that every walkable room tile is reachable and
  the nurse or clerk can be talked to across the counter, that no visible walkable tile on
  any map (rooms, gyms and the fort and lodge included) is out of reach and that removing
  the NPCs frees only the tiles they stand on, so no NPC or furniture cuts ground off
  (`TestNothingSealsOffGround`), that every door, both sides of 25 doorways, leads just
  inside the matching door, still heading the way the rider walked in, and straight back
  out, and that rooms and gyms have one way out (`TestDoorsRoundTrip`), that the fort and
  lodge are entered from their bottom edge (`TestBuildingsAreEnteredFromTheBottom`), that
  their gyms are entered walking north through their top wall, with the old east-wall
  doors walled up and riders saved there moved onto the floor
  (`TestGymsLieBeyondTheFortAndLodgeNorthWalls`), that each room's shortest walk from the arrival
  tile to the Talk tile has no detour (`TestServiceRoomsHaveADirectAisle`), and that every nurse, clerk, trainer and gym leader works from the
  first tile a rider can reach them from: healing sets the respawn, the shop sells, and
  challenges and, with every badge, leader rematches are accepted
  (`TestEveryServiceWorksFromWhereRidersStand` in `game_test.go`), that every primary route (from
  each way into a town to the clinic and shop doors and the gym door) can be walked on
  tiles with a fully open 3×3 square around them and is at most four steps longer than the
  shortest walk, with three clear tiles in front of each clinic and shop door, that encounter maps have
  tall grass, that ordinary trainers have unique positive IDs and leaders none, and that atlas points are distinct. `buildWorld` panics on malformed layouts or
  mismatched openings, so mistakes fail every test run. `internal/web` renders every map's
  real artwork over a rider on each walkable tile and fails if one object sorted on its row
  mostly overlaps it (art from rows in front may hide it: that's depth sorting), and checks
  `Footprints` against `props.png`.
- **Saved positions after layout changes:** storage loads every saved position and nurse
  respawn point through `game.Relocate`. A position that is still valid is kept. One that
  is now out of bounds, inside scenery, on an exit or walled off moves to the nearest tile
  on the same map that a player can stand on and walk to from the map's entrances (a
  breadth-first search). Only an unknown map ID falls back to `game.Start`. Towns have only
  been compacted by trimming rows from their south edge, so no saved coordinate shifts and
  anything saved below the new edge is relocated this way. Every tile a rider could stand
  on in v0.0.12 relocates onto standable ground on its own map, at most 11 tiles away (St.
  Augustine's old north-east corner, now past the moat); the old outdoor respawns beside
  each town's nurse move to the counter in its clinic. The database
  isn't rewritten; the corrected position is saved with the next change. Discoveries are
  kept as they are.
- **Wild encounters:** `routes` in `roster.go` lists each encounter map with its level
  range and base slots; species 10–91 join a route through the route column of
  `roster.json`, which must name a map in that table. Habitats and the atlas's level
  ranges are derived from it. Tables follow each map's geography:
  `TestEncountersMatchGeography` keeps Water species and strictly aquatic ones off maps
  without Surf and makes Ice the heaviest element on Alpine Pass.
- **Species and moves:** the first ten species and all 90 moves are in `content.go`.
  Species 10–91, with stats, lessons, habitats and rarity, are in `roster.json`. Run
  `go run ./tools/contentreport` for the full roster, learnsets, move descriptions and
  encounter odds. Every lesson is a Normal move or, for non-Normal species, a move of the
  species' own element; `TestMovesMatchSpeciesElement` checks every species fresh, as it
  levels up and as a rematch foe, which covers starters, wild monsters and trainers.
  Owned monsters keep moves learned before the learnsets were corrected; stale pending
  lessons that are no longer in the species' learnset are not offered.
- **Elements:** species and moves are single-typed. `Element` numeric IDs 0–3
  (Fire, Water, Grass, Normal) are save/wire compatible; Electric, Flying, Ice and Poison
  use IDs 4–7. Flying replaces Ground at ID 5 without rewriting saves: the five converted
  species and seven renamed moves keep their IDs, stats/PP and lesson order. In-progress
  foes (including Flying Gym rematches) still reconstruct their moves from species and
  level, not from the current trainer lineup. `Effect[attack][defense]` is the damage chart:

  | Attack ↓ / Defense → | Fire | Water | Grass | Normal | Electric | Flying | Ice | Poison |
  |---|---:|---:|---:|---:|---:|---:|---:|---:|
  | Fire | 50 | 50 | 200 | 100 | 100 | 100 | 200 | 100 |
  | Water | 200 | 50 | 50 | 100 | 100 | 100 | 100 | 100 |
  | Grass | 50 | 200 | 50 | 100 | 200 | 50 | 100 | 50 |
  | Normal | 100 | 100 | 100 | 100 | 100 | 100 | 100 | 100 |
  | Electric | 100 | 200 | 50 | 100 | 50 | 200 | 100 | 100 |
  | Flying | 100 | 100 | 200 | 100 | 50 | 100 | 50 | 200 |
  | Ice | 50 | 50 | 200 | 100 | 100 | 200 | 50 | 100 |
  | Poison | 100 | 100 | 200 | 100 | 100 | 100 | 100 | 50 |

  Values mean percent of ordinary damage: 200 is super effective, 50 resisted,
  and 100 neutral. The original 4×4 block is
  unchanged. Grass beats Electric, so every element but Normal has a weakness, and Grass
  is neutral against Ice, so no element is resisted by more than four others
  (`TestTypeChartBalance`). `Player.Seen` and `Player.Caught` retain the original low 64 species bits;
  companion high-word fields hold IDs 64–127. SQLite already stores collection flags as
  one row per species ID, so expanding the in-memory bitsets needs no database migration.
- **Type emblems:** `internal/game/emblems.go` holds each element's color
  (`ElementColors`, used by the client and docs) and a 9×9 pixel pattern (`Emblems`): a
  flame, droplet, leaf, star, bolt, feather, snowflake and skull, so types differ by shape
  as well as color. `EmblemImage` renders one with a 1-pixel dark outline at any integer
  scale. The client draws them at 1× (11 px, about a capital's height) and caches one
  Ebitengine image per element, so the emblems add no downloaded assets. Docgen writes 2×
  PNGs to `assets/emblems` for the generated and hand-written documents.
- **Generated documentation:** `MONSTERS.md` is built by `tools/docgen` from `game.Dex`,
  `game.Moves`, `game.Elements`, the encounter tables (`game.WildRoutes`,
  `game.EncounterWeight`, `game.Rarity`) and map names, so it uses the same loading and
  validation as the game. Each row links the game's own sprite in `assets/monsters`, so
  the catalog shows the same files the game ships without copying them. Element names in
  the type chart, element table, species and move library follow their type emblems, which
  docgen also writes (and `-check` verifies) in `assets/emblems`. After changing species,
  moves or encounters, run `make docs` and commit the result. `make docs-check` compares in
  memory and lists stale files; it needs no server, database, browser or network.
- **Player guide (`/docs`):** `make` uses `tools/docgen` and Goldmark to render
  `docs/how-to-play.md` and the generated monster catalog into `internal/web/dist/docs.html`,
  retaining the credits page's style. The contents menu follows the guide's section
  headings. Write illustrations as linked PNGs with descriptive alt text
  (`[![Description](screenshots/guide-example.png)](screenshots/guide-example.png)`).
  Docgen validates the local files, adds dimensions and native lazy loading, and copies
  just the referenced screenshots to `dist/guide-images`. The server embeds and serves them
  separately from the WASM and gameplay asset set; `.dockerignore` allows the guide source
  and `guide-*.png` inputs (plus the sign-in page's `landing-*.png` and `landing-*.mp4`), not the rest of the gallery. The sign-in page (Gameplay
  Documentation) and **Menu → Guide → How to play** both link to it.
  Output has no timestamps, so unchanged content gives no diff. The generator fails on a
  missing or wrongly sized sprite, an unknown element or an unknown move. To add another
  generated document, such as `MOVES.md`, write a function like `monsters` that adds its
  files to the output set and call it from `main`.
- **Trainers** are listed in `game.Trainers` by map and NPC index. Gym badges retain their
  original IDs (Water 1, Grass 2, Fire 3); Electric, Flying, Poison and Ice use IDs
  4–7. The in-memory badge array preserves those first three positions when reading older
  saves, and SQLite still stores earned badges by their original index.
- **Pocket Atlas:** `game.WorldAtlas()` derives the regional map points, facilities and
  level ranges from the world data, and the local view is drawn from the actual tiles, so
  there's no separate map drawing to keep in sync. The client computes it at start-up. The local
  view also marks the other riders on the map that the server already replicates to the
  client (`chartRiders`), so it shows no one the overworld wouldn't and needs no extra
  requests; selecting a marker names the rider. `window.lowtidePanel()` reports the map's
  details title and rider markers for `tools/travel_smoke.py`.
- **Fast Travel:** the atlas and online rider controls share the server's intent queue
  and a transition that marks discovery, saves before replying, and replicates presence
  in the same tick. The active party must contain a Flying species (HP and moves don't
  matter). Battle and invite state are checked server-side; unread NPC dialogue is local
  presentation and gates the client rather than inventing a persistent server dialogue
  state. Outdoor destinations have validated fixed landing tiles. Player destinations
  resolve the current rider position and search up to six walking steps without crossing
  exits, skipping encounter tiles and occupied landings. Travel uses the existing map
  fades, even when both positions are in the same map.
- **Appearances:** `appearances.json` lists 24 stable IDs and their LPC layer recipes.
  ID 0 means the original look derived from the player ID.

## Client: rendering, input and presentation

- `index.html` and `boot.js` load `wasm_exec.js` and stream `game.wasm`. Everything after
  that, including sign-in status, menus and the atlas, is drawn in one Ebitengine canvas.
- **Journey screen:** right after a new rider picks a starter, "Your journey begins" (`journey.go`,
  `journeyGeometry` in `layout.go`) introduces duels, exploring and catching on three cards over
  the dimmed menu backdrop. It is purely client-side and transient: the page sets a pending flag
  when it sends `ActStarter` and shows the screen only when the resulting state gives a rider
  who had no party a party. There is no database column, migration or `localStorage`: existing
  riders never pick a starter, a reload after picking never shows it again, and guests and
  linked accounts behave the same. Each card fades and slides up over 700 ms, the first after
  300 ms and the next ones 900 ms apart (all in by about 2.9 s); the gold **Start exploring** button shows from
  the first frame. A tap, click, Enter, Space or E skips the animation. Start exploring, Esc or a
  move key (which also moves the rider) close it, and so does anything else taking over the
  screen: a panel or menu, battle, invitation, trade, emote, later notice or reconnect. It is
  never a prerequisite for play. `window.lowtideControls().Journey` reports `""`, `"animating"`
  or `"complete"`, and the layout report names `startExploring` and `journeyWells`.
- **Navigation:** the toolbar's **Menu** is the gameplay hub: Monsters caught (the
  collection), Duels (the battle record), Moves (lessons), Guide and Settings in a grid of icon
  buttons, above the **Progress** dashboard (`mainMenuLayout` in `layout.go`, below them in
  portrait and beside them in landscape). Progress draws `game.Player.Completion()` (see
  Completion below) under a centered gold tab (`goldTab`, placed by `panelTab` like the starter
  picker's Type advantage tab). Riders meet nearby riders by tapping them in the world (within
  five steps; `riderTaps`) or facing them and pressing Interact; the directory lists everyone
  online. **Guide** holds only the How to
  play link, keyboard and touch help and a badge summary. The top bar's map button toggles the
  atlas like `M`; it sits left of the gear. The count reads "N online" and keeps the width of
  "99 online" up to 99 riders; only a longer count that leaves no room drops the LOWTIDE
  wordmark (`headerGeometry` in `layout.go`). The gear opens
  **Settings** (sound volume, battle speed, battle text, on-screen D-pad, Appearance, My profile, Account), and the online count
  opens the directory. In landscape the rider's name sits between the streak and the online
  count; it is a button (`headerName`, the name plus 4 px each side, at least two header
  icons wide and as tall as them) that opens the rider's own trainer profile. Like Settings'
  **My profile**, which portrait relies on because its bar has no room for the name, it
  sends `ActDirectoryProfile` with the rider's own ID, so the server answers with the same
  `TrainerProfile` other riders get (without a rivalry) and the client shows it in the
  usual profile panel. Back (`Esc`) goes to the parent (`parentPanel` in `input.go`):
  Guide, Monsters caught, Moves and Duels return to Menu; Account, Appearance and the own
  profile opened from My profile to Settings; the directory, rider and profile panels to
  wherever they were opened from (the rider's own profile from the top bar, like the
  directory, to Menu if it was open and otherwise the map).
- **Completion:** `game.Player.Completion()` in `internal/game/completion.go` is the one
  place the Progress percentage is computed, at runtime from saved data with nothing stored:
  species caught (`Caught`/`CaughtHigh` over `Dex`, 92), gyms defeated (`Badges`, 7), areas
  explored (`Visits` over the atlas districts, 19) and player victories (`DuelWins`, capped at
  `VictoryGoal` = 5). `DuelWins` is the lifetime duel wins from `duel_sides` plus
  `EarlierDuels`; the server fills it at login and after each duel and never saves it. The
  percentage is the equal-weight mean of the four fractions, each capped at 1, floored to a
  whole percent with integer arithmetic, so it reads 100% only when every category is done.
- **Party and Storage:** the two monster lists are always called **Party** and **Storage**.
  A Party monster's actions are **Lead**, **Move to Storage** (`ActDeposit`), then one
  button per usable item, **Tonic**, **Buff Tonic** and **Cordial** (`ActItem`;
  `partyActions`; `partyActionButtons` wraps them onto two rows when one row can't fit the
  labels);
  a stored monster's is **Add to Party** (`ActWithdraw`). Never "Store" or "Withdraw",
  which read like a shop. Server replies name the monster and the list ("Moved Pogo to
  Storage.", "Added Pogo to your Party.", "Your Party is full. Move a monster to Storage
  first."), and so do catches with a full Party.
- **Monster profile** (`profileGeometry`, `monsterProfile`, panel `"monster"`): selecting
  a Party or Storage card (outside a trade's monster pick) opens the monster's profile,
  remembering the tab it came from in `monsterFrom`. It shows the sprite, name, level, type
  emblem, HP and XP gauges, a row per known move (emblem, name, type, power, PP and max PP)
  and `originText` of `Monster.Origin`, sent as an omitempty msgpack field (`Kind`, `Map`,
  `From`) so unknown origins cost nothing. The map name comes from `game.World` when drawn.
  The footer hosts the card's actions (Lead, Move to Storage, Tonic, Buff Tonic and Cordial, or Add
  to Party), so
  every common task still takes two taps, and the profile stays open after them. Wide
  layouts put the moves in a right column so four moves and a two-line origin need no
  scrolling; otherwise the content scrolls inside its clipped view with ↑/↓ beside Back,
  a finger drag, the mouse wheel, Page Up/Down and Home/End. Back and `Esc` return to the
  same tab and page with the card still selected. A server reply that would switch to Party
  (Add to Party) leaves the profile in place. Battle swaps, the tonic picker and trade
  offers pick a monster and never open the profile.
- **Party and Storage layout** (`rosterGeometry`, `partyMenu`): one responsive screen with
  **Party N** and **Storage N** tabs in place of a title, a grid of monster cards, and the
  selected monster's summary (sprite, name, XP gauge) beside or above its action row. Each
  card reuses the battle selection's pattern: the collection's sprite at 3/8 scale, the
  type emblem, name, level, the shared `hpBar` and current/max HP ("Fainted" at 0), so
  monsters of the same species read apart by level and HP. Columns are as many ~129 px
  cards as the width fits and rows as many 28 px cards as the height fits (shrinking to
  24 px where that keeps a whole party of six on one page). That gives 3×3 = 9 per page
  on landscape phones and desktops, 10 on a 390×844 phone and 5 on 768×1024 (where a
  Party of six still fits one page and Storage gives a row to its page controls). When a list
  needs more than a page, «Prev, "10–18 of 65" and Next» appear in the tab row if it has
  room and under the cards otherwise; Page Up/Down and the mouse wheel page too
  (`rosterKeys`). Paging, not scrolling, matches the other paged menus and keeps every
  card a whole tap target. `window.lowtidePanel()` reports the page, page count and the
  IDs shown for `tools/party_smoke.py`, and the keyboard-focused button (`Focus`) for
  `tools/tonic_smoke.py`.
- **Preferences** are client-only `localStorage` keys read at startup: `lowtide-controls`
  (D-pad), `lowtide-volume` (`0`, `25`, `50`, `75` or `100`, default `75`), `lowtide-sound`
  (`on`/`off`, the header's mute), `lowtide-speed` (`1x`/`2x`) and
  `lowtide-battle-text` (`manual`, shown as Standard, or `auto`).
- **External links:** Ebitengine reads input in its update loop, outside the browser's
  user-gesture handling, so `window.open` from Go is blocked (notably by Safari). Each frame,
  `links.go` sends the on-screen link buttons (How to play, Artwork credits) to
  `lowtideLinks.sync` in `boot.js`, which keeps a transparent `<a target="_blank"
  rel="noopener">` over each one. Taps and clicks hit the real link, so the page opens in a
  new tab and the game keeps its WebSocket. With the keyboard, `Enter`, `Space` or `E` on a
  focused link button opens it from the same DOM `keydown` event. On the sign-in, credits
  and guide pages, links to other sites open in a new tab; links between Lowtide's own
  pages stay in the same tab.
- The interface takes the canvas's aspect ratio (`uiSize`), so it fills the window at
  any shape instead of leaving bars: 240 logical pixels across the short side, and on
  squarer canvases (tablets, square or narrow desktop windows) at least 425 along a
  landscape long side or 340 along a portrait one, with the short side growing to match.
  Longer canvases, up to 32:9 monitors and tall, narrow phones, have no upper limit: the
  extra length goes to the world view, which shows more of the map (a map smaller than the
  view is centered on dark ink, as before) and to the battle scene, while landscape's
  control column keeps its width and its control panel keeps its size at the bottom, with
  the dialogue above it taking any extra height. Only whole-pixel rounding, under one UI
  pixel, is left around the interface, filled with its own background. The game draws at
  the canvas's device resolution (`LayoutF`, `fitCanvas`), so the browser never resamples
  it: the interface is scaled once, the same both ways, to device pixels with pixelated
  filtering. The page is `100dvh` tall, following mobile browsers' toolbars, and without
  `viewport-fit=cover` browsers keep it clear of notches and other unsafe areas, showing
  the page's dark teal background there.
- The overworld is a separate layer with its own scale. It is drawn in artwork pixels (32
  per tile) into an offscreen image the size of the view, then scaled once onto the canvas
  by `worldScale`: a whole number of device pixels per artwork pixel, or exactly a half on
  small low-density screens (each device pixel then averages a 2×2 block), so every
  artwork pixel covers the same device pixels and nothing is blurred. Of those scales it
  picks the one nearest 1.4 times the tiles each way that the old 16 interface pixel tiles
  showed, and never under 1.1 times. Whole scales are a factor apart, so the gain varies
  by screen; text and buttons keep their size, and tile size, speed and gameplay are
  unchanged. Visible tiles with the D-pad shown, before → after (gain across):
  390×844 at 3× 14.2×18.8 → 17.4×28.6 (1.22), at 2× → 23.2×38.1 (1.62);
  360×740 at 2× 14.2×17.1 → 21.4×32.7 (1.50); 320×568 at 2× 14.2×12.9 → 19.0×23.5 (1.33);
  844×390 at 3× 18.8×12.6 → 22.9×15.4 (1.22); 740×360 at 2× 17.2×12.6 → 25.8×18.9
  (1.50); 568×320 at 2× 13.0×12.6 → 17.3×16.8 (1.33); 1280×800 at 1× or 2× and
  1920×1080 at 2× about 13×12.6 → 19.5×19.0 (1.50); 1366×768 at 1× → 20.8×20.2 (1.60);
  1920×1080 and 2560×1080 at 1× → 1.12 times (14.6×14.2 and 22.3×14.2). Portrait shows
  more still down, since the view runs under the dialogue box. A whole scale is drawn
  with nearest sampling, which gives the same pixels as pixelated filtering at a fraction
  of the GPU cost. The screen isn't cleared between frames
  (`SetScreenClearedEveryFrame(false)`): the opaque world layer covers its rectangle and
  only the area around it is filled, so no full-screen clear or fill runs under it.
  Layout tests cover each viewport at device pixel ratios 1 to 3. Maps smaller than the
  view are centered on dark ink. Indoor maps (clinics, shops, gyms, the Castillo and the
  lodge) that fit the view whole at a larger whole scale are drawn at the largest such scale
  (`canvasFit.mapScale`, kept in `client.worldFit` for the frame), so a 9–12 tile room
  fills the view instead of floating in it: a clinic on a 390×844 phone at 3× is drawn at
  3 device pixels per artwork pixel instead of 2, and at 1× at 1 instead of a half. Gyms,
  17×15 tiles, grow wherever they fit too. Outdoor maps never change scale. The switch
  happens while a door's fade covers the screen, and name tags and the camera lift use the
  same scale.
- Screen geometry lives in `internal/client/layout.go` as pure functions of the logical
  size and the font metrics, without Ebitengine, so native tests check it. Portrait stacks
  the scene, dialogue and a full-width control panel. Landscape puts the dialogue and
  controls in a right-hand column that is as wide as its content needs: the longest move
  name or "Element · PP" line, the longest monster name, and every battle tab label,
  measured in their fonts (at least the original 156 px). The playfield gets the rest.
  - Battle status cards (`battleCards`, `cardHeader`) put the type emblem before the name,
    on its baseline, and fit the name before the level; a test checks every species name
    whole at two-digit levels, and still recognizable beside a five-digit level, in every
    viewport (monsters have no level cap). The emblem's hit area (`battleEmblem`, 4 px larger than
    the emblem) is an invisible button registered after the battle controls. Mouse hover
    or keyboard focus shows "<Type> type" with the header icons' tooltip; a tap or click
    shows it for 1.6 s. The `emblem` command only sets that client-side tooltip, so it
    never sends a battle intent. The emblem follows the species the HUD shows, including
    during switch and send-out animations.
  - The opponent's card puts a pixel-art check (`caughtCheck`, `caughtBadge`) on its
    emblem's top right corner when the rider has caught that species before, inside the
    frame and clear of the name and HP row, so the card keeps its size; a test checks it
    beside every species name at two-digit levels in every viewport. It reads the collection bits
    (`Caught`/`CaughtHigh`) of the player state the client already shows, so it adds no
    state or request: trainer battles and duels use the viewer's own collection. A
    successful catch shows it once the snare settles (`presentation.caught`), before the
    state that records the catch replaces the battle.
  - Riders' monsters and gym rematch foes level without a cap. Level and XP text is sized
    for level 999 (`widestLevel`) and HP numbers for level 50. Beyond that, text gives way
    as it is drawn rather than overlapping: roster cards leave room for two-digit levels
    (`rosterCardLevel`, so desktops keep three columns) and a longer level shortens a long
    name (`rosterCard.nameRoom`); wider HP numbers shorten the roster and trade cards' HP
    bar (`barBeside`); and a selection card that can't fit the level beside current/max
    HP shows only the current HP (`switchHP`).
  - Battle tabs are equal quarter-width slots when their labels fit them (portrait), and
    otherwise each label's width plus an even share of the rest, so Move and Swap are
    never cut. Button rows in menus use the same `labelRow` rule.
  - The battle's monster selection (`switchGeometry`, `switchMenu`), forced after a faint
    or opened with Swap, covers the dialogue and controls with a heading and two columns
    of three cards in party order, with the battle tabs kept below for cancelling a
    voluntary swap. Each card shows the type emblem and name, the HUD's HP bar (`hpBar`,
    shared with the status cards), the level and current/max HP. Fainted monsters show an
    empty bar and "Fainted" and, like the active monster, are disabled. Cards read the
    player state the server sends, whose party is the live battle party; a duel's state
    carries the duel's copy of each party. A test checks the cards at least 44 CSS px tall
    with every species name, level 999 and its HP in every viewport. The landscape D-pad sits at the top
    of the column with Interact and Hide beside it and Monsters, Bag, Menu and Emote in a row below.
  - The overworld has a compact mode (`screenLayout(..., compact)`) with the D-pad hidden:
    a short toolbar where every button keeps its whole label (Interact, Monsters, Bag, Menu,
    Emote, D-pad: in portrait one row of labels where they fit, otherwise two rows of icons
    beside labels, Interact, Emote and D-pad above Monsters, Bag and Menu; in landscape
    Interact alone, then Monsters and Bag, Menu and Emote, and D-pad) and a smaller location panel whose
    title wraps instead of shortening. The scene keeps its origin and scale and grows
    into the freed space, so more tiles show; the camera centers or clamps as before.
    Battles and duel invites always use the full layout. The D-pad starts hidden when the
    CSS media query `(hover: hover) and (pointer: fine)` matches (a mouse or trackpad is
    the primary pointer), and shown otherwise. The **D-pad**/**Hide** button saves the
    choice to `localStorage` (`lowtide-controls`); without a saved choice, the first touch
    on a compact overworld shows the D-pad. Keyboard input works in both modes.
  - Landscape menus that are too short to stack (Menu, Settings, Account, a rider's
    profile) use two columns; Party and Storage fill the width with card columns.
  - `layout_test.go` checks 13 viewports from 320×568 to ultrawide: controls stay inside
    their panels and don't overlap, the longest moves, monsters, HP, items and labels fit,
    tap targets are at least 20 px, and portrait geometry is unchanged. They also check
    that every overworld view shows at least 30% more tiles each way than the old camera,
    that the canvas fit maps every UI pixel to and from device pixels, and that every
    map's place card fits.
    `tools/layout_smoke.py` resizes one live game through seven viewports and both
    orientations and taps the D-pad and party where `tools/layoutreport` says they are. It
    also checks the desktop's compact toolbar at six window sizes, keyboard, mouse and
    touch with the D-pad hidden and shown, and that the choice survives a reload.
- The overworld is drawn in layers: ground, animated water, shoreline foam and ripples,
  then one depth-sorted pass of objects, then falling snow, with name tags and battle markers
  on top. Name tags are drawn in artwork pixels, finer than the interface's, so they stay
  compact; `canvasFit.nameScale` keeps each font pixel at least 0.6 interface pixels. Every prop, building, tall-grass tuft, swinging door, NPC and rider (local or
  remote) is a `scenery.Sprite` whose `Depth` is the bottom pixel of the row its base stands
  on (a building's is its footprint's bottom row; a moving character's is its feet, so it
  changes smoothly). `scenery.SortObjects` orders them by `Depth`, then `Layer` (scenery,
  door, person, overlay), so a character behind a tree or building is drawn first and hidden
  by the canopy or roof, one in front is drawn over the trunk or walls, a door swings over
  its building but under whoever walks through it, and tall grass covers the legs of a
  character standing in it. The client reuses one slice of visible objects each frame and
  sorts only those (a stable sort, so draw order is deterministic). `internal/scenery` maps gameplay tiles to sprites and
  never affects collision. Only the visible part of the prerendered ground is drawn;
  water, props, NPCs, riders, name tags and the collision overlay outside the camera are
  skipped, so the larger view adds little draw work. Sub-images are cached per sheet.
- **Overworld animations** are cosmetic, client-only and driven by events the client already
  has; nothing is sent, the protocol is unchanged and collision never depends on them. The
  timing logic lives in `internal/client/effects.go` (no build tag, so native tests cover
  it) and draws with frames from `doors.png`, `sway.png` and `shore.png`
  (`tools/assetgen/motion.py`), picked by offsetting a sprite's source rectangle as NPC
  breathing does. Per frame they cost a few array scans and draws, with no allocations:
  - **Doors.** Buildings whose spec has a door (every clinic, shop and gym entrance) get a `scenery.Door`
    over their closed door art. Stepping into a door opens it (shut, ajar for 60 ms, open)
    as the walk starts: the rider is drawn stepping into the doorway (`walkIn`) while the
    server moves them, and the fade out waits at most 90 ms for the door to show open. A
    rider shown arriving beside a door that leads back where they came from (`arrive`, on
    the fade in) is drawn walking out of the doorway over one step while the door swings
    open and shuts behind them, about 300 ms in all. Only the drawn position eases; the
    predicted position and corrections are untouched, so there is no rubber-banding or
    second transition. A rejected step cancels the entry. Remote riders use the same rules
    from replication: a rider who appears on the map beside a door (outside a snapshot
    reset) walks out of it, and one who leaves the map while standing beside a door is
    kept as a ghost (at most four) that finishes its queued steps and walks in.
  - **Tall grass** is drawn per tile (`scenery.Rustles`, `GrassTile`). Each step into or out
    of it, from local prediction or a remote rider's interpolation step, records a rustle in
    a ring of 12: the grass a foot enters parts and shakes for 280 ms, the grass it leaves
    shakes for 180 ms. Rustles belong to the shown map and are dropped on a map change.
  - **Water** keeps its four-frame drifting highlights and adds foam at shorelines: each
    point of the corner grid where water meets land gets a four-frame lapping piece in the
    land terrain's row of `shore.png`, phased along the coast, skipping points under
    decks. About one open-water tile in eleven gets a ripple that widens over four frames
    and then rests for the rest of a 3.1 s cycle on its own phase.
  - **Vegetation**: about a third of the reeds, cattails and potted flowers lean for 450 ms
    once every 3.2 s, each on a phase hashed from its position.
  - **Snow** falls outdoors on alpine maps (Tahoe and Alpine Pass), never indoors: 20 to 40
    two- and three-pixel flakes (one per 12,000 artwork pixels of view) in a fixed array,
    anchored to the world so they drift as the camera moves and wrap around the view. A
    long frame advances them by at most 100 ms. Each is a translucent white square over a
    faint 1-pixel shadow, so it reads on snow at high device pixel ratios, drawn with one
    reused 1×1 image and `DrawImageOptions`. Flakes outside the map's pixel bounds are
    skipped, so none fall on the backdrop around a map smaller than the view.
  - **NPCs** turn to face a rider talking to them while the rider stands beside them and
    their line is showing, then turn back to their default facing; breathing continues.
  - Opening the game with `?fx` (as `tools/anim_smoke.py` does) exposes
    `window.lowtideFX()`, which reports and clears per-frame counts of the effects drawn.
- In portrait the view reaches under the dialogue box, which is drawn over the map only
  while it has something to say: a line, a notice, a prompt, a duel challenge or a scene
  transition. Near the bottom of a map the camera eases down far enough (`camera`'s
  inset, `cameraLift`) to keep the rider above the box. Entering a map shows a place card (name and subtitle) at the top of the
  view for three seconds, then fades it out. The subtitle wraps onto a second line rather
  than shortening; `layout_test.go` checks every map's card shows its whole subtitle in
  at most two lines at every portrait width down to 320 px. Landscape keeps the map's name and subtitle
  in the idle dialogue column instead, so the name never shows twice.
- Ebitengine handles touch IDs, mouse and keyboard. Small browser hooks cover touch
  cancel, focus loss and audio unlock. Several fingers can be on the screen at once.
- Text uses Ebitengine `text/v2` with pixel fonts embedded at their native sizes. Faces
  are measured with `x/image/font` advances, which `text/v2` also draws with, so layout
  tests measure exactly what the browser renders:
  Galmuri11 (12 px) for body text and menus, Galmuri11 Bold for headings and names,
  Galmuri9 (10 px) for secondary text. Button labels use Galmuri11 Bold. Text is
  measured, wrapped and truncated by pixel width. See
  [internal/client/fonts/README.md](internal/client/fonts/README.md).
- One visual style covers every screen. `palette.go` holds the palette (deep teal surfaces,
  muted gold, cream text), the button tones (primary gold, secondary teal, pressed,
  disabled) and the pixel icons, which are text grids, as is the top bar's slab-serif
  LOWTIDE wordmark. `style.go` draws the shapes: rounded panels with a thin light rim,
  full-screen menu panels, gold-rimmed notices for invites and confirmations, recessed
  insets, separators, the dark name labels over riders, and the bevelled button
  (`bevel`). A button has a light top edge and a darker bottom lip. Pressed, it sinks a
  pixel with no lip; focused, it gets a gold outline; disabled, it is flat and subdued.
  Buttons whose label is in `labelIcons` (Back, Close, Confirm, Duel, Trade, Tonic, Fast
  Travel…) show the icon beside the label, or above it in the small face when the button
  is squarish (`iconLabelGeometry`). Icons in `iconScale`, such as Emote's speech bubble,
  are drawn at twice the pixel size. The current tab of a tab row is sunk with a gold underline.
  Icon images are built once and cached, so drawing allocates nothing per frame.
- The overworld's portrait control panel follows the same style: one connected cross
  D-pad on the left, whose four arms are still separate buttons with held movement and
  whose touch targets reach past the cross into the free space around it (`padLayout.targets`;
  a test keeps arms and targets at least 44 CSS px on phones 360 px and wider), a
  wide gold Interact button with a pointing hand, dimmed when nothing is in reach, Monsters, Bag and Menu below it with their
  icons above the labels, and Emote (a speech bubble with a heart) beside a small Hide control on the lower edge. The world view runs
  full width from the top bar to the panel. The top bar shows the wordmark, the streak
  flame, the online dot and count, and the map, gear and speaker icons, with thin
  separators between the sections.
- The dialogue box's heading names whoever is speaking. NPC lines, including refusals such
  as a gym leader's "You've already earned my badge.", carry the NPC's name from
  `game.World` in `Result.Speaker` or `Message.Speaker`. A refusal is a `game.Speech`
  error, which the server forwards with its speaker. Signs are headed "Sign", messages
  nobody says (purchases, catches, server errors) "Notice", and an idle landscape box
  shows the map's name. A trainer's challenge is headed by the trainer during its intro animation.
- A line can carry selectable responses, which makes it a prompt (`line.responses` in
  `dialogue.go`): a trainer's offer becomes name, role, quoted greeting, team summary and
  **Not Now** and **Challenge**/**Rematch** (on the right), or **OK** alone when unavailable. A prompt
  covers the dialogue box and controls (`promptGeometry`, growing over the scene when
  needed, with 30-pixel buttons) and blocks movement, menus, the atlas and fast travel until
  answered. Focus starts on **Challenge**. Answers are ignored for 450 ms after the prompt
  appears and until every key, button and touch that could answer has been released, so the
  Interact press, key repeat or a double tap can't confirm. Arrows or `Tab` move the focus,
  `Enter`, `Space` or `E` answer, and `Escape` declines; declining sends nothing.
  Each line remembers the map and tile it was said on (`internal/client/dialogue.go`), so a
  speaker never follows the rider to another map, and an ordinary line (talk, signs, notices)
  closes as soon as the rider steps off that tile (`line.walkedAway`). Turning in place keeps
  it. Prompts never close by walking: they block movement until answered or declined.
- If the connection drops, the client reconnects with backoff: 300 ms, doubling to 4 s.
  Only a connection that lasted 5 s resets it (`retry` in `internal/client/retry.go`), so a
  socket that keeps closing at once backs off instead of reconnecting several times a
  second. It returns to the sign-in page only when `/auth/session` reports the session has
  ended.

## Assets

`make assets` runs `tools/assetgen/generate.py`, which writes every runtime image and sound
into `internal/web/dist/assets`:

- **Original art:** items, the Pocket Atlas and interface icons are
  generated by code. They're original to Lowtide. Monster sprites are drawn by code too
  (`beasts.py` and `beasts()` in `generate.py`), but the results are committed in
  `assets/monsters` so `MONSTERS.md` can show them on GitHub; the build copies them in.
  In `beasts.py`, a species registered with `@drawn(id)` is built from inked parts (bodies,
  limbs and marks, each outlined in the shared ink) with its `Sprite`; the rest are shaded
  polygons in `ART`. Battles show the same sprite mirrored for the foe, so each is drawn
  facing right.
  After changing a drawing, run `make monster-sprites`, then `make docs`.
- **Site icons:** `favicon.py` draws the favicon as 16×16 pixel art in the interface
  palette (the wordmark's gold L on a panel above low water) and scales it by whole
  numbers into `favicon.ico` (16/32/48 px), `icon-192.png` and `apple-touch-icon.png`
  beside `credits.html`.
- **LPC art:** `lpc.py` cuts and composes the vendored Liberated Pixel Cup files in
  `art/upstream` into terrain, water, prop, town and battle-scene sheets. `people.py`
  composes Universal LPC character layers into rider, NPC and appearance sheets.
- **Sound effects:** `sounds.py` converts vendored CC0 recordings into the game's 58 MP3 cues
  (see [Sound effects](#sound-effects)).
- No network access is needed. Upstream files and their checksums
  (`art/upstream/SHA256SUMS`) are in the repository.

### Licensing boundaries

| Part | License | Where |
|---|---|---|
| Lowtide's code, tools and generated original art | MIT | [LICENSE](LICENSE) |
| LPC artwork and Lowtide's prepared sheets made from it | CC0, CC-BY, OGA-BY, CC-BY-SA (sheets: CC-BY-SA 4.0) | `art/`, [art/CREDITS.md](art/CREDITS.md) |
| Sound effects, converted from Kenney's and OpenGameArt CC0 packs | CC0 | `art/upstream` (the packs in `art/manifest.json`'s `sounds`), [art/CREDITS.md](art/CREDITS.md) |
| Galmuri and Silkscreen fonts | SIL OFL 1.1 | `internal/client/fonts/` |

The server executable bundles all of these, but each keeps its own license. The `/credits` page
is built into the executable. It's public and linked from the sign-in page and from
**Settings → Account → Artwork credits** (in a new tab). It carries the artwork credits, Lowtide's MIT license
and the font licenses, so they're available wherever the game is distributed.

### LPC artwork

Third-party art and sound live only in `art/`. Every file used is recorded in `art/manifest.json`
(tiles and objects in `packs`, sound packs in `sounds`) or `art/characters.json` (character layers), with author, source,
license and modifications. `tools/assetgen/credits.py` generates
[art/CREDITS.md](art/CREDITS.md) and the `/credits` page (built into `internal/web/dist/credits.html`) from those manifests. Only
CC0, CC-BY, OGA-BY and CC-BY-SA art is used, with no GPL-only or noncommercial art. Art also
offered under GPL uses its Creative Commons license (`select_license` in `tools/assetgen/vendor_ulpc.py`). Lowtide's
prepared sheets are adaptations distributed under CC-BY-SA 4.0. That license is separate
from the code. License texts are in `art/licenses`. To add or change artwork, follow
[art/README.md](art/README.md), regenerate `art/CREDITS.md` and `art/upstream/SHA256SUMS`, and
keep the manifests complete.

### Loading and caching

- The server embeds `internal/web/dist` (`internal/web/embed.go`). Long-cached URLs carry
  their version in the path, never a query string, so a CDN that ignores query strings can't
  serve an old build after a deploy. `index.html` loads `style.css`, `sound.js`, `wasm_exec.js` and
  `boot.js` as `name.<content hash>.ext`, and `boot.js` loads `game.<content hash>.wasm`.
  The client loads artwork from `/assets/<revision>/`, where the revision is a hash of all
  assets written into `index.html`. Those URLs are served
  `Cache-Control: public, max-age=31536000, immutable`, and any other version is a 404, so
  no cache stores new content under an old URL. They are served without a session, so a
  CDN caches one copy for every player rather than passing each download to the origin.
  The page and unversioned URLs use `no-cache` with an ETag, so a normal reload picks up a
  new build, and unversioned game files still need a session.
- **Client builds:** the server writes the content hash of its `game.wasm`
  (`web.ClientBuild`) into `index.html` as `<meta name="client-build">`, so a page knows
  which build it runs, and the client sends it as `?build=` on `/auth/session` and `/play`.
  A `/play` whose build isn't the server's is accepted only to send `UpdateRequired` and
  close normally, before the rider is loaded, so an old tab never replaces the connection of
  an up-to-date one; the server logs `client update required`. The page shows "Updating
  Lowtide…" with "A new version of Lowtide is available. Reloading…" and reloads, which
  revalidates `index.html` and gets the current build. Before reloading it stores its build
  in `sessionStorage` (`lowtide-reloaded-build`); if the reload brings back that same build,
  say from a cache, or storage is unavailable, it shows "Update needed" and asks for a manual
  reload instead of looping. The key is cleared once a connection gets its first state. Pages
  from releases before builds were named send no `build` and don't know `UpdateRequired`, so
  their `/play` instead gets a `State` holding only a position on map -1. Those clients
  already reload, silently, when the rider is on a map they lack (`knownMap`), so they go
  from "Connecting to Del Mar…" straight to the current page, never through their sign-out
  or failure states. `boot.js`
  reloads once, with the same key, when the page's versioned `game.<hash>.wasm` is a 404, as
  for a page kept from before a deploy. Network failures keep the ordinary "Reconnecting"
  state. A build differs whenever the client binary does, so a server-only release doesn't
  reload anyone.
- `game.wasm` is built with `-trimpath -ldflags="-s -w"`, which drops the DWARF debug
  information, the symbol table and the `name` section (about 0.45 MB) and build paths.
  Go's own function table stays, so panics still print function names, files and lines in
  the browser console. Make compresses that exact binary into `game.wasm.br` (Brotli
  quality 11, 16 MB window) and `game.wasm.gz` (gzip), checks that both decompress to it,
  and rebuilds both whenever it changes. The server sends Brotli to browsers that accept
  it, otherwise gzip, otherwise the uncompressed binary, always as `application/wasm` with
  `Vary: Accept-Encoding` and an ETag per encoding, so streaming compilation and the cache
  rules above are unchanged. Brotli at quality 11 is 3.25 MB against gzip's 4.59 MB
  (18.97 MB raw). Cloudflare asks the origin for `br, gzip`, caches the Brotli copy and
  decodes it for any visitor without Brotli, so no CDN or proxy setting is needed. Binaryen's
  `wasm-opt -O2` saves only another 14 KB after Brotli, so it isn't used.
- The client loads a map's sheets, character sheets, battle backgrounds, monster sprites and
  sounds only when they're first needed. Failed loads are retried after 3 seconds. The atlas
  data and art load only when the atlas is opened, and appearance previews only when viewed.

### Sound effects

The cues are short, polished electronic effects in the style of early-2000s Flash games:
impacts, whooshes, spell and element sounds, and brass, steel-drum and pizzicato jingles.
`tools/assetgen/sounds.py` converts each from a CC0 recording vendored unmodified in
`art/upstream`, from Kenney's Impact, Interface, Digital, RPG Audio and Music Jingles packs and
OpenGameArt CC0 packs (rubberduck's RPG and SFX collections, "150 CC0 combat sounds", and
single elemental and spell packs). `art/manifest.json` and [art/CREDITS.md](art/CREDITS.md)
list every file. SoX decodes each source, mixes it to mono, resamples it to 44.1 kHz and
applies any pitch shift for a lighter variant. The script then keeps a set time before the
loudest moment, so a move's hit lands as the attacker reaches its target, cuts the cue to
length, normalizes it by its loudest 30 ms window (quieter for menu ticks and layers) and fades
both ends. LAME encodes it as VBR MP3 (`-V 4`). `CUES` maps each cue to its file. The 58 cues
are 350 KB in all; as 16-bit WAV they would be about 2.8 MB (1.4 MB at 22050 Hz). There is no
music, ambience or footstep sound.

| Cue | Event | Length |
|---|---|---:|
| `select`, `back`, `error` | Menu move or confirm; Back, Escape or closing the atlas; a disabled button, a rejected action or "Wait a moment" | 0.10–0.24 s |
| `encounter`, `trainer` | A wild or trainer (including gym and PvP) battle starts | 0.50–0.73 s |
| Move sounds (below) | A move is used, as the attacker lunges | 0.10–1.04 s |
| `super`, `weak`, `crit`, `miss` | Layered on the move: super or not very effective (or no effect, `weak` alone), a critical hit, a miss | 0.13–0.39 s |
| `burn`, `toxic`, `sleep`, `blur`, `buff`, `guard`, `haste`, `focus`, `quick`, `recoil`, `drain` | Layered on a damaging move: a burn, poison or sleep newly applied, the target's aim lowered, or the move's own effect | 0.10–1.04 s |
| `faint` | A monster faints | 0.60 s |
| `throw`, `capture`, `break` | A snare is thrown; it holds or the monster breaks out | 0.13–0.81 s |
| `xp`, `level` | Experience, and a level-up | 0.24–0.84 s |
| `victory`, `defeat`, `badge` | Jingles that end a battle; a newly earned badge replaces the victory jingle | 0.73–1.33 s |
| `money`, `heal`, `door` | A purchase; the clinic or a tonic; a door opening as its animation starts | 0.57–0.91 s |

Every move has its own sound, declared in `internal/client/movesounds.go` rather than per
move, so a new move sounds right without an entry. A damaging move sounds like its element
(`fire`, `water`, `grass`, `zap`, `wind`, `ice`, `poison`, or `strike` for Normal), with a
`-light` variant below power 40 and a `-heavy` one from 65: Warm Snap crackles, Backfire roars.
A move without power sounds like what it does (`cure`, `buff`, `guard`, `haste`, `focus`,
`sleep`, `poison-light`, `burn`, `blur`). `moveOverrides` names the few exceptions, such as
Scratch and Side Swipe (`slash`). Struggle sounds `strike`, and a turn lost to sleep `sleep`.
`TestEveryMoveHasASound` checks that every move resolves to a built cue and that every cue
named exists.

Battle cues come from the presentation's beats on the client. `BattleBeat.Move` names the
move a strike used, `Crit`, `Asleep` and `Miss` mark how it went, and `Element` with the type
chart gives its effectiveness. The server fills them in the same `strike` for wild, trainer and
PvP battles, so every battle and both duellists hear the same thing. The step plays the move's
sound (`strikeSound`); as it lands, `impactSounds` adds at most two layers: effectiveness or a
miss, a critical hit, then a burn, poison, sleep or lowered aim the strike newly left on its
target, or the move's own effect. The layers never replace the move's sound. Other results carry the
server's `Result.Sound` (`money`, `heal`, `badge`), which plays only for results the
presentation doesn't animate, so a purchase sounds `money` and no button `select` as well. The
door cue starts with the door effect in `send`.

The browser plays the cues; the WASM client has no audio code. `web/sound.js`, a small plain
script served as `sound.<content hash>.js`, exposes `window.lowtideAudio`. The client passes it
only cue names, jingle flags and the volume. It fetches `/assets/<revision>/<cue>.mp3` (cached
as immutable), decodes it with `decodeAudioData` off the game's thread, keeps the decoded
buffer and starts it through one `GainNode`, skipping any leading encoder padding. MP3 is
chosen over AAC because every browser's `decodeAudioData` supports it, including Firefox on
Linux without system codecs, and LAME is in every distribution. Decoded, all 58 cues take
about 6.5 MB, so loaded ones are kept for the session.

Nothing loads or sounds before the first tap, click or key press. Browsers start audio only
inside a trusted gesture, and iOS Safari counts `touchend` and a touch's `pointerup` but not
its `pointerdown`. So `sound.js` listens on `window` in the capture phase, ahead of the game's
canvas handlers, for `pointerdown`, `pointerup`, `touchend`, `mousedown`, `keydown` and `click`.
Until the context runs, each of those synchronously creates or resumes the `AudioContext` and
starts a one-sample silent buffer, which older iOS versions also need. WebKit leaves a refused
`resume()` pending rather than rejecting it, so every gesture asks again. Safari suspends or
interrupts the context in the background, and calls can interrupt it too. Returning to the page
(`visibilitychange` or `pageshow`) resumes it, and failing that the next gesture does. A cue
asked for while the context is stopped, outside the 1.5 s after a resume request, is dropped
rather than held to burst out on resuming.

With only Web Audio, iOS uses the ambient audio session, which the Ring/Silent switch mutes,
even though the tab's speaker indicator still shows. On Safari 16.4 and later, `sound.js` sets
`navigator.audioSession.type` to `playback` while sound is on, so cues play with the switch on
silent. Like starting a video, this pauses other apps' audio. Turning sound off or muting sets
it back to `auto`.

The console gets one line per context state change (`audio: running`), and a warning for a
failed resume, a cue that failed to load, the first cue dropped while audio is stopped or
arrived too late, and a browser without Web Audio. There is nothing per cue in normal play.

The common cues are then
prefetched, and the sounds of both sides' moves when a battle starts. A cue that isn't loaded
yet plays when it arrives, unless that takes more than 1.5 s. Up to three cues sound at once: a
cue restarts rather than doubling, a new jingle replaces a playing one, and when all three play
the oldest non-jingle is stopped, so a menu tick never cuts off a victory. Settings → Sound
steps the volume Off, 25%, 50%, 75% or 100% and previews it with `select`; the header speaker
mutes without forgetting the step. A saved `lowtide-sound=off` from before volume steps loads
as muted at 75%. `window.lowtideSound()` reports the recent cues asked for, and from
`lowtideAudio.stats()` those started, their delay from request to start, what is loaded and
sounding and the context's latency, for `tools/sound_smoke.py`.

Playing the cues through Ebitengine's audio package instead (as before `sound.js`) was measured
against this with identical build flags, the same MP3 cues and assets kept outside the WASM, in
headless Chromium:

| | `sound.js` (Web Audio) | Ebitengine + WAV | Ebitengine + MP3 | Ebitengine + Vorbis |
|---|---:|---:|---:|---:|
| WASM, raw / gzip | 18.97 / 4.59 MB | +497 / +92 KB | +648 / +127 KB | +699 / +144 KB |
| New Go packages | none | oto, audio, wav | + go-mp3 | + oggvorbis, vorbis |
| 58 cue files | 350 KB | 2.62 MB | 350 KB | 453 KB |
| First tap to common cues ready | 254 ms | 295 ms | 586 ms | 492 ms |
| Longest frame while loading cues | 33 ms | 33 ms | 133 ms | 117–133 ms |
| Tap to audible cue (median) | 20 ms | 79 ms | 90 ms | 79 ms |
| WASM memory, all cues loaded | 49.3 MB | 49.3 MB | 55.6 MB | 54.0 MB |
| Audio code | 160 lines JS + Go glue | ~230 lines Go | ~230 lines Go | ~230 lines Go |

Ebitengine decodes on the game's single WASM thread, which stalls frames for compressed formats,
and its mixer adds about 60 ms of buffering. It uses Web Audio underneath, so it is subject to
the same gesture and Ring/Silent rules. `sound.js` stays.

## Testing and diagnostics

`make test` builds everything and runs the race-checked Go tests. They cover:

- Combat, capture, party ownership, item purchases, map connectivity and all seven badges.
- Map validation (`internal/game/world_test.go`): every exit leads to a passable arrival
  with a reachable way back; each town's nurse, clerk and gym leader can be reached from
  its spawn and from every way in (through gym interiors such as the Castillo and lodge);
  every NPC and sign is reachable; fast-travel arrivals are passable; outdoor doors open
  onto a standable street tile; building specs and prop footprints agree with the artwork;
  prop bases and building footprints are solid while canopy and roof-only tiles are walkable;
  towns gained reachable ground; and no visible walkable ground is cut off. `internal/web` checks that the ground layer covers every tile
  of every map with opaque art, and that prop footprints match `props.png`.
- Progressive gym rematches: same-element shuffled teams derived from per-rider wins, uncapped levels, victory-only counting that survives restarts, campaign unlocking, ordinary rewards and persistent gym records.
- Roster, move references and obtainability.
- Sound: every move resolves to a built cue, strike beats name their move in wild battles
  and duels, and a strike's cues layer effectiveness, critical hits and effects on its move.
- SQLite WAL reopen, migrations and atomic duel results.
- Player tables: migrating every kind of JSON save, writing only changed rows, trading
  party slots, releasing monsters with their moves, batched positions, `import`, and
  foreign keys after migrating. Battles: the rows each turn writes, a full trainer battle
  of real turns reloaded after every turn, and refusing opponents or hitters that can't be
  stored.
- Duel records: exactly-once saving, statistics, streaks, draws, head-to-head from both
  sides, snapshots after monsters change, renames, rival ordering, paging, filters,
  participant-only details and migration of old counters.
- Simultaneous authenticated clients and movement replication.
- Malformed and oversized packets, and origin rejection.
- Reconnects and device replacement.
- Presence, duel invitations, hidden choices, timeouts and reconnect grace.
- Emotes (`TestEmotesReachOnlyTheSendersMap`, `TestInvalidEmotesAreRejected`): three riders,
  the sender and a rider on its map get the emote and a rider elsewhere doesn't; malformed,
  unknown and in-battle emotes are refused with no broadcast. `TestEmoteBubbles` checks the
  client's 5-second bubbles, replacement and clearing, and the layout tests place Emote, its
  menu and bubbles at every viewport.
- The opening (`internal/game/opening_test.go`, `internal/server/opening_test.go`,
  `TestNewPlayersStartWithOneSnareAndExistingSavesKeepTheirs`): one Snare for new guest and
  Discord riders and none granted to an existing save; Coach Remy's patrol near but never
  on or beside the spawn point; each starter's level 3 first opponent from his roster with
  a clear type disadvantage, the starter still level 5, a loss changing nothing and a
  victory leading to the ordinary rematch; the beckon cadence under controlled time, its
  pause for a rider facing him or battling and for no one else, its resumption and its
  absence on another map; a real 4 s interval; and that older clients skip `NPCEmote`.
- Duel XP: the multiplier (including zero), sharing between monsters, XP for both sides,
  level-ups and move lessons, restored parties, forfeits, disconnects, reconnects,
  exactly-once settlement and persistence across restarts.
- Duel history end to end: wins, forfeits, draws, declined and restart-canceled duels,
  offline renamed rivals, history requests and their authorization.
- Trades (`internal/game/trade_test.go`, `internal/server/trade_test.go`,
  `storage.TestSaveTradeIsAtomic`): in-place exchanges that keep every monster attribute,
  collection updates, ownership, battle and conscious-party checks, declined and canceled
  invitations, confirmations bound to the current offers, stale and replayed requests,
  concurrent offers and confirmations, actions held during a trade, disconnects, timeouts,
  and a failing save (an SQLite trigger) that leaves both riders and the database unchanged,
  and the `trade completed` log line, written only for a committed exchange.
- Monster origins (`storage.TestMonsterOriginsPersist`,
  `TestTradedOriginOutlivesRenamesMovesAndRestarts`, the catch and starter tests in
  `internal/game`): caught, starter and traded origins through saves, Party↔Storage moves,
  renames, reconnects and restarts; pre-version-13 monsters load as unknown, and the CHECKs
  reject inconsistent columns. `TestMonsterProfileFits` checks the profile at every viewport.
- Logs and metrics (`TestMetricsAndLifecycleLogs`): `/metrics` exposition and uptime, the
  connected and battle gauges through wild battles, duels, a replaced connection, a
  disconnect mid-battle, its resumption and shutdown, while another goroutine keeps scraping
  under the race detector; and the connect, disconnect and duel log lines.
- Battle lifecycle (`TestNPCBattleLifecycleLogsAndGauge`, `TestDuelBattleLifecycleLogs`,
  `TestMetricsAndLifecycleLogs`): every field of `battle_started` for a Discord
  rider's wild battle, a guest's trainer battle and both sides of a duel; `victory`,
  `defeat`, `forfeit` (running, a duel forfeit), `disconnect`, `timeout`, `cancelled` at
  shutdown and `error` for a battle cleared outside the rules; a replaced connection
  keeping the battle and a reconnection resuming it as a new one; exactly one start and end
  per battle and rider; the NPC battle gauge through each, unchanged by duels and by ending
  a battle twice, scraped from `/metrics`.
- A 12-socket movement load test.

Discord sign-in tests use a fake Discord that checks client credentials, the redirect URI,
single-use codes and PKCE. They cover:

- Gated pages and WebSockets.
- One rider per Discord ID across renames and concurrent sign-ins.
- Rejected, replayed, expired or denied `state` values.
- Expired and revoked sessions, and logout.
- Restarts and device switching.
- Cookie attributes over HTTP and HTTPS.

Guest tests (`internal/server/guest_test.go`, `internal/storage/guests_test.go`) cover Play
Now creating and resuming a guest, its rate limits, two guests seeing each other, dueling
and trading, linking keeping the player and every saved row with a rotated session,
existing Discord riders signing in unchanged, the conflict page and both choices, forged,
replayed and cross-session choices and link callbacks, restarts, and expiry: only stale,
offline, unlinked guests go, other riders' monsters, trades and duel history stay, sessions
end, and linking or connecting concurrently with expiry never loses a rider.

```sh
make test
go vet ./...
GOOS=js GOARCH=wasm go vet ./internal/client ./cmd/client
go test ./internal/protocol -run '^$' -fuzz FuzzDecode -fuzztime=2s
go test ./internal/server -run '^$' -bench BenchmarkReplicate64Moving -benchmem
```

The browser tests run the real server and WASM client in Chromium against a fake Discord.
They use the real sign-in page and a temporary database:

```sh
python -m pip install playwright msgpack
python -m playwright install chromium
make
python tools/browser_smoke.py      # gameplay, touch and keyboard, atlas, shop, battles, capture, duels under jitter, restart, accounts
python tools/movement_smoke.py     # held movement at 0/50/100/200 ms simulated RTT and jitter, one step per tap, collision, reconnection
python tools/appearance_smoke.py   # appearance, nickname controls and persistence
python tools/content_smoke.py      # collection and move-lesson screens
python tools/pvp_smoke.py          # repeated duels between two phones, records, paged directory, offline profiles and rivalry
python tools/trade_smoke.py        # trades between two browser contexts at 390x844, 844x390 and 1280x800: Offer to Trade, a declined invitation, a canceled trade, Party and Storage offers, both confirmations, ownership in both clients and the saved database; TRADE_SHOTS=dir also copies its screenshots there
python tools/guest_smoke.py        # Play Now at 390x844 and 1280x800 without loading the game first, reload and server restart restore guests, two guests duel and trade, Link Discord from Settings › Account keeps the rider, a Discord account with a rider shows the choice page and both choices; GUEST_SHOTS=dir for its screenshots (default build/guest)
python tools/update_smoke.py       # a page naming another client build shows Updating and reloads into the current one; a reload that brings back the old build stops with Update needed; a missing game binary reloads once; a real outage still shows Reconnecting and never reloads; LEGACY_LOWTIDE=path/to/old/lowtide also reloads a real page from a release before named builds after swapping servers, with every session check succeeding so it is never sent to sign in
python tools/layout_smoke.py       # live resizing through phone, tablet, desktop and ultrawide; taps and purchases at reported positions
python tools/travel_smoke.py       # atlas and online rider travel in portrait/landscape, gym artwork, replication, reconnect and Local map rider markers
python tools/guide_smoke.py        # public guide links, images and layout at desktop and iPhone sizes
python tools/emblem_smoke.py       # type emblems in every battle mode and size, switches, tap/hover tooltips, monster screens, caught check
python tools/tonic_smoke.py        # battle Bag tonic picker: eligible cards only, Back/Escape spend nothing, a benched monster healed and saved, 390x844, 844x390 and 1280x800; Buff Tonics bought, listed in the Bag and used in battle and from a profile for full HP, and a Tonic's 30 HP; a battle Cordial revives the bench to half HP; Cordials bought (and refused at $500), and Tonic, Buff Tonic and Cordial used from the overworld Bag's picker by touch at 390x844 and keyboard/mouse at 1280x800, with Back/Escape/disabled cards spending nothing and 844x390 rendered
python tools/switch_smoke.py       # battle monster selection: forced and voluntary, wild/trainer/gym/rematch/PvP, 390x844, 844x390 and 1280x800
python tools/challenge_smoke.py    # trainer, gym, rematch and unavailable battle prompts: touch, keyboard and mouse at 390x844, 844x390 and 1280x800
python tools/opening_smoke.py      # new guests at 390x844 and 1280x800: the journey screen once (button from the first frame, tap/Enter skip, Start exploring, a move key closing it and stepping, never after a reload or for a returning rider; shots at 320x568 and 844x390 too), one Snare, Coach Remy's "Let’s duel!" bubble over him near spawn every 4 s, hidden while he talks, the welcome, a level 3 foe the starter beats, the win and his ordinary rematch; OPENING_SHOTS=dir for its screenshots (default build/opening)
python tools/emote_smoke.py        # emotes between real riders at 390x844 (touch) and 1280x800 (mouse and keyboard): the menu, bubbles over the nameplate for both riders on the map, replacement, expiry after 5 s, nothing for a rider on another map, Esc and tapping outside send nothing; EMOTE_SHOTS=dir for its screenshots (default build/emote)
python tools/party_smoke.py        # own profile from the top bar name and Menu; Party and Storage pages, Move to Storage and Add to Party at four sizes; monster profiles from Party and Storage (origins, scrolling, Back to the same tab, page and card, no tap-through) at six sizes
python tools/interior_smoke.py [dir] # into Del Mar's shop to buy and its clinic to heal beside a second rider, its line closing as the rider walks away, and out; into St. Augustine's fort from the bottom, north through it into the Poison Gym and back
python tools/battle_dialogue_smoke.py # routine battle messages read on alone, outcomes wait for one Continue by touch, mouse and keyboard; held and action-picking input; run returns with no input; win/capture/loss; Auto; a slow duel reader; rapid, held and stalled presses as the battle menu returns pick no action
python tools/anim_smoke.py [dir]   # doors on entry and exit, NPC facing, local and remote grass, sway, foam, ripples and snow via ?fx; frame times at 390x844
python tools/sound_smoke.py        # under an iOS-like gesture policy with an analyser on the output: nothing loads or sounds before a gesture, cues are audible after it, audioSession asks for playback only while sound is on, an interrupted context resumes on returning to the page; common cues prefetched then, move sounds at battle start; each move's sound and its layers in a wild battle and for both riders in a duel; at most three voices with jingle priority; cues for menus, errors, encounters, captures, outcomes, money, heal, badge and doors; volume and mute persist at 390x844 and 1280x800
# Optional: install Playwright's WebKit browser and its host dependencies, then run:
python tools/guide_smoke.py --engine webkit  # iPhone emulation, not real iOS Safari
```

The smoke tests write screenshots to `build/`, including landscape versions of the
menus. Set `LOWTIDE_SMOKE_HOST` to bind the movement test server to a LAN address.

Other tools:

- `python tools/screenshots.py [--size=WxH@DPR] DIR` captures every map ID: the 19 regional areas, seven gyms, two
  landmark interiors and the 16 clinics and shops (`<town>-clinic`, `<town>-shop`), in portrait by default or at another viewport, such as `--size=844x390@3` (landscape phone)
  or `--size=1280x800@1` (desktop).
- `python tools/readme_screenshots.py` captures Key Largo from the compiled game using a temporary database and fake Discord and cuts the logo from its in-game top bar.
  `--landing` captures the sign-in page's desktop battle screenshot (`landing-battle.png`, a beach
  battle) without the game's top bar; shrink it with oxipng.
- `make trailer` (`tools/trailer.py`) re-records the sign-in page's 20–30 second gameplay
  trailer, `docs/screenshots/landing-trailer.mp4`, and its poster, `landing-trailer.png`, from
  the compiled game: synthetic riders on a temporary database walk Key Largo's harbor, meet
  and catch a wild monster in Sunline, challenge the Electric Gym's leader and duel on Del
  Mar's beach, driven by the desktop keyboard and mouse at 1280x720. Chromium's screencast
  captures the frames; FFmpeg crossfades the scenes into a silent H.264 (yuv420p, faststart)
  MP4. It needs the Playwright setup above (`PYTHON=.venv/bin/python make trailer`), FFmpeg
  with `libx264` or `libopenh264`, and oxipng; neither `make` nor `make test` runs it. A failed
  catch, or a wild monster other than one of its featured Sunline species, is
  replayed. Watch the result before committing it.
  The README's map pictures (`carmel`, `st-augustine`, `fort-interior` and `tahoe`) are the matching files from
  `tools/screenshots.py`, copied into `docs/screenshots`.
- After running the browser, appearance, travel, PvP, trade, layout, emblem, challenge, switch and battle dialogue smokes above, run
  `python tools/readme_screenshots.py --guide` to optimize their selected gameplay
  captures into `docs/screenshots/guide-*.png`. Review the images before committing;
  the guide and README share the same source files. Shrink changed images losslessly with
  `oxipng -o max --strip safe docs/screenshots/*.png`.
- `go run ./tools/scenepreview -out build/scenes` renders whole maps.
- `python tools/assetgen/generate.py internal/web/dist/assets build/contact.png` writes an
  art contact sheet after `make`.

**Diagnostics overlay:** turn it on under **Settings → Account → Diagnostics**, then return to
the overworld. It's off by default and shows:

- FPS/TPS, frame and draw time, allocations, GC cycles and texture creation.
- WebSocket RTT and message rates.
- Movement requests, acknowledgments and rejections, pending inputs and corrections.
- Server receipt-to-processing time.

**Collision overlay:** open the game with `?collision` (for example
`http://localhost:8080/?collision`) to tint the overworld by the shared collision rule: green
tiles are walkable, cyan ones walkable behind a canopy, roof or other tall art (the rider is
mostly hidden there), red ones blocked, amber ones blocked by the spreading base of a prop
such as a big rock, and blue ones are exits to another map. `go run ./tools/scenepreview
-collision` renders the same tints over every map without a browser. It's a developer aid with no setting or key, so players
never see it.

## Deployment

**Plain HTTP is for a trusted local network only.** It doesn't encrypt the session cookie or
gameplay traffic. For anything public, use an HTTPS `PUBLIC_URL` behind a reverse proxy that
forwards HTTP and upgrades WebSockets on `/play`:

```sh
PUBLIC_URL=https://game.example.org TRUSTED_PROXY=127.0.0.1 \
    ./build/lowtide -addr 127.0.0.1:8080 -db /var/lib/lowtide/world.db
```

`TRUSTED_PROXY` lists the reverse proxies allowed to say who the client is: IP addresses
(`127.0.0.1` means exactly that address) or CIDR ranges (`10.88.0.0/16`), separated by
commas or spaces. A middleware resolves each request's client address once, before any
handler, and sign-in rate limits, WebSocket connections and logs all use it. When the
connecting peer is a trusted proxy, the client is the rightmost `X-Forwarded-For` entry
that isn't itself a trusted proxy; entries to its left can be forged by the client and are
ignored. Requests from any other peer use the peer's address and their forwarded headers
are ignored. IPv4-mapped IPv6 addresses such as `::ffff:127.0.0.1` count as their IPv4
form, ports on entries are dropped, and a malformed entry stops the walk at the last
trusted hop rather than guessing. `X-Real-IP` and `Forwarded` are not read. Without
`TRUSTED_PROXY`, every player behind the proxy shares the proxy's address. To find the
address the proxy connects from, start without it and read the `ip` of a `rejected game
connection` or `player signed in` log line.

The proxy should pass `Host`, `Origin`, `Upgrade` and `Connection` unchanged. The server
pings each game connection every 20 seconds, so nginx's default 60-second
`proxy_read_timeout` keeps idle riders connected.

### Cloudflare, nginx and Podman

For Cloudflare → nginx → Podman → Lowtide on one host, run the container with host
networking so Lowtide sees nginx's real loopback address. With Podman's default bridge or
rootless port forwarding, connections instead appear to come from the container network's
gateway, which then would have to be trusted. Listen on loopback only, so players can't
reach Lowtide without nginx:

```yaml
services:
  lowtide:
    image: ghcr.io/jrgp/lowtide:v0.0.24
    network_mode: host
    command: ["-addr", "127.0.0.1:8080", "-db", "/data/lowtide.db"]
    # ports: is ignored with host networking; remove it.
```

and in `.env`:

```sh
PUBLIC_URL=https://game.example.org
TRUSTED_PROXY=127.0.0.1,::1
```

`::1` covers an nginx `proxy_pass` to `localhost`, which nginx may reach over IPv6. nginx
first restores the visitor's address from Cloudflare's ranges, then appends it to
`X-Forwarded-For`:

```nginx
# http { } context. Cloudflare's ranges are published at https://www.cloudflare.com/ips/;
# list every IPv4 and IPv6 range and keep them current.
set_real_ip_from 173.245.48.0/20;
set_real_ip_from 2400:cb00::/32;
# ...the rest of Cloudflare's ranges...
real_ip_header CF-Connecting-IP;

map $http_upgrade $connection_upgrade {
    default upgrade;
    ''      close;
}

server {
    listen 443 ssl;
    server_name game.example.org;
    # ssl_certificate and ssl_certificate_key as usual.

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection $connection_upgrade;
    }
}
```

After `real_ip_header`, nginx's `$remote_addr` is the visitor, so
`$proxy_add_x_forwarded_for` ends with it; whatever Cloudflare or the visitor put earlier in
the header is ignored. `proxy_set_header X-Forwarded-For $remote_addr;` works the same. A
visitor connecting to nginx directly, bypassing Cloudflare, is logged with their own
address because nginx only honours `CF-Connecting-IP` from Cloudflare's ranges.

## Logs and metrics

The server logs with `log/slog`'s JSON handler to stderr, one JSON object per line with
`time`, `level`, `msg` and the event's attributes, which Podman and journald capture as is
and log tools can parse without patterns. Errors are `"level":"ERROR"`, recoverable
problems such as a failed Discord sign-in are `WARN`, and lifecycle events are `INFO`.
Session tokens, cookies, OAuth codes and Discord credentials are never logged. `ip` is the
client address resolved as in [Deployment](#deployment): the visitor behind a trusted
proxy, otherwise the connecting peer, without a port. The lifecycle events are:

| `msg` | Attributes | When |
|---|---|---|
| `player signed in` | `player_id`, `account` (`discord`), `ip` | A Discord sign-in creates a session. A failed one logs `Discord sign-in failed` at `WARN` with `ip` and `err`. |
| `guest created` | `player_id`, `account` (`guest`), `ip` | Play Now creates a guest. |
| `guest linked Discord` | `player_id`, `account` (`discord`), `ip` | A guest links Discord, keeping its player ID. A link finished with a different session logs `Discord link rejected` at `WARN` with `reason`. |
| `Discord link conflict` | `player_id`, `owner_id`, `ip` | The Discord account a guest tried to link already has a rider; the choice page is shown. |
| `expired guest accounts removed` | `count` | Each hourly guest expiry run, including when it removes none. |
| `rejected game connection` | `ip`, `reason` | A game connection is refused: not signed in, wrong `Origin`, or the world is full or shutting down. |
| `player connected` | `player_id`, `nickname`, `account` (`guest` or `discord`), `ip` | A rider's game connection opens. A newer connection replacing an open one logs `player connection replaced` with `player_id` and the newer connection's `ip` instead. |
| `player disconnected` | `player_id`, `nickname`, `account`, `ip` | The rider's last connection closes, including at shutdown. `ip` is the address that connection opened from. A replaced connection doesn't log it. |
| `duel started` | `duel_id`, `player_a_id`, `player_a`, `player_b_id`, `player_b` | A challenge is accepted. Player A accepted it. |
| `duel completed` | the above, `outcome` (`knockout`, `forfeit`, `disconnect` or `timeout`), `draw`, and `winner_id` and `winner` unless drawn | The result is saved. |
| `battle_started` | `battle_id`, `player_id`, `account` (`guest` or `discord`), `player_name`, `map_id`, `map_name`, `opponent_kind` (`npc` or `player`), `opponent_type`, `opponent_id`, `opponent_name`, and `resumed` for NPC battles or `duel_id` for duels | A battle becomes active for a rider in this server process. See [Battle lifecycle](#battle-lifecycle). |
| `battle_ended` | the same as its `battle_started`, plus `result` and `duration_ms`, and for duels `duel_result` (`won`, `lost` or `drawn`) unless cancelled | That battle ends for that rider, exactly once. |
| `trade completed` | `trade_id`, both players as above, and for each player's monster `monster_a_species`, `monster_a_level`, `monster_a_id` (its ID with player A) and `monster_a_new_id` (its ID with player B), likewise `monster_b_*` | The exchange's transaction commits. Failed trades log `save trade` at `ERROR`. |

For example, behind nginx with `TRUSTED_PROXY=127.0.0.1,::1`:

```json
{"time":"2026-12-26T20:41:31.134539237-08:00","level":"INFO","msg":"player signed in","player_id":1,"ip":"203.0.113.50"}
{"time":"2026-12-26T20:41:31.135655162-08:00","level":"INFO","msg":"player connected","player_id":1,"nickname":"Smoke Rider 1","ip":"203.0.113.50"}
{"time":"2026-12-26T20:41:34.601188403-08:00","level":"INFO","msg":"duel completed","duel_id":1,"player_a_id":2,"player_a":"ben","player_b_id":1,"player_b":"Smoke Rider 1","outcome":"forfeit","draw":false,"winner_id":2,"winner":"ben"}
{"time":"2026-12-26T20:41:36.237500953-08:00","level":"INFO","msg":"player disconnected","player_id":1,"nickname":"Smoke Rider 1","ip":"203.0.113.50"}
```

### Battle lifecycle

Every battle logs one `battle_started` and one `battle_ended` per rider, written under the
simulation lock from the server's own state, never from client messages. `time` is the
event's timestamp; no address or other private data is logged.

- **NPC battles** (wild, trainer, gym and gym rematch) have `opponent_kind` `npc`.
  `opponent_type` is `wild`, `trainer`, `gym` or `gym_rematch`; `opponent_id` is the wild
  species or the trainer's `game.Trainer.ID` (0 for a gym leader's first team), and
  `opponent_name` is the battle title, such as `Wild Pogo` or `Dale`. `battle_id` is a random
  ID the server gives the battle when it starts; it is neither saved nor sent to clients.
  The battle starts when an action or a connection finds the rider in a battle the server
  isn't tracking yet, and ends when an action ends it (`victory`, including a catch;
  `defeat`; `forfeit` for running away), when the rider's last connection closes
  (`disconnect`), when the server shuts down (`cancelled`) or when the battle disappears
  any other way, such as a failed reload of a replaced connection (`error`). A connection
  that replaces an open one carries the battle on with the same ID. Battles are saved, so a
  rider reconnecting, even after a restart, resumes it as a new battle with a new ID and
  `resumed` true.
- **Duels** log a pair for each of the two riders, sharing `battle_id` (the duel's
  `match_key`) and `duel_id`, with `opponent_kind` `player` and `opponent_type` `duel`. A
  knockout is `victory` for the winner and `defeat` for the loser; a forfeit, reconnect
  timeout or turn timeout is `forfeit`, `disconnect` or `timeout` for both, with
  `duel_result` telling who won. A duel ends when its result is saved, not when a duelist
  drops out: it waits for them to reconnect. A duel in progress at shutdown is `cancelled`.

`result` is one of `victory`, `defeat`, `forfeit`, `disconnect`, `cancelled`, `timeout` and
`error`. `duration_ms` is the time between the two events.

### Metrics

`GET /metrics` serves Prometheus text-format gauges on the game's own listener, without
signing in. It exposes only these seven aggregate numbers, with no labels; restrict it at the reverse
proxy if it shouldn't be public. Scrapes read atomics, never the database or the
simulation lock.

| Metric | Meaning |
|---|---|
| `lowtide_uptime_seconds` | Seconds since the server process started, computed at each scrape. |
| `lowtide_connected_players` | Riders with an open game connection. A rider with a replaced connection counts once. |
| `lowtide_active_battles` | Wild and trainer battles of connected riders, plus duels. A duel counts once, including while a duelist is away. A saved battle of an offline rider counts again when they reconnect. |
| `lowtide_npc_battles_in_progress` | NPC (non-player) battles currently active: wild, trainer and gym battles, raised and lowered exactly once each with their `battle_started` and `battle_ended` ([Battle lifecycle](#battle-lifecycle)). Unlike `lowtide_active_battles` it never counts duels. |
| `lowtide_player_accounts` | Player accounts linked to Discord. Riders without a Discord account, such as imported test riders, aren't counted. Counted once when the database opens and raised when a sign-in creates a new account or a guest links Discord, so a scrape never queries SQLite. |
| `lowtide_guest_accounts` | Guest accounts (no Discord, not expired). Counted when the database opens and kept current as guests are created, linked and expired. |
| `lowtide_connected_guests` | The connected riders that are guests; `lowtide_connected_players` includes them. |

A Prometheus scrape configuration:

```yaml
scrape_configs:
  - job_name: lowtide
    scheme: https
    static_configs:
      - targets: ["game.example.org"]
```

## Containers

The production image is `ghcr.io/jrgp/lowtide`, built from `Containerfile` and published
for `linux/amd64` only, which keeps release builds quick. `compose.example.yaml` deploys it; the README's
[Self-hosting](README.md#self-hosting) section is the short version of this one.

### Image

`Containerfile` has two stages and builds with Docker Buildx or Podman:

- **Build** (`golang:1.26-trixie`, the Go version in `go.mod`) installs SoX, LAME, Brotli and Python, with Pillow from
  `tools/assetgen/requirements.txt`, downloads modules into a cache mount and runs
  `make build/lowtide`. That generates the assets, builds the WASM client and embeds all of
  it in the server, exactly as a local build does. The server uses `modernc.org/sqlite`, a
  pure-Go SQLite, so it builds with `CGO_ENABLED=0` into a static binary. The stage runs
  on the build machine's architecture (`--platform=$BUILDPLATFORM`) and cross-compiles
  with `GOARCH=$TARGETARCH`, so an arm64 image still builds without emulation, for
  example with `podman build --platform linux/arm64 -f Containerfile .`.
- **Runtime** (`gcr.io/distroless/static-debian13:nonroot`) holds only the server binary,
  CA certificates for Discord, time zone data and the license notices in
  `/usr/share/doc/lowtide`: Lowtide's MIT license, `art/CREDITS.md`, the artwork licenses
  and the font licenses, which the game also serves at `/credits`, plus `go/`, the license
  and notice files of Go and of each module compiled into the server or WASM client. The
  build lists those modules with `go list -deps` and fails if one has no license file. It
  has no shell, package manager, Go toolchain or source. The image is about 57 MB, 3.25 MB of
it the Brotli copy of the WASM client.

The image runs `lowtide -addr :8080 -db /data/lowtide.db` as user and group 65532
(`nonroot`), exposes port 8080 and stops on `SIGTERM`. On `SIGTERM` the server stops
accepting connections, saves every online rider's position and closes the database
cleanly, normally in well under a second. Compose's `stop_grace_period: 30s` leaves room.
Configuration comes only from the environment ([Environment variables](#environment-variables));
the image reads no `.env` file. The entry point is the `lowtide` binary, so its other
commands run the same way, for example `docker compose run --rm lowtide players -db /data/lowtide.db`.

`.dockerignore` is an allowlist: only the Makefile, Go module files, `LICENSE`, `README.md`,
`cmd/`, `internal/` (without `internal/web/dist`), `web/`, `art/`, `assets/`,
`tools/assetgen/` and `tools/docgen/` reach the build. `.env` files, databases, `data/`, backups, Git metadata and build output
never do. Podman reads `.dockerignore` too.

### Data directory

Everything Lowtide writes is in `/data`, bind-mounted from `./data` beside the Compose file:

```text
lowtide/
├── compose.yaml
├── .env              PUBLIC_URL and the Discord client ID and secret
└── data/             writable by the container's user 65532:65532
    ├── lowtide.db
    ├── lowtide.db-wal   while the server runs
    └── lowtide.db-shm   while the server runs
```

The container's writable layer holds nothing of value, so containers can be removed,
replaced or upgraded freely. Moving a deployment means stopping it and copying the
directory. Run exactly one server per database: each server keeps online riders in
memory, so a second replica on the same `data/` would overwrite the first's saves. Keep
`data/` on a local disk, not a network file system.

**Permissions.** The server runs as 65532:65532, never root, so `data/` must be writable
by that user. SQLite creates `lowtide.db` on the first start, and its `-wal` and `-shm`
files beside it, so the directory needs write access, not just the database file.

- **Podman**, rootless or rootful: mount `./data:/data:Z,U`. On every start, `U` changes
  the owner of `data/` and its files to the container's user. That's 65532 inside the
  container. With rootless Podman it is one of your subordinate UIDs (`/etc/subuid`) on the
  host, so use `podman unshare` to read or copy the files as yourself.
- **Docker:** `sudo chown 65532:65532 data && sudo chmod 750 data`. Docker has no `U`
  option. World-writable permissions aren't needed.
- On SELinux-enforcing hosts (Fedora, RHEL, AlmaLinux, Rocky), the `Z` option relabels the
  directory for the container. Without it, the server can't open the database.

If the directory isn't writable, the server exits with SQLite's `unable to open database
file (14)`, followed by which user can't write to which directory. Check the owner, the
mode and, on SELinux hosts, the `Z` label.

### Backups and restores

The database is in WAL mode, so a copy of `lowtide.db` alone while the server runs can be
missing recent saves or be inconsistent. Use one of these.

**Online backup** with SQLite's backup API, which is consistent while the server runs:

```sh
sudo sqlite3 data/lowtide.db ".backup 'lowtide-$(date +%Y%m%d-%H%M%S).db'"
```

With rootless Podman, use `podman unshare sqlite3 …` instead of `sudo`. The backup is a
single self-contained file.

**Offline copy:** `docker compose stop`, copy `data/` (all of `lowtide.db*`), then
`docker compose start`. A clean stop leaves the database checkpointed.

**Restore:**

```sh
docker compose stop
sudo rm -f data/lowtide.db-wal data/lowtide.db-shm
sudo cp lowtide-20270101-120000.db data/lowtide.db
sudo chown 65532:65532 data/lowtide.db
docker compose start
```

With Podman and `U`, use `podman unshare` instead of `sudo` and skip the `chown`. Podman
sets the owner again when the container starts.

To look inside without risk, open a backup, or open the live file read-only:
`sudo sqlite3 -readonly data/lowtide.db 'SELECT id, name FROM players'`. Commands that
change saves, such as `link`, need the server stopped:
`docker compose stop && docker compose run --rm lowtide link -player 7 -discord 123… -db /data/lowtide.db`.

**Upgrades.** Pin a version tag in `compose.yaml`. To upgrade, back up, change the tag, and
run `docker compose pull && docker compose up -d`. Migrations run on start. A database
that a newer release has migrated can't be opened by an older one, which refuses it with
`unsupported database schema version`, so keep the backup if you might roll back.

### Releases

`.github/workflows/container.yml` runs for version tags and by hand:

1. **test**: `make test` on Ubuntu with the Go version from `go.mod`, Pillow, SoX and LAME.
2. **image**: Buildx builds both platforms from `Containerfile` with the GitHub Actions
   cache. For tag pushes it logs in to GHCR with the workflow's `GITHUB_TOKEN` and pushes;
   manual runs build both platforms and push nothing. The workflow asks only for
   `contents: read` and `packages: write`.

Tags come from `docker/metadata-action`, and the image name is `ghcr.io/` plus the
repository name in lowercase:

| Git tag | Image tags |
|---|---|
| `v1.2.3` | `v1.2.3`, `v1.2`, `v1`, `latest` |
| `v1.3.0-rc.1` (prerelease) | `v1.3.0-rc.1` only |
| `v0.4.0` | `v0.4.0`, `v0.4`, `latest` (no `v0` alias) |

Prereleases never move `latest` or the version aliases. Images carry OCI labels and
annotations for the source repository, revision, version, creation time, description and
licenses. Pushing a stable tag for an older line, such as `v1.0.9` after `v1.1.0`, moves
`latest` back to it, so tag releases in order.

To publish a release:

```sh
git tag -a v0.1.0 -m "Lowtide v0.1.0"
git push origin v0.1.0
```

One-time GitHub settings the workflow can't make:

- **Package visibility.** The first release creates the `lowtide` package, linked to this
  repository through its `org.opencontainers.image.source` label. A package from a private
  repository starts private, so anonymous `docker pull` fails. Make it public once under
  **Your profile → Packages → lowtide → Package settings → Change visibility**. GitHub
  doesn't let a public package become private again.
- **The example files.** The README fetches `compose.example.yaml` and `.env.example` from
  `raw.githubusercontent.com`, which works without signing in only for a public repository.
  For a private repository, attach those two files to a GitHub release or share them
  another way.
- If a `lowtide` package already exists without a link to this repository, grant the
  repository's Actions **Write** access under the package's **Manage Actions access**.

After the first release, check from a signed-out machine:
`docker pull ghcr.io/jrgp/lowtide:v0.1.0`.

## Security

- **Identity** comes only from the session cookie, for guests and Discord riders alike.
  Linking binds the OAuth attempt to the session that started it and checks it again on the
  callback and in the linking transaction; the conflict choice is single-use, kept
  server-side and bound to the same session. Intents never carry a player ID that
  is trusted for ownership. Target IDs, such as the rider you challenge, are only looked up
  and validated.
- **Origins:** WebSocket upgrades, logout, Play Now and the linking choice are only accepted from `PUBLIC_URL`. Pages are
  sent with `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff` and
  `Referrer-Policy: same-origin`. The sign-in and linking pages have a strict Content Security Policy whose forms may only post to Lowtide.
- **Input bounds:** 32-byte intents, typed integer decoding, a 16-per-second rate limit,
  bounded inbound and outbound queues, 128 connections, and rate limits on sign-in, guest creation (per address and overall), online
  lists, interactions and challenges.
- **Game rules** are checked on the server: collision, distances, turn numbers, duel IDs,
  move and switch legality, PP, money, inventory and party ownership. Turn numbers make
  replayed or stale actions harmless. A replaced connection's queued actions are discarded.
- **Privacy:** other clients receive only name, look, position, facing, battling state,
  badge count, collection count and lifetime duel totals. Duel history and details are
  only sent to the duel's participants.
- **Secrets:** `.env` and databases are ignored by Git. Session tokens are stored hashed.
  Discord access tokens aren't stored.

## Performance

Measured on a Ryzen 5 5600X with Chromium. These numbers aren't from a physical iPhone,
and they don't represent production capacity.

| Measurement | Result |
|---|---:|
| `game.wasm` transfer | 3.25 MB Brotli, 4.59 MB gzip (19.0 MB uncompressed), about 115 KB of it fonts |
| All generated assets (124 files, loaded as needed) | 788 KB: 474 KB PNG, 315 KB WAV |
| 64 riders on one map, about 21 moving each tick (`BenchmarkReplicate64Moving`) | 0.49–0.59 ms per replication pass; 20.6 KB sent per tick; about 322 bytes per client update |
| 12 authenticated WebSocket clients, 8 steps each, same map | All 96 steps accepted; 32.4 KB of game messages received in total |
| Held movement, 0–200 ms simulated RTT and ±35 ms jitter (`movement_smoke.py`) | Every unobstructed step accepted; authoritative step gap p95 160–188 ms at fixed latency |
| Overworld animations, 390×844 idle and walking in Tahoe (40 flakes) and Key Largo (foam, ripples) (`anim_smoke.py --perf`) | Frame intervals unchanged from the build without them: median 33.3 ms at 1× and 116.7 ms at 3× in headless software-rendered Chromium |
| Overworld overhaul, 390×844 idle and walking in Del Mar, Key Largo and Tahoe (larger, shadowed snow) | Median 33.3 ms (p95 33.4 ms) at 1× and 116.7 ms (p95 133.4 ms) at 3× in every town, idle and walking, in headless software-rendered Chromium; the same as before the overhaul |
| Saving 64 walking riders (26 monsters each), JSON saves → player tables | 2.2 ms and 264 KB of WAL → 0.16 ms and 4 KB per flush |
| One trainer battle turn (both monsters' HP, PP, log and turn), JSON saves → player tables | 37 µs and 4 KB of WAL → 113 µs and 16 KB (four rows on four pages) |
| Loading a rider in a battle on connect, JSON saves → player tables | 70 µs → 240 µs (ten indexed reads) |

Design choices that keep it light:

- Map-based interest: riders only receive updates for their current map.
- Compact steps after a full snapshot.
- Ordinary movement isn't written to SQLite on every step.
- No database queries inside the tick loop.
- Lazy asset loading with immutable caching.
- Camera culling and cached sub-images in the renderer.

The WASM client is the largest download and, even with Brotli, exceeds the roughly 3 MB target. There is no
background music.

`tools/perf_bench.py` compares builds in the browser: loads, map transitions under network
profiles, walking frame times, input latency and memory. [docs/performance.md](docs/performance.md)
describes the method and compares v0.0.12, the world overhaul and the optimized build.
