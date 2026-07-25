package tcpapi

import (
	"fmt"
	"time"

	"github.com/eegdb/eegdb/pkg/auth"
	"github.com/eegdb/eegdb/pkg/common"
)

func (s *TCPServer) logTCPRequest(connectionID, requestID, remote, client, messageName string, frame *Frame, outcome string, started time.Time) {
	elapsed := time.Since(started)
	operation := "tcp_" + messageName
	common.ObserveOperation(operation, elapsed)
	baseArgs := []any{
		"protocol", "tcp",
		"connection_id", connectionID,
		"request_id", requestID,
		"remote", remote,
		"client", client,
		"message", messageName,
		"msg_type", fmt.Sprintf("0x%02x", frame.MsgType),
		"payload_bytes", len(frame.Payload),
		"outcome", outcome,
		"duration_ms", elapsed.Milliseconds(),
	}
	if s.accessLog {
		accessArgs := append([]any{"category", "access"}, baseArgs...)
		s.accessLogger.Info("tcp access", accessArgs...)
	}
	if common.PerfEnabled() && elapsed >= common.SlowThreshold() {
		perfArgs := append([]any{"category", "perf"}, baseArgs...)
		perfArgs = append(perfArgs, "slow", true, "op_name", operation)
		s.logger.Warn("slow tcp request", perfArgs...)
	}
}

func tcpMessageName(msgType uint8) string {
	switch msgType {
	case MsgHandshakeReq:
		return "handshake"
	case MsgAuthProof:
		return "auth"
	case MsgWriteSample:
		return "write_sample"
	case MsgWriteBatch:
		return "write_batch"
	case MsgCreateStudy:
		return "create_study"
	case MsgWriteEvents:
		return "write_events"
	case MsgWriteEventsJSON:
		return "write_events_json"
	case MsgFlushStudy:
		return "flush_study"
	case MsgHeartbeatReq:
		return "heartbeat"
	case MsgStatsReq:
		return "stats"
	case MsgListStudiesReq:
		return "list_studies"
	case MsgGetStudyReq:
		return "get_study"
	case MsgSearchStudiesReq:
		return "search_studies"
	case MsgDeleteStudyReq:
		return "delete_study"
	case MsgUpdateStudyReq:
		return "update_study"
	case MsgReadBatchReq:
		return "read_batch"
	case MsgReadCompressedBatchReq:
		return "read_compressed_batch"
	case MsgReadEventsReq:
		return "read_events"
	case MsgReadEventsJSONReq:
		return "read_events_json"
	case MsgQueryChannelReq:
		return "query_channel"
	case MsgClose:
		return "close"
	default:
		return "unknown"
	}
}

func allowsTCPMessage(role auth.Role, msgType uint8) bool {
	if role == auth.RoleAdmin {
		return true
	}
	switch msgType {
	case MsgHeartbeatReq, MsgStatsReq, MsgListStudiesReq, MsgGetStudyReq, MsgSearchStudiesReq, MsgReadBatchReq, MsgReadCompressedBatchReq, MsgReadEventsReq, MsgReadEventsJSONReq, MsgQueryChannelReq, MsgClose:
		return role == auth.RoleRead || role == auth.RoleWrite
	case MsgWriteSample, MsgWriteBatch, MsgCreateStudy, MsgWriteEvents, MsgWriteEventsJSON, MsgFlushStudy, MsgDeleteStudyReq, MsgUpdateStudyReq:
		return role == auth.RoleWrite
	default:
		return false
	}
}
