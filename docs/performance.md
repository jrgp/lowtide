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
server or `lowtide.db`. It plans walking routes on this repository's maps
(`go run ./tools/contentreport -maps`), so compare builds whose maps match.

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

- **sizes**: the deployed WASM, raw, gzip and Brotli, and every client asset.
- **load**: cold (empty cache) and warm reloads until interactive. That is the first
  frame on which a held D-pad key makes the client send a move. It also records the
  navigation timings, when the WASM arrived and was instantiated, when the socket opened,
  the first state, request counts, bytes transferred and memory.
- **tours**: fast travel to every outdoor map, twice (cold, then with its assets cached),
  timed from the travel intent leaving the page until the client is interactive on the
  new map. It also records the server reply time, the longest frame, and the asset fetch
  times.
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

## Results: v0.0.12, the overhaul and the optimized build

These are the measurements for the presentation optimization:

| Build | Commit |
|---|---|
| v0.0.12, the last release before the world overhaul | `06a54dd` |
| The completed overhaul | `994a7ee` |
| The optimized build | `d9a7c22` |

v0.0.13 was tagged partway through the overhaul and already contains most of it, so
v0.0.12 is the baseline.

The host was 4 vCPUs and 7 GB of RAM running Fedora 44, with headless Chromium 161
(Playwright 1.66) and SwiftShader WebGL. The only other process was an idle Lowtide
server on another port.

The main run used the default suites at 1× (`--dpr 1`). Each build had:

- 7 local, 5 4G and 3 3G cold/warm load pairs;
- three local tours over the 19 outdoor maps;
- one 4G and one 3G tour;
- 3 battles, 40 input taps and 8 crowd bots.

Phone-density frame times come from a separate `--suites walk,input --maps 0,12,13 --dpr
3` run. Percentages are against v0.0.12.

| Metric | v0.0.12 | Overhaul | Optimized |
|---|---|---|---|
| WASM transfer (gzip) | 4.58 MB | 4.65 MB (+1%) | 4.65 MB (+1%) |
| Client assets deployed (lazy-loaded) | 935 kB | 1.28 MB (+37%) | 1.28 MB (+37%) |
| Cold load to interactive, local, median | 867 ms | 935 ms (+8%) | 930 ms (+7%) |
| Warm load to interactive, local, median | 625 ms | 679 ms (+9%) | 626 ms (+0%) |
| Cold load to interactive, 4G, median | 6.24 s | 6.47 s (+4%) | 6.45 s (+3%) |
| Cold load to interactive, 3G, median | 32.3 s | 33.3 s (+3%) | 33.3 s (+3%) |
| Fast travel to a new map, local, median | 578 ms | 619 ms (+7%) | 600 ms (+4%) |
| Fast travel to a visited map, local, median | 529 ms | 533 ms (+1%) | 526 ms (−1%) |
| Fast travel to a new map, 4G, median | 949 ms | 984 ms (+4%) | 959 ms (+1%) |
| Fast travel to a new map, 3G, median | 2.24 s | 2.32 s (+4%) | 2.30 s (+3%) |
| Walking map change, local, median | 517 ms | 497 ms (−4%) | 483 ms (−7%) |
| Walking map change, 4G, median | 725 ms | 717 ms (−1%) | 736 ms (+2%) |
| Fleeing a battle until the rider can walk | ≈455 ms | ≈1065 ms | ≈1030 ms |
| Walking FPS at 1×, all towns | 42.9 | 34.5 (−20%) | 37.3 (−13%) |
| Walking frame time at 1×, p99, median of towns | 33.4 ms | 50.0 ms | 33.5 ms |
| Frames over 33 ms at 1×, all towns | 409 | 775 (+89%) | 604 (+48%) |
| Walking FPS at 3× | 11.5 | 7.8 (−32%) | 10.0 (−13%) |
| Walking frame time at 3×, median / p95 | 83 / 100 ms | 117 / 150 ms | 100 / 117 ms |
| GPU time per frame at 3×, Tahoe walk | 78 ms | 117 ms | 93 ms |
| Game frame callback (CPU), p95 | 2.2 ms | 2.4 ms | 2.4 ms |
| Key to move sent, median | 1.6 ms | 2.0 ms | 1.8 ms |
| Key to moved frame drawn, 1×, median / p95 | 22.5 / 24.9 ms | 27.9 / 34.5 ms | 25.6 / 30.6 ms |
| Key to moved frame drawn, 3×, median / p95 | 86 / 91 ms | 126 / 141 ms | 101 / 108 ms |
| Walking FPS with 8 other riders, 1× | 45.9 | 36.6 | 39.8 |
| WASM memory after visiting every town | 51.9 MB | 67.6 MB (+30%) | 67.6 MB (+30%) |
| Bytes after visiting every town | 5.38 MB | 5.66 MB (+5%) | 5.67 MB (+5%) |

Fast-travel and map-change times vary by ±50 ms between maps and runs, so differences
under about 5% are noise. Every version spends about 415 ms of each map change in its fade
animation. The flee-to-walk time is longer because the overhaul's battle dialogue makes
its last line ("Got away safely!") readable before a press can skip it. That is a
deliberate presentation change, not a performance cost.

### What the profiles showed

- **Frames are GPU-bound.** The game's per-frame work, about 2.4 ms, is unchanged. Chrome
  traces show the renderer waiting on the GPU process. In software-rendered Chromium, the
  GPU spent 23.4 ms per 1× frame in the overhaul against 18.5 ms in v0.0.12.
- **The overhaul draws at device resolution.** At 3× that is 1170×2532 instead of v0.0.12's
  480×1040 scaled by the browser. The before-optimization 3× frame had:
  - a full-screen clear plus background fill: 19.6 ms;
  - the world layer scaled through the pixelated-filter shader: 17.4 ms;
  - the interface layer: 24 ms;
  - Ebitengine's two final canvas passes: 47 ms.
- **Fixed:** the clear and fill now cover only the area around the opaque world layer,
  and whole-number scales use nearest sampling. This took 3× GPU time from 117 to 93 ms
  per frame, with pixel-identical screenshots.
- **Not changed:** drawing the overworld into its layer costs 10 ms per 1× frame against
  4 ms before. That is the 32-pixel LPC art, with water and foam drawn over the ground;
  off-screen sprites are already culled.
- **Not changed:** the interface layer is scaled by a non-whole factor (for example 4.875
  at 3×), so it needs the pixelated filter to keep its pixels even.
- **Not changed:** Ebitengine's final passes are inside the engine.
- **Memory:** the overhaul's art sheets decode to 72 MB of pixels, against 51 MB before,
  in total. `props.png` alone is 5 MB and `shore.png` 4.5 MB. The WASM heap grows to hold
  each decode while it happens. It levels off after the first few towns, so memory stays
  bounded.
- **Ruled out:** loading, HTTP caching and transitions are at parity with v0.0.12. WASM
  and immutable asset caching are unchanged. Warm reloads transfer under 8 kB. Map JSON
  is a few kB per map and is cached in memory for the session.

### Remaining differences

- In software rendering, walking is still 13% slower than v0.0.12 at both densities.
  This is the price of drawing larger art and a separate interface layer at the screen's
  own resolution, which is what keeps the art sharp. A phone GPU has far more fill rate
  than SwiftShader, so the gap there is likely much smaller. It couldn't be measured,
  because no iPhone or WebKit was available.
- WASM memory is 30% higher, from the larger art.
- A first visit to a map loads about 0.3 MB more art over a whole tour. Fast travel to a
  new map is within 1–4% of v0.0.12.
