package domain

// Magic numbers
const (
	SSTableMagic   = "EEGS"
	SSTableVersion = 0x01
	SSTableFileExt = ".edb" // on-disk SSTable filename extension
)

const EEGDBVersion = "v1"

// DataType encodings
const (
	DataTypeADC_RAW_INT16 = 0x01
	DataTypeADC_RAW_INT24 = 0x02
	DataTypeFLOAT32       = 0x03
	DataTypeFLOAT64       = 0x04
	DataTypeINT64         = 0x05
	DataTypeEVENT         = 0xFF
)

// Compression algorithms
const (
	CompressNone             = 0x00
	CompressDeltaBitPack     = 0x01
	CompressDeltaOfDeltaS8b  = 0x02
	CompressGorillaXOR       = 0x03
	CompressRLE              = 0x04
	CompressFrameBitPack     = 0x05
	CompressLZ4              = 0x10
	CompressZstd             = 0x11
	CompressFLAC             = 0x12
	CompressWavPack          = 0x13
	CompressMultiChannelFLAC = 0x14
	CompressDWTLossy         = 0x15 // Haar DWT + threshold + quantize (lossy)
	CompressDCTLossy         = 0x16 // DCT-II + sparse coeffs (lossy)
	CompressPredictiveRice   = 0x17 // second-order predictor + Rice residuals (lossless)
	CompressMultiChannelRice = 0x18 // reference channel + predictive Rice residuals (lossless)
	CompressGraphRice        = 0x19 // adaptive parent-channel residuals + predictive Rice (lossless)
	CompressUVQuantize       = 0x1A // FLOAT fixed-step µV quantize → int16/int24 PCM
	CompressGraphZstd        = 0x1B // segmented graph/time residual + shared-dictionary Zstd
)

// Block duration defaults
const (
	DefaultWindowDurationMs               = 1000  // realtime flush: 1-second storage window
	DefaultImportWindowDurationMs         = 10000 // EDF import: max 10-second storage window
	DefaultSegmentDurationSec             = 1.0   // delta+bitpack window (seconds of signal per segment)
	DefaultCompactionTargetFileSize int64 = 256 * 1024 * 1024
	MaxChannels                           = 64
)

// Time precision: microseconds
const (
	TimePrecision = int64(1000) // 1ms = 1000us, but we store us
)
