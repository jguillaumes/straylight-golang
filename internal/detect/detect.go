// Package detect implements the stray-light detection algorithm described
// in SPEC.md §3–§5.
package detect

import (
	"math"
	"path/filepath"
	"runtime"
	"sort"

	"golang.org/x/sync/errgroup"

	ifits "github.com/jguillaumes/straightlight-go/internal/fits"
	iraw  "github.com/jguillaumes/straightlight-go/internal/raw"
)

// Params holds all tuneable detection parameters (see SPEC §6).
type Params struct {
	RatioThreshold  float64
	MinBrightness   float64
	MinBlobFraction float64
	MinRedDensity   float64
	EdgeMargin      int
	ClosingRadius   int
	// Edge brightness elevation parameters.
	// ElevStrip is the fraction of the frame dimension used as edge strip width (0 = disabled).
	// ElevThreshold is the minimum fractional elevation above centre to flag (e.g. 0.05 = 5%).
	ElevStrip     float64
	ElevThreshold float64
}

// DefaultParams returns default detection parameters per SPEC §6.
func DefaultParams() Params {
	return Params{
		RatioThreshold:  2.0,
		MinBrightness:   0.05,
		MinBlobFraction: 0.005,
		MinRedDensity:   0.002,
		EdgeMargin:      5,
		ClosingRadius:   20,
		ElevStrip:       0.01,
		ElevThreshold:   0.04,
	}
}

// Persistence labels.
const (
	PersistenceUnknown   = "unknown"
	PersistenceIsolated  = "isolated"
	PersistenceSustained = "sustained"
)

// BBox is a bounding box in R-plane pixel coordinates.
type BBox struct {
	RowMin, ColMin, RowMax, ColMax int
}

// BlobInfo describes a single qualified stray-light blob.
type BlobInfo struct {
	Edge         string
	AreaFraction float64
	BBox         BBox
	Persistence  string
	// Elevation is non-zero for blobs detected by the brightness-elevation
	// detector; it holds the fractional excess above the frame centre mean.
	Elevation float64
}

// Result holds the detection outcome for one FITS file.
type Result struct {
	Path     string
	Detected bool
	Blobs    []BlobInfo
	Error    string // non-empty if the file could not be read
	Mask     []bool // R-plane detection mask; nil if not detected
}

// Detect runs the full detection pipeline on a single file (FITS or camera raw).
func Detect(path string, p Params) Result {
	var r, b []float32
	var h, w int
	var err error

	if iraw.IsRaw(path) {
		r, b, h, w, err = iraw.ReadRBPlanes(path)
	} else {
		r, b, h, w, err = ifits.ReadRBPlanes(path)
	}
	if err != nil {
		return Result{Path: path, Error: err.Error()}
	}
	blobs, mask := detect(r, b, h, w, p)

	// Edge brightness elevation detection (runs independently of colour detection).
	if p.ElevStrip > 0 && p.ElevThreshold > 0 {
		var lum []float32
		var lh, lw int
		var lerr error
		if iraw.IsRaw(path) {
			lum, lh, lw, lerr = iraw.ReadLumPlane(path)
		} else {
			lum, lh, lw, lerr = ifits.ReadLumPlane(path)
		}
		if lerr == nil {
			elevBlobs := detectElevation(lum, lh, lw, p)
			blobs = append(blobs, elevBlobs...)
		}
	}

	res := Result{
		Path:     path,
		Detected: len(blobs) > 0,
		Blobs:    blobs,
	}
	if res.Detected {
		res.Mask = mask
	}
	return res
}

// detect is the core pipeline operating on float32 slices.
func detect(r, b []float32, h, w int, p Params) ([]BlobInfo, []bool) {
	// Step 3.1 — robust normalisation of R
	rNorm := robustNormalise(r)

	// Step 3.1b — background R/B ratio: median of per-pixel raw ratios,
	// used to cancel the sensor's native colour imbalance so that the
	// RatioThreshold is relative to the frame background, not absolute ADU.
	bgRatio := medianRatio(r, b)

	// Step 3.2 — red/orange pixel mask
	const eps = 1e-6
	redMask := make([]bool, h*w)
	for i := range r {
		bright := float64(rNorm[i]) >= p.MinBrightness
		// Ratio relative to frame background colour balance.
		ratio := (float64(r[i]) / (float64(b[i]) + eps)) / (bgRatio + eps)
		redMask[i] = bright && ratio >= p.RatioThreshold
	}

	// Step 3.3 — morphological dilation
	effectiveRadius := math.Min(float64(p.ClosingRadius), float64(min(h, w))/10.0)
	if effectiveRadius < 1 {
		effectiveRadius = 1
	}
	radius := int(effectiveRadius)
	dilated := dilate(redMask, h, w, radius)

	// Step 3.4 — connected-component labelling
	labels, _ := labelComponents(dilated, h, w)

	// Step 3.5 — component filtering
	blobs, qualLabels := filterComponents(labels, redMask, dilated, h, w, p)

	// Build detection mask from qualifying labels
	var mask []bool
	if len(blobs) > 0 {
		mask = make([]bool, h*w)
		for i, lbl := range labels {
			if lbl > 0 && qualLabels[lbl] {
				mask[i] = true
			}
		}
	}

	return blobs, mask
}

// detectElevation samples 8 square patches around the frame perimeter
// (4 corners + 4 edge midpoints) and flags any patch whose mean luminance
// exceeds the frame centre by more than p.ElevThreshold (fractional).
// Each patch is ElevStrip×ElevStrip of the frame dimensions.
// When multiple patches on the same edge trigger, only the highest is kept
// to avoid duplicate edge labels.
func detectElevation(lum []float32, h, w int, p Params) []BlobInfo {
	// Patch size in pixels (at least 1).
	ph := int(float64(h)*p.ElevStrip + 0.5)
	if ph < 1 {
		ph = 1
	}
	pw := int(float64(w)*p.ElevStrip + 0.5)
	if pw < 1 {
		pw = 1
	}

	// Centre reference patch: middle 20% of each dimension.
	ctrMean := stripMean(lum, h, w, h*4/10, h*6/10, w*4/10, w*6/10)
	if ctrMean <= 0 {
		return nil
	}

	// colMid/rowMid: centre of the frame along each axis.
	colMidLo := w/2 - pw/2
	colMidHi := colMidLo + pw
	rowMidLo := h/2 - ph/2
	rowMidHi := rowMidLo + ph

	type zone struct {
		label            string // edge label reported
		rowLo, rowHi     int
		colLo, colHi     int
	}
	zones := []zone{
		// corners
		{"top-left",     0,      ph,     0,         pw},
		{"top-right",    0,      ph,     w - pw,    w},
		{"bottom-left",  h - ph, h,      0,         pw},
		{"bottom-right", h - ph, h,      w - pw,    w},
		// edge midpoints
		{"top",    0,      ph,     colMidLo, colMidHi},
		{"bottom", h - ph, h,      colMidLo, colMidHi},
		{"left",   rowMidLo, rowMidHi, 0,    pw},
		{"right",  rowMidLo, rowMidHi, w-pw, w},
	}

	// Collect best (highest) elevation per edge label.
	best := make(map[string]float64)
	for _, z := range zones {
		mean := stripMean(lum, h, w, z.rowLo, z.rowHi, z.colLo, z.colHi)
		elev := (mean - ctrMean) / ctrMean
		if elev >= p.ElevThreshold {
			if elev > best[z.label] {
				best[z.label] = elev
			}
		}
	}

	// Emit one BlobInfo per triggered label, ordered to match zone order.
	seen := make(map[string]bool)
	var blobs []BlobInfo
	for _, z := range zones {
		elev, ok := best[z.label]
		if !ok || seen[z.label] {
			continue
		}
		seen[z.label] = true
		blobs = append(blobs, BlobInfo{
			Edge:        z.label,
			Persistence: PersistenceUnknown,
			Elevation:   elev,
		})
	}
	return blobs
}

// stripMean returns the mean value of lum pixels inside [rowLo,rowHi) x [colLo,colHi).
func stripMean(lum []float32, h, w, rowLo, rowHi, colLo, colHi int) float64 {
	var sum float64
	var n int
	for r := rowLo; r < rowHi; r++ {
		for c := colLo; c < colHi; c++ {
			sum += float64(lum[r*w+c])
			n++
		}
	}
	if n == 0 {
		return 0
	}
	return sum / float64(n)
}

// medianRatio returns the median of the per-pixel R/B ratios across the frame.
// It is used as a background colour-balance reference so that RatioThreshold
// is applied relative to the frame's own neutral sky tone rather than as an
// absolute ADU ratio (which varies with sensor, gain, and filter response).
// Returns 1.0 when the median is zero (degenerate dark/clipped frame where
// more than half of pixels have zero B, which would cause division by ~ε and
// produce artificially enormous relative ratios everywhere).
func medianRatio(r, b []float32) float64 {
	const eps = 1e-6
	ratios := make([]float64, len(r))
	for i := range r {
		ratios[i] = float64(r[i]) / (float64(b[i]) + eps)
	}
	sort.Float64s(ratios)
	n := len(ratios)
	if n == 0 {
		return 1.0
	}
	var result float64
	if n%2 == 1 {
		result = ratios[n/2]
	} else {
		result = (ratios[n/2-1] + ratios[n/2]) * 0.5
	}
	if result <= 0 {
		return 1.0
	}
	return result
}

// robustNormalise computes the 1st/99th percentile clamp normalisation (SPEC §3.1).
func robustNormalise(r []float32) []float32 {
	n := len(r)
	sorted := make([]float32, n)
	copy(sorted, r)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })

	lo := sorted[n/100]
	hi := sorted[n*99/100]

	out := make([]float32, n)
	if hi <= lo {
		return out // all zeros
	}
	scale := 1.0 / float64(hi-lo)
	for i, v := range r {
		norm := float64(v-lo) * scale
		if norm < 0 {
			norm = 0
		} else if norm > 1 {
			norm = 1
		}
		out[i] = float32(norm)
	}
	return out
}

// boxFilter1D applies a 1D box filter of given radius to src, writing to dst.
// Both slices have length n. Uses prefix sums: O(n).
func boxFilter1D(src []float32, dst []float32, n, radius int) {
	prefix := make([]float64, n+1)
	for i, v := range src {
		prefix[i+1] = prefix[i] + float64(v)
	}
	for i := 0; i < n; i++ {
		lo := i - radius
		if lo < 0 {
			lo = 0
		}
		hi := i + radius + 1
		if hi > n {
			hi = n
		}
		dst[i] = float32(prefix[hi] - prefix[lo])
	}
}

// dilate performs morphological dilation using a separable box filter (SPEC §3.3).
func dilate(mask []bool, h, w, radius int) []bool {
	// Convert bool mask to float32
	src := make([]float32, h*w)
	for i, v := range mask {
		if v {
			src[i] = 1.0
		}
	}

	// Horizontal pass: apply boxFilter1D to each row
	hPass := make([]float32, h*w)
	rowBuf := make([]float32, w)
	for row := 0; row < h; row++ {
		rowSlice := src[row*w : row*w+w]
		boxFilter1D(rowSlice, rowBuf, w, radius)
		copy(hPass[row*w:], rowBuf)
	}

	// Vertical pass: apply boxFilter1D to each column
	vPass := make([]float32, h*w)
	colSrc := make([]float32, h)
	colDst := make([]float32, h)
	for col := 0; col < w; col++ {
		for row := 0; row < h; row++ {
			colSrc[row] = hPass[row*w+col]
		}
		boxFilter1D(colSrc, colDst, h, radius)
		for row := 0; row < h; row++ {
			vPass[row*w+col] = colDst[row]
		}
	}

	// Threshold: any value > 0 means at least one source pixel was true
	dilated := make([]bool, h*w)
	for i, v := range vPass {
		dilated[i] = v > 0
	}
	return dilated
}

// unionFind implements union-find with path compression.
type unionFind struct {
	parent []int32
}

func newUnionFind(n int) *unionFind {
	p := make([]int32, n)
	for i := range p {
		p[i] = int32(i)
	}
	return &unionFind{parent: p}
}

func (uf *unionFind) find(x int32) int32 {
	for uf.parent[x] != x {
		uf.parent[x] = uf.parent[uf.parent[x]] // path compression (halving)
		x = uf.parent[x]
	}
	return x
}

func (uf *unionFind) union(x, y int32) {
	rx, ry := uf.find(x), uf.find(y)
	if rx != ry {
		uf.parent[rx] = ry
	}
}

// labelComponents performs 4-connected component labelling (SPEC §3.4).
// Returns labels (0=background) and number of labels assigned.
func labelComponents(dilated []bool, h, w int) ([]int32, int) {
	labels := make([]int32, h*w)
	uf := newUnionFind(h*w/2 + 10) // over-allocated; will grow if needed
	nextLabel := int32(1)

	// Ensure union-find has enough capacity
	ensureCapacity := func(n int) {
		for len(uf.parent) <= n {
			uf.parent = append(uf.parent, int32(len(uf.parent)))
		}
	}

	for row := 0; row < h; row++ {
		for col := 0; col < w; col++ {
			idx := row*w + col
			if !dilated[idx] {
				continue
			}
			var left, up int32
			if col > 0 && dilated[idx-1] {
				left = labels[idx-1]
			}
			if row > 0 && dilated[idx-w] {
				up = labels[idx-w]
			}
			switch {
			case left == 0 && up == 0:
				ensureCapacity(int(nextLabel))
				labels[idx] = nextLabel
				nextLabel++
			case left != 0 && up == 0:
				labels[idx] = left
			case left == 0 && up != 0:
				labels[idx] = up
			default: // both
				labels[idx] = left
				uf.union(left, up)
			}
		}
	}

	// Second pass: resolve labels via union-find
	for i, lbl := range labels {
		if lbl != 0 {
			labels[i] = uf.find(lbl)
		}
	}

	return labels, int(nextLabel) - 1
}

// filterComponents applies the three gates (SPEC §3.5) and returns qualifying blobs.
func filterComponents(labels []int32, redMask, dilated []bool, h, w int, p Params) ([]BlobInfo, map[int32]bool) {
	total := h * w

	// Accumulate per-label stats
	type compStats struct {
		dilArea int
		redArea int
		rowMin  int
		colMin  int
		rowMax  int
		colMax  int
	}
	statsMap := make(map[int32]*compStats)

	for i, lbl := range labels {
		if lbl == 0 {
			continue
		}
		s := statsMap[lbl]
		if s == nil {
			s = &compStats{rowMin: h, colMin: w, rowMax: -1, colMax: -1}
			statsMap[lbl] = s
		}
		row, col := i/w, i%w
		s.dilArea++
		if redMask[i] {
			s.redArea++
		}
		if row < s.rowMin {
			s.rowMin = row
		}
		if row > s.rowMax {
			s.rowMax = row
		}
		if col < s.colMin {
			s.colMin = col
		}
		if col > s.colMax {
			s.colMax = col
		}
	}

	var blobs []BlobInfo
	qualLabels := make(map[int32]bool)

	for lbl, s := range statsMap {
		// Gate 1: minimum dilated area
		areaFrac := float64(s.dilArea) / float64(total)
		if areaFrac < p.MinBlobFraction {
			continue
		}

		// Gate 2: minimum red density
		redDensity := float64(s.redArea) / float64(s.dilArea)
		if redDensity < p.MinRedDensity {
			continue
		}

		// Gate 3: edge attachment
		top := s.rowMin <= p.EdgeMargin
		bottom := s.rowMax >= h-1-p.EdgeMargin
		left := s.colMin <= p.EdgeMargin
		right := s.colMax >= w-1-p.EdgeMargin

		if !top && !bottom && !left && !right {
			continue
		}

		edge := edgeLabel(top, bottom, left, right)
		qualLabels[lbl] = true
		blobs = append(blobs, BlobInfo{
			Edge:        edge,
			AreaFraction: areaFrac,
			BBox: BBox{
				RowMin: s.rowMin, ColMin: s.colMin,
				RowMax: s.rowMax, ColMax: s.colMax,
			},
			Persistence: PersistenceUnknown,
		})
	}

	return blobs, qualLabels
}

// edgeLabel returns the edge label string for the given attachment flags.
func edgeLabel(top, bottom, left, right bool) string {
	switch {
	case top && left:
		return "top-left"
	case top && right:
		return "top-right"
	case bottom && left:
		return "bottom-left"
	case bottom && right:
		return "bottom-right"
	case top:
		return "top"
	case bottom:
		return "bottom"
	case left:
		return "left"
	default:
		return "right"
	}
}

// AnnotatePersistence labels blobs in an ordered result list (SPEC §5).
func AnnotatePersistence(results []Result, minRun int) {
	n := len(results)
	detected := make([]bool, n)
	for i, r := range results {
		detected[i] = r.Detected
	}

	i := 0
	for i < n {
		if !detected[i] {
			i++
			continue
		}
		// Find end of run
		j := i
		for j < n && detected[j] {
			j++
		}
		runLen := j - i
		label := PersistenceIsolated
		if runLen >= minRun {
			label = PersistenceSustained
		}
		for k := i; k < j; k++ {
			for b := range results[k].Blobs {
				results[k].Blobs[b].Persistence = label
			}
		}
		i = j
	}
}

// ScanFiles runs detection on a list of files in parallel,
// sorts by filename, and annotates persistence.
func ScanFiles(files []string, p Params, minRun int) []Result {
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
	_ = g.Wait()

	// Sort by absolute path (lexicographic)
	sort.Slice(results, func(i, j int) bool {
		return results[i].Path < results[j].Path
	})

	AnnotatePersistence(results, minRun)
	return results
}

// GlobFITS returns FITS and camera raw files from a directory, sorted
// lexicographically. Despite the name it covers all formats supported by the
// tool.
//
// The pattern argument is applied only to FITS files (preserving backward
// compatibility with callers that pass e.g. "*.fits"). Camera raw files are
// always collected with a wildcard and filtered by extension, so they are
// never excluded by a FITS-specific pattern.
func GlobFITS(dir, pattern string) ([]string, error) {
	seen := make(map[string]bool)
	var result []string

	// FITS: honour the caller-supplied pattern (may be "*.fits", "Light_*.fit", etc.)
	fitsMatches, err := filepath.Glob(filepath.Join(dir, pattern))
	if err != nil {
		return nil, err
	}
	for _, m := range fitsMatches {
		if isFITS(m) {
			abs, _ := filepath.Abs(m)
			if !seen[abs] {
				seen[abs] = true
				result = append(result, abs)
			}
		}
	}

	// Raw: always scan everything and filter by extension.
	rawMatches, err := filepath.Glob(filepath.Join(dir, "*"))
	if err != nil {
		return nil, err
	}
	for _, m := range rawMatches {
		if iraw.IsRaw(m) {
			abs, _ := filepath.Abs(m)
			if !seen[abs] {
				seen[abs] = true
				result = append(result, abs)
			}
		}
	}

	sort.Strings(result)
	return result, nil
}

// isFITS reports whether path has a recognised FITS file extension.
func isFITS(path string) bool {
	ext := filepath.Ext(path)
	switch ext {
	case ".fits", ".fit", ".fts",
		".FITS", ".FIT", ".FTS":
		return true
	}
	return false
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
