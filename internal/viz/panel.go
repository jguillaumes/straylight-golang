// Package viz implements per-frame PNG panel generation and timeline PNG.
package viz

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"sort"
	"strings"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"

	ifits "github.com/jguillaumes/straightlight-go/internal/fits"
	iraw  "github.com/jguillaumes/straightlight-go/internal/raw"
	"github.com/jguillaumes/straightlight-go/internal/detect"
)

const (
	panelW      = 700
	panelH      = 400
	headerH     = 24
	titleH      = 20
	pad         = 60 // zoom crop padding in display pixels
)

// SaveCleanPanel generates a simple full-frame greyscale PNG for a clean
// (non-detected) frame. Output: <stem>_clean.png in outDir.
func SaveCleanPanel(path string, outDir string) error {
	var disp []float32
	var h, w int
	var err error
	if iraw.IsRaw(path) {
		disp, h, w, err = iraw.ReadDisplayPlane(path)
	} else {
		disp, h, w, err = ifits.ReadDisplayPlane(path)
	}
	if err != nil {
		return err
	}

	stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	outPath := filepath.Join(outDir, stem+"_clean.png")

	figW := panelW
	figH := headerH + titleH + panelH
	fig := image.NewNRGBA(image.Rect(0, 0, figW, figH))
	draw.Draw(fig, fig.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)

	drawText(fig, filepath.Base(path), 4, headerH-6, color.RGBA{30, 30, 30, 255})
	drawText(fig, "Full frame  |  clean", 4, headerH+titleH-4, color.RGBA{60, 150, 60, 255})

	vmin, vmax := zscale(disp)
	baseImg := renderGreyscale(disp, h, w, vmin, vmax)
	scaledFull := scaleToFit(baseImg, panelW, panelH)
	drawAt(fig, scaledFull, 0, headerH+titleH)

	f, err := os.Create(outPath)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, fig)
}

// SavePanel generates a per-frame PNG panel for a detected FITS file.
// outDir is the directory where <stem>_straylight.png will be written.
func SavePanel(path string, blobs []detect.BlobInfo, mask []bool, outDir string) error {
	var disp []float32
	var h, w int
	var err error
	if iraw.IsRaw(path) {
		disp, h, w, err = iraw.ReadDisplayPlane(path)
	} else {
		disp, h, w, err = ifits.ReadDisplayPlane(path)
	}
	if err != nil {
		return err
	}

	stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	outPath := filepath.Join(outDir, stem+"_straylight.png")

	// Determine if the input was an RGB file (we need this for the zoom label).
	// We detect this by checking if display plane size == h*w exactly (not h/2*w/2).
	// Actually ReadDisplayPlane always returns the R-plane size, so we need another
	// approach: check the filename extension absence of Bayer pattern. Instead,
	// we pass a flag through the filename convention or just always say "Bayer-binned"
	// unless the display is the same as a 3-plane image. We use a simpler heuristic:
	// we store the naxis in a secondary call. For now we always note "Bayer-binned"
	// (conservative; the zoom label is cosmetic).
	isBayer := true // default; display plane was block-averaged

	// Build greyscale base image at display size (w × h)
	vmin, vmax := zscale(disp)
	baseImg := renderGreyscale(disp, h, w, vmin, vmax)

	nBlobs := len(blobs)
	if nBlobs == 0 {
		return nil
	}

	// Overall figure: 1400 × (nBlobs*(panelH+titleH) + headerH)
	figW := panelW * 2
	figH := headerH + nBlobs*(panelH+titleH)
	fig := image.NewNRGBA(image.Rect(0, 0, figW, figH))
	// White background
	draw.Draw(fig, fig.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)

	// Header: filename
	filename := filepath.Base(path)
	drawText(fig, filename, 4, headerH-6, color.RGBA{30, 30, 30, 255})

	for bi, blob := range blobs {
		overlayColor := persistenceOverlayColor(blob.Persistence)
		labelColor := persistenceLabelColor(blob.Persistence)

		// Compose full-frame image with mask overlay
		fullImg := applyMaskOverlay(baseImg, mask, h, w, overlayColor)

		// Scale full-frame to fit panelW × panelH
		scaledFull := scaleToFit(fullImg, panelW, panelH)

		// --- Zoom panel: crop to bbox + pad ---
		r0 := blob.BBox.RowMin - pad
		r1 := blob.BBox.RowMax + pad + 1
		c0 := blob.BBox.ColMin - pad
		c1 := blob.BBox.ColMax + pad + 1
		r0 = clampInt(r0, 0, h)
		r1 = clampInt(r1, 0, h)
		c0 = clampInt(c0, 0, w)
		c1 = clampInt(c1, 0, w)

		cropDisp := cropSlice(disp, h, w, r0, c0, r1, c1)
		cropH, cropW := r1-r0, c1-c0
		cropVmin, cropVmax := zscale(cropDisp)
		cropBase := renderGreyscale(cropDisp, cropH, cropW, cropVmin, cropVmax)

		cropMask := cropBoolSlice(mask, h, w, r0, c0, r1, c1)
		cropImg := applyMaskOverlay(cropBase, cropMask, cropH, cropW, overlayColor)
		scaledCrop := scaleToFit(cropImg, panelW, panelH)

		// Row Y offset within figure
		rowY := headerH + bi*(panelH+titleH)

		// Draw title bars
		fullTitle := fmt.Sprintf("Full frame  |  %s  %.1f%%  [%s]",
			blob.Edge, blob.AreaFraction*100, blob.Persistence)
		drawText(fig, fullTitle, 4, rowY+titleH-4, labelColor)

		zoomLabel := "Zoom  (pad=60 px  Bayer-binned)"
		if !isBayer {
			zoomLabel = "Zoom  (pad=60 px)"
		}
		drawText(fig, zoomLabel, panelW+4, rowY+titleH-4, labelColor)

		// Draw panels
		drawAt(fig, scaledFull, 0, rowY+titleH)
		drawAt(fig, scaledCrop, panelW, rowY+titleH)
	}

	f, err := os.Create(outPath)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, fig)
}

// renderGreyscale converts a float32 display plane to an NRGBA image.
func renderGreyscale(data []float32, h, w int, vmin, vmax float32) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	scale := float32(1.0)
	if vmax > vmin {
		scale = 255.0 / (vmax - vmin)
	}
	for i, v := range data {
		grey := clampUint8(float32(v-vmin) * scale)
		img.SetNRGBA(i%w, i/w, color.NRGBA{grey, grey, grey, 255})
	}
	return img
}

// applyMaskOverlay composites a coloured overlay over the base image.
func applyMaskOverlay(base *image.NRGBA, mask []bool, h, w int, overlay color.NRGBA) *image.NRGBA {
	out := image.NewNRGBA(base.Bounds())
	draw.Draw(out, out.Bounds(), base, image.Point{}, draw.Src)
	if mask == nil {
		return out
	}
	a := float64(overlay.A) / 255.0
	for i, masked := range mask {
		if !masked {
			continue
		}
		x, y := i%w, i/w
		b := base.NRGBAAt(x, y)
		out.SetNRGBA(x, y, color.NRGBA{
			R: clampUint8F(float64(overlay.R)*a + float64(b.R)*(1-a)),
			G: clampUint8F(float64(overlay.G)*a + float64(b.G)*(1-a)),
			B: clampUint8F(float64(overlay.B)*a + float64(b.B)*(1-a)),
			A: 255,
		})
	}
	return out
}

// scaleToFit scales src to fit within maxW×maxH preserving aspect ratio.
func scaleToFit(src *image.NRGBA, maxW, maxH int) *image.NRGBA {
	srcW, srcH := src.Bounds().Dx(), src.Bounds().Dy()
	scaleX := float64(maxW) / float64(srcW)
	scaleY := float64(maxH) / float64(srcH)
	scale := scaleX
	if scaleY < scale {
		scale = scaleY
	}
	dstW := int(float64(srcW) * scale)
	dstH := int(float64(srcH) * scale)
	if dstW < 1 {
		dstW = 1
	}
	if dstH < 1 {
		dstH = 1
	}
	dst := image.NewNRGBA(image.Rect(0, 0, maxW, maxH))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.Black), image.Point{}, draw.Src)
	dstRect := image.Rect(0, 0, dstW, dstH)
	xdraw.NearestNeighbor.Scale(dst, dstRect, src, src.Bounds(), xdraw.Over, nil)
	return dst
}

// drawAt copies src into dst at offset (ox, oy).
func drawAt(dst *image.NRGBA, src *image.NRGBA, ox, oy int) {
	r := src.Bounds().Add(image.Point{ox, oy})
	draw.Draw(dst, r, src, image.Point{}, draw.Over)
}

// drawText draws a string at (x, y) with the given colour using basicfont.
func drawText(dst *image.NRGBA, text string, x, y int, c color.Color) {
	d := &font.Drawer{
		Dst:  dst,
		Src:  image.NewUniform(c),
		Face: basicfont.Face7x13,
		Dot:  fixed.P(x, y),
	}
	d.DrawString(text)
}

// zscale returns the 2nd and 98th percentile of the sample (SPEC §9.2).
func zscale(data []float32) (vmin, vmax float32) {
	n := len(data)
	// Draw up to 1000 evenly-spaced samples
	sampleN := 1000
	if n < sampleN {
		sampleN = n
	}
	sample := make([]float32, sampleN)
	for i := 0; i < sampleN; i++ {
		idx := i * (n - 1) / (sampleN - 1)
		if sampleN == 1 {
			idx = 0
		}
		sample[i] = data[idx]
	}
	sort.Slice(sample, func(i, j int) bool { return sample[i] < sample[j] })
	lo := sample[sampleN*2/100]
	hi := sample[sampleN*98/100]
	return lo, hi
}

// cropSlice extracts a rectangular region [r0:r1, c0:c1] from a flat slice.
func cropSlice(data []float32, h, w, r0, c0, r1, c1 int) []float32 {
	out := make([]float32, (r1-r0)*(c1-c0))
	cw := c1 - c0
	for row := r0; row < r1; row++ {
		src := data[row*w+c0 : row*w+c1]
		copy(out[(row-r0)*cw:], src)
	}
	return out
}

// cropBoolSlice extracts a rectangular region from a flat bool slice.
func cropBoolSlice(data []bool, h, w, r0, c0, r1, c1 int) []bool {
	if data == nil {
		return nil
	}
	out := make([]bool, (r1-r0)*(c1-c0))
	cw := c1 - c0
	for row := r0; row < r1; row++ {
		src := data[row*w+c0 : row*w+c1]
		copy(out[(row-r0)*cw:], src)
	}
	return out
}

// persistenceOverlayColor returns the NRGBA overlay colour for a persistence label.
func persistenceOverlayColor(p string) color.NRGBA {
	switch p {
	case detect.PersistenceSustained:
		return color.NRGBA{255, 50, 50, 90}  // red ~35% opacity
	case detect.PersistenceIsolated:
		return color.NRGBA{255, 165, 0, 90}  // orange ~35% opacity
	default:
		return color.NRGBA{255, 255, 0, 90}  // yellow
	}
}

// persistenceLabelColor returns a solid text colour matching the overlay.
func persistenceLabelColor(p string) color.RGBA {
	switch p {
	case detect.PersistenceSustained:
		return color.RGBA{200, 30, 30, 255}
	case detect.PersistenceIsolated:
		return color.RGBA{200, 100, 0, 255}
	default:
		return color.RGBA{160, 140, 0, 255}
	}
}

func clampUint8(v float32) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v)
}

func clampUint8F(v float64) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v)
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
