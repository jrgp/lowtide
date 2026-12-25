# Performance benchmarks

`tools/perf_bench.py` measures a Lowtide build in headless Chromium (Playwright) and writes
the results as JSON; `--compare` turns several result files into Markdown tables. It needs
no client changes: everything is measured in the page (requestAnimationFrame timestamps,
Resource Timing, wrappers around `WebSocket`, `requestAnimationFrame` and WebGL) or
through the Chrome DevTools Protocol. The same script therefore measures old releases too.

## Running it

Build each version in its own git worktree with the usual production build, then run the
harness from this repository against each one. It starts that worktree's server on its
own port and a scratch database under `build/perf/<label>`; it never touches another
server or `lowtide.db`.

```sh
git worktree add ../lowtide-v0.0.12 v0.0.12 && make -C ../lowtide-v0.0.12
python tools/perf_bench.py --root ../lowtide-v0.0.12 --label v0.0.12 --dpr 1 --out build/perf/base.json
python tools/perf_bench.py --root . --label head --dpr 1 --out build/perf/head.json
python tools/perf_bench.py --compare build/perf/base.json build/perf/head.json
```

Use `--suites`, `--profiles`, `--maps`, `--loads` and `--tours` to run a subset. For
example, `--suites walk,input --maps 0,12,13 --profiles local --tours local=1 --dpr 3`
gives a quick frame-time comparison at phone pixel density. Run benchmarks one at a time
on an otherwise idle machine.

## What it measures

The page is a 390×844 phone viewport (touch, mobile) at the chosen device pixel ratio.
Riders are new accounts with an imported save.

- **sizes**: the deployed WASM, raw and gzip, and every client asset.
- **load**: cold (empty cache) and warm reloads until interactive. That is the first
  frame on which a held D-pad key makes the client send a move. It also records the
  navigation timings, when the WASM arrived and was instantiated, when the socket opened,
  the first state, request counts, bytes transferred and memory.
- **tours**: fast travel to every outdoor map, twice (cold, then with its assets cached),
  timed from the travel intent leaving the page until the client is interactive on the
  new map. It also records the server reply time, the longest frame, and the map JSON and
  asset fetch times.
  - In the first local tour, it walks each town's longest route there and back, holding
    keys like a player. It records frame-time distribution, FPS, game-callback time, draw
    calls, step cadence, main-thread CPU and memory per map.
- **exits** and **doors**: walking map changes over town edges and through doors, and
  back.
- **battle**: wild battle entry, and fleeing back to the overworld (until interactive).
- **input**: tapping left and right on open ground. It times each key until the move is
  sent, and until the first frame drawn after it.
- **crowd**: walking alone, then with 8 other riders (raw WebSocket bots) walking around
  the same map.

Network profiles use DevTools throttling for HTTP:

| Profile | Latency | Download | Upload |
|---|---|---|---|
| `4g` | 150 ms | 9 Mbps | 1.5 Mbps |
| `3g` | 562.5 ms | 1.44 Mbps | 675 kbps |

DevTools throttling doesn't apply to WebSocket frames. The page wrapper therefore holds
each frame for half the profile's latency, in each direction, preserving order. Under
`3g`, only loads and fast travel are measured, because the 1.1 s round trip stalls the
exit-walking script.

## Limitations

- Headless Chromium renders WebGL with SwiftShader, a CPU rasterizer. Frame times
  therefore reflect GPU fill cost far more than on a phone GPU. The game's own per-frame
  CPU work (the requestAnimationFrame callback) is reported separately. Compare frame
  times between builds, not with real devices.
- WebKit can't run on the Fedora benchmark host. Safari and iPhone behaviour, including
  memory limits and GPU speed, isn't measured.
- Latency and bandwidth are emulated on loopback; there is no packet loss.
