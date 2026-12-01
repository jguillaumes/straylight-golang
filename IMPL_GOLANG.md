# IMPL_GOLANG.md — Go Implementation Notes

Read `SPEC.md` first. This document covers only Go-specific concerns.

---

## Prerequisites

```bash
brew install cfitsio        # macOS
# or: apt-get install libcfitsio-dev  (Debian/Ubuntu)
go version                  # requires >= 1.22
```

---

## Project scaffold

```
straightlight-go/
├── go.mod
├── go.sum
├── cmd/
│   └── straightlight-scan/
│       └── main.go
├── internal/
│   ├── fits/
│   │   └── fits.go          # cgo cfitsio wrapper
│   ├── detect/
│   │   └── detect.go        # algorithm (pure Go)
│   └── viz/
│       ├── panel.go         # per-frame PNG
│       └── timeline.go      # timeline PNG
└── LICENSE
```

Module name suggestion: `github.com/jguillaumes/straightlight-go`

```bash
go mod init github.com/jguillaumes/straightlight-go
go get gonum.org/v1/plot
go get golang.org/x/sync/errgroup
go get golang.org/x/image                # for font rendering in panels
```

---

## FITS reading (`internal/fits/fits.go`)

Use cgo to wrap `cfitsio`. Expose a single exported function:

```go
// ReadRBPlanes opens a FITS file and returns the R and B float32 planes,
// their height and width (in R-plane coordinates), and any error.
func ReadRBPlanes(path string) (r, b []float32, h, w int, err error)
```

### cgo preamble

```go
// #cgo LDFLAGS: -lcfitsio
// #include <fitsio.h>
// #include <stdlib.h>
import "C"
import "unsafe"
```

### Reading procedure

```go
var fptr *C.fitsfile
var status C.int

// Open
C.fits_open_file(&fptr, C.CString(path), C.READONLY, &status)
defer C.fits_close_file(fptr, &status)

// Get NAXIS
var naxis C.int
C.fits_get_img_dim(fptr, &naxis, &status)

// Get dimensions: naxes[0]=width(NAXIS1), naxes[1]=height(NAXIS2), naxes[2]=planes(NAXIS3)
naxes := make([]C.long, int(naxis))
C.fits_get_img_size(fptr, naxis, (*C.long)(unsafe.Pointer(&naxes[0])), &status)

// Read all pixels as float32 (cfitsio applies BZERO/BSCALE automatically with TFLOAT)
npix := product(naxes)
data := make([]C.float, npix)
var anynul C.int
C.fits_read_img(fptr, C.TFLOAT, 1, C.LONGLONG(npix), nil,
    unsafe.Pointer(&data[0]), &anynul, &status)
```

After reading, check `status != 0` and return an error using `C.fits_get_errstatus`.

### BAYERPAT keyword

```go
var bayerpat [72]C.char
var comment [72]C.char
C.fits_read_key(fptr, C.TSTRING, C.CString("BAYERPAT"),
    unsafe.Pointer(&bayerpat[0]), &comment[0], &status)
// If status != 0, default to "RGGB"; reset status to 0.
```

### Array indexing (NAXIS=2)

cfitsio stores row-major with NAXIS1 = number of columns (fastest axis).  
`data[row * width + col]` where `width = int(naxes[0])`, `height = int(naxes[1])`.

Subsampling for GBRG (R offset row=1, col=0; B offset row=0, col=1):
```go
outH, outW := height/2, width/2
r := make([]float32, outH*outW)
b := make([]float32, outH*outW)
for row := 0; row < outH; row++ {
    for col := 0; col < outW; col++ {
        r[row*outW+col] = float32(data[(1+2*row)*width+(0+2*col)])
        b[row*outW+col] = float32(data[(0+2*row)*width+(1+2*col)])
    }
}
```

### Array indexing (NAXIS=3)

`data[plane * height * width + row * width + col]`  
R = plane 0, B = plane 2.

---

## Detection (`internal/detect/detect.go`)

Pure Go, no cgo. Accepts `[]float32` slices.

### Params struct

```go
type Params struct {
    RatioThreshold  float64
    MinBrightness   float64
    MinBlobFraction float64
    MinRedDensity   float64
    EdgeMargin      int
    ClosingRadius   int
}

func DefaultParams() Params {
    return Params{2.0, 0.05, 0.005, 0.002, 5, 20}
}
```

### Robust percentile (Step 3.1)

Sort a **copy** of the slice. Index at `len/100` and `len*99/100`.  
Use `sort.Slice` or `slices.Sort` (Go 1.21+).

### Box filter dilation (Step 3.3)

Implement as two 1D prefix-sum passes. Suggested helper:

```go
// boxFilter1D applies a 1D box filter of given radius to src, writing to dst.
// Both slices have length n. Uses prefix sums: O(n).
func boxFilter1D(src []float32, dst []float32, n, radius int) {
    // Build prefix sum
    prefix := make([]float64, n+1)
    for i, v := range src {
        prefix[i+1] = prefix[i] + float64(v)
    }
    for i := 0; i < n; i++ {
        lo := max(0, i-radius)
        hi := min(n, i+radius+1)
        dst[i] = float32(prefix[hi] - prefix[lo])
    }
}
```

Horizontal pass: apply `boxFilter1D` to each row of length W.  
Vertical pass: apply `boxFilter1D` to each column of length H (requires a transpose or column-stride iteration).  
Threshold result > 0 → `dilated []bool`.

### Connected-component labelling (Step 3.4)

Standard two-pass with union-find:

```go
type unionFind struct{ parent []int32 }
func (uf *unionFind) find(x int32) int32 { ... } // path-compressed
func (uf *unionFind) union(x, y int32)   { ... }
```

First pass (row-major): for each foreground pixel, check left and up neighbours. Assign/merge labels.  
Second pass: relabel each pixel with `find(provisionalLabel)`.  
Return `labels []int32` and `nLabels int`.

### Parallel directory scan

```go
import "golang.org/x/sync/errgroup"
import "runtime"

func ScanDirectory(dir, pattern string, p Params, minRun int) ([]Result, error) {
    files := globFITS(dir, pattern) // sorted lexicographically
    results := make([]Result, len(files))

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
    if err := g.Wait(); err != nil {
        return nil, err
    }
    AnnotatePersistence(results, minRun)
    return results, nil
}
```

Because `results[i]` is pre-allocated and each goroutine writes to a distinct index, no mutex is needed.

---

## Per-frame panel PNG (`internal/viz/panel.go`)

Use only the Go standard library: `image`, `image/color`, `image/draw`, `image/png`.

### Greyscale rendering

```go
img := image.NewNRGBA(image.Rect(0, 0, w, h))
for i, v := range display {
    grey := clampUint8((v - vmin) / (vmax - vmin) * 255)
    img.SetNRGBA(i%w, i/w, color.NRGBA{grey, grey, grey, 255})
}
```

### Mask overlay (alpha compositing)

```go
// Persistence colours (R, G, B, A)
sustained := color.NRGBA{255, 50, 50, 90}
isolated  := color.NRGBA{255, 165, 0, 90}

for i, masked := range mask {
    if !masked { continue }
    x, y := i%w, i/w
    base := img.NRGBAAt(x, y)
    overlay := persistenceColour
    // Porter-Duff "over": out = src + dst*(1 - srcA/255)
    a := float64(overlay.A) / 255.0
    img.SetNRGBA(x, y, color.NRGBA{
        R: clampUint8(float64(overlay.R)*a + float64(base.R)*(1-a)),
        G: clampUint8(float64(overlay.G)*a + float64(base.G)*(1-a)),
        B: clampUint8(float64(overlay.B)*a + float64(base.B)*(1-a)),
        A: 255,
    })
}
```

### Image scaling (fit into panel slot)

Scale `image.NRGBA` to fit within `700×400` while preserving aspect ratio using `golang.org/x/image/draw`:

```go
import xdraw "golang.org/x/image/draw"

dst := image.NewNRGBA(image.Rect(0, 0, 700, 400))
xdraw.NearestNeighbor.Scale(dst, dst.Bounds(), src, src.Bounds(), xdraw.Over, nil)
```

### Panel assembly

Build a final `image.NRGBA` of size `1400 × (400 * nBlobs + headerHeight)`.  
Draw each row's left and right panels using `draw.Draw` at the appropriate offset.

For text labels, use `golang.org/x/image/font/basicfont` and `golang.org/x/image/math/fixed`:

```go
import "golang.org/x/image/font/basicfont"
import "golang.org/x/image/math/fixed"
import "golang.org/x/image/font"

d := &font.Drawer{
    Dst:  img,
    Src:  image.NewUniform(labelColour),
    Face: basicfont.Face7x13,
    Dot:  fixed.P(x, y),
}
d.DrawString(text)
```

---

## Timeline PNG (`internal/viz/timeline.go`)

Use `gonum.org/v1/plot`. Key types: `plot.Plot`, `plotter.Line`, `plotter.Scatter`, `plotter.Polygon` (for shading).

```go
p := plot.New()
p.Title.Text = "Stray-light timeline"
p.X.Label.Text = "Frame"
p.Y.Label.Text = "Stray-light area (%)"
```

### Sustained-run shading

`plotter.Polygon` does not exist in gonum; use `plotter.Line` with fill, or draw a filled rectangle manually using `vg.Canvas` primitives. Alternatively, use a `plotter.QuartPlot` or simply skip shading and annotate sustained points with a different marker shape.

The simplest approach: add a `*plotter.Line` with `FillColor` set for each sustained run span.

### Step line

```go
pts := make(plotter.XYs, n)
for i := range results { pts[i].X = float64(i); pts[i].Y = areaPct[i] }
line, _ := plotter.NewLine(pts)
line.Color = color.RGBA{85, 85, 85, 255}
line.Width = vg.Points(0.6)
p.Add(line)
```

For a step effect, duplicate each point: `(i, y)` → `(i-0.5, y), (i+0.5, y)`.

### Scatter points

```go
scatter, _ := plotter.NewScatter(detectedPts)
scatter.GlyphStyle.Color = edgeColour
scatter.GlyphStyle.Radius = vg.Points(radius)
p.Add(scatter)
```

### Save

```go
figW := vg.Length(clamp(float64(n)*0.08, 20, 60)) * vg.Inch
figH := 5 * vg.Inch
p.Save(figW, figH, outPath)
```

---

## CLI (`cmd/straightlight-scan/main.go`)

Use the standard `flag` package. The `flag` package supports `-flag` and `--flag` interchangeably.

```go
ratioThreshold  := flag.Float64("ratio", 2.0, "R/B ratio threshold")
minBrightness   := flag.Float64("min-brightness", 0.05, "...")
// ... etc
flag.Parse()
paths := flag.Args() // positional arguments
```

For the report, use `fmt.Fprintf` with explicit width formatting:
```go
fmt.Fprintf(w, "%-13s %s\n", status, path)
fmt.Fprintf(w, "  %s edge=%-12s  area=%.1f%%  persist=%-9s  bbox=(%d,%d)–(%d,%d)\n",
    sym, blob.Edge, blob.AreaFraction*100, blob.Persistence,
    blob.BBox.RowMin, blob.BBox.ColMin, blob.BBox.RowMax, blob.BBox.ColMax)
```

The `·` character (U+00B7) is a valid Go string literal: `"·"`.

---

## Build

```bash
cd straightlight-go
go build ./cmd/straightlight-scan/
./straightlight-scan --help
```

For cross-compilation (e.g. Linux ARM64 for Raspberry Pi):
```bash
# Note: cgo cross-compilation requires a cross-toolchain
CGO_ENABLED=1 CC=aarch64-linux-gnu-gcc GOOS=linux GOARCH=arm64 \
    go build ./cmd/straightlight-scan/
```

---

## Suggested implementation order

1. `internal/fits` — verify correct pixel values and dimensions on a real Vespera FITS file
2. `internal/detect` — verify detection counts match reference (see SPEC §12)
3. `cmd/…/main.go` — CLI, report, reject list (no visualisation yet)
4. `internal/viz/panel.go` — per-frame PNG panel
5. `internal/viz/timeline.go` — timeline PNG
