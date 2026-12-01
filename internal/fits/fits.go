// Package fits provides a cgo wrapper around cfitsio for reading FITS files.
// It exposes functions that return the R and B float32 planes suitable for
// stray-light detection, plus a display plane for visualisation.
//
// We call cfitsio's underlying ff* functions directly because the
// fits_* names are macros and cgo cannot handle C macros.
package fits

// #cgo CFLAGS: -I/opt/homebrew/include
// #cgo LDFLAGS: -L/opt/homebrew/lib -lcfitsio
// #include <fitsio.h>
// #include <stdlib.h>
import "C"
import (
	"fmt"
	"strings"
	"unsafe"
)

// bayerOffsets maps a Bayer pattern string to
// [R row offset, R col offset, B row offset, B col offset].
var bayerOffsets = map[string][4]int{
	"RGGB": {0, 0, 1, 1},
	"GRBG": {0, 1, 1, 0},
	"GBRG": {1, 0, 0, 1},
	"BGGR": {1, 1, 0, 0},
}

// bayerLumOffsets maps a Bayer pattern string to the two G sub-pixel offsets
// [G1 row, G1 col, G2 row, G2 col] used for luminance extraction.
var bayerLumOffsets = map[string][4]int{
	"RGGB": {0, 1, 1, 0},
	"GRBG": {0, 0, 1, 1},
	"GBRG": {0, 0, 1, 1},
	"BGGR": {0, 1, 1, 0},
}

// ReadRBPlanes opens a FITS file and returns the R and B float32 planes,
// their height and width in R-plane coordinates, and any error.
// BZERO/BSCALE are applied automatically by cfitsio when reading with TFLOAT.
func ReadRBPlanes(path string) (r, b []float32, h, w int, err error) {
	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))

	var fptr *C.fitsfile
	var status C.int

	// ffopen = fits_open_file underlying function
	C.ffopen(&fptr, cpath, C.READONLY, &status)
	if status != 0 {
		return nil, nil, 0, 0, fitsError(status, "open")
	}
	defer C.ffclos(fptr, &status)

	naxis, naxes, err2 := readDimensions(fptr)
	if err2 != nil {
		return nil, nil, 0, 0, err2
	}

	data, err2 := readAllPixels(fptr, naxes)
	if err2 != nil {
		return nil, nil, 0, 0, err2
	}

	switch naxis {
	case 2:
		return extractBayer(data, fptr, int(naxes[0]), int(naxes[1]))
	case 3:
		return extractRGB(data, int(naxes[0]), int(naxes[1]))
	default:
		return nil, nil, 0, 0, fmt.Errorf("unsupported NAXIS=%d", naxis)
	}
}

// ReadDisplayPlane returns a float32 display plane for visualisation.
// NAXIS=2: 2×2 block average. NAXIS=3: R plane directly.
func ReadDisplayPlane(path string) (display []float32, h, w int, err error) {
	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))

	var fptr *C.fitsfile
	var status C.int

	C.ffopen(&fptr, cpath, C.READONLY, &status)
	if status != 0 {
		return nil, 0, 0, fitsError(status, "open")
	}
	defer C.ffclos(fptr, &status)

	naxis, naxes, err2 := readDimensions(fptr)
	if err2 != nil {
		return nil, 0, 0, err2
	}

	data, err2 := readAllPixels(fptr, naxes)
	if err2 != nil {
		return nil, 0, 0, err2
	}

	width := int(naxes[0])
	height := int(naxes[1])

	switch naxis {
	case 2:
		outH, outW := height/2, width/2
		disp := make([]float32, outH*outW)
		for row := 0; row < outH; row++ {
			for col := 0; col < outW; col++ {
				v := float32(data[(2*row)*width+(2*col)]) +
					float32(data[(2*row)*width+(2*col+1)]) +
					float32(data[(2*row+1)*width+(2*col)]) +
					float32(data[(2*row+1)*width+(2*col+1)])
				disp[row*outW+col] = v / 4.0
			}
		}
		return disp, outH, outW, nil
	case 3:
		planeSize := height * width
		disp := make([]float32, planeSize)
		for i := 0; i < planeSize; i++ {
			disp[i] = float32(data[i])
		}
		return disp, height, width, nil
	default:
		return nil, 0, 0, fmt.Errorf("unsupported NAXIS=%d", naxis)
	}
}

// ReadLumPlane opens a FITS file and returns a luminance (green-channel average
// for Bayer, or (R+G+B)/3 for RGB) float32 plane and its dimensions.
// Rows are flipped so that row 0 = top of the displayed image.
func ReadLumPlane(path string) (lum []float32, h, w int, err error) {
	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))

	var fptr *C.fitsfile
	var status C.int

	C.ffopen(&fptr, cpath, C.READONLY, &status)
	if status != 0 {
		return nil, 0, 0, fitsError(status, "open")
	}
	defer C.ffclos(fptr, &status)

	naxis, naxes, err2 := readDimensions(fptr)
	if err2 != nil {
		return nil, 0, 0, err2
	}

	data, err2 := readAllPixels(fptr, naxes)
	if err2 != nil {
		return nil, 0, 0, err2
	}

	width := int(naxes[0])
	height := int(naxes[1])

	switch naxis {
	case 2:
		return extractBayerLum(data, fptr, width, height)
	case 3:
		return extractRGBLum(data, width, height)
	default:
		return nil, 0, 0, fmt.Errorf("unsupported NAXIS=%d", naxis)
	}
}

// extractBayerLum extracts a luminance plane from a raw Bayer mosaic by
// averaging the two green sub-pixels in each 2×2 cell, flipped so row 0 = top.
func extractBayerLum(data []C.float, fptr *C.fitsfile, width, height int) ([]float32, int, int, error) {
	pattern := readBayerPat(fptr)
	off, ok := bayerLumOffsets[pattern]
	if !ok {
		off = bayerLumOffsets["RGGB"]
	}
	g1r, g1c := off[0], off[1]
	g2r, g2c := off[2], off[3]

	outH, outW := height/2, width/2
	lum := make([]float32, outH*outW)
	for row := 0; row < outH; row++ {
		srcRow := outH - 1 - row
		for col := 0; col < outW; col++ {
			g1 := float32(data[(g1r+2*srcRow)*width+(g1c+2*col)])
			g2 := float32(data[(g2r+2*srcRow)*width+(g2c+2*col)])
			lum[row*outW+col] = (g1 + g2) * 0.5
		}
	}
	return lum, outH, outW, nil
}

// extractRGBLum extracts a luminance plane from a debayered RGB cube as
// (R+G+B)/3, flipped so row 0 = top.
func extractRGBLum(data []C.float, width, height int) ([]float32, int, int, error) {
	planeSize := height * width
	lum := make([]float32, planeSize)
	for row := 0; row < height; row++ {
		srcRow := height - 1 - row
		for col := 0; col < width; col++ {
			r := float32(data[srcRow*width+col])
			g := float32(data[planeSize+srcRow*width+col])
			b := float32(data[2*planeSize+srcRow*width+col])
			lum[row*width+col] = (r + g + b) / 3.0
		}
	}
	return lum, height, width, nil
}

// readDimensions reads NAXIS and axis sizes from an open FITS file.
func readDimensions(fptr *C.fitsfile) (naxis int, naxes []C.long, err error) {
	var status C.int
	var cnaxis C.int
	// ffgidm = fits_get_img_dim
	C.ffgidm(fptr, &cnaxis, &status)
	if status != 0 {
		return 0, nil, fitsError(status, "get_img_dim")
	}
	naxArr := make([]C.long, int(cnaxis))
	// ffgisz = fits_get_img_size
	C.ffgisz(fptr, cnaxis, (*C.long)(unsafe.Pointer(&naxArr[0])), &status)
	if status != 0 {
		return 0, nil, fitsError(status, "get_img_size")
	}
	return int(cnaxis), naxArr, nil
}

// readAllPixels reads all pixels from an open FITS file as float32.
// cfitsio applies BZERO/BSCALE automatically with TFLOAT.
func readAllPixels(fptr *C.fitsfile, naxes []C.long) ([]C.float, error) {
	npix := 1
	for _, ax := range naxes {
		npix *= int(ax)
	}
	data := make([]C.float, npix)
	var status C.int
	var anynul C.int
	// ffgpv = fits_read_img
	C.ffgpv(fptr, C.TFLOAT, 1, C.LONGLONG(npix), nil,
		unsafe.Pointer(&data[0]), &anynul, &status)
	if status != 0 {
		return nil, fitsError(status, "read_img")
	}
	return data, nil
}

// extractBayer handles NAXIS=2 raw Bayer mosaic frames.
// FITS stores rows bottom-first (row 0 = bottom of the displayed image), so we
// flip vertically so that row 0 in the output planes = top of the display.
func extractBayer(data []C.float, fptr *C.fitsfile, width, height int) (r, b []float32, h, w int, err error) {
	pattern := readBayerPat(fptr)
	offsets, ok := bayerOffsets[pattern]
	if !ok {
		offsets = bayerOffsets["RGGB"]
	}
	ro, co := offsets[0], offsets[1]
	bo, bc := offsets[2], offsets[3]

	outH, outW := height/2, width/2
	rPlane := make([]float32, outH*outW)
	bPlane := make([]float32, outH*outW)
	for row := 0; row < outH; row++ {
		// srcRow: map output row (top=0) to FITS row (bottom=0)
		srcRow := outH - 1 - row
		for col := 0; col < outW; col++ {
			rPlane[row*outW+col] = float32(data[(ro+2*srcRow)*width+(co+2*col)])
			bPlane[row*outW+col] = float32(data[(bo+2*srcRow)*width+(bc+2*col)])
		}
	}
	return rPlane, bPlane, outH, outW, nil
}

// extractRGB handles NAXIS=3 debayered RGB cube (plane 0=R, plane 1=G, plane 2=B).
// FITS stores rows bottom-first; flip vertically so row 0 = top of the display.
func extractRGB(data []C.float, width, height int) (r, b []float32, h, w int, err error) {
	planeSize := height * width
	rPlane := make([]float32, planeSize)
	bPlane := make([]float32, planeSize)
	for row := 0; row < height; row++ {
		srcRow := height - 1 - row
		for col := 0; col < width; col++ {
			rPlane[row*width+col] = float32(data[srcRow*width+col])
			bPlane[row*width+col] = float32(data[2*planeSize+srcRow*width+col])
		}
	}
	return rPlane, bPlane, height, width, nil
}

// readBayerPat reads the BAYERPAT keyword; returns "RGGB" on failure.
func readBayerPat(fptr *C.fitsfile) string {
	var val [72]C.char
	var comment [72]C.char
	var status C.int
	kw := C.CString("BAYERPAT")
	defer C.free(unsafe.Pointer(kw))
	// ffgky = fits_read_key
	C.ffgky(fptr, C.TSTRING, kw, unsafe.Pointer(&val[0]), &comment[0], &status)
	if status != 0 {
		return "RGGB"
	}
	return strings.TrimSpace(C.GoString((*C.char)(unsafe.Pointer(&val[0]))))
}

// fitsError returns a formatted error from a cfitsio status code.
func fitsError(status C.int, op string) error {
	var buf [32]C.char
	// ffgerr = fits_get_errstatus
	C.ffgerr(status, &buf[0])
	msg := C.GoString(&buf[0])
	return fmt.Errorf("cfitsio %s: %s (status %d)", op, msg, int(status))
}
