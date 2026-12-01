# straightlight-go

A Go implementation of `straightlight-scan` — a command-line tool that scans
sequences of OSC (one-shot colour) astrophotography FITS frames **or camera raw files**
for red/orange stray-light contamination attached to frame edges.

It reports contaminated frames with edge location and area, classifies runs as
*sustained* or *isolated*, and optionally produces:
- a machine-readable reject list (plain paths or Siril format)
- per-frame PNG visualisation panels
- a timeline PNG showing contamination across the full sequence

This is a Go port of the Python reference implementation. Both produce identical
detection counts on the reference datasets (see `SPEC.md §12`).

---

## Requirements

| Dependency | Version | Purpose |
|---|---|---|
| Go | ≥ 1.22 | — |
| cfitsio | any recent (tested with 4.6.3) | FITS reading |
| libraw | ≥ 0.20 | Camera raw reading (CR2, CR3, NEF, ARW, …) |

**macOS (Homebrew):**
```bash
brew install cfitsio libraw
```

**Debian / Ubuntu:**
```bash
apt-get install libcfitsio-dev libraw-dev
```

---

## Build

```bash
git clone https://github.com/jguillaumes/straightlight-go
cd straightlight-go
go build ./cmd/straightlight-scan/
```

The binary `straightlight-scan` is produced in the current directory.

---

## Usage

```
straightlight-scan [options] FILE_OR_DIR [FILE_OR_DIR ...]
```

Each positional argument may be:
- A FITS file (`.fits`, `.fit`, `.fts`) or camera raw file (`.cr2`, `.cr3`, `.nef`, `.arw`, `.raf`, `.orf`, `.rw2`, `.dng`), case-insensitive
- A path without suffix — tries appending the above extensions in order
- A directory — globs for FITS using `--pattern`; always collects camera raw files (non-recursive)

### Options

| Flag | Default | Description |
|---|---|---|
| `--pattern` | `*.fits` | Glob pattern for FITS directory scans |
| `--ratio` | `2.0` | Minimum R/B ratio (relative to frame background) for a pixel to be red/orange |
| `--min-brightness` | `0.05` | Minimum normalised R brightness |
| `--min-blob` | `0.005` | Minimum blob area as fraction of frame |
| `--min-red-density` | `0.002` | Minimum red pixel density inside a blob |
| `--edge-margin` | `5` | Pixel distance from border to count as edge-attached |
| `--closing-radius` | `20` | Dilation radius in pixels |
| `--min-run` | `3` | Minimum consecutive detected frames to label as sustained |
| `--quiet` | — | Suppress clean-frame lines in report |
| `--reject` | — | Write reject list to this path (`-` = stdout) |
| `--reject-format` | `paths` | `paths` = absolute paths · `siril` = bare filenames |
| `--visualize` | — | Save per-frame PNG panel for each detected frame |
| `--visualize-clean` | — | Save full-frame greyscale PNG for each clean frame |
| `--plot` | — | Save timeline PNG covering all scanned frames |
| `--viz-dir` | — | Output directory for PNGs |

### Example

```bash
# Scan a directory, suppress clean lines, write a Siril reject list
straightlight-scan --quiet --reject reject.txt --reject-format siril \
    ~/Pictures/NGC2264/frames/

# Scan and produce both a timeline and per-frame panels
straightlight-scan --plot --visualize --viz-dir ~/Pictures/NGC2264/viz/ \
    ~/Pictures/NGC2264/frames/
```

### Output format

```
STRAY LIGHT   /data/NGC2264/img-0428.fits
  ~ edge=top-right     area=27.7%  persist=sustained  bbox=(0,1255)–(1089,1927)
clean         /data/NGC2264/img-0001.fits

466 file(s) scanned — 51 with stray light (51 sustained, 0 isolated), 0 error(s).
```

Persistence symbols: `~` = sustained · `·` = isolated · ` ` = unknown

### Exit codes

| Code | Meaning |
|---|---|
| 0 | Success, no read errors |
| 1 | No supported files found |
| 2 | One or more files had read errors |

---

## How it works

1. **File reading** — FITS files are read with cfitsio (NAXIS=2 Bayer or NAXIS=3
   RGB cube); camera raw files (CR2, CR3, NEF, ARW, …) are read with libraw with
   automatic black-level subtraction and Bayer pattern detection. R and B planes
   are extracted at half-resolution in both cases.

2. **Normalisation** — robust 1st/99th-percentile clamp on the R plane, so
   stars and hot pixels do not dominate the scale.

3. **Red/orange mask** — a pixel is red/orange if its normalised R exceeds
   `min_brightness` AND its R/B ratio exceeds `ratio_threshold` **relative to
   the frame's own median R/B** (cancels the sensor's native colour imbalance).

4. **Dilation** — separable box-filter dilation (O(h·w) via prefix sums) closes
   gaps and connects nearby red blobs.

5. **Connected components** — two-pass 4-connected labelling with union-find
   (path compression).

6. **Filtering** — three gates: minimum dilated area, minimum internal red
   density, edge attachment. Only components passing all three are reported.

7. **Persistence annotation** — after all files are scanned and sorted
   lexicographically, maximal consecutive detected runs are labelled *sustained*
   (≥ `min_run` frames) or *isolated*.

8. **Parallelism** — files are processed in parallel (one goroutine per CPU
   core); results are sorted by filename before persistence annotation.

See `SPEC.md` for the full behavioural specification and `TECHNICAL.md` for
Go-specific implementation notes.

---

## Project structure

```
straightlight-go/
├── cmd/straightlight-scan/main.go   CLI entry point
├── internal/fits/fits.go            cgo cfitsio wrapper (FITS)
├── internal/raw/raw.go              cgo libraw wrapper (CR2, CR3, NEF, ARW, …)
├── internal/detect/detect.go        detection algorithm (pure Go)
└── internal/viz/
    ├── panel.go                     per-frame PNG panels
    └── timeline.go                  timeline PNG (gonum/plot)
```

---

## Licence

See `LICENSE`.
