// straightlight-scan scans FITS frames and camera raw files for red/orange stray-light contamination.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/jguillaumes/straightlight-go/internal/detect"
	iraw "github.com/jguillaumes/straightlight-go/internal/raw"
	"github.com/jguillaumes/straightlight-go/internal/viz"
)

func main() {
	// --- flags ---
	pattern        := flag.String("pattern", "*.fits", "Glob pattern for directory scans")
	ratio          := flag.Float64("ratio", 2.0, "Minimum R/B ratio threshold")
	minBrightness  := flag.Float64("min-brightness", 0.05, "Minimum normalised R brightness")
	minBlob        := flag.Float64("min-blob", 0.005, "Minimum blob area fraction")
	minRedDensity  := flag.Float64("min-red-density", 0.002, "Minimum red density in blob")
	edgeMargin     := flag.Int("edge-margin", 5, "Edge attachment margin in pixels")
	closingRadius  := flag.Int("closing-radius", 20, "Dilation radius in pixels")
	minRun         := flag.Int("min-run", 3, "Min consecutive frames for sustained label")
	quiet          := flag.Bool("quiet", false, "Suppress clean-frame lines")
	rejectPath     := flag.String("reject", "", "Write reject list to this path (- = stdout)")
	rejectFormat   := flag.String("reject-format", "paths", "Reject list format: paths or siril")
	doVisualize    := flag.Bool("visualize", false, "Save per-frame PNG panels")
	doVizClean     := flag.Bool("visualize-clean", false, "Save PNG panel for clean (non-detected) frames too")
	doPlot         := flag.Bool("plot", false, "Save timeline PNG")
	vizDir         := flag.String("viz-dir", "", "Output directory for PNGs")
	elevStrip      := flag.Float64("elev-strip", 0.01, "Edge patch size as fraction of frame (0 = disable elevation check)")
	elevThreshold  := flag.Float64("elev-threshold", 0.04, "Min fractional brightness elevation above centre to flag (e.g. 0.04 = 4%%)")
	flag.Parse()

	args := flag.Args()
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "Usage: straightlight-scan [options] FILE_OR_DIR [...]")
		fmt.Fprintln(os.Stderr, "Supported formats: FITS (.fits/.fit/.fts), Canon/Nikon/Sony/Fuji/Olympus/Panasonic raw (.cr2/.cr3/.nef/.arw/.raf/.orf/.rw2/.dng)")
		flag.PrintDefaults()
		os.Exit(1)
	}

	params := detect.Params{
		RatioThreshold:  *ratio,
		MinBrightness:   *minBrightness,
		MinBlobFraction: *minBlob,
		MinRedDensity:   *minRedDensity,
		EdgeMargin:      *edgeMargin,
		ClosingRadius:   *closingRadius,
		ElevStrip:       *elevStrip,
		ElevThreshold:   *elevThreshold,
	}

	// Collect all files
	var files []string
	var firstArg string
	for i, arg := range args {
		if i == 0 {
			firstArg = arg
		}
		fi, err := os.Stat(arg)
		if err != nil {
			// Try appending FITS suffixes
			found := false
			for _, ext := range []string{".fits", ".fit", ".fts", ".cr2", ".cr3", ".nef", ".arw", ".raf", ".orf", ".rw2", ".dng"} {
				candidate := arg + ext
				if _, e2 := os.Stat(candidate); e2 == nil {
					files = append(files, absPath(candidate))
					if i == 0 {
						firstArg = candidate
					}
					found = true
					break
				}
			}
			if !found {
				fmt.Fprintf(os.Stderr, "ERROR  %s: file not found\n", arg)
			}
			continue
		}
		if fi.IsDir() {
			dirFiles, err := detect.GlobFITS(arg, *pattern)
			if err != nil {
				fmt.Fprintf(os.Stderr, "ERROR  %s: %v\n", arg, err)
				continue
			}
			for _, f := range dirFiles {
				files = append(files, absPath(f))
			}
		} else if isFITS(arg) || iraw.IsRaw(arg) {
			files = append(files, absPath(arg))
		} else {
			fmt.Fprintf(os.Stderr, "ERROR  %s: not a supported file (FITS or camera raw)\n", arg)
		}
	}

	if len(files) == 0 {
		fmt.Fprintln(os.Stderr, "No supported files found.")
		os.Exit(1)
	}

	// Resolve viz output directory
	resolvedVizDir := resolveVizDir(*vizDir, firstArg, *doVisualize || *doVizClean, *doPlot)

	// Run detection
	results := detect.ScanFiles(files, params, *minRun)

	// --- Print report ---
	nDetected, nSustained, nIsolated, nErrors := 0, 0, 0, 0
	for _, res := range results {
		if res.Error != "" {
			fmt.Fprintf(os.Stderr, "ERROR  %s: %s\n", res.Path, res.Error)
			nErrors++
			continue
		}
		if res.Detected {
			nDetected++
			fmt.Fprintf(os.Stdout, "%-13s %s\n", "STRAY LIGHT", res.Path)
			// Count sustained/isolated per frame (by first blob's persistence)
			switch res.Blobs[0].Persistence {
			case detect.PersistenceSustained:
				nSustained++
			case detect.PersistenceIsolated:
				nIsolated++
			}
			for _, blob := range res.Blobs {
				sym := persistenceSymbol(blob.Persistence)
				if blob.Elevation > 0 {
					fmt.Fprintf(os.Stdout,
						"  %s edge=%-12s  elev=+%.1f%%  persist=%-9s\n",
						sym, blob.Edge, blob.Elevation*100, blob.Persistence)
				} else {
					fmt.Fprintf(os.Stdout,
						"  %s edge=%-12s  area=%.1f%%  persist=%-9s  bbox=(%d,%d)–(%d,%d)\n",
						sym, blob.Edge, blob.AreaFraction*100, blob.Persistence,
						blob.BBox.RowMin, blob.BBox.ColMin,
						blob.BBox.RowMax, blob.BBox.ColMax)
				}
			}
		} else if !*quiet {
			fmt.Fprintf(os.Stdout, "%-13s %s\n", "clean", res.Path)
		}
	}

	// Summary line
	fmt.Fprintf(os.Stdout, "\n%d file(s) scanned — %d with stray light (%d sustained, %d isolated), %d error(s).\n",
		len(results), nDetected, nSustained, nIsolated, nErrors)

	// --- Reject list ---
	if *rejectPath != "" {
		if err := writeRejectList(results, *rejectPath, *rejectFormat); err != nil {
			fmt.Fprintf(os.Stderr, "ERROR writing reject list: %v\n", err)
		}
	}

	// --- Visualisation ---
	if *doVisualize || *doVizClean {
		for _, res := range results {
			if res.Error != "" {
				continue
			}
			outDir := resolvedVizDir
			if outDir == "" {
				outDir = filepath.Dir(res.Path)
			}
			if res.Detected && *doVisualize {
				if err := viz.SavePanel(res.Path, res.Blobs, res.Mask, outDir); err != nil {
					fmt.Fprintf(os.Stderr, "ERROR panel %s: %v\n", res.Path, err)
				}
			} else if !res.Detected && *doVizClean {
				if err := viz.SaveCleanPanel(res.Path, outDir); err != nil {
					fmt.Fprintf(os.Stderr, "ERROR panel %s: %v\n", res.Path, err)
				}
			}
		}
	}

	if *doPlot {
		outPath := filepath.Join(resolvedVizDir, "straylight_timeline.png")
		if err := viz.SaveTimeline(results, outPath); err != nil {
			fmt.Fprintf(os.Stderr, "ERROR timeline: %v\n", err)
		} else {
			absOut, _ := filepath.Abs(outPath)
			fmt.Fprintf(os.Stdout, "Timeline saved to %s\n", absOut)
		}
	}

	// Exit codes
	if nErrors > 0 {
		os.Exit(2)
	}
}

func persistenceSymbol(p string) string {
	switch p {
	case detect.PersistenceSustained:
		return "~"
	case detect.PersistenceIsolated:
		return "·"
	default:
		return " "
	}
}

func isFITS(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".fits" || ext == ".fit" || ext == ".fts"
}

// isSupported reports whether a file has a supported image extension.
func isSupported(path string) bool {
	return isFITS(path) || iraw.IsRaw(path)
}

func absPath(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	return abs
}

func resolveVizDir(flagVal, firstArg string, doViz, doPlot bool) string {
	if flagVal != "" {
		if err := os.MkdirAll(flagVal, 0o755); err == nil {
			abs, _ := filepath.Abs(flagVal)
			return abs
		}
		return flagVal
	}
	if !doViz && !doPlot {
		return ""
	}
	fi, err := os.Stat(firstArg)
	if err == nil && fi.IsDir() {
		abs, _ := filepath.Abs(firstArg)
		return abs
	}
	abs, _ := filepath.Abs(filepath.Dir(firstArg))
	return abs
}

func writeRejectList(results []detect.Result, path, format string) error {
	var w io.Writer
	if path == "-" {
		w = os.Stdout
	} else {
		f, err := os.Create(path)
		if err != nil {
			return err
		}
		defer f.Close()
		w = f
	}

	for _, res := range results {
		if !res.Detected {
			continue
		}
		var line string
		switch format {
		case "siril":
			line = filepath.Base(res.Path)
		default: // "paths"
			line = res.Path
		}
		fmt.Fprintln(w, line)
	}
	return nil
}
