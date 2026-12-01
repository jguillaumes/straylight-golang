# straightlight — Behavioural Specification

Version: 1.2
Status: Reference
Source implementation: Python 3.12, `src/straightlight/` in this repository.

This document describes **what** the system does. It is intentionally free of programming-language specifics. Any conforming implementation — in any language — that satisfies every requirement here is considered equivalent to the reference.

---

## 1. Purpose

`straightlight-scan` scans a sequence of OSC (one-shot colour) astrophotography FITS frames **or camera raw files** for red/orange stray-light contamination attached to frame edges. It reports contaminated frames, optionally writes a machine-readable reject list, and optionally produces visualisation PNG files.

---

## 2. Input

### 2.1 Supported file formats

The tool accepts two categories of input:

#### FITS files

Two layouts are supported, auto-detected from the `NAXIS` FITS header keyword:

**NAXIS=2 — Raw Bayer mosaic**

A 2D pixel array of shape `(H, W)`, typically `uint16`. The Bayer pattern is read from the `BAYERPAT` header keyword. Supported patterns and their R/B subsampling offsets:

| BAYERPAT | R (row offset, col offset) | B (row offset, col offset) |
|---|---|---|
| RGGB | (0, 0) | (1, 1) |
| GRBG | (0, 1) | (1, 0) |
| GBRG | (1, 0) | (0, 1) |
| BGGR | (1, 1) | (0, 0) |

If `BAYERPAT` is absent or unrecognised, default to RGGB.

The R plane is extracted by taking every other pixel starting at `(ro, co)`:
`R[row, col] = raw[ro + 2*row, co + 2*col]`
giving a subsampled plane of shape `(H/2, W/2)`.
B is extracted analogously. All subsequent processing operates on these subsampled planes.

**Row orientation**: FITS stores rows with row 1 at the bottom of the displayed image (astronomical convention). Implementations must flip rows vertically when extracting planes so that **row 0 in all output arrays corresponds to the top of the displayed image**. This ensures that edge labels (top/bottom) match what an observer sees in a standard FITS viewer.

FITS `BZERO`/`BSCALE` scaling must be applied before any arithmetic. For `uint16` data with `BZERO=32768`, `BSCALE=1`, this produces signed 32-bit values; implementations should convert to `float32` after scaling.

**NAXIS=3 — Debayered RGB cube**

A 3D pixel array of shape `(3, H, W)` following the Siril/PixInsight convention: plane 0 = R, plane 1 = G, plane 2 = B. R and B planes are used directly (no subsampling); shape is `(H, W)`.

#### Camera raw files

Native raw files from digital cameras, read via libraw (≥ 0.20). Supported
formats and extensions (case-insensitive):

| Manufacturer | Format | Extensions |
|---|---|---|
| Canon | CR2, CR3 | `.cr2`, `.cr3` |
| Nikon | NEF | `.nef` |
| Sony | ARW | `.arw` |
| Fujifilm | RAF | `.raf` |
| Olympus / OM System | ORF | `.orf` |
| Panasonic | RW2 | `.rw2` |
| Adobe | DNG | `.dng` |

libraw automatically handles:
- Bayer pattern detection (via internal `filters` / `libraw_COLOR`)
- Per-channel black level subtraction (`libraw_subtract_black`)
- Active image area margins (`top_margin`, `left_margin`)

R and B planes are extracted at half-resolution from the active area after black
subtraction. Rows are flipped vertically so row 0 = top of the displayed image,
consistent with the FITS reader.

> **Note**: Nikon NEF is implemented but not validated against real hardware.

### 2.2 Accepted file suffixes

FITS: `.fits`, `.fit`, `.fts` (case-insensitive).
Camera raw: `.cr2`, `.cr3`, `.nef`, `.arw`, `.raf`, `.orf`, `.rw2`, `.dng` (case-insensitive).

---

## 3. Detection algorithm

All detection operates on `float32` arithmetic.

### 3.1 Robust normalisation of R

Compute the 1st and 99th percentile of all values in the R plane (`lo`, `hi`).
If `hi <= lo`, treat the normalised plane as all zeros.
Otherwise: `r_norm[i] = clamp((R[i] - lo) / (hi - lo), 0.0, 1.0)`

This clips stars and hot pixels rather than allowing them to dominate the scale.

### 3.1b Background colour balance

Compute `bg_ratio` = the **median** of `R[i] / (B[i] + ε)` over all pixels in
the frame.

This cancels the sensor's native spectral imbalance, which varies with camera
model, gain setting, and optical train. Sensors with firmware white-balance
applied before writing (e.g. Vespera) have `bg_ratio ≈ 1.0`, so the correction
is effectively a no-op. Sensors that write truly raw data (e.g. ZWO ASI585MC at
gain 200, Canon DSLRs) may have `bg_ratio` in the range 1.5–3.0.

### 3.2 Red/orange pixel mask

A pixel at index `i` is classified as red/orange if **both** conditions hold:

1. `r_norm[i] >= min_brightness`
2. `(R[i] / (B[i] + ε)) / (bg_ratio + ε) >= ratio_threshold`   where `ε = 1e-6`

Condition 1 uses the normalised R (keeps background noise out).
Condition 2 compares each pixel's R/B ratio **relative to the frame's own
background colour balance** (`bg_ratio`). This makes `ratio_threshold` sensor-
and gain-agnostic: a pixel must be `ratio_threshold` times redder than the
typical sky background to qualify, regardless of the camera's native channel
response.

Result: a boolean mask `red_mask` of shape `(h, w)`.

### 3.3 Morphological dilation

Dilate `red_mask` using a **separable box filter** with kernel size `struct_size = 2 * effective_radius + 1`, where:

```
effective_radius = min(closing_radius, min(h, w) / 10)
effective_radius = max(effective_radius, 1)
```

The box filter is applied as two 1D passes (horizontal then vertical) using prefix sums, making the operation O(h·w) regardless of kernel size.

A pixel in the dilated mask is `true` if any pixel in the `struct_size × struct_size` neighbourhood of `red_mask` was `true`.

**Important**: use dilation only, **not** morphological closing (dilation + erosion). Erosion would shrink blobs touching frame borders, moving their bounding boxes away from the edge.

### 3.4 Connected-component labelling

Apply 4-connected component labelling to the dilated mask (consider only up and left neighbours; diagonal neighbours are not connected). Background pixels (dilated = false) have label 0. Foreground pixels are assigned integer labels 1..N.

The standard two-pass algorithm with union-find (path compression) is recommended for performance.

### 3.5 Component filtering

For each component with label L (1..N):

**Gate 1 — minimum dilated area**  
`dil_area` = count of pixels with label L  
`area_fraction = dil_area / (h * w)`  
If `area_fraction < min_blob_fraction` → discard.

**Gate 2 — minimum red pixel density**  
`red_in_comp` = count of pixels where `label == L AND red_mask == true`  
If `red_in_comp / dil_area < min_red_density` → discard.  
*Rationale*: hot-pixel clusters dilated into large regions have ~0.1% internal red density. Real stray-light blobs have ≥ 0.2%. The default threshold (0.002 = 0.2%) cleanly separates the two populations.

**Gate 3 — edge attachment**  
Compute bounding box of the component: `(row_min, col_min, row_max, col_max)`.  
The component is edge-attached if any of:
- `top`:    `row_min <= edge_margin`
- `bottom`: `row_max >= h - 1 - edge_margin`
- `left`:   `col_min <= edge_margin`
- `right`:  `col_max >= w - 1 - edge_margin`

If none → discard. Otherwise assign an edge label:

| Conditions | Label |
|---|---|
| top AND left | `top-left` |
| top AND right | `top-right` |
| bottom AND left | `bottom-left` |
| bottom AND right | `bottom-right` |
| top only | `top` |
| bottom only | `bottom` |
| left only | `left` |
| right only | `right` |

**Qualifying components** pass all three gates. For each:
- Create a `BlobInfo` record (see §4).
- Record the label as qualifying.

**Detection mask**: a boolean array of shape `(h, w)` where a pixel is `true` if its label is a qualifying label. This mask is returned as part of the result for use in visualisation.

### 3.6 Edge brightness elevation detection

This detector runs **independently** of the colour-cast pipeline (§3.1–3.5) on a luminance plane derived from the same FITS file. Its output blobs are merged into the same result as colour-cast blobs.

**Luminance plane**

- NAXIS=2 (Bayer): average the two green sub-pixels in each 2×2 cell (using `bayerLumOffsets` for the pattern), with the same vertical row-flip as §2.1. Output shape `(H/2, W/2)`.
- NAXIS=3 (RGB): `lum = (R + G + B) / 3` per pixel, with the same vertical row-flip. Output shape `(H, W)`.

**Reference mean**

Compute `ctr_mean` = mean of all luminance pixels in the central 20% × 20% patch:
`rows [h×0.4 .. h×0.6)`, `cols [w×0.4 .. w×0.6)`

If `ctr_mean ≤ 0`, skip elevation detection for this frame.

**Patch sampling**

Sample 8 square patches of size `ph × pw` where:
- `ph = max(1, round(h × elev_strip))`
- `pw = max(1, round(w × elev_strip))`

The 8 zones and their edge labels:

| Label | Row range | Col range |
|---|---|---|
| `top-left` | `[0, ph)` | `[0, pw)` |
| `top-right` | `[0, ph)` | `[w−pw, w)` |
| `bottom-left` | `[h−ph, h)` | `[0, pw)` |
| `bottom-right` | `[h−ph, h)` | `[w−pw, w)` |
| `top` | `[0, ph)` | `[w/2−pw/2, w/2+pw/2)` |
| `bottom` | `[h−ph, h)` | `[w/2−pw/2, w/2+pw/2)` |
| `left` | `[h/2−ph/2, h/2+ph/2)` | `[0, pw)` |
| `right` | `[h/2−ph/2, h/2+ph/2)` | `[w−pw, w)` |

**Elevation threshold**

For each zone, compute `elev = (patch_mean − ctr_mean) / ctr_mean`.
If `elev ≥ elev_threshold`, the zone triggers.

When multiple zones trigger with the same edge label, keep only the highest elevation. Emit one `BlobInfo` per distinct triggered label, with `elevation` field set to the elevation value. The `area_fraction` and `bbox` fields are not meaningful for elevation blobs.

**Disabled**: if `elev_strip = 0`, skip this detector entirely.

---

## 4. Data structures

### BlobInfo

| Field | Type | Description |
|---|---|---|
| `edge` | enum/string | One of the 8 edge labels |
| `area_fraction` | float | Fraction of frame area covered by dilated component (0–1); not meaningful for elevation blobs |
| `bbox` | 4-tuple of int | `(row_min, col_min, row_max, col_max)` in R-plane pixels; not meaningful for elevation blobs |
| `persistence` | enum/string | `unknown` / `isolated` / `sustained` |
| `elevation` | float | Fractional brightness excess above frame centre (0 for colour-cast blobs) |

### Result

| Field | Type | Description |
|---|---|---|
| `path` | string/path | Absolute path to the FITS file |
| `detected` | bool | True if at least one qualifying blob was found |
| `blobs` | list of BlobInfo | Empty if not detected |
| `error` | string or null | Non-null if the file could not be read |
| `mask` | bool array or null | Detection mask in R-plane coordinates; null if not detected |

---

## 5. Persistence annotation

After scanning a sequence of files in acquisition order, annotate each blob with a persistence label.

Algorithm (operates on the ordered result list):

1. Build a boolean sequence `detected[i]` for i = 0..N-1.
2. Find all maximal consecutive runs of `true` values.
3. For each run of length `L`:
   - If `L >= min_run`: label all blobs in those frames `sustained`.
   - Otherwise: label all blobs in those frames `isolated`.
4. Frames not in any run retain `persistence = unknown` (no blobs to label).

Persistence annotation is applied across the **entire result list** after all files are collected, so that runs spanning directory boundaries are correctly detected.

---

## 6. Parameters and defaults

| Parameter | Default | Description |
|---|---|---|
| `ratio_threshold` | 2.0 | Minimum R/B ratio relative to frame background (`bg_ratio`) for a pixel to be red/orange |
| `min_brightness` | 0.05 | Minimum normalised R value for a pixel to be included |
| `min_blob_fraction` | 0.005 | Minimum dilated blob area as fraction of frame |
| `min_red_density` | 0.002 | Minimum fraction of dilated blob that must be genuine red pixels |
| `edge_margin` | 5 | Pixel distance from frame border to count as edge-attached |
| `closing_radius` | 20 | Dilation radius in pixels (capped to min(h,w)/10) |
| `min_run` | 3 | Minimum consecutive detected frames to label as sustained |
| `elev_strip` | 0.01 | Edge patch size as fraction of frame dimension (0 = disable elevation detector) |
| `elev_threshold` | 0.04 | Minimum fractional brightness elevation above frame centre to flag a patch |

---

## 7. CLI

### 7.1 Invocation

```
straightlight-scan [options] FILE_OR_DIR [FILE_OR_DIR ...]
```

Each positional argument may be:
- A FITS file or camera raw file (with a recognised suffix)
- A path without a suffix — try appending `.fits`, `.fit`, `.fts`, `.cr2`, `.cr3`, `.nef`, `.arw`, `.raf`, `.orf`, `.rw2`, `.dng` and use the first that exists
- A directory — globs for FITS files using `--pattern`; always collects camera raw files (non-recursive)

### 7.2 Options

| Flag | Type | Default | Description |
|---|---|---|---|
| `--pattern` | string | `*.fits` | Glob pattern for directory scans |
| `--ratio` | float | 2.0 | `ratio_threshold` |
| `--min-brightness` | float | 0.05 | `min_brightness` |
| `--min-blob` | float | 0.005 | `min_blob_fraction` |
| `--min-red-density` | float | 0.002 | `min_red_density` |
| `--edge-margin` | int | 5 | `edge_margin` |
| `--closing-radius` | int | 20 | `closing_radius` |
| `--min-run` | int | 3 | `min_run` |
| `--quiet` | flag | false | Suppress clean-frame lines in report |
| `--reject` | string | — | Write reject list to this path; `-` = stdout |
| `--reject-format` | string | `paths` | `paths` = absolute paths, `siril` = bare filenames |
| `--visualize` | flag | false | Save per-frame PNG panel for each detected frame |
| `--visualize-clean` | flag | false | Save full-frame greyscale PNG (`<stem>_clean.png`) for each clean frame |
| `--plot` | flag | false | Save timeline PNG covering all scanned frames |
| `--viz-dir` | string | — | Output directory for PNGs (see §7.3) |
| `--elev-strip` | float | 0.01 | `elev_strip` |
| `--elev-threshold` | float | 0.04 | `elev_threshold` |

### 7.3 viz-dir resolution

```
if --viz-dir given:
    use that directory; create it if absent
else if --visualize or --visualize-clean or --plot is set:
    use the directory of the first positional argument
    (if it is a file, use its parent; if a directory, use it directly)
else:
    each per-frame panel goes alongside its FITS file
```

### 7.4 Standard output — report

For each result (omit clean lines if `--quiet`):

Colour-cast blob line:
```
STRAY LIGHT   /path/to/img-0428.fits
  ~ edge=top-right     area=27.7%  persist=sustained  bbox=(0,1255)–(1089,1927)
clean         /path/to/img-0001.fits
```

Elevation blob line (no `area` or `bbox`):
```
STRAY LIGHT   /path/to/img-0400.fits
  ~ edge=top-right     elev=+5.3%  persist=sustained
```

Formatting rules:
- Status field: left-padded to width 13 (`"STRAY LIGHT  "` or `"clean        "`)
- Persistence symbol prefix: `~` = sustained, `·` (U+00B7) = isolated, ` ` = unknown
- `edge=` field: left-aligned to width 12
- `persist=` field: left-aligned to width 9
- Elevation blobs: `elev=` field shows the percentage with a `+` sign prefix
- Errors: printed to stderr as `ERROR  <path>: <message>`

Summary line (always printed):

```

466 file(s) scanned — 51 with stray light (51 sustained, 0 isolated), 0 error(s).
```

### 7.5 Exit codes

| Code | Condition |
|---|---|
| 0 | Success, no file read errors |
| 1 | No supported files found |
| 2 | One or more files had read errors |

---

## 8. Reject list format

**`paths` format** — one absolute file path per line:
```
/data/NGC2264/img-0428.fits
/data/NGC2264/img-0429.fits
```

**`siril` format** — bare filename only, no path:
```
img-0428.fits
img-0429.fits
```

Only detected frames are written. Clean frames are omitted. File ends with a newline.

---

## 9. Per-frame visualisation panel

Triggered by `--visualize`. One PNG per detected frame, named `<stem>_straylight.png`.
`--visualize-clean` produces a companion single-panel PNG (`<stem>_clean.png`) for clean frames: full-frame greyscale with a green "clean" label and no overlay.

### 9.1 Display plane

**Raw Bayer (NAXIS=2)**: produce a greyscale display plane by 2×2 block averaging:
```
display[row, col] = mean(raw[2r, 2c], raw[2r, 2c+1], raw[2r+1, 2c], raw[2r+1, 2c+1])
```
Display plane shape: `(H/2, W/2)` — identical to the R-plane / detection mask.

**Debayered RGB (NAXIS=3)**: use plane 0 (R channel) directly as the display plane.

### 9.2 Z-scale stretch

Compute display stretch limits using an approximation of the IRAF Z-scale algorithm:
1. Draw a sample of up to 1000 evenly-spaced pixels from the display plane.
2. Sort the sample.
3. The stretch limits are the **2nd and 98th percentile** of the sample.

Apply: `grey = clamp((pixel - vmin) / (vmax - vmin) * 255, 0, 255)` → `uint8`

For the zoom crop (§9.4), recompute Z-scale limits independently on the crop.

### 9.3 Mask overlay

Colour by the first blob's persistence:
- `sustained` → red, 35% opacity
- `isolated`  → orange, 35% opacity
- `unknown`   → yellow, 35% opacity

Composite the coloured overlay over the greyscale base using standard alpha blending (Porter-Duff "over" operation) for every pixel where `mask == true`.

### 9.4 Layout

One row per blob. Each row has two panels side by side:

**Left panel — full frame**
- Full greyscale display plane with mask overlay
- Title: `"Full frame  |  <edge>  <area>%  [<persistence>]"` in the persistence colour

**Right panel — zoomed crop**
- Crop the display plane and mask to `bbox` padded by 60 display-plane pixels on each side (clamped to image bounds)
- Z-scale recomputed on the crop
- Title: `"Zoom  (pad=60 px  Bayer-binned)"` or `"Zoom  (pad=60 px)"` for RGB

Supra-title: the FITS filename (not full path).

Both panels must fill their allocated subplot area without distorting the pixel aspect ratio (i.e., do not stretch the image to fill non-square axes — use letterboxing/pillarboxing if necessary, or set aspect to auto on the axes independently of the image).

---

## 10. Timeline plot

Triggered by `--plot`. One PNG named `straylight_timeline.png` in `viz-dir`.

### 10.1 Data

For each frame i = 0..N-1:
- `area_pct[i]` = sum of `blob.area_fraction * 100` for all blobs in frame i (0.0 for clean frames)
- `dominant_edge[i]` = edge of the blob with largest `area_fraction` (undefined for clean frames)
- `persistence[i]` = persistence of the first blob (undefined for clean frames)

### 10.2 Chart elements (back to front)

1. **Sustained-run shading**: for each maximal run of consecutive detected frames where persistence is `sustained`, draw a filled rectangle spanning `[run_start - 0.5, run_end + 0.5]` on the X axis, full Y height, colour `#e06c75` at 12% opacity.

2. **Baseline step line**: thin dark grey (`#555555`, linewidth ≈ 0.6 pt) step plot through all N frames including zeros (Y = area_pct).

3. **Detected frame scatter points**: one filled circle per detected frame at `(i, area_pct[i])`, coloured by `dominant_edge[i]`:

   | Edge | Colour |
   |---|---|
   | `top` | `#e06c75` |
   | `bottom` | `#61afef` |
   | `left` | `#98c379` |
   | `right` | `#e5c07b` |
   | `top-left` | `#c678dd` |
   | `top-right` | `#ff7f50` |
   | `bottom-left` | `#56b6c2` |
   | `bottom-right` | `#abb2bf` |

   Marker size scales with area: radius proportional to `area_pct`, range 20–200 pt² (or equivalent in the target library).

4. **Legend**: one coloured patch per edge label that appears in the results, plus one for "sustained run". Placed upper-left.

5. **Axes and title**: X = "Frame", Y = "Stray-light area (%)", title = "Stray-light timeline". X tick labels show filename stems at an interval of `max(1, N/30)`, rotated 45°.

### 10.3 Figure size

Width = `clamp(N * 0.08, 20, 60)` inches, height = 5 inches (or equivalent in the target unit system).

### 10.4 After saving

Print to stdout: `Timeline saved to <absolute_path>`

---

## 11. Concurrency

Implementations are encouraged to process files in parallel (e.g. one worker per CPU core). The result list must be sorted by filename (lexicographic, same as `sort` on the filesystem) before persistence annotation is applied, regardless of the order in which workers complete.

---

## 12. Reference behaviour

The following counts were produced by the Go implementation on the test datasets using default parameters (including the elevation detector):

| Dataset | Frames | Detected | Sustained | Isolated |
|---|---|---|---|---|
| NGC 2264 (2026-11-28) | 466 | 79 | 77 | 2 |
| IC 443 (2026-11-27) | 646 | — | — | — |
| IC 443 (2026-11-28a) | 49 | — | — | — |
| IC 443 (2026-11-28b) | 293 | — | — | — |

> **Note**: counts differ from v1.0 because (a) the elevation detector catches neutral sky-glow contamination before the colour cast develops, and (b) the row-flip fix corrects edge labels (but does not change detection counts).
> The IC 443 datasets have not been re-validated against the new defaults.
