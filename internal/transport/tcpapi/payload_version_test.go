package tcpapi

import (
	"context"
	"testing"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	protocolv1 "github.com/EEG-DB/eeg-db/proto/gen/go/eegdb/v1"
	"github.com/stretchr/testify/require"
)

func TestIncompatiblePayloadRejectedBeforeReading(t *testing.T) {
	for _, version := range []uint32{0, eegcodec.PayloadVersion + 1} {
		s := new(protobufSession)
		response, err := s.handleProtobufReadCompressedBatch(context.Background(), nil, &protocolv1.ReadCompressedBatchRequest{
			StudyId: "s", SampleCount: 256, PayloadVersion: version,
		})
		require.Nil(t, response)
		require.ErrorContains(t, err, "unsupported codec payload version")
	}
}
