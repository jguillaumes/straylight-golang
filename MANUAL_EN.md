# `straightlight-scan` User Manual

Document version: 1.0  
Software version: 0.1.0  
Language: British English

---

## Table of Contents

1. [Introduction](#1-introduction)
2. [Requirements and Installation](#2-requirements-and-installation)
3. [Building from Source](#3-building-from-source)
4. [Basic Usage](#4-basic-usage)
5. [Command-Line Options](#5-command-line-options)
6. [Supported File Formats](#6-supported-file-formats)
7. [Interpreting the Results](#7-interpreting-the-results)
8. [Reject List](#8-reject-list)
9. [PNG Visualisations](#9-png-visualisations)
10. [How the Detection Algorithm Works](#10-how-the-detection-algorithm-works)
11. [Tuning the Parameters](#11-tuning-the-parameters)
12. [Usage Examples](#12-usage-examples)
13. [Exit Codes](#13-exit-codes)
14. [Troubleshooting](#14-troubleshooting)

---

## 1. Introduction

`straightlight-scan` is a command-line tool that analyses sequences of OSC
(*one-shot colour*) astrophotography frames — in FITS or camera raw format —
for red/orange stray-light contamination attached to the edges of the frame.

It reports contaminated frames with their edge location and affected area,
classifies runs of detections as *sustained* or *isolated*, and optionally
produces:

- A machine-readable reject list (plain absolute paths or Siril format).
- Per-frame PNG visualisation panels.
- A timeline PNG showing contamination across the full sequence.

### Typical use cases

- Screening an imaging session before stacking, to discard frames spoiled by
  stray light (e.g. a passing vehicle, inadvertent torch illumination).
- Automatically generating a reject list compatible with **Siril** to exclude
  affected frames from integration.
- Visualising which frames in a long session are contaminated and when
  contamination occurs.

### Types of contamination detected

The tool detects two distinct problems:

| Type | Description |
|---|---|
| **Colour-cast stray light** | Excess red-channel brightness relative to blue, attached to a frame edge |
| **Luminosity elevation** | Overall brightness increase at a frame edge, regardless of colour (e.g. moonlight, terrestrial albedo) |

---

## 2. Requirements and Installation

### System dependencies

| Dependency | Minimum version | Purpose |
|---|---|---|
| Go | ≥ 1.22 | Build toolchain |
| cfitsio | any recent (tested 4.6.3) | Reading FITS files |
| libraw | ≥ 0.20 | Reading camera raw files |

### macOS (Homebrew)

```bash
brew install cfitsio libraw
```

### Debian / Ubuntu

```bash
sudo apt-get install libcfitsio-dev libraw-dev
```

---

## 3. Building from Source

```bash
git clone https://github.com/jguillaumes/straightlight-go
cd straightlight-go
go build ./cmd/straightlight-scan/
```

This produces the `straightlight-scan` binary in the current directory. Copy
it to any directory on your `PATH`:

```bash
sudo cp straightlight-scan /usr/local/bin/
```

---

## 4. Basic Usage

```
straightlight-scan [options] FILE_OR_DIR [FILE_OR_DIR ...]
```

Each positional argument may be:

- A **FITS file** (extensions `.fits`, `.fit`, `.fts`) or a **camera raw
  file** (`.cr2`, `.cr3`, `.nef`, `.arw`, `.raf`, `.orf`, `.rw2`, `.dng`),
  matched case-insensitively.
- A **path without an extension** — the tool tries appending the above
  extensions in order and uses the first file that exists.
- A **directory** — globs for FITS files using `--pattern` (default `*.fits`)
  and always collects all camera raw files by extension. The search is
  non-recursive.

### Minimal example

```bash
# Scan a directory and display the summary
straightlight-scan ~/Pictures/NGC2264/frames/
```

Typical output:

```
STRAY LIGHT   /home/user/Pictures/NGC2264/frames/img-0428.fits
  ~ edge=top-right     area=27.7%  persist=sustained  bbox=(0,1255)–(1089,1927)
clean         /home/user/Pictures/NGC2264/frames/img-0001.fits
clean         /home/user/Pictures/NGC2264/frames/img-0002.fits
...

466 file(s) scanned — 51 with stray light (51 sustained, 0 isolated), 0 error(s).
```

---

## 5. Command-Line Options

### File search options

| Flag | Default | Description |
|---|---|---|
| `--pattern` | `*.fits` | Glob pattern for FITS file discovery in a directory |

### Detection options

These parameters control the sensitivity of the algorithm. The default values
work well for most cameras; adjust them only if you encounter false positives
or false negatives. See [Section 11](#11-tuning-the-parameters) for guidance.

| Flag | Default | Description |
|---|---|---|
| `--ratio` | `2.0` | Minimum R/B ratio (relative to frame background) for a pixel to be classified as red/orange |
| `--min-brightness` | `0.05` | Minimum normalised R brightness |
| `--min-blob` | `0.005` | Minimum blob area as a fraction of the frame |
| `--min-red-density` | `0.002` | Minimum density of red pixels inside a blob |
| `--edge-margin` | `5` | Pixel distance from the border to count as edge-attached |
| `--closing-radius` | `20` | Dilation radius in pixels |
| `--min-run` | `3` | Minimum number of consecutive detected frames to label a run as *sustained* |
| `--elev-strip` | `0.01` | Edge patch size as a fraction of the frame dimension for the elevation detector (`0` = disable) |
| `--elev-threshold` | `0.04` | Minimum fractional brightness elevation above the frame centre to trigger the elevation detector (4%) |

### Text output options

| Flag | Default | Description |
|---|---|---|
| `--quiet` | — | Suppress clean-frame lines in the report |
| `--reject` | — | Write the reject list to this path (`-` = standard output) |
| `--reject-format` | `paths` | List format: `paths` = absolute paths · `siril` = bare filenames |

### Visualisation options

| Flag | Default | Description |
|---|---|---|
| `--visualize` | — | Save a PNG panel for each detected frame |
| `--visualize-clean` | — | Save a greyscale PNG for each clean frame |
| `--plot` | — | Save a timeline PNG covering all scanned frames |
| `--viz-dir` | — | Output directory for PNG files |

---

## 6. Supported File Formats

### FITS files

Two layouts are accepted, auto-detected from the `NAXIS` FITS header keyword:

**NAXIS=2 — Raw Bayer mosaic**

A 2D pixel array of shape `(H, W)`, typically `uint16`. The Bayer pattern is
read from the `BAYERPAT` header keyword. If absent or unrecognised, RGGB is
used by default. Supported patterns: **RGGB**, **GRBG**, **GBRG**, **BGGR**.

**NAXIS=3 — Debayered RGB cube**

A 3D pixel array of shape `(3, H, W)` following the Siril/PixInsight
convention: plane 0 = R, plane 1 = G, plane 2 = B.

### Camera raw files

| Manufacturer | Format | Extensions |
|---|---|---|
| Canon | CR2, CR3 | `.cr2`, `.cr3` |
| Nikon | NEF | `.nef` |
| Sony | ARW | `.arw` |
| Fujifilm | RAF | `.raf` |
| Olympus / OM System | ORF | `.orf` |
| Panasonic | RW2 | `.rw2` |
| Adobe | DNG | `.dng` |

> **Note**: Nikon NEF support is implemented but has not been validated against
> real hardware. Canon CR2/CR3 is validated.

---

## 7. Interpreting the Results

### Report format

Each frame produces one or more output lines:

**Frame with colour-cast stray light:**
```
STRAY LIGHT   /path/to/img-0428.fits
  ~ edge=top-right     area=27.7%  persist=sustained  bbox=(0,1255)–(1089,1927)
```

**Frame with luminosity elevation:**
```
STRAY LIGHT   /path/to/img-0400.fits
  ~ edge=top-right     elev=+5.3%  persist=sustained
```

**Clean frame:**
```
clean         /path/to/img-0001.fits
```

### Report fields

| Field | Description |
|---|---|
| `STRAY LIGHT` / `clean` | Detection status |
| Persistence symbol | `~` = sustained · `·` = isolated · ` ` = unknown |
| `edge=` | Frame edge where contamination was detected |
| `area=` | Percentage of the frame area covered by the blob (colour-cast blobs only) |
| `elev=` | Fractional brightness excess above the frame centre (elevation blobs only) |
| `persist=` | Persistence type: `sustained`, `isolated`, or `unknown` |
| `bbox=` | Blob bounding box in R-plane coordinates, format `(row_min,col_min)–(row_max,col_max)` |

### Values of the `edge` field

| Value | Meaning |
|---|---|
| `top` | Top edge |
| `bottom` | Bottom edge |
| `left` | Left edge |
| `right` | Right edge |
| `top-left` | Top-left corner |
| `top-right` | Top-right corner |
| `bottom-left` | Bottom-left corner |
| `bottom-right` | Bottom-right corner |

### Persistence types

| Value | Meaning |
|---|---|
| `sustained` | The frame belongs to a run of ≥ `--min-run` consecutive contaminated frames |
| `isolated` | Isolated contaminated frame (fewer than `--min-run` consecutive detections) |
| `unknown` | Clean frame (no blobs) |

**Sustained** frames typically correspond to a stray-light source that
remained active across several exposures (e.g. a building light, dawn, or dusk).
**Isolated** frames typically correspond to one-off events (torchlight,
passing vehicle).

### Summary line

The following line is always printed at the end of the report:

```
466 file(s) scanned — 51 with stray light (51 sustained, 0 isolated), 0 error(s).
```

---

## 8. Reject List

When `--reject` is specified, the tool writes contaminated files to a plain
text file, one per line. Only detected frames are included; clean frames are
omitted.

### `paths` format (default)

```
/data/NGC2264/img-0428.fits
/data/NGC2264/img-0429.fits
```

Absolute file paths. Useful for scripts that work directly with files on the
filesystem.

### `siril` format

```
img-0428.fits
img-0429.fits
```

Bare filename only, without any path component. Suitable for Siril's reject
list feature.

### Writing to standard output

```bash
straightlight-scan --reject - --reject-format siril ~/frames/
```

Using `-` as the path, the list is printed to standard output instead of a
file. This is useful for piping into other tools:

```bash
straightlight-scan --reject - ~/frames/ | wc -l
```

---

## 9. PNG Visualisations

### Per-frame panel (`--visualize`)

For each contaminated frame, a PNG file named `<stem>_straylight.png` is
created.

The panel has **one row per detected blob**, and each row contains two
sub-panels:

- **Left panel — full frame**: greyscale image with the detection mask
  overlaid in a semi-transparent colour.
- **Right panel — zoomed crop**: a crop centred on the blob's bounding box,
  padded by 60 pixels on each side.

The mask colour indicates the persistence type:

| Persistence | Mask colour |
|---|---|
| `sustained` | Red |
| `isolated` | Orange |
| `unknown` | Yellow |

### Clean-frame PNG (`--visualize-clean`)

For each clean frame, a file `<stem>_clean.png` is created showing the full
frame in greyscale with a green "clean" label.

### Timeline (`--plot`)

Creates `straylight_timeline.png` in the output directory. The chart shows:

- **Background shading** for intervals of sustained frames.
- **Grey step line** representing the contaminated area (%) per frame.
- **Coloured scatter points** for each detected frame; the colour indicates
  the dominant edge.
- **Legend** with one colour per edge label and one for "sustained run".

### Output directory (`--viz-dir`)

```
If --viz-dir is given:
    use that directory (create it if absent)
Otherwise, if --visualize, --visualize-clean, or --plot is set:
    use the directory of the first positional argument
Otherwise:
    each panel is saved alongside its FITS/raw file
```

---

## 10. How the Detection Algorithm Works

### Colour-cast detection pipeline

1. **File reading** — The R and B planes are read from the FITS or raw file.
   For Bayer mosaics, the planes are extracted at half-resolution. Rows are
   flipped vertically so that row 0 corresponds to the top of the displayed
   image.

2. **Robust normalisation of R** — The 1st and 99th percentiles of the R
   plane are computed. Each pixel is normalised to the range `[0, 1]`. This
   prevents bright stars or hot pixels from dominating the scale.

3. **Background colour balance** — The **median** R/B ratio across all pixels
   in the frame (`bg_ratio`) is computed. This compensates for the sensor's
   native spectral response, which varies between camera models and gain
   settings.

4. **Red/orange pixel mask** — A pixel is classified as red/orange if **both**
   conditions hold:
   - Its normalised R brightness ≥ `--min-brightness`
   - Its R/B ratio divided by `bg_ratio` ≥ `--ratio`

5. **Morphological dilation** — The binary mask is dilated using a separable
   box filter (two 1D passes via prefix sums, O(h·w)). This closes gaps
   between nearby red pixels.

6. **Connected-component labelling** — A two-pass 4-connected algorithm with
   union-find path compression identifies individual blobs.

7. **Component filtering** — Three gates:
   - **Minimum area**: the dilated area must exceed `--min-blob` as a
     fraction of the frame.
   - **Minimum red density**: the fraction of genuinely red pixels inside the
     blob must exceed `--min-red-density`.
   - **Edge attachment**: the blob's bounding box must touch or nearly touch
     one of the frame edges (within `--edge-margin` pixels).

### Luminosity elevation detector

This detector runs **independently** of the colour-cast pipeline and catches
neutral contamination (e.g. moonlight, twilight) *before* it manifests as a
colour cast.

For each frame, 8 square zones are sampled (4 corners + 4 edge midpoints),
each of size `elev_strip × elev_strip` of the frame. A zone triggers if its
mean luminance exceeds the frame centre by a factor ≥ `--elev-threshold`.

### Persistence annotation

After all files have been scanned, results are sorted by filename
(lexicographic order) and maximal runs of consecutive contaminated frames are
identified. A run of length ≥ `--min-run` is labelled `sustained`; shorter
runs are labelled `isolated`.

### Parallelism

Processing is performed in parallel (one goroutine per CPU core). Results are
sorted by filename *after* processing, ensuring a deterministic order for
persistence annotation regardless of goroutine completion order.

---

## 11. Tuning the Parameters

### When to adjust

The default values are calibrated for typical OSC cameras (ZWO ASI585MC,
Canon DSLRs, Vespera). If you observe **false positives** (clean frames
flagged as contaminated) or **false negatives** (visible contamination not
detected), you may need to adjust one or more parameters.

### `--ratio`

Controls how much redder a pixel must be compared to the frame background.
The default (2.0) means "twice as red as the sky background".

- **Increase** if you get false positives on clean images of red emission
  nebulae (e.g. H-alpha) or star fields with many red stars.
- **Decrease** if contamination is not detected despite being clearly visible.

### `--min-brightness`

Excludes dark regions. Increase it if false positives occur in very dark
areas of the frame.

### `--min-blob`

Minimum blob area. Increase it to ignore small specks of contamination (e.g.
optical reflections). Decrease it if contamination is small but significant.

### `--min-red-density`

Detects and discards hot-pixel clusters which, once dilated, appear as large
blobs but have very low internal red pixel density. This parameter rarely
needs adjustment.

### `--min-run`

Minimum number of consecutive frames to label a run as sustained. Set it to
`1` if you want all detected frames to be labelled as sustained without
exception.

### `--elev-strip` and `--elev-threshold`

Control the luminosity elevation detector:

- **`--elev-strip 0`** disables the elevation detector entirely. Useful if
  you have many false positives caused by legitimate background gradients.
- **Increase `--elev-threshold`** (e.g. to `0.10`) if the elevation detector
  produces false positives in sessions with moderate background gradients.

---

## 12. Usage Examples

### Basic directory scan

```bash
straightlight-scan ~/Pictures/NGC2264/frames/
```

### Quiet scan (show only contaminated frames)

```bash
straightlight-scan --quiet ~/Pictures/NGC2264/frames/
```

### Generate a reject list for Siril

```bash
straightlight-scan --quiet \
    --reject reject.txt \
    --reject-format siril \
    ~/Pictures/NGC2264/frames/
```

### Scan with visualisations and timeline

```bash
straightlight-scan \
    --visualize \
    --plot \
    --viz-dir ~/Pictures/NGC2264/viz/ \
    ~/Pictures/NGC2264/frames/
```

### Scan camera raw files

```bash
straightlight-scan --quiet \
    --reject reject.txt \
    ~/Pictures/NGC2264/raw/
```

The tool automatically collects all `.cr2`, `.cr3`, `.nef`, `.arw`, `.raf`,
`.orf`, `.rw2`, and `.dng` files in the directory.

### Scan individual files

```bash
straightlight-scan img-0428.fits img-0429.fits img-0430.cr2
```

### Reduce sensitivity to avoid false positives

```bash
straightlight-scan --ratio 3.0 --min-blob 0.01 ~/Pictures/frames/
```

### Disable the elevation detector

```bash
straightlight-scan --elev-strip 0 ~/Pictures/frames/
```

### Advanced: pipe reject list into a line count

```bash
straightlight-scan --quiet --reject - ~/Pictures/frames/ | wc -l
```

---

## 13. Exit Codes

| Code | Meaning |
|---|---|
| `0` | Success, no file read errors |
| `1` | No supported files found |
| `2` | One or more files had read errors |

Individual read errors are printed to standard error (stderr) in the format:

```
ERROR  /path/to/file.fits: <error message>
```

---

## 14. Troubleshooting

### Nothing is detected in a directory containing FITS files

Check the filename pattern. The default is `*.fits`; if your files have the
extension `.fit` or `.fts`, use:

```bash
straightlight-scan --pattern "*.fit" ~/frames/
```

### False positives in emission nebulae (H-alpha, SII)

Ionised gas nebulae (e.g. the Rosette Nebula, NGC 2264) emit a great deal of
red light. If your images contain large emission regions, the tool may flag
them as stray light. Increase `--ratio`:

```bash
straightlight-scan --ratio 4.0 ~/Pictures/emission_nebula/
```

### False positives from a sensor with a high native R/B imbalance

From version 0.1.0 onwards, the tool automatically compensates for the
sensor's native colour imbalance by computing the per-frame background ratio
(`bg_ratio`). If false positives persist, the `bg_ratio` value may itself be
skewed by the contamination. In that case, increase `--ratio` slightly.

### Build error: `cfitsio` not found

Ensure that `cfitsio` is installed and visible to the C compiler. On macOS
with Homebrew on Apple Silicon:

```bash
brew install cfitsio
# Libraries are located under /opt/homebrew/lib/
```

On Linux, install `libcfitsio-dev` via your distribution's package manager and
ensure the header directory is on the include path:

```bash
sudo apt-get install libcfitsio-dev
```

### Build error: `libraw` not found

```bash
# macOS
brew install libraw

# Debian / Ubuntu
sudo apt-get install libraw-dev
```

### The timeline is not generated

Check that `--viz-dir` points to an existing directory, or that the tool has
write permission in the directory of the first positional argument. If
`--viz-dir` is not specified, the timeline is saved in the directory of the
first positional argument.

### Nikon NEF files are not detected correctly

NEF support is implemented but has not been validated against real hardware.
If you encounter issues, please open an issue on the project repository,
stating your camera model and attaching a sample NEF file.
