// Package raw provides a cgo wrapper around libraw for reading camera raw files
// (CR2, CR3, NEF, ARW, etc.). It exposes functions that return the R and B
// float32 planes in the same format as internal/fits, suitable for stray-light
// detection without any further conversion.
package raw

// #cgo CFLAGS: -I/opt/homebrew/include
// #cgo LDFLAGS: -L/opt/homebrew/lib -lraw_r
// #include <libraw/libraw.h>
// #include <stdlib.h>
import "C"
import (
	"fmt"
	"unsafe"
)

// ReadRBPlanes opens a camera raw file and returns the R and B float32 planes,
// their height and width in Bayer-subsampled coordinates, and any error.
//
// The function:
//  1. Opens and unpacks the raw file via libraw.
//  2. Calls libraw_subtract_black to remove per-channel black levels.
//  3. Reads the Bayer pattern from libraw's filters field.
//  4. Extracts the R and B sub-pixel planes from the raw mosaic.
//  5. Flips rows vertically so that row 0 = top of the displayed image,
//     consistent with the FITS reader in internal/fits.
//
// Output dimensions are (raw_height/2, raw_width/2) after Bayer subsampling,
// excluding any top/left margin set by the camera.
func ReadRBPlanes(path string) (r, b []float32, h, w int, err error) {
	lr := C.libraw_init(0)
	if lr == nil {
		return nil, nil, 0, 0, fmt.Errorf("libraw: init failed")
	}
	defer C.libraw_close(lr)

	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))

	if ret := C.libraw_open_file(lr, cpath); ret != C.LIBRAW_SUCCESS {
		return nil, nil, 0, 0, rawError(ret, "open")
	}
	if ret := C.libraw_unpack(lr); ret != C.LIBRAW_SUCCESS {
		return nil, nil, 0, 0, rawError(ret, "unpack")
	}

	// Subtract per-channel black levels in-place.
	C.libraw_subtract_black(lr)

	sz := lr.sizes
	rawW := int(sz.raw_width)
	topMargin := int(sz.top_margin)
	leftMargin := int(sz.left_margin)
	// Active image area after margins.
	activeH := int(sz.height)
	activeW := int(sz.width)

	// Bayer pattern via libraw_COLOR: encodes which colour occupies each
	// (row%2, col%2) position. We call it for the four sub-pixel positions.
	//   libraw_COLOR returns: 0=R, 1=G, 2=B, 3=G2
	rRow, rCol := bayerOffset(lr, 0) // R sub-pixel row/col parity within 2×2
	bRow, bCol := bayerOffset(lr, 2) // B sub-pixel row/col parity within 2×2

	outH := activeH / 2
	outW := activeW / 2

	rPlane := make([]float32, outH*outW)
	bPlane := make([]float32, outH*outW)

	rawImg := lr.rawdata.raw_image // ushort* pointing to the raw mosaic

	for row := 0; row < outH; row++ {
		// Flip: FITS/libraw store rows bottom-first; map output row (top=0)
		// to source row (bottom=0) within the active area.
		srcRow := outH - 1 - row
		for col := 0; col < outW; col++ {
			// Absolute mosaic coordinates for the R and B sub-pixels.
			rMosaicRow := topMargin + rRow + 2*srcRow
			rMosaicCol := leftMargin + rCol + 2*col
			bMosaicRow := topMargin + bRow + 2*srcRow
			bMosaicCol := leftMargin + bCol + 2*col

			rVal := float32(*(*C.ushort)(unsafe.Pointer(
				uintptr(unsafe.Pointer(rawImg)) +
					uintptr(rMosaicRow*rawW+rMosaicCol)*2)))
			bVal := float32(*(*C.ushort)(unsafe.Pointer(
				uintptr(unsafe.Pointer(rawImg)) +
					uintptr(bMosaicRow*rawW+bMosaicCol)*2)))

			rPlane[row*outW+col] = rVal
			bPlane[row*outW+col] = bVal
		}
	}

	return rPlane, bPlane, outH, outW, nil
}

// bayerOffset returns the (row parity, col parity) within a 2×2 Bayer cell
// for the colour identified by colorID (0=R, 1=G, 2=B, 3=G2).
// It probes the four 2×2 positions until it finds the matching colour.
// Falls back to (0,0) for R and (1,1) for B if not found (RGGB default).
func bayerOffset(lr *C.libraw_data_t, colorID C.int) (rowOff, colOff int) {
	for r := 0; r < 2; r++ {
		for c := 0; c < 2; c++ {
			if C.libraw_COLOR(lr, C.int(r), C.int(c)) == colorID {
				return r, c
			}
		}
	}
	// Fallback: RGGB defaults
	if colorID == 0 {
		return 0, 0 // R
	}
	return 1, 1 // B
}

// rawError formats a libraw error code into a Go error.
func rawError(code C.int, op string) error {
	msg := C.GoString(C.libraw_strerror(code))
	return fmt.Errorf("libraw %s: %s (code %d)", op, msg, int(code))
}

// ReadLumPlane opens a camera raw file and returns a luminance plane (average
// of the two green sub-pixels per 2×2 Bayer cell), flipped so row 0 = top.
// Output dimensions are (activeH/2, activeW/2).
func ReadLumPlane(path string) (lum []float32, h, w int, err error) {
	lr := C.libraw_init(0)
	if lr == nil {
		return nil, 0, 0, fmt.Errorf("libraw: init failed")
	}
	defer C.libraw_close(lr)

	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))

	if ret := C.libraw_open_file(lr, cpath); ret != C.LIBRAW_SUCCESS {
		return nil, 0, 0, rawError(ret, "open")
	}
	if ret := C.libraw_unpack(lr); ret != C.LIBRAW_SUCCESS {
		return nil, 0, 0, rawError(ret, "unpack")
	}
	C.libraw_subtract_black(lr)

	sz := lr.sizes
	rawW := int(sz.raw_width)
	topMargin := int(sz.top_margin)
	leftMargin := int(sz.left_margin)
	activeH := int(sz.height)
	activeW := int(sz.width)

	// Find the two green sub-pixel offsets within the 2×2 cell.
	g1r, g1c, g2r, g2c := -1, -1, -1, -1
	for r := 0; r < 2; r++ {
		for c := 0; c < 2; c++ {
			col := C.libraw_COLOR(lr, C.int(r), C.int(c))
			if col == 1 || col == 3 { // G or G2
				if g1r < 0 {
					g1r, g1c = r, c
				} else {
					g2r, g2c = r, c
				}
			}
		}
	}
	if g1r < 0 {
		g1r, g1c = 0, 1 // RGGB fallback
	}
	if g2r < 0 {
		g2r, g2c = 1, 0
	}

	outH := activeH / 2
	outW := activeW / 2
	lumPlane := make([]float32, outH*outW)
	rawImg := lr.rawdata.raw_image

	for row := 0; row < outH; row++ {
		srcRow := outH - 1 - row
		for col := 0; col < outW; col++ {
			g1MosaicRow := topMargin + g1r + 2*srcRow
			g1MosaicCol := leftMargin + g1c + 2*col
			g2MosaicRow := topMargin + g2r + 2*srcRow
			g2MosaicCol := leftMargin + g2c + 2*col

			g1Val := float32(*(*C.ushort)(unsafe.Pointer(
				uintptr(unsafe.Pointer(rawImg)) +
					uintptr(g1MosaicRow*rawW+g1MosaicCol)*2)))
			g2Val := float32(*(*C.ushort)(unsafe.Pointer(
				uintptr(unsafe.Pointer(rawImg)) +
					uintptr(g2MosaicRow*rawW+g2MosaicCol)*2)))

			lumPlane[row*outW+col] = (g1Val + g2Val) * 0.5
		}
	}
	return lumPlane, outH, outW, nil
}

// ReadDisplayPlane opens a camera raw file and returns a display-ready
// luminance plane (2×2 block average of all four Bayer sub-pixels),
// flipped so row 0 = top. Output dimensions are (activeH/2, activeW/2).
func ReadDisplayPlane(path string) (disp []float32, h, w int, err error) {
	lr := C.libraw_init(0)
	if lr == nil {
		return nil, 0, 0, fmt.Errorf("libraw: init failed")
	}
	defer C.libraw_close(lr)

	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))

	if ret := C.libraw_open_file(lr, cpath); ret != C.LIBRAW_SUCCESS {
		return nil, 0, 0, rawError(ret, "open")
	}
	if ret := C.libraw_unpack(lr); ret != C.LIBRAW_SUCCESS {
		return nil, 0, 0, rawError(ret, "unpack")
	}
	C.libraw_subtract_black(lr)

	sz := lr.sizes
	rawW := int(sz.raw_width)
	topMargin := int(sz.top_margin)
	leftMargin := int(sz.left_margin)
	activeH := int(sz.height)
	activeW := int(sz.width)

	outH := activeH / 2
	outW := activeW / 2
	dispPlane := make([]float32, outH*outW)
	rawImg := lr.rawdata.raw_image

	for row := 0; row < outH; row++ {
		srcRow := outH - 1 - row
		for col := 0; col < outW; col++ {
			baseRow := topMargin + 2*srcRow
			baseCol := leftMargin + 2*col
			v00 := float32(*(*C.ushort)(unsafe.Pointer(uintptr(unsafe.Pointer(rawImg)) + uintptr((baseRow+0)*rawW+(baseCol+0))*2)))
			v01 := float32(*(*C.ushort)(unsafe.Pointer(uintptr(unsafe.Pointer(rawImg)) + uintptr((baseRow+0)*rawW+(baseCol+1))*2)))
			v10 := float32(*(*C.ushort)(unsafe.Pointer(uintptr(unsafe.Pointer(rawImg)) + uintptr((baseRow+1)*rawW+(baseCol+0))*2)))
			v11 := float32(*(*C.ushort)(unsafe.Pointer(uintptr(unsafe.Pointer(rawImg)) + uintptr((baseRow+1)*rawW+(baseCol+1))*2)))
			dispPlane[row*outW+col] = (v00 + v01 + v10 + v11) * 0.25
		}
	}
	return dispPlane, outH, outW, nil
}

// IsRaw reports whether the file extension is a supported camera raw format.
func IsRaw(path string) bool {
	// Extract extension manually to avoid importing filepath in this package.
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] == '.' {
			ext := path[i:]
			switch ext {
			case ".cr2", ".CR2",
				".cr3", ".CR3",
				".nef", ".NEF",
				".arw", ".ARW",
				".raf", ".RAF",
				".orf", ".ORF",
				".rw2", ".RW2",
				".dng", ".DNG":
				return true
			}
			return false
		}
	}
	return false
}
