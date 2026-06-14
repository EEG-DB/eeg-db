//go:build cgo

package wavpacknative

/*
#cgo CFLAGS: -I${SRCDIR}/vendor/include -I${SRCDIR}/vendor/src -std=c99 -O2 -D_GNU_SOURCE
#include <stdlib.h>
#include "wavpack.h"
*/
import "C"

import (
	"fmt"
	"unsafe"
)

// DecodeMonoPCM unpacks a mono WavPack stream (tiny-encoder / raw blocks) to signed samples.
// bits is 16 or 24; returned values are sign-extended int32 samples.
func DecodeMonoPCM(data []byte, version int16, numSamples int, bits int) ([]int32, error) {
	return DecodeMonoPCMRange(data, version, numSamples, bits, 0, numSamples)
}

// DecodeMonoPCMRange unpacks only [start,end) samples without allocating the full chunk.
func DecodeMonoPCMRange(data []byte, version int16, numSamples, bits, start, end int) ([]int32, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("wavpack: empty payload")
	}
	if numSamples <= 0 {
		return nil, fmt.Errorf("wavpack: invalid sample count %d", numSamples)
	}
	if start < 0 {
		start = 0
	}
	if end <= 0 || end > numSamples {
		end = numSamples
	}
	if start >= end {
		return []int32{}, nil
	}

	errBuf := (*C.char)(C.calloc(80, 1))
	defer C.free(unsafe.Pointer(errBuf))

	mainPtr := unsafe.Pointer(&data[0])
	wpc := C.WavpackOpenRawDecoder(
		mainPtr, C.int32_t(len(data)),
		nil, 0,
		C.int16_t(version),
		errBuf,
		C.OPEN_STREAMING,
		0,
	)
	if wpc == nil {
		return nil, fmt.Errorf("wavpack open: %s", C.GoString(errBuf))
	}
	defer C.WavpackCloseFile(wpc)

	gotBits := int(C.WavpackGetBitsPerSample(wpc))
	if gotBits != bits {
		return nil, fmt.Errorf("wavpack: expected %d-bit, got %d-bit", bits, gotBits)
	}
	if int(C.WavpackGetNumChannels(wpc)) != 1 {
		return nil, fmt.Errorf("wavpack: expected mono, got %d channels", int(C.WavpackGetNumChannels(wpc)))
	}

	want := end - start
	out := make([]int32, 0, want)
	pos := 0
	buf := make([]C.int32_t, 4096)
	for pos < end {
		req := C.uint32_t(len(buf))
		remain := end - pos
		if int(req) > remain {
			req = C.uint32_t(remain)
		}
		n := C.WavpackUnpackSamples(wpc, &buf[0], req)
		if n == 0 {
			return nil, fmt.Errorf("wavpack: unpack stalled at sample %d", pos)
		}
		for i := C.uint32_t(0); i < n; i++ {
			if pos >= start {
				out = append(out, int32(buf[i]))
			}
			pos++
		}
	}
	if len(out) != want {
		return nil, fmt.Errorf("wavpack range decode got %d samples, want %d", len(out), want)
	}
	return out, nil
}
