package main

import (
	"encoding/binary"
	"fmt"
	"os"

	"github.com/eegdb/eegdb-storage/pkg/domain"
	"github.com/eegdb/eegdb-storage/pkg/sstable"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: inspect-edb <path.edb>")
		os.Exit(1)
	}
	path := os.Args[1]
	fi, err := os.Stat(path)
	if err != nil {
		panic(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		panic(err)
	}

	r, err := sstable.NewReader(path)
	if err != nil {
		panic(err)
	}
	defer r.Close()

	h := r.Header()
	fmt.Printf("file_size=%d (%.2f MB)\n", fi.Size(), float64(fi.Size())/1e6)
	fmt.Printf("num_blocks=%d num_channels=%d window_duration_ms=%d\n", h.NumBlocks, h.NumChannels, h.WindowDurationMs)
	fmt.Printf("min_sample_index=%d max_sample_index=%d sample_span=%d\n", h.MinSampleIndex, h.MaxSampleIndex, h.MaxSampleIndex-h.MinSampleIndex)

	chs := r.Channels()
	for i, ch := range chs {
		if i >= 3 {
			break
		}
		fmt.Printf("ch%d label=%q rate=%.0f type=%d\n", ch.ChannelID, ch.Label, ch.SampleRate, ch.DataType)
	}

	algoCount, payload, uncomp := scanChunkPayloads(raw, int(h.NumBlocks))
	fmt.Println("compress_algo_counts:")
	for algo, n := range algoCount {
		fmt.Printf("  0x%02x: %d chunks\n", algo, n)
	}
	if uncomp > 0 {
		fmt.Printf("chunk_payload_bytes=%d uncompressed_declared=%d payload_ratio=%.4f\n", payload, uncomp, float64(payload)/float64(uncomp))
		fmt.Printf("non_payload_overhead=%d (%.1f%% of file)\n", fi.Size()-int64(payload), 100*float64(fi.Size()-int64(payload))/float64(fi.Size()))
	}

	if len(chs) > 0 {
		ch := chs[0]
		switch ch.DataType {
		case domain.DataTypeADC_RAW_INT24:
			samples, err := r.ReadChannelInt24ByIndex(ch.ChannelID, h.MinSampleIndex, h.MaxSampleIndex)
			if err != nil {
				fmt.Printf("read ch0 err: %v\n", err)
			} else {
				fmt.Printf("ch0 decoded_samples=%d\n", len(samples))
			}
		default:
			samples, err := r.ReadChannelByIndex(ch.ChannelID, h.MinSampleIndex, h.MaxSampleIndex)
			if err != nil {
				fmt.Printf("read ch0 err: %v\n", err)
			} else {
				fmt.Printf("ch0 decoded_samples=%d\n", len(samples))
			}
		}
	}
}

func scanChunkPayloads(data []byte, numBlocks int) (map[uint8]int, uint64, uint64) {
	if len(data) < 64 {
		return nil, 0, 0
	}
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
