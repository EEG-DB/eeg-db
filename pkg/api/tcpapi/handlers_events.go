package tcpapi

import (
	"encoding/json"
	"net"

	"github.com/eegdb/eegdb/pkg/common"
)

func (s *TCPServer) handleReadEvents(conn net.Conn, payload []byte) {
	studyID, filterJSON, err := DecodeReadEventsReq(payload)
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x6D, "invalid read events"))
		return
	}
	filter := common.QueryEventsFilter{}
	if len(filterJSON) > 0 {
		var tf tcpQueryEventsFilter
		if err := json.Unmarshal(filterJSON, &tf); err != nil {
			WriteFrame(conn, MsgError, EncodeError(0x6E, "invalid events filter"))
			return
		}
		filter.StartUS = tf.StartUS
		filter.EndUS = tf.EndUS
		filter.ChannelID = tf.ChannelID
		filter.CodePrefix = tf.CodePrefix
		filter.Type = tf.Type
		filter.TrialID = tf.TrialID
		filter.Source = tf.Source
	}
	events, err := s.database.QueryEvents(studyID, filter)
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x6F, err.Error()))
		return
	}
	resp, err := EncodeReadEventsResp(events)
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x70, err.Error()))
		return
	}
	detail := map[string]interface{}{
		"protocol":    "tcp",
		"remote_addr": conn.RemoteAddr().String(),
		"count":       len(events),
		"start_us":    filter.StartUS,
		"end_us":      filter.EndUS,
		"code":        filter.CodePrefix,
		"type":        filter.Type,
		"trial_id":    filter.TrialID,
		"source":      filter.Source,
	}
	if filter.ChannelID != nil {
		detail["channel_id"] = *filter.ChannelID
	}
	s.database.Audit("query_events", studyID, detail)
	WriteFrame(conn, MsgReadEventsResp, resp)
}

func (s *TCPServer) handleReadEventsJSON(conn net.Conn, payload []byte) {
	studyID, filterJSON, err := DecodeReadEventsJSONReq(payload)
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x90, "invalid read events json"))
		return
	}
	filter := common.QueryEventsFilter{}
	if len(filterJSON) > 0 {
		var tf tcpQueryEventsFilter
		if err := json.Unmarshal(filterJSON, &tf); err != nil {
			WriteFrame(conn, MsgError, EncodeError(0x91, "invalid events filter"))
			return
		}
		filter.StartUS = tf.StartUS
		filter.EndUS = tf.EndUS
		filter.ChannelID = tf.ChannelID
		filter.CodePrefix = tf.CodePrefix
		filter.Type = tf.Type
		filter.TrialID = tf.TrialID
		filter.Source = tf.Source
	}
	events, err := s.database.QueryEvents(studyID, filter)
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x92, err.Error()))
		return
	}
	resp, err := EncodeReadEventsJSONResp(events)
	if err != nil {
		WriteFrame(conn, MsgError, EncodeError(0x93, err.Error()))
		return
	}
	s.database.Audit("query_events", studyID, map[string]interface{}{
		"protocol":    "tcp",
		"remote_addr": conn.RemoteAddr().String(),
		"count":       len(events),
		"start_us":    filter.StartUS,
		"end_us":      filter.EndUS,
		"code":        filter.CodePrefix,
		"type":        filter.Type,
		"trial_id":    filter.TrialID,
		"source":      filter.Source,
		"mode":        "json",
	})
	WriteFrame(conn, MsgReadEventsJSONResp, resp)
}
