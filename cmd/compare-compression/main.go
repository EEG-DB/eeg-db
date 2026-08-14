package main

import (
	"encoding/binary"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	eegcodec "github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/ingest"
	"github.com/eegdb/eegdb/pkg/sstable"
)

type mode struct {
	name  string
	codec eegcodec.BlockCodec
}

func main() {
	blockMS := flag.Uint("block-ms", 10000, "import block duration in milliseconds")
	tmpRoot := flag.String("tmp", "", "temporary output directory (default: os temp)")
	keep := flag.Bool("keep", false, "keep generated .edb files")
	modeList := flag.String("modes", "lz4,zstd,flac,wavpack,best", "comma-separated modes to benchmark")
	autoBlock := flag.Bool("auto-block", false, "choose 10/30/60-second block duration from EDF characteristics")
	flag.Parse()

	if flag.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: compare-compression [flags] FILE.edf|FILE.bdf")
		flag.PrintDefaults()
		os.Exit(2)
	}
	source := flag.Arg(0)
	if _, err := os.Stat(source); err != nil {
		fmt.Fprintf(os.Stderr, "source: %v\n", err)
		os.Exit(1)
	}

	workDir := *tmpRoot
	if workDir == "" {
		workDir = filepath.Join(os.TempDir(), "eegdb-compare-compression")
	}
	if !*keep {
		_ = os.RemoveAll(workDir)
		defer os.RemoveAll(workDir)
	}
	if err := os.MkdirAll(workDir, 0755); err != nil {
		fmt.Fprintf(os.Stderr, "tmp: %v\n", err)
		os.Exit(1)
	}

	modes := []mode{
		{"lz4", eegcodec.BlockCodecLZ4},
		{"zstd", eegcodec.BlockCodecZstd},
		{"flac", eegcodec.BlockCodecFLAC},
		{"wavpack", eegcodec.BlockCodecWavPack},
		{"best", eegcodec.BlockCodecBest},
	}
	wanted := make(map[string]bool)
	for _, name := range strings.Split(*modeList, ",") {
		wanted[strings.TrimSpace(name)] = true
	}

	fmt.Printf("source: %s (%.2f MB)\n", source, mb(fileSize(source)))
	fmt.Printf("block_ms: %d\n\n", *blockMS)
	fmt.Println("| mode | .edb size | payload/raw | import | decode ch0 | algos |")
	fmt.Println("|------|-----------|-------------|--------|------------|-------|")
	for _, m := range modes {
		if !wanted[m.name] {
			continue
		}
		row := runMode(source, workDir, uint32(*blockMS), m, *autoBlock)
		fmt.Println(row)
	}
	if *keep {
		fmt.Printf("\noutputs kept under: %s\n", workDir)
	}
}

func runMode(source, workDir string, blockMS uint32, m mode, autoBlock bool) string {
	outDir := filepath.Join(workDir, safeName(m.name))
	if err := os.MkdirAll(outDir, 0755); err != nil {
		return fmt.Sprintf("| %s | ERROR | | | | %v |", m.name, err)
	}
	imp := ingest.NewEDFImporter(outDir, blockMS, m.codec, eegcodec.LossyCodecNone, eegcodec.DefaultLossyParams()).WithAutoWindowDuration(autoBlock)

	start := time.Now()
	res, err := imp.Import(source, "compression-bench", domain.StudyAttrs{})
	importDur := time.Since(start)
	if err != nil {
		return fmt.Sprintf("| %s | ERROR | | %s | | %v |", m.name, formatDuration(importDur), err)
	}

	fi, err := os.Stat(res.SSTablePath)
	if err != nil {
		return fmt.Sprintf("| %s | ERROR | | %s | | %v |", m.name, formatDuration(importDur), err)
	}
	algos, payload, raw := inspectPayload(res.SSTablePath)
	if autoBlock {
		algos = fmt.Sprintf("block=%dms, %s", res.WindowDurationMs, algos)
	}
	decodeDur := decodeFirstChannel(res.SSTablePath)
	ratio := "-"
	if raw > 0 {
		ratio = fmt.Sprintf("%.2f%%", 100*float64(payload)/float64(raw))
	}
	return fmt.Sprintf("| %s | %.2f MB | %s | %s | %s | %s |",
		m.name, mb(fi.Size()), ratio, formatDuration(importDur), formatDuration(decodeDur), algos)
}

func inspectPayload(path string) (string, uint64, uint64) {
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
	return formatAlgoCounts(counts), payload, uncomp
}

func scanChunks(data []byte, numBlocks int) (map[uint8]int, uint64, uint64) {
	if len(data) < 64 {
		return nil, 0, 0
	}
	dataOff := binary.LittleEndian.Uint64(data[48:56])
	counts := map[uint8]int{}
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
		footerStart := blockEnd
		for c := uint32(0); c < numChunks && chunkPos+24 <= blockEnd; c++ {
			algo := data[chunkPos+3]
			compSz := binary.LittleEndian.Uint32(data[chunkPos+8 : chunkPos+12])
			uncompSz := binary.LittleEndian.Uint32(data[chunkPos+12 : chunkPos+16])
			counts[algo]++
			payload += uint64(compSz)
			uncomp += uint64(uncompSz)
			chunkPos += 24 + int(compSz)
		}
		if reserved2&1 != 0 && chunkPos < footerStart {
			payload += uint64(footerStart - chunkPos)
		}
		pos += 32 + int(blockDataSize) + 8
	}
	return counts, payload, uncomp
}

func decodeFirstChannel(path string) time.Duration {
	r, err := sstable.NewReader(path)
	if err != nil {
		return 0
	}
	defer r.Close()
	chs := r.Channels()
	if len(chs) == 0 {
		return 0
	}
	h := r.Header()
	ch := chs[0]
	start := time.Now()
	switch ch.DataType {
	case domain.DataTypeADC_RAW_INT24:
		_, _ = r.ReadChannelInt24ByIndex(ch.ChannelID, h.MinSampleIndex, h.MaxSampleIndex)
	default:
		_, _ = r.ReadChannelByIndex(ch.ChannelID, h.MinSampleIndex, h.MaxSampleIndex)
	}
	return time.Since(start)
}

func formatAlgoCounts(counts map[uint8]int) string {
	if len(counts) == 0 {
		return "?"
	}
	type pair struct {
		algo uint8
		n    int
	}
	pairs := make([]pair, 0, len(counts))
	for algo, n := range counts {
		pairs = append(pairs, pair{algo: algo, n: n})
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].n == pairs[j].n {
			return pairs[i].algo < pairs[j].algo
		}
		return pairs[i].n > pairs[j].n
	})
	parts := make([]string, 0, len(pairs))
	for _, p := range pairs {
		parts = append(parts, fmt.Sprintf("%s:%d", algoName(p.algo), p.n))
	}
	return strings.Join(parts, ", ")
}

func algoName(algo uint8) string {
	switch algo {
	case domain.CompressNone:
		return "none"
	case domain.CompressDeltaBitPack:
		return "delta"
	case domain.CompressLZ4:
		return "lz4"
	case domain.CompressZstd:
		return "zstd"
	case domain.CompressFLAC:
		return "flac"
	case domain.CompressWavPack:
		return "wavpack"
	case domain.CompressMultiChannelFLAC:
		return "mcfb"
	case domain.CompressPredictiveRice:
		return "rice"
	case domain.CompressMultiChannelRice:
		return "mcrice"
	case domain.CompressGraphRice:
		return "grrice"
	case domain.CompressAdaptivePCM:
		return "adaptive"
	default:
		return fmt.Sprintf("0x%02x", algo)
	}
}

func fileSize(path string) int64 {
	fi, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return fi.Size()
}

func formatDuration(d time.Duration) string {
	if d == 0 {
		return "-"
	}
	if d < time.Second {
		return fmt.Sprintf("%.0fms", float64(d.Microseconds())/1000)
	}
	return fmt.Sprintf("%.2fs", d.Seconds())
}

func mb(n int64) float64 {
	return float64(n) / 1e6
}

func safeName(s string) string {
	return strings.NewReplacer("/", "_", " ", "_", "(", "", ")", "").Replace(s)
}
