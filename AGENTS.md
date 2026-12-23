# Development principles

## Keep it small and correct

* Choose the simplest correct implementation with the least code. Do not trade
  correctness, security, or required behavior for simplicity.
* Investigate existing solutions before writing substantial custom code. Prefer
  maintained Go libraries and the standard library over reinventing solved problems.
* Use idiomatic modern Go and ordinary constructors with explicit dependencies.
  Keep application state out of mutable package globals.
* Prefer composition. Avoid DI frameworks, unnecessary interfaces, factories,
  speculative abstractions, and package proliferation. Do not add interfaces
  solely for tests or hypothetical future implementations.
* Preserve existing gameplay, controls, saves, and development tooling. Reuse
  the current game, networking, persistence, and rendering code. Avoid unrelated
  refactors and speculative features.
* Surface errors clearly. Do not hide failures behind silent defaults, stubs,
  skipped work, or success-shaped responses.

## Preserve the architecture

* Keep the server and client in Go. Ship one native server executable with an
  embedded Ebitengine browser WASM client, one SQLite database, and minimal
  JavaScript for browser interop.
* The server owns gameplay state. Treat clients as untrusted and validate
  gameplay intentions, session ownership, and WebSocket origins. Bound sockets,
  queues, message sizes, and request rates.
* Preserve independent progression, private battles, and nearby player
  replication. Keep important saves atomic and avoid querying SQLite on every
  simulation tick.
* Keep gameplay content data-driven where straightforward. Keep browser assets
  original, reproducible, and loaded as needed. Preserve mobile touch controls
  and desktop keyboard play.
* Third-party art lives only in `art/` with verified licenses (no GPL-only or
  noncommercial art). Record every used file in `art/manifest.json` or
  `art/characters.json`, regenerate `art/CREDITS.md` and
  `art/upstream/SHA256SUMS`, and keep it separate from the code license.
  `internal/scenery` turns gameplay tiles into visuals only; it must never
  change collision, encounters, or coordinates.

## Verify real behavior

* Use `github.com/stretchr/testify/require` for checks that must pass before
  proceeding and `github.com/stretchr/testify/assert` for independent checks in
  Go tests. Keep native Go fuzzing and benchmarking.
* Prioritize end-to-end tests with the actual compiled server and WASM client,
  real browser contexts and WebSockets, and a temporary SQLite database. Do not
  mock major components.
* Inspect real rendered output at desktop and mobile viewport sizes for
  user-visible changes. Assert movement, gameplay, isolation, and persistence,
  not just successful HTTP calls or compilation.
* Use isolated test data, deterministic synchronization, explicit timeouts,
  and reliable process/socket cleanup. Prefer waiting for observable state to
  fixed sleeps.
* Add focused regression coverage for fixes. Run the smallest relevant tests
  first, then broader suites for changes affecting shared behavior.
* Never weaken, delete, or skip failing tests to get green results. Investigate
  and fix the root cause. Distinguish verified behavior from assumptions.
* Run `make test` for a build and race-checked Go tests. For meaningful runtime
  changes, also run `python tools/browser_smoke.py` after building and setting
  up Playwright as documented in [ARCHITECTURE.md](ARCHITECTURE.md).
* Put client screen geometry in `internal/client/layout.go` as pure functions so
  `layout_test.go` can check it at every viewport. For UI layout changes, also run
  `python tools/layout_smoke.py` and look at portrait and landscape screenshots.
* `MONSTERS.md` is generated. After changing species, moves or encounters, run
  `make docs` and commit the result; `make test` runs `make docs-check`. Monster
  sprites are committed in `assets/monsters`; redraw them with `make monster-sprites`.

Use `gofmt` on Go changes. Build the embedded assets before using direct Go
commands on the whole project:

```sh
make
go test -count=1 ./...
go test -race -count=1 ./...
go vet ./...
```

## Keep history and releases safe

* Keep commits focused on meaningful, working milestones and validate them
  before committing.
* Treat Git history as append-only: no amend, rebase, squash, history resets,
  or force-push. Fix mistakes with new commits and preserve unrelated changes.
* Create or push release tags only when requested. Never move an existing tag.
* Keep dependency versions pinned. Release the self-hostable server executable
  without adding unnecessary distribution infrastructure. Do not commit save
  databases or generated build artifacts.
* Continue through implementation, testing, and debugging rather than stopping
  at scaffolding. Report genuine blockers and unverified behavior.

Read [ARCHITECTURE.md](ARCHITECTURE.md) for the architecture, build prerequisites, commands,
and test coverage.
