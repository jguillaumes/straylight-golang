package viz

import (
	"image/color"
	"math"
	"path/filepath"
	"strings"

	"gonum.org/v1/plot"
	"gonum.org/v1/plot/plotter"
	"gonum.org/v1/plot/vg"
	"gonum.org/v1/plot/vg/draw"

	"github.com/jguillaumes/straightlight-go/internal/detect"
)

// edgeColor maps an edge label to a colour per SPEC §10.2.
var edgeColor = map[string]color.RGBA{
	"top":          {224, 108, 117, 255},
	"bottom":       {97, 175, 239, 255},
	"left":         {152, 195, 121, 255},
	"right":        {229, 192, 123, 255},
	"top-left":     {198, 120, 221, 255},
	"top-right":    {255, 127, 80, 255},
	"bottom-left":  {86, 182, 194, 255},
	"bottom-right": {171, 178, 191, 255},
}

// SaveTimeline generates the straylight_timeline.png file.
func SaveTimeline(results []detect.Result, outPath string) error {
	n := len(results)
	if n == 0 {
		return nil
	}

	// Build per-frame data arrays
	areaPct := make([]float64, n)
	domEdge := make([]string, n)
	persistence := make([]string, n)
	detected := make([]bool, n)

	for i, res := range results {
		if !res.Detected || len(res.Blobs) == 0 {
			continue
		}
		detected[i] = true
		sum := 0.0
		for _, b := range res.Blobs {
			sum += b.AreaFraction
		}
		areaPct[i] = sum * 100.0
		// Dominant edge: blob with largest area fraction
		best := res.Blobs[0]
		for _, b := range res.Blobs[1:] {
			if b.AreaFraction > best.AreaFraction {
				best = b
			}
		}
		domEdge[i] = best.Edge
		persistence[i] = res.Blobs[0].Persistence
	}

	maxArea := maxAreaPct(areaPct)
	yAxisMax := maxArea * 1.15
	if yAxisMax <= 0 {
		yAxisMax = 5
	}

	p := plot.New()
	p.Title.Text = "Stray-light timeline"
	p.X.Label.Text = "Frame"
	p.Y.Label.Text = "Stray-light area (%)"
	p.Legend.Top = true
	p.Legend.Left = true

	// Fix axis ranges explicitly so shading and scatter live in the same space
	p.X.Min = -0.5
	p.X.Max = float64(n) - 0.5
	p.Y.Min = 0
	p.Y.Max = yAxisMax

	// Track which edge labels actually appear (for legend, in stable order)
	edgeOrder := []string{"top", "bottom", "left", "right", "top-left", "top-right", "bottom-left", "bottom-right"}
	edgeSeen := make(map[string]bool)
	for i := 0; i < n; i++ {
		if detected[i] {
			edgeSeen[domEdge[i]] = true
		}
	}

	// 1. Sustained-run shading — drawn first (back layer)
	type run struct{ start, end int }
	var sustainedRuns []run
	for i := 0; i < n; {
		if !detected[i] || persistence[i] != detect.PersistenceSustained {
			i++
			continue
		}
		j := i
		for j < n && detected[j] && persistence[j] == detect.PersistenceSustained {
			j++
		}
		sustainedRuns = append(sustainedRuns, run{i, j - 1})
		i = j
	}

	for _, sr := range sustainedRuns {
		xmin := float64(sr.start) - 0.5
		xmax := float64(sr.end) + 0.5
		pts := plotter.XYs{
			{X: xmin, Y: 0},
			{X: xmax, Y: 0},
			{X: xmax, Y: yAxisMax},
			{X: xmin, Y: yAxisMax},
		}
		poly, err := plotter.NewPolygon(pts)
		if err != nil {
			continue
		}
		poly.Color = color.RGBA{224, 108, 117, 31} // #e06c75 at 12% opacity
		poly.LineStyle.Width = 0
		p.Add(poly)
	}

	// 2. Baseline step line (all frames including zeros)
	stepPts := make(plotter.XYs, 0, 2*n)
	for i := 0; i < n; i++ {
		stepPts = append(stepPts, plotter.XY{X: float64(i) - 0.5, Y: areaPct[i]})
		stepPts = append(stepPts, plotter.XY{X: float64(i) + 0.5, Y: areaPct[i]})
	}
	stepLine, err := plotter.NewLine(stepPts)
	if err == nil {
		stepLine.Color = color.RGBA{85, 85, 85, 255}
		stepLine.Width = vg.Points(0.6)
		p.Add(stepLine)
	}

	// 3. Scatter points — one plotter per detected frame so each can have its
	// own radius proportional to area.  Group by edge colour for the legend.
	// We add one scatter per (edge, radius-bucket) but it's simpler to just add
	// individual single-point scatters.  With 51 detected frames that's fine.
	for i := 0; i < n; i++ {
		if !detected[i] {
			continue
		}
		pts := plotter.XYs{{X: float64(i), Y: areaPct[i]}}
		sc, err := plotter.NewScatter(pts)
		if err != nil {
			continue
		}
		c := edgeColor[domEdge[i]]
		if c == (color.RGBA{}) {
			c = color.RGBA{150, 150, 150, 255}
		}
		sc.GlyphStyle.Color = c
		// Radius: scale area [0,maxArea] → pt² [20,200], then sqrt for radius
		radiusPt2 := 20.0
		if maxArea > 0 {
			radiusPt2 = 20.0 + (areaPct[i]/maxArea)*(200.0-20.0)
		}
		sc.GlyphStyle.Radius = vg.Points(math.Sqrt(radiusPt2))
		sc.GlyphStyle.Shape = draw.CircleGlyph{}
		p.Add(sc)
	}

	// 4. Legend entries
	// Sustained-run shading swatch
	if len(sustainedRuns) > 0 {
		shadePoly, _ := plotter.NewPolygon(plotter.XYs{{X: 0, Y: 0}, {X: 1, Y: 0}, {X: 1, Y: 1}, {X: 0, Y: 1}})
		shadePoly.Color = color.RGBA{224, 108, 117, 31}
		shadePoly.LineStyle.Width = 0
		p.Legend.Add("sustained run", shadePoly)
	}
	// One scatter swatch per distinct edge label (stable order)
	for _, edge := range edgeOrder {
		if !edgeSeen[edge] {
			continue
		}
		c := edgeColor[edge]
		sc, _ := plotter.NewScatter(plotter.XYs{{X: 0, Y: 0}})
		sc.GlyphStyle.Color = c
		sc.GlyphStyle.Radius = vg.Points(5)
		sc.GlyphStyle.Shape = draw.CircleGlyph{}
		p.Legend.Add(edge, sc)
	}

	// 5. X tick labels: filename stems at interval = max(1, N/30)
	interval := n / 30
	if interval < 1 {
		interval = 1
	}
	ticks := make([]plot.Tick, 0)
	for i := 0; i < n; i += interval {
		stem := filenameStem(results[i].Path)
		ticks = append(ticks, plot.Tick{Value: float64(i), Label: stem})
	}
	p.X.Tick.Marker = manualTicks(ticks)

	// 6. Figure size: width = clamp(N*0.08, 20, 60) inches, height = 5 inches
	figW := clampF(float64(n)*0.08, 20, 60)
	figH := 5.0

	return p.Save(vg.Length(figW)*vg.Inch, vg.Length(figH)*vg.Inch, outPath)
}

// filenameStem returns the filename without directory and extension.
func filenameStem(path string) string {
	base := filepath.Base(path)
	ext := filepath.Ext(base)
	return strings.TrimSuffix(base, ext)
}

func maxAreaPct(areaPct []float64) float64 {
	m := 0.0
	for _, v := range areaPct {
		if v > m {
			m = v
		}
	}
	return m
}

func clampF(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// manualTicks implements plot.Ticker using a pre-built tick slice.
type manualTicks []plot.Tick

func (m manualTicks) Ticks(min, max float64) []plot.Tick {
	var out []plot.Tick
	for _, t := range m {
		if t.Value >= min && t.Value <= max {
			out = append(out, t)
		}
	}
	return out
}
