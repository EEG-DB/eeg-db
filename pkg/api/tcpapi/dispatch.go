package tcpapi

import (
	"fmt"
	"net"
)

// dispatchFrame maps one authenticated protocol frame to its handler. It
// returns the access-log outcome and whether the connection should close.
func (s *TCPServer) dispatchFrame(conn net.Conn, frame *Frame, remoteAddr string) (string, bool) {
	switch frame.MsgType {
	case MsgWriteSample:
		s.handleWriteSample(conn, frame.Payload)
	case MsgWriteBatch:
		s.handleWriteBatch(conn, frame.Payload)
	case MsgCreateStudy:
		s.handleCreateStudy(conn, frame.Payload)
	case MsgWriteEvents:
		s.handleWriteEvents(conn, frame.Payload)
	case MsgWriteEventsJSON:
		s.handleWriteEventsJSON(conn, frame.Payload)
	case MsgFlushStudy:
		s.handleFlushStudy(conn, frame.Payload)
	case MsgHeartbeatReq:
		if err := WriteFrame(conn, MsgHeartbeatResp, nil); err != nil {
			s.logger.Warn("heartbeat response failed", "remote", remoteAddr, "err", err)
			return "write_error", true
		}
	case MsgStatsReq:
		s.handleStats(conn)
	case MsgListStudiesReq:
		s.handleListStudies(conn)
	case MsgGetStudyReq:
		s.handleGetStudy(conn, frame.Payload)
	case MsgSearchStudiesReq:
		s.handleSearchStudies(conn, frame.Payload)
	case MsgDeleteStudyReq:
		s.handleDeleteStudy(conn, frame.Payload)
	case MsgUpdateStudyReq:
		s.handleUpdateStudy(conn, frame.Payload)
	case MsgReadBatchReq:
		s.handleReadBatch(conn, frame.Payload)
	case MsgReadCompressedBatchReq:
		s.handleReadCompressedBatch(conn, frame.Payload)
	case MsgReadEventsReq:
		s.handleReadEvents(conn, frame.Payload)
	case MsgReadEventsJSONReq:
		s.handleReadEventsJSON(conn, frame.Payload)
	case MsgQueryChannelReq:
		s.handleQueryChannel(conn, frame.Payload)
	case MsgClose:
		s.logger.Debug("close received", "remote", remoteAddr)
		return "closed", true
	default:
		s.logger.Warn("unknown message type", "remote", remoteAddr, "msg_type", frame.MsgType)
		_ = WriteFrame(conn, MsgError, EncodeError(0x03, fmt.Sprintf("unknown msg type: %02x", frame.MsgType)))
		return "unknown", false
	}
	return "handled", false
}
