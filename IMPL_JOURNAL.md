# straightlight-go — Implementation Journal

**Session:** 2026-11-29  
**Project:** Go port of `straightlight-scan` from Python reference  
**Author:** Bob (AI assistant)

---

## Legend

| Marker | Meaning |
|--------|---------|
| 🔴 Build error | Caught by the compiler / linker before any run |
| 🔵 Self-discovered | Found at first runtime or visual inspection |
| 🟣 User-reported | Pointed out by the user |

---

## 1. FITS reading — cgo / cfitsio integration

### 🔴 Missing cfitsio header include path

The initial cgo preamble used `#cgo LDFLAGS: -lcfitsio` with no `CFLAGS`, so the
compiler could not find `fitsio.h` on the Homebrew ARM64 layout
(`/opt/homebrew/include/`).

**Fix:** added `#cgo CFLAGS: -I/opt/homebrew/include` and `-L/opt/homebrew/lib`.

**Cause:** The `IMPL_GOLANG.md` document showed a generic `-lcfitsio` line that
works when cfitsio is in a system path. On macOS ARM64 with Homebrew the prefix
is non-standard. A platform-specific detail not visible from the spec or impl
document.

---

### 🔴 cfitsio `fits_*` names are C macros — invisible to cgo

The IMPL document (and cfitsio documentation) shows functions like
`fits_open_file`, `fits_read_img`, etc. On this installation they are defined in
`longnam.h` as preprocessor macros that expand to the underlying `ff*` symbol
names (e.g. `ffopen`, `ffgpv`). cgo cannot resolve C macros — only real function
declarations.

A first attempt to include `longnam.h` directly in the cgo preamble still did not
work, because cgo performs symbol resolution, not macro expansion.

**Fix:** rewrote all cfitsio calls to use the underlying `ff*` names directly:

| `fits_*` alias | Underlying symbol used |
|---|---|
| `fits_open_file` | `ffopen` |
| `fits_close_file` | `ffclos` |
| `fits_get_img_dim` | `ffgidm` |
| `fits_get_img_size` | `ffgisz` |
| `fits_read_img` | `ffgpv` |
| `fits_read_key` | `ffgky` |
| `fits_get_errstatus` | `ffgerr` |

**Cause:** The macro aliasing is a cfitsio implementation detail that the IMPL
document correctly abstracted away. The only clean fix for cgo is to bypass the
macro layer entirely and call the `ff*` symbols directly.

---

## 2. Detection algorithm

### 🔵 Summary line counted blob occurrences, not frames

The report summary printed `55 sustained, 0 isolated` instead of the expected
`51 sustained, 0 isolated`. The `nSustained`/`nIsolated` counters were inside
the per-blob inner loop. Some late frames (463–466) have two simultaneous blobs
(`top` and `bottom-right`), so those frames were counted twice.

**Fix:** moved the counter increment to once per frame, keyed on
`res.Blobs[0].Persistence`.

**Cause:** SPEC §7.4 gives the example `51 with stray light (51 sustained, 0
isolated)`, meaning *frames*, not blob instances. The intent was clear in
retrospect but I initially wired the counter inside the blob loop. Caught
immediately when the first real dataset produced 55 instead of 51.

---

## 3. Timeline visualisation

### 🔵 Y axis blown to 500%+ by oversized polygon vertices

The sustained-run shading rectangle was drawn using a `plotter.Line` closed
polygon with its top vertices set to `yAxisMax * 10` (intended as "clip to
axis"). gonum expands the axis to fit all data before rendering, so the explicit
`p.Y.Max` assignment was overridden and the axis became ~500%.

**Fix (iteration 1):** used `yAxisMax` for the polygon top.  
**Fix (iteration 2):** switched from `plotter.Line` to `plotter.Polygon` (see
below), making the axis issue moot.

**Cause:** gonum does not clip polygon data to the declared axis range before
computing axis bounds. The "use a large number and let it clip" trick works in
matplotlib (which separates data range from display range) but not in gonum.

---

### 🔵 `plotter.Line` FillColor fills below the path, not the polygon interior

Even after fixing the Y axis, the shading appeared as a large opaque block.
`plotter.Line` with `FillColor` fills the area *below the drawn polyline to the
axis baseline* — not the interior of a closed polygon. The IMPL document
suggested this as an approximation, but with a closed rectangle the fill
semantics produced an unexpected result.

**Fix:** replaced `plotter.NewLine` with `plotter.NewPolygon`, which fills the
polygon interior correctly and honours the `Color` alpha channel.

**Cause:** `plotter.Polygon` exists in gonum v0.17 (the version actually
installed) but the IMPL document noted it "does not exist" and suggested the
`Line` workaround. Checking the installed module directly revealed the correct
type.

---

### 🔵 Per-edge scatter radius used group average, not per-point area

The initial scatter implementation grouped all detected frames by edge label and
created one `plotter.Scatter` per edge with a fixed radius derived from the
group's average area. This lost the area-proportional sizing required by SPEC
§10.2 ¶3.

**Fix:** switched to one `plotter.Scatter` per detected frame (single-point XYs
slice), each with its own radius computed from its actual `areaPct[i]` value.

**Cause:** gonum's `Scatter` applies one `GlyphStyle` to all points in a single
plotter instance. Per-point radii require per-point plotters. With only ~51
detected frames this is perfectly efficient.

---

### 🟣 Legend missing entirely

The initial implementation omitted the legend. SPEC §10.2 item 4 requires one
coloured patch per edge label that appears in the results, plus one entry for
"sustained run".

**Fix:** added `p.Legend.Add()` calls using:
- `plotter.Polygon` for the "sustained run" swatch
- Single-point `plotter.Scatter` instances for each distinct edge label, emitted
  in the stable order defined in the spec colour table

**Cause:** Pure oversight during initial coding — all chart elements (shading,
step line, scatter) were implemented but the legend pass was forgotten. Pointed
out by the user on first visual inspection.

---

## 4. Summary table

| # | Area | Issue | Discovered by | SPEC § |
|---|------|-------|---------------|--------|
| 1 | FITS / cgo | Missing Homebrew include/lib path in cgo flags | Build error | — |
| 2 | FITS / cgo | `fits_*` names are macros; must use `ff*` directly | Build error | — |
| 3 | CLI / report | Summary counted blob instances instead of frames | First real run | §7.4 |
| 4 | Timeline | Y axis expanded to 500%+ due to oversized polygon vertices | First plot render | §10.2 |
| 5 | Timeline | `plotter.Line` FillColor wrong for closed rectangle; switched to `plotter.Polygon` | Visual inspection | §10.2 |
| 6 | Timeline | Per-edge scatter used group-average radius; switched to per-point scatters | Visual inspection | §10.2 |
| 7 | Timeline | Legend missing entirely | **User** | §10.2 ¶4 |

---

## 5. Things that worked first time

- NAXIS=2 Bayer subsampling (all four patterns) and NAXIS=3 RGB plane extraction
- BZERO/BSCALE applied automatically via `TFLOAT` read mode
- Robust 1st/99th-percentile normalisation
- Separable O(h·w) box-filter dilation with prefix sums
- Two-pass 4-connected union-find component labelling with path compression
- All three component gates (area fraction, red density, edge attachment)
- Edge label assignment (all 8 cases including corners)
- Persistence annotation with maximal-run detection
- Parallel scan with `errgroup` + semaphore, sort-before-annotate
- CLI flags, report formatting (widths, symbols `~`/`·`), reject list (paths/siril)
- Detection counts matching the reference exactly: 466 frames, 51 detected, 51 sustained
- Per-frame PNG panel (greyscale, z-scale, mask overlay, zoom crop)
- viz-dir resolution and timeline file saving
