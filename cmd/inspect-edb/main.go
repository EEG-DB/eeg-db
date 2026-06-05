package main

import (
	"encoding/binary"
	"fmt"
	"os"

	"github.com/eegdb/eegdb/pkg/sstable"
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
	fmt.Printf("num_blocks=%d num_channels=%d block_duration_ms=%d\n", h.NumBlocks, h.NumChannels, h.BlockDurationMs)
	fmt.Printf("min_index=%d max_index=%d\n", h.MinIndex, h.MaxIndex)

	chs := r.Channels()
	for i, ch := range chs {
		if i >= 3 {
			break
		}
		fmt.Printf("ch%d label=%q rate=%.0f type=%d\n", ch.ChannelID, ch.Label, ch.SampleRate, ch.DataType)
	}

	algoCount := map[uint8]int{}
	var totalChunkPayload, totalUncompressed uint64
	scanChunks(raw, int(h.NumChannels), algoCount, &totalChunkPayload, &totalUncompressed)
	fmt.Println("compress_algo_counts:")
	for algo, n := range algoCount {
		fmt.Printf("  0x%02x: %d chunks\n", algo, n)
	}
	fmt.Printf("chunk_payload_bytes=%d uncompressed_declared=%d ratio=%.3f\n",
		totalChunkPayload, totalUncompressed, float64(totalChunkPayload)/float64(totalUncompressed))

	if len(chs) > 0 {
		samples, err := r.ReadChannel(chs[0].ChannelID)
		if err != nil {
			fmt.Printf("read ch0 err: %v\n", err)
		} else {
			fmt.Printf("ch0 decoded_samples=%d\n", len(samples))
		}
	}
}

func scanChunks(data []byte, numChannels int, algoCount map[uint8]int, payload, uncompressed *uint64) {
	if len(data) < 64 {
		return
	}
	// After header: channel dir at offset from header
	chDirOff := binary.LittleEndian.Uint64(data[40:48])
	dataOff := binary.LittleEndian.Uint64(data[48:56])
	_ = chDirOff
	pos := int(dataOff)
	// scan blocks until block index (footer at end) - heuristic: parse block headers
	for pos+32 < len(data)-200 {
		if pos+32 > len(data) {
			break
		}
		blockDataSize := binary.LittleEndian.Uint32(data[pos+12 : pos+16])
		numChunks := binary.LittleEndian.Uint32(data[pos+8 : pos+12])
		bitmapBytes := int(binary.LittleEndian.Uint16(data[pos+16 : pos+18]))
		if blockDataSize == 0 || numChunks == 0 || numChunks > 512 || bitmapBytes > 64 {
			break
		}
		blockTotal := 32 + blockDataSize + 8
		if pos+int(blockTotal) > len(data) {
			break
		}
		chunkPos := pos + 32 + bitmapBytes
		end := pos + 32 + int(blockDataSize)
		for c := uint32(0); c < numChunks && chunkPos+24 <= end; c++ {
			algo := data[chunkPos+3]
			compSz := binary.LittleEndian.Uint32(data[chunkPos+8 : chunkPos+12])
			uncompSz := binary.LittleEndian.Uint32(data[chunkPos+12 : chunkPos+16])
			algoCount[algo]++
			*payload += uint64(compSz)
			*uncompressed += uint64(uncompSz)
			chunkPos += 24 + int(compSz)
		}
		pos += int(blockTotal)
		if pos > len(data)-100 {
			break
		}
	}
}
