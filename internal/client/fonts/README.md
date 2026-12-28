# Lowtide fonts

Lowtide uses two redistributable pixel font families; the WASM client embeds the Galmuri faces:

| File | Family | Use | Author | License |
|---|---|---|---|---|
| `Galmuri11.ttf` | Galmuri 2.40.4 | Body text, dialogue, buttons and menus (12 px) | Lee Minseo ([quiple/galmuri](https://github.com/quiple/galmuri)) | SIL OFL 1.1, `OFL-Galmuri.txt` |
| `Galmuri11-Bold.ttf` | Galmuri 2.40.4 | Headings, speakers and monster names (12 px) | Lee Minseo | SIL OFL 1.1, `OFL-Galmuri.txt` |
| `Galmuri9.ttf` | Galmuri 2.40.4 | Secondary text, gauges and map labels (10 px) | Lee Minseo | SIL OFL 1.1, `OFL-Galmuri.txt` |
| `Silkscreen-Regular.ttf` | Silkscreen 1.001 | The sign page, landing page and building signs; not drawn by the client, whose wordmark is a pixel drawing in `palette.go` | Jason Kottke and the Silkscreen Project Authors ([googlefonts/silkscreen](https://github.com/googlefonts/silkscreen)) | SIL OFL 1.1, `OFL-Silkscreen.txt` |

Neither license declares a Reserved Font Name. The upstream files include Korean and Japanese glyphs (about 12 MB), so they were subset to Latin with fontTools. All original name-table entries, including copyright and license metadata, were kept:

```sh
pyftsubset FONT.ttf --unicodes='U+0020-007E,U+00A0-00FF,U+2013-2014,U+2018-201F,U+2022,U+2026,U+2190-2193,U+2665,U+2605' \
  --layout-features='*' --name-IDs='*' --name-languages='*' --notdef-outline --output-file=FONT.ttf
```

Sources: `Galmuri-v2.40.4.zip` from the Galmuri GitHub release and `ofl/silkscreen/Silkscreen-Regular.ttf` from the Google Fonts repository.
