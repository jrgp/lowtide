# Lowtide

Lowtide is a mobile-first, browser-based monster-collecting RPG set along an original coastal league. Pick a starter in Del Mar, travel the coast and inland, and earn the Water, Grass, and Fire badges. Players sign in with Discord, and their progress follows their Discord account to any browser or device. No other player is required.

## Build and play

Install **Go 1.26**, **GNU Make**, **gzip**, and **Python 3 with Pillow**. If Pillow isn't installed, use a virtual environment:

```sh
python3 -m venv .venv
. .venv/bin/activate
python -m pip install -r tools/assetgen/requirements.txt
make
```

`make` builds `build/lowtide`, `make assets` rebuilds the generated asset pack when needed, `make test` builds and runs the native race-checked tests, and `make clean` removes generated build files without touching saves. The first build fetches pinned Go dependencies; it does not fetch art or sound. The finished executable embeds its web files, WASM, and art and needs no Python or Go tooling at runtime.

### Configure Discord sign-in

Lowtide has no guest mode. It needs a Discord application, but no bot, bot token, server installation, or public web server.

1. Create an application named **Lowtide** at <https://discord.com/developers/applications>.
2. Open **OAuth2** in the application's settings.
3. Copy the **Client ID**. Select **Reset Secret** and copy the **Client Secret**.
4. Under **Redirects**, add the exact redirect URI `PUBLIC_URL/auth/discord/callback` and save. For `PUBLIC_URL=http://10.0.0.176` that is:

   ```text
   http://10.0.0.176/auth/discord/callback
   ```

5. Copy `.env.example` to `.env` (Git ignores it) and fill it in:

   ```sh
   PUBLIC_URL=http://10.0.0.176
   DISCORD_CLIENT_ID=<client ID>
   DISCORD_CLIENT_SECRET=<client secret>
   ```

6. Start Lowtide (see below), and open `PUBLIC_URL`, for example http://10.0.0.176, on a phone or desktop browser on the same network.

`PUBLIC_URL` is the exact address players open: a scheme, host, and optional port, with no path. Lowtide derives the Discord redirect URI from it and never from request headers, accepts browser and WebSocket origins only from it, and logs the redirect URI at startup. Open the game only at that address; another host name or port for the same computer won't keep you signed in. Variables already set in the environment override `.env`; use `-env path` to read another file. The server refuses to start, explaining what is missing, if any of the three values is absent or malformed.

### Run

`PUBLIC_URL=http://10.0.0.176` has no port, so the server must listen on port 80. On Linux an unprivileged user can't bind ports below 1024. Allow the binary to do so once after each build rather than running it as root:

```sh
make
sudo setcap cap_net_bind_service=+ep build/lowtide
./build/lowtide -addr :80 -db lowtide.db
```

`make run ADDR=:80` also works if the binary was not rebuilt since `setcap`. Alternatively, put a port in `PUBLIC_URL` (for example `http://10.0.0.176:8080`, with the matching redirect URI in Discord) and run `make run ADDR=:8080`. The default address, `127.0.0.1:8080`, accepts connections from this computer only. Allow the port through the firewall if necessary.

**Plain HTTP is for a trusted local network only.** It does not encrypt the session cookie or gameplay traffic, so anyone on the network can intercept them. For anything public, use an HTTPS `PUBLIC_URL` behind a reverse proxy that forwards HTTP and upgrades WebSockets:

```sh
PUBLIC_URL=https://game.example.org ./build/lowtide -addr 127.0.0.1:8080 -db /var/lib/lowtide/world.db
```

With an HTTPS `PUBLIC_URL`, cookies are marked `Secure`; nothing else changes. Set `TRUSTED_PROXY` to the proxy's IP address (`127.0.0.1` above) so sign-in rate limits apply to each player, using the client address the proxy appends to `X-Forwarded-For`, rather than to the proxy as a whole. Back up the SQLite database with SQLite's backup tooling or after stopping the server cleanly.

### Accounts and sessions

- Lowtide asks Discord only for the `identify` scope: the account's ID, user name, and display name. It doesn't see e-mail addresses or servers. The OAuth2 flow uses a single-use `state` that expires after 10 minutes and is bound to the browser by a short-lived cookie, plus PKCE (S256). The Discord access token is used once to read `/users/@me` and then discarded.
- A player belongs to the Discord user ID, which never changes. Renaming the Discord account, clearing cookies, switching devices, or restarting the server keeps the same rider. The first Discord display name (or user name) becomes the in-game name, limited to 16 characters the game's fonts can draw.
- Signing in creates a new 30-day session. The browser keeps a random, `HttpOnly`, `SameSite=Lax` cookie; the database stores only its SHA-256 hash. Expired sessions are removed hourly. Starting a sign-in is rate-limited per address.
- **Guide → Account** shows the rider and Discord names and has **Log out**. Logging out saves the rider, closes that browser's game connection, revokes its session, and returns to the sign-in page. Progress is never deleted.
- Each rider plays in one place at a time. Opening the game on another device takes over the rider with its current state, and the earlier device pauses with **Play here** rather than taking it back automatically.

### Riders from before Discord sign-in

Schema version 2 rebuilds the `players` table with a unique `discord_id` and adds a `sessions` table. It keeps every rider, its ID, and its progress. Before Discord sign-in, riders belonged to anonymous browser cookies; those cookies no longer work, and unlinked riders can't be played. To attach one to a Discord account, stop the server, find the rider, and link it to your Discord user ID. To copy your user ID, turn on **Developer Mode** in Discord's **Advanced** settings, then right-click or long-press your name and select **Copy User ID**.

```sh
./build/lowtide players -db lowtide.db
./build/lowtide link -db lowtide.db -player 4 -discord 80351110224678912
```

Linking only attaches a rider that has no Discord account. If the Discord account already signed in and got a new rider, linking still works as long as that new rider hasn't chosen a starter; the empty rider is unlinked, not deleted. Sign in again afterwards.

## How to play

Choose **Appearance** during onboarding or under **Guide → Account**. Browse
24 animated LPC looks and select **Wear this**. Your choice follows your Discord
account, and existing riders keep their original look until they change it.

**Guide → Collection** tracks 50 species. Catch a monster to reveal its
habitats. New moves fill free slots automatically; when all four slots are
filled, use **Guide → Learn moves** to replace one or decline. Each existing
walkable brush route retains its original encounter chance and level range.
Run `go run ./tools/contentreport` for the full roster, learnsets, move
descriptions, and weighted encounter odds.

- **Move** by holding the on-screen D-pad or using arrows/WASD. Use **Talk** or `E` beside a healer, clerk, trainer, or sign. `P` opens Party and `B` opens Bag. Use `Tab` and `Enter` to navigate the canvas menus; `Esc` goes back.
- **Explore** Del Mar → Sunline → Key Largo → Sawgrass → Palmetto → Red Grade → Mesa Vista. Taller grass has wild monsters; deeper routes have higher levels. Look for each gym on the north side of town.
- **Read the Pocket Atlas** from **Guide → Map** or press `M`. **Region** shows the routes, visited areas, and gym badges; tap a location for facilities and recommended levels. **Local** shows the actual terrain, your tile, and selectable facility and exit icons. Drag to pan after zooming, pinch or use `+`/`-` to zoom, and use **Center** to find yourself again. On a keyboard use arrows to select (pan when zoomed, or hold `Alt` to select), `C` to center, and `Esc` to close. The mouse wheel also zooms.
- **Battle and collect.** There are ten species across four types. Each monster has up to four moves, with limited uses. Weaken wild monsters before throwing a snare. Run from wild fights freely. Store or withdraw monsters in Party; there's room for six in the party and 120 in storage.
- **Recover and progress.** Nurses restore HP and move uses for free. A wipe returns you, healed, to the last nurse who healed you (Del Mar if you have never visited one). Wild battles and repeatable trainers earn cash and experience. Ordinary trainers rest for 45 seconds. Each gym leader awards a one-time persistent badge.
- **Duel** by standing within five tiles of a visible rider and opening Guide. The other rider has to accept. Friendly battles use temporary healed copies of both parties; there are no items, rewards, or permanent losses. Private wild/trainer battles survive reconnects and restarts; friendly duels end if someone disconnects or stops responding.
- **Speed up** repeated battles with the `Speed: 2x` toggle in Guide or during a transition. **Continue** or `Enter` advances the current animation.

### Combat rules

Faster monsters act first; speed ties are random. Switching or using an item normally gives the opponent a turn. After a knockout, choosing a replacement is free. If no move has uses left, Struggle is available. NPCs choose the available move with the best expected damage after accuracy and type are taken into account.

Base damage is `2 + floor((8 + level) × power × attack / (35 × defense))`. A hit has an 8% chance to critically hit for `floor(base × 1.5)`; apply the element multiplier and an 85–100% roll, rounding down to at least 1 damage. Fire beats Grass, Water beats Fire, and Grass beats Water. Fire/Water/Grass also resist their own type and the element they beat; Normal is neutral. A knockout gives `14 + 8 × foe level` XP, shared evenly (rounded up) between the active monster and every other conscious party monster that damaged that foe. Leveling requires `species curve × (2 × level + 4)` XP for the next level. The cap is 50.

Capture chance is `clamp(5, 95, floor(species catch score × (3 × max HP − current HP × 2) × item modifier / (300 × max HP)))` percent. The modifier is 100 for a Snare or 150 for a Grip Snare. A throw consumes one item whether it succeeds or fails. A full party sends successful catches to storage.

## How it fits together

- `internal/game` defines content, tile collision, combat, and progression. `internal/server` runs a 20 Hz authoritative world; movement is capped at one tile per three ticks (150 ms). One Chi server handles Discord sign-in (`golang.org/x/oauth2`), sessions, lazy map data, static files, and WebSockets. Without a valid session it serves the sign-in page and artwork credits; the WASM client, art, maps, and WebSocket all require a session, and the server, not the client, resolves which rider a connection controls.
- `internal/protocol` defines binary MessagePack. Clients send `[action, argument, turn]` tuples no larger than 32 bytes; movement adds a fourth field for a connection-local sequence. World updates acknowledge processed movement, including blocked requests. The client predicts up to four local inputs using the current map's collision data, then replays outstanding inputs after an acknowledgment. Map changes, encounters and all gameplay results are authoritative. Queues and message rates are bounded; up to 128 profiles can be connected.
- `internal/storage` stores one SQLite record per rider, keyed to a unique Discord user ID, and hashed session tokens in a separate table. Versioned migrations upgrade older databases. WAL keeps a single database; each important action commits atomically. Ordinary movement is saved every five seconds and on disconnect or graceful shutdown; first visits are saved when entering a location. Old saves start with only the saved district marked visited.
- `internal/client` renders the entire interface in an Ebitengine canvas. Ebitengine tracks touch IDs, keyboard, and mouse input; browser glue covers startup, fetching, and focus/cancel events. Server snapshots take effect immediately in the authoritative client model, while a bounded sequence of already-resolved battle events and scene fades controls what is visible. The server never waits for animations. Maps, sprites, battle backgrounds, and sounds load as needed.
- Text uses Ebitengine `text/v2` with pixel fonts embedded in the client at their native sizes. Galmuri11 (12 px) is used for body text, menus, and dialogue, Galmuri11 Bold for headings, speakers, and monster names, and Galmuri9 (10 px) for secondary text, gauges, and map labels. Silkscreen is used only for the LOWTIDE wordmark. Full hinting keeps advances and kerning on whole pixels; text is measured, wrapped, and truncated by pixel width.

## Credits

Fonts are licensed under the SIL Open Font License 1.1: [Galmuri](https://github.com/quiple/galmuri) by Lee Minseo and [Silkscreen](https://github.com/googlefonts/silkscreen) by Jason Kottke. Latin subsets, licenses, and the subsetting command are in `internal/client/fonts/`. Monsters, items, the Pocket Atlas, interface art and sound are original and generated by `tools/assetgen`.

The overworld, characters, buildings, gym interiors and battle backdrops use [Liberated Pixel Cup](https://lpc.opengameart.org/) artwork by bluecarrot16, Lanea Zimmerman (Sharm), Daniel Armstrong, William Thompson, Johann Charlot, Stephen Challener (Redshrike), Eliza Wyatt, the Universal LPC Spritesheet Character Generator contributors and others, under CC0, CC-BY 3.0, OGA-BY 3.0 and CC-BY-SA 3.0/4.0. Lowtide's prepared sheets are distributed under CC-BY-SA 4.0. That artwork license is separate from the code. Full per-file and per-layer attribution is in [`art/CREDITS.md`](art/CREDITS.md), at `/credits` (public, and linked from the sign-in page and Guide → Account → Artwork credits), and the pipeline is described in [`art/README.md`](art/README.md).

## Verification and sizing

`make test` covers combat, capture, party ownership, item purchases, map connectivity, all three badges, SQLite WAL reopen and schema migration, simultaneous clients, movement replication, malformed/oversized packets, origin rejection, and reconnects. Discord sign-in tests use a fake Discord that checks client credentials, the redirect URI, single-use codes, and PKCE. They cover gated pages and WebSockets, one rider per Discord ID across renames and concurrent sign-ins, rejected, replayed, expired, or denied `state` values, expired and revoked sessions, logout, restarts, device switching, and cookie attributes over HTTP and HTTPS. To fuzz the binary decoder or benchmark server replication:

```sh
go test ./internal/protocol -run '^$' -fuzz FuzzDecode -fuzztime=2s
go test ./internal/server -run '^$' -bench BenchmarkReplicate64Moving -benchmem
```

The optional Chromium smoke test runs the real server against a small fake Discord (the test-only `DISCORD_URL` variable replaces `https://discord.com`) and signs in through the real sign-in page. It uses separate desktop and mobile browser contexts. It checks held and canceled touches, a second finger, keyboard movement, map fades, atlas selection and gestures, duels, the shop, wild and trainer introductions, capture, fainting, level-up and defeat recovery. It also checks visits after a server restart, logging out, and switching Discord accounts:

```sh
python -m pip install playwright msgpack
python -m playwright install chromium
make
python tools/browser_smoke.py
```

The smoke test writes screenshots in `build/` and also checks the public credits page. `python tools/screenshots.py DIR` captures every town, route and gym, and `go run ./tools/scenepreview -out build/scenes` renders whole maps. To reproduce the art contact sheet, run `python tools/assetgen/generate.py internal/web/dist/assets build/contact.png` after `make`.

**Movement diagnostics:** turn them on under **Guide → Account → Diagnostics**, then return to the overworld. The overlay is off by default and shows FPS/TPS, WebSocket RTT and traffic, movement acknowledgments and rejections, pending inputs, corrections, server receipt-to-processing time, draw time, allocations, GC cycles and texture creation. `python tools/movement_smoke.py` exercises held touch under loopback, 50/100/200 ms simulated RTT, and jitter, and checks collision and reconnection. Set `LOWTIDE_SMOKE_HOST` to a local interface address to bind the test server there instead.

**Online riders and friendly duels:** Guide → Online lists connected riders and their locations. Tap a nearby rider, talk when no NPC or sign takes precedence, or select a nearby rider in Guide to view a profile or challenge them. A challenge expires after 22 seconds. The turn limit is 30 seconds: if only one rider locked in a choice, that rider wins; no choices means a draw; missing a mandatory replacement forfeits. Disconnects pause the clock and each rider has up to 12 cumulative seconds to reconnect, including when switching devices. If both are away when grace expires, the duel is a draw. Restarting cancels unfinished duels. Your overworld party, inventory and progression are untouched, and completed results update both players' win/loss/completion records atomically.

| Measurement | Result |
|---|---:|
| WASM, gzip transfer | 4.36 MB (18.17 MB uncompressed), including about 115 KB of fonts |
| Del Mar overworld graphics (terrain, props, ground, decals, water, town buildings and four character sheets) | 114 KB |
| All PNGs and WAVs | 442 KB |
| Two-client browser smoke, eight local moves | 224 bytes received in 8 WebSocket messages, excluding framing and transport overhead |
| 64 clustered riders, one changing direction per simulation tick | 0.13–0.21 ms per replication pass; approximately 75 payload bytes per changed client update |

The benchmark ran on a Ryzen 5 5600X and measures avatar replication, not full production capacity or database latency. Chromium was tested with desktop and mobile touch layouts. Physical iOS Safari, device FPS, and real cellular latency were not verified. The gzip WASM still exceeds the approximate 3 MB target. The game has twelve original sound effects and no background music.

Recommended next steps: test on physical iPhones over Wi-Fi and cellular, tune early-game capture and gym difficulty with playtesters, then profile the WASM bundle on low-end phones.
