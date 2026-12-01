# TECHNICAL.md — Go implementation notes

This document covers Go-specific design decisions, non-obvious implementation
details, and known constraints. Read `SPEC.md` first for the behavioural
specification.

---

## Prerequisites

```bash
brew install cfitsio libraw        # macOS (Homebrew)
apt-get install libcfitsio-dev libraw-dev  # Debian / Ubuntu
go version                         # requires >= 1.22
```

---

## Module

```
github.com/jguillaumes/straightlight-go
```

Dependencies (see `go.mod`):

| Package | Purpose |
|---|---|
| `gonum.org/v1/plot` | Timeline PNG rendering |
| `golang.org/x/sync/errgroup` | Parallel file scanning |
| `golang.org/x/image` | Font rendering in per-frame panels |

---

## Package layout

```
cmd/straightlight-scan/main.go   CLI, report, reject list, viz dispatch
internal/fits/fits.go            cgo wrapper — FITS reading (cfitsio)
internal/raw/raw.go              cgo wrapper — camera raw reading (libraw)
internal/detect/detect.go        Detection pipeline — pure Go, no cgo
internal/viz/panel.go            Per-frame PNG panels — stdlib only
internal/viz/timeline.go         Timeline PNG — gonum/plot
```

---

## `internal/fits` — cgo / cfitsio notes

### Why `ff*` function names instead of `fits_*`

cfitsio's public API (`fits_open_file`, `fits_read_img`, etc.) is defined in
`longnam.h` as C preprocessor macros that expand to the underlying `ff*` symbol
names. cgo performs symbol resolution, not macro expansion, so the `fits_*`
names are invisible to it.

All cfitsio calls therefore use the `ff*` symbols directly:

| Public alias | Symbol used |
|---|---|
| `fits_open_file` | `ffopen` |
| `fits_close_file` | `ffclos` |
| `fits_get_img_dim` | `ffgidm` |
| `fits_get_img_size` | `ffgisz` |
| `fits_read_img` | `ffgpv` |
| `fits_read_key` | `ffgky` |
| `fits_get_errstatus` | `ffgerr` |

### cgo preamble

The preamble hard-codes the Homebrew prefix (`/opt/homebrew`). On Linux with a
system cfitsio, remove those flags and the defaults (`-lcfitsio`) suffice:

```go
// #cgo CFLAGS: -I/opt/homebrew/include
// #cgo LDFLAGS: -L/opt/homebrew/lib -lcfitsio
// #include <fitsio.h>
// #include <stdlib.h>
```

### BZERO / BSCALE

cfitsio applies BZERO and BSCALE automatically when reading pixels with the
`TFLOAT` datatype code. No manual scaling is needed. This is the idiomatic
approach and is documented in the cfitsio programmer's guide.

### Array layout

- **NAXIS=2**: row-major, `data[row * width + col]`. `NAXIS1` = number of
  columns (fastest axis), `NAXIS2` = number of rows.
- **NAXIS=3**: `data[plane * height * width + row * width + col]`. Plane 0 = R,
  plane 1 = G, plane 2 = B (Siril/PixInsight convention).

---

## `internal/raw` — cgo / libraw notes

### Why `libraw_r` (thread-safe variant)

libraw ships two library variants: `libraw` (not thread-safe) and `libraw_r`
(reentrant, all state in a `libraw_data_t*` handle). Because the tool processes
files in parallel (one goroutine per CPU core), `libraw_r` is required. The cgo
preamble links against it:

```go
// #cgo CFLAGS: -I/opt/homebrew/include
// #cgo LDFLAGS: -L/opt/homebrew/lib -lraw_r
// #include <libraw/libraw.h>
// #include <stdlib.h>
```

### Bayer pattern detection

libraw exposes `libraw_COLOR(lr, row, col)` which returns the colour channel
(0=R, 1=G, 2=B, 3=G2) at a given `(row%2, col%2)` position in the Bayer
mosaic. We probe the four positions of a 2×2 cell to find the R and B offsets
rather than decoding the `filters` bitfield directly — simpler and
manufacturer-agnostic.

### Black level subtraction

`libraw_subtract_black(lr)` subtracts per-channel black levels (`cblack[]` +
`black`) from `rawdata.raw_image` in-place, before we read pixel values. This
is equivalent to what `dcraw -k` does. The result is a true-zero-offset mosaic
suitable for ratio arithmetic.

### Active area margins

Cameras expose only a subset of the sensor as the "active" image:
`sizes.top_margin` and `sizes.left_margin` give the offset into `raw_image`
(which covers the full `raw_height × raw_width` sensor readout). We index
using `topMargin + 2*srcRow + rowOffset` to stay within the active area.

### Pixel pointer arithmetic

`rawdata.raw_image` is a `ushort*`. Because cgo does not support pointer
arithmetic on C array types, we use `unsafe.Pointer` + `uintptr` offsets
(multiplied by 2 for `sizeof(ushort)`):

```go
val := float32(*(*C.ushort)(unsafe.Pointer(
    uintptr(unsafe.Pointer(rawImg)) + uintptr(row*rawW+col)*2)))
```

### Cross-compilation

As with cfitsio, cross-compiling requires a matching C cross-toolchain and
a target-architecture libraw installation. The `libraw_r.a` static archive
(available in the Homebrew formula) can be used for static linking.

---

## `internal/detect` — algorithm notes

### Background colour balance (§3.1b)

`medianRatio` sorts all per-pixel `R[i]/(B[i]+ε)` values and returns the
median. For a 2M-pixel frame this is a ~16 MB sort, comparable in cost to the
`robustNormalise` sort already performed. The result (`bg_ratio`) is used as a
per-frame denominator so that `ratio_threshold` is interpreted relative to the
frame's own colour balance rather than as an absolute ADU ratio.

This fixes false positives on cameras whose native R/B response differs from
1.0 (ZWO ASI585MC at gain 200 has bg_ratio ≈ 2.0; Canon DSLRs typically ≈ 2.0–2.5).

### Percentile computation (§3.1)

The 1st and 99th percentiles are computed by sorting a full copy of the R plane:

```go
lo := sorted[n/100]
hi := sorted[n*99/100]
```

Integer division gives `floor(n/100)` and `floor(n*99/100)`, matching the
Python `numpy.percentile` default (`linear` interpolation, effectively index
`floor`) for large arrays.

### Box-filter dilation (§3.3)

Dilation uses two 1D prefix-sum passes (horizontal then vertical). The kernel
half-width is:

```
effectiveRadius = min(closingRadius, min(h, w) / 10)
effectiveRadius = max(effectiveRadius, 1)
```

The vertical pass requires iterating columns in a strided pattern; the
implementation copies each column into a temporary slice, applies the filter,
and writes back — avoiding transposition overhead.

### Union-find (§3.4)

Path compression uses the "halving" variant (`parent[x] = parent[parent[x]]`)
rather than full path compression. This avoids recursion and is cache-friendlier
for large arrays.

The parent slice is pre-allocated to `h*w/2 + 10` and grown on demand via
`append`. In practice the number of provisional labels is well below `h*w/2`
for natural images.

### Component stats accumulation

All component statistics (dilated area, red pixel count, bounding box) are
accumulated in a single row-major pass over the label array using a `map[int32]*compStats`.
The map lookup cost is negligible compared to the per-pixel work.

### Parallel scan

```go
sem := make(chan struct{}, runtime.NumCPU())
var g errgroup.Group
for i, f := range files {
    i, f := i, f
    g.Go(func() error {
        sem <- struct{}{}
        defer func() { <-sem }()
        results[i] = Detect(f, p)
        return nil
    })
}
```

Results are written to pre-allocated indices — no mutex needed. After
`g.Wait()`, results are sorted by absolute path before `AnnotatePersistence` is
called, ensuring lexicographic order regardless of goroutine completion order.

---

## `internal/viz/panel` — per-frame PNG

The panel uses only the Go standard library plus `golang.org/x/image`:

- **Greyscale rendering**: Z-scale stretch (2nd/98th percentile of a 1000-point
  sample), clamped to `uint8`.
- **Mask overlay**: Porter-Duff "over" compositing per pixel where mask is true.
  Colour is determined by the first blob's persistence:
  - `sustained` → red `{255, 50, 50, 90}`
  - `isolated` → orange `{255, 165, 0, 90}`
  - `unknown` → yellow `{255, 255, 0, 90}`
- **Scaling**: `golang.org/x/image/draw.NearestNeighbor.Scale` fits each panel
  into 700×400 preserving aspect ratio (letterboxed on black).
- **Text**: `golang.org/x/image/font/basicfont.Face7x13`.

Panel layout: `1400 × (nBlobs * (400 + 20) + 24)` pixels.

---

## `internal/viz/timeline` — gonum/plot notes

### Sustained-run shading

`plotter.Polygon` (available in gonum v0.17+) is used for the shading
rectangles. `plotter.Line` with `FillColor` fills *below the polyline to the
baseline*, not the polygon interior, so it is not suitable here.

The polygon `Color` field accepts `color.RGBA` with an alpha channel; the
`vgimg` backend alpha-composites correctly over previously drawn content.

Polygon vertices are set to exactly `yAxisMax` (not an oversized value). gonum
expands the axis to fit all plotter data, so using an oversized Y would push
the axis beyond the intended range.

### Per-point scatter radius

gonum's `plotter.Scatter` applies one `GlyphStyle` to all points. To achieve
per-point radius scaling (proportional to area), one single-point `Scatter` is
created per detected frame. With typically ≪100 detected frames this has
negligible cost.

Radius formula: `r = sqrt(20 + (areaPct / maxArea) * 180)` vg.Points —
mapping area linearly to `pt² ∈ [20, 200]` and taking the square root gives
a visually linear size scaling.

### Legend

Legend entries are created using `Thumbnailer`-implementing plotters (both
`Polygon` and `Scatter` implement the interface) but are **not** added to the
plot with `p.Add()`. Adding them only to `p.Legend.Add()` keeps them out of the
data area while still rendering a correct thumbnail swatch.

### Figure size

Width: `clamp(N × 0.08, 20, 60)` inches; height: 5 inches. For 466 frames the
width is 20 inches (minimum clamp), giving a 3579×480 PNG at the default 144 DPI.

---

## Cross-compilation

cgo cross-compilation requires a matching C cross-toolchain and target-architecture
libraries for both cfitsio and libraw:

```bash
# Linux ARM64 (e.g. Raspberry Pi)
CGO_ENABLED=1 CC=aarch64-linux-gnu-gcc GOOS=linux GOARCH=arm64 \
    go build ./cmd/straightlight-scan/
```
