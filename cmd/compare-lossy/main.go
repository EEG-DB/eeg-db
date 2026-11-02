package main

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"

	eegcodec "github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb-storage/pkg/domain"
	"github.com/eegdb/eegdb-storage/pkg/ingest"
	"github.com/eegdb/eegdb-storage/pkg/sstable"
	"github.com/eegdb/go-edflib"
)

type mode struct {
	name  string
	codec eegcodec.BlockCodec
	lossy eegcodec.LossyCodec
}

func main() {
	edfPath := "/home/qiushui/db/EEGDB/data/tmp/data.edf"
	if len(os.Args) > 1 {
		edfPath = os.Args[1]
	}
	tmp := filepath.Join(os.TempDir(), "eegdb-compare-lossy")
	os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0755); err != nil {
		panic(err)
	}

	modes := []mode{
		{"balanced (lossless)", eegcodec.BlockCodecBalanced, eegcodec.LossyCodecNone},
		{"flac (lossless)", eegcodec.BlockCodecFLAC, eegcodec.LossyCodecNone},
		{"dwt (lossy)", eegcodec.BlockCodecBalanced, eegcodec.LossyCodecDWT},
		{"dct (lossy)", eegcodec.BlockCodecBalanced, eegcodec.LossyCodecDCT},
	}

	fmt.Printf("source: %s (%.2f MB)\n\n", edfPath, mb(fileSize(edfPath)))
	fmt.Printf("| mode | .edb size | payload/raw | algo | SNR ch0 (dB) |\n")
	fmt.Printf("|------|-----------|-------------|------|-------------|\n")

	for _, m := range modes {
		outDir := filepath.Join(tmp, m.name)
		if err := os.MkdirAll(outDir, 0755); err != nil {
			panic(err)
		}
		imp := ingest.NewEDFImporter(outDir, 0, m.codec, m.lossy, eegcodec.DefaultLossyParams())
		res, err := imp.Import(edfPath, "cmp", domain.StudyAttrs{})
		if err != nil {
			fmt.Printf("| %s | ERROR: %v |\n", m.name, err)
			continue
		}
		fi, _ := os.Stat(res.SSTablePath)
		algo, payload, uncomp := inspectPayload(res.SSTablePath)
		ratio := float64(payload) / float64(uncomp)
		snr := snrChannel0(edfPath, res.SSTablePath)
		fmt.Printf("| %s | %.2f MB | %.1f%% | %s | %.1f |\n",
			m.name, mb(fi.Size()), 100*ratio, algo, snr)
	}
}

func fileSize(path string) int64 {
	fi, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return fi.Size()
}

func mb(n int64) float64 { return float64(n) / 1e6 }

func inspectPayload(path string) (algoSummary string, payload, uncomp uint64) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "?", 0, 0
	}
	r, err := sstable.NewReader(path)
	if err != nil {
		return "?", 0, 0
	}
	defer r.Close()
	counts, payload, uncomp := scanChunks(raw, int(r.Header().NumBlocks))
	// dominant algo
	var top uint8
	var topN int
	for a, n := range counts {
		if n > topN {
			top, topN = a, n
		}
	}
	return fmt.Sprintf("0x%02x×%d", top, topN), payload, uncomp
}

func scanChunks(data []byte, numBlocks int) (map[uint8]int, uint64, uint64) {
	dataOff := binary.LittleEndian.Uint64(data[48:56])
	algoCount := map[uint8]int{}
	var payload, uncomp uint64
	pos := int(dataOff)
	for b := 0; b < numBlocks; b++ {
		if pos+32 > len(data) {
			break
		}
		numChunks := binary.LittleEndian.Uint32(data[pos+12 : pos+16])
		blockDataSize := binary.LittleEndian.Uint32(data[pos+20 : pos+24])
		reserved2 := binary.LittleEndian.Uint32(data[pos+28 : pos+32])
		bitmapBytes := binary.LittleEndian.Uint16(data[pos+16 : pos+18])
		chunkPos := pos + 32 + int(bitmapBytes)
		blockEnd := pos + 32 + int(blockDataSize)
		footerStart := pos + 32 + int(blockDataSize)
		for c := uint32(0); c < numChunks && chunkPos+24 <= blockEnd; c++ {
			algo := data[chunkPos+3]
			compSz := binary.LittleEndian.Uint32(data[chunkPos+8 : chunkPos+12])
			uncompSz := binary.LittleEndian.Uint32(data[chunkPos+12 : chunkPos+16])
			algoCount[algo]++
			payload += uint64(compSz)
			uncomp += uint64(uncompSz)
			chunkPos += 24 + int(compSz)
		}
		if reserved2&1 != 0 && chunkPos < footerStart {
			payload += uint64(footerStart - chunkPos)
		}
		pos += 32 + int(blockDataSize) + 8
	}
	return algoCount, payload, uncomp
}

func snrChannel0(edfPath, edbPath string) float64 {
	r, err := edflib.OpenRead(edfPath, true)
	if err != nil {
		return math.NaN()
	}
	defer r.Close()

	reader, err := sstable.NewReader(edbPath)
	if err != nil {
		return math.NaN()
	}
	defer reader.Close()

	h := reader.Header()
	chs := reader.Channels()
	if len(chs) == 0 {
		return math.NaN()
	}
	ch := chs[0]
	n := int(h.MaxSampleIndex - h.MinSampleIndex)

	raw, err := r.ReadDigitalAt(0, 0, n)
	if err != nil {
		return math.NaN()
	}
	orig := make([]float64, len(raw))
	for i, v := range raw {
		orig[i] = float64(v)
	}

	var recon []float64
	switch ch.DataType {
	case domain.DataTypeADC_RAW_INT24:
		got, err := reader.ReadChannelInt24ByIndex(ch.ChannelID, h.MinSampleIndex, h.MaxSampleIndex)
		if err != nil {
			return math.NaN()
		}
		recon = make([]float64, len(got))
		for i, v := range got {
			recon[i] = float64(v)
		}
	default:
		got, err := reader.ReadChannelByIndex(ch.ChannelID, h.MinSampleIndex, h.MaxSampleIndex)
		if err != nil {
			return math.NaN()
		}
		recon = make([]float64, len(got))
		for i, v := range got {
			recon[i] = float64(v)
		}
	}
	return snrDB(orig, recon)
}

func snrDB(orig, recon []float64) float64 {
	if len(orig) != len(recon) || len(orig) == 0 {
		return math.NaN()
	}
	var sig, err float64
	for i := range orig {
		d := orig[i] - recon[i]
		err += d * d
		sig += orig[i] * orig[i]
	}
	if err == 0 {
		return math.Inf(1)
	}
	return 10 * math.Log10(sig/err)
}
