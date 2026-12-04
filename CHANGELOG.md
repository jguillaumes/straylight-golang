# Changelog

All notable changes to this project will be documented in this file.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).
This project uses [Semantic Versioning](https://semver.org/).

---

## [0.1.1] — 2026-12-04

### Changed

- Renamed the executable from `straightlight-scan` to `straylight-scan` to match the project name.

## [0.1.0] — 2026-12-02

Initial release. Go port of the Python `straightlight-scan` reference
implementation, conforming to `SPEC.md` v1.2.

### Added

**Detection pipeline** (`internal/detect`)
- Robust 1st/99th-percentile normalisation of the R plane
- R/B ratio mask with configurable `ratio_threshold` and `min_brightness`
- Ratio condition normalised by the frame-median R/B ratio (`bg_ratio`) to
  eliminate sensor-native colour-imbalance false positives (e.g. ZWO ASI585MC):
  `(R[i] / (B[i] + ε)) / (bg_ratio + ε) >= ratio_threshold`
- Separable O(h·w) box-filter morphological dilation via prefix sums
- Two-pass 4-connected connected-component labelling with union-find (path
  compression)
- Three-gate component filter: minimum dilated area, minimum red pixel density,
  edge attachment with 8-way corner/edge labelling
- Persistence annotation: maximal consecutive-run detection, *sustained* /
  *isolated* / *unknown* labels
- **Edge brightness elevation detector**: a second, independent detection path
  that catches neutral sky-glow contamination before the red/orange colour cast
  develops. For each frame it samples 8 square patches (4 corners + 4 edge
  midpoints, each `elev_strip × elev_strip` of the frame) and flags any patch
  whose mean luminance exceeds the frame centre by more than `elev_threshold`.
  Results are merged with colour-cast blobs in the same `Result`. Elevation
  blobs carry a non-zero `Elevation` field and omit `AreaFraction` / `BBox`.
- Parallel file scanning (`errgroup` + semaphore, one worker per CPU core)
- Lexicographic sort before persistence annotation

**FITS reading** (`internal/fits`)
- cgo wrapper for cfitsio
- NAXIS=2 raw Bayer mosaic: RGGB, GRBG, GBRG, BGGR patterns; R and B planes
  extracted at half-resolution
- NAXIS=3 debayered RGB cube (Siril/PixInsight plane order)
- BZERO/BSCALE applied automatically via `TFLOAT` read mode
- Fallback to RGGB when `BAYERPAT` keyword is absent or unrecognised
- Rows flipped vertically so that row 0 = top of the displayed image (FITS
  stores rows bottom-first); edge labels now match a standard FITS viewer
- `ReadLumPlane`: returns a green-channel average plane (Bayer) or
  `(R+G+B)/3` plane (RGB); used by the elevation detector
- Display-plane extraction for visualisation (2×2 block average for Bayer,
  R plane for RGB)

**Camera raw file support** (`internal/raw`)
- New package wrapping libraw (≥ 0.20, thread-safe `libraw_r` variant) via cgo
- Supported formats: Canon CR2/CR3, Nikon NEF, Sony ARW, Fuji RAF, Olympus ORF,
  Panasonic RW2, Adobe DNG
- Provides `ReadRBPlanes`, `ReadLumPlane`, and `ReadDisplayPlane` with the same
  interface as `internal/fits`
- Black-level subtraction via `libraw_subtract_black`; Bayer pattern
  auto-detected via `libraw_COLOR`
- Rows flipped vertically for consistency with the FITS reader
- **Note**: Nikon NEF is implemented but untested due to lack of hardware;
  Canon CR2/CR3 is validated

**CLI** (`cmd/straightlight-scan`)
- All flags from SPEC §7.2: `--pattern`, `--ratio`, `--min-brightness`,
  `--min-blob`, `--min-red-density`, `--edge-margin`, `--closing-radius`,
  `--min-run`, `--quiet`, `--reject`, `--reject-format`, `--visualize`,
  `--visualize-clean`, `--plot`, `--viz-dir`
- `--elev-strip` (default `0.01`): edge patch size as a fraction of frame dimension
- `--elev-threshold` (default `0.04`): minimum fractional brightness elevation
  above frame centre to flag a patch (4%)
- Directory glob, bare-path suffix probing, mixed file/directory arguments
- Directory scans always collect camera raw files regardless of `--pattern`;
  FITS files continue to be filtered by `--pattern`
- Report formatting per SPEC §7.4 (13-char status field, persistence symbol,
  12-char edge field, 9-char persistence field)
- Elevation blobs printed with `elev=+N.N%` instead of `area=` / `bbox=`
- Reject list in `paths` and `siril` formats
- Exit codes 0 / 1 / 2 per SPEC §7.5
- viz-dir resolution per SPEC §7.3

**Per-frame PNG panels** (`internal/viz/panel`)
- Z-scale stretch (2nd/98th percentile, 1000-point sample)
- Mask overlay with Porter-Duff alpha compositing, coloured by persistence
- Aspect-ratio-preserving scaling to 700×400 panel slots (letterboxed on black)
- One row per blob: full-frame left panel, zoomed crop right panel (pad=60 px)
- Supra-title (filename) and per-panel titles with persistence colour

**Timeline PNG** (`internal/viz/timeline`)
- Sustained-run shading rectangles (`plotter.Polygon`, #e06c75 at 12% opacity)
- Baseline step line (dark grey, 0.6 pt)
- Per-frame scatter points with area-proportional radii, coloured by dominant
  edge label
- Legend: "sustained run" swatch + one entry per distinct edge label that
  appears in results, in stable spec-defined order
- X tick labels (filename stems, interval = max(1, N/30))
- Figure size: `clamp(N×0.08, 20, 60)` inches wide, 5 inches tall
- **`SaveCleanPanel`** (`internal/viz`): saves a full-frame greyscale PNG
  (`<stem>_clean.png`) for frames that pass detection, using the same display
  plane and Z-scale stretch as the stray-light panels

### Requirements

- **cfitsio** (FITS reading): `brew install cfitsio` / `apt-get install libcfitsio-dev`
- **libraw** ≥ 0.20 (camera raw reading): `brew install libraw` / `apt-get install libraw-dev`

### Reference validation

Detection counts match the Python reference on all test datasets (SPEC §12):

| Dataset | Frames | Detected | Sustained | Isolated |
|---|---|---|---|---|
| NGC 2264 (2026-11-28) | 466 | 51 | 51 | 0 |
