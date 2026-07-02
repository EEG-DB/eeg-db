package tcp

import (
	"encoding/json"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/eegdb/eegdb-codec/pkg/compress"
	"github.com/eegdb/eegdb/pkg/auth"
	"github.com/eegdb/eegdb/pkg/common"
	"github.com/eegdb/eegdb/pkg/db"
	"github.com/eegdb/eegdb/pkg/ipallow"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTCPFloat32WriteBatchRoundTrip(t *testing.T) {
	database, err := db.Open(db.Options{
		DataDir:      t.TempDir(),
		MemTableSize: 64 * 1024 * 1024,
	})
	require.NoError(t, err)
	t.Cleanup(func() { database.Close() })

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { ln.Close() })

	srv := NewServer(database, ServerConfig{})
	go func() {
		conn, acceptErr := ln.Accept()
		if acceptErr != nil {
			return
		}
		srv.handleConnection(conn)
	}()

	conn, err := net.Dial("tcp", ln.Addr().String())
	require.NoError(t, err)
	t.Cleanup(func() { conn.Close() })

	require.NoError(t, WriteFrame(conn, MsgHandshakeReq, EncodeHandshakeReq("test-client")))
	frame, err := ReadFrame(conn)
	require.NoError(t, err)
	assert.Equal(t, MsgHandshakeResp, frame.MsgType)

	channels := []common.ChannelDef{
		{ChannelID: 0, Label: "F3", DataType: common.DataTypeFLOAT32, SampleRate: 512},
	}
	chJSON, _ := json.Marshal(channels)
	require.NoError(t, WriteFrame(conn, MsgCreateStudy, EncodeCreateStudy("tcp-test", chJSON, nil)))
	frame, err = ReadFrame(conn)
	require.NoError(t, err)
	studyID, err := DecodeCreateStudyResp(frame.Payload)
	require.NoError(t, err)

	want := []float32{1.25, 2.5, 3.75}
	payload, err := EncodeWriteBatch(studyID, 0, common.DataTypeFLOAT32, 0, want)
	require.NoError(t, err)
	require.NoError(t, WriteFrame(conn, MsgWriteBatch, payload))

	require.NoError(t, WriteFrame(conn, MsgFlushStudy, EncodeFlushStudy(studyID)))
	time.Sleep(50 * time.Millisecond)

	got, err := database.QueryChannelFloat32ByIndex(studyID, 0, 0, 3)
	require.NoError(t, err)
	assert.Equal(t, want, got)
}

func TestTCPMessageAuthorization(t *testing.T) {
	assert.True(t, allowsTCPMessage(auth.RoleRead, MsgReadBatchReq))
	assert.True(t, allowsTCPMessage(auth.RoleRead, MsgListStudiesReq))
	assert.False(t, allowsTCPMessage(auth.RoleRead, MsgWriteBatch))
	assert.False(t, allowsTCPMessage(auth.RoleRead, MsgCreateStudy))

	assert.True(t, allowsTCPMessage(auth.RoleWrite, MsgWriteBatch))
	assert.True(t, allowsTCPMessage(auth.RoleWrite, MsgReadBatchReq))
	assert.False(t, allowsTCPMessage(auth.RoleWrite, MsgAuthProof))

	assert.True(t, allowsTCPMessage(auth.RoleAdmin, MsgAuthProof))
}

func TestTCPInt24WriteBatchRoundTrip(t *testing.T) {
	database, err := db.Open(db.Options{
		DataDir:      t.TempDir(),
		MemTableSize: 64 * 1024 * 1024,
	})
	require.NoError(t, err)
	t.Cleanup(func() { database.Close() })

	conn, studyID := dialTCPStudy(t, database, []common.ChannelDef{
		{ChannelID: 0, Label: "Fp1", DataType: common.DataTypeADC_RAW_INT24, SampleRate: 250},
	})
	defer conn.Close()

	want := []int32{100, -200, 300, -400}
	payload, err := EncodeWriteBatch(studyID, 0, common.DataTypeADC_RAW_INT24, 0, want)
	require.NoError(t, err)
	require.NoError(t, WriteFrame(conn, MsgWriteBatch, payload))
	require.NoError(t, WriteFrame(conn, MsgFlushStudy, EncodeFlushStudy(studyID)))
	time.Sleep(50 * time.Millisecond)

	got, err := database.QueryChannelInt24ByIndex(studyID, 0, 0, 4)
	require.NoError(t, err)
	assert.Equal(t, want, got)
}

func TestTCPEventsServerRoundTrip(t *testing.T) {
	database, err := db.Open(db.Options{DataDir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { database.Close() })

	conn, studyID := dialTCPStudy(t, database, []common.ChannelDef{
		{ChannelID: 0, Label: "F3", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 512},
	})
	defer conn.Close()

	events := []common.Event{{Onset: 12345, Duration: 1000, Code: "stim", Description: "odd", ChannelID: 0xFFFF}}
	eventData, err := EncodeEventsList(events)
	require.NoError(t, err)
	require.NoError(t, WriteFrame(conn, MsgWriteEvents, EncodeWriteEvents(studyID, eventData)))
	time.Sleep(50 * time.Millisecond)

	got, err := database.QueryEvents(studyID, common.QueryEventsFilter{})
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "stim", got[0].Code)
	assert.Equal(t, "odd", got[0].Description)
}

func TestTCPFloat64WriteBatchRoundTrip(t *testing.T) {
	database, err := db.Open(db.Options{DataDir: t.TempDir(), MemTableSize: 64 * 1024 * 1024})
	require.NoError(t, err)
	t.Cleanup(func() { database.Close() })

	conn, studyID := dialTCPStudy(t, database, []common.ChannelDef{
		{ChannelID: 0, Label: "X", DataType: common.DataTypeFLOAT64, SampleRate: 200},
	})
	defer conn.Close()

	want := []float64{1.1, 2.2, 3.3}
	payload, err := EncodeWriteBatch(studyID, 0, common.DataTypeFLOAT64, 0, want)
	require.NoError(t, err)
	require.NoError(t, WriteFrame(conn, MsgWriteBatch, payload))
	require.NoError(t, WriteFrame(conn, MsgFlushStudy, EncodeFlushStudy(studyID)))
	time.Sleep(50 * time.Millisecond)

	got, err := database.QueryChannelFloat64ByIndex(studyID, 0, 0, 3)
	require.NoError(t, err)
	assert.Equal(t, want, got)
}

func TestTCPInt64WriteBatchRoundTrip(t *testing.T) {
	database, err := db.Open(db.Options{DataDir: t.TempDir(), MemTableSize: 64 * 1024 * 1024})
	require.NoError(t, err)
	t.Cleanup(func() { database.Close() })

	conn, studyID := dialTCPStudy(t, database, []common.ChannelDef{
		{ChannelID: 0, Label: "T", DataType: common.DataTypeINT64, SampleRate: 100},
	})
	defer conn.Close()

	want := []int64{42, -7, 99}
	payload, err := EncodeWriteBatch(studyID, 0, common.DataTypeINT64, 0, want)
	require.NoError(t, err)
	require.NoError(t, WriteFrame(conn, MsgWriteBatch, payload))
	require.NoError(t, WriteFrame(conn, MsgFlushStudy, EncodeFlushStudy(studyID)))
	time.Sleep(50 * time.Millisecond)

	got, err := database.QueryChannelInt64ByIndex(studyID, 0, 0, 3)
	require.NoError(t, err)
	assert.Equal(t, want, got)
}

func TestTCPCreateStudyAttrsRoundTrip(t *testing.T) {
	database, err := db.Open(db.Options{DataDir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { database.Close() })

	conn, studyID := dialTCPStudyWithAttrs(t, database,
		[]common.ChannelDef{{ChannelID: 0, Label: "F3", SampleRate: 512}},
		common.StudyAttrs{Lab: "PKU", Paradigm: "oddball"},
	)
	defer conn.Close()

	study, err := database.GetStudy(studyID)
	require.NoError(t, err)
	assert.Equal(t, "PKU", study.Attributes.Lab)
	assert.Equal(t, "oddball", study.Attributes.Paradigm)
	_ = conn
}

func TestTCPReadBatchRoundTrip(t *testing.T) {
	database, err := db.Open(db.Options{DataDir: t.TempDir(), MemTableSize: 64 * 1024 * 1024})
	require.NoError(t, err)
	t.Cleanup(func() { database.Close() })

	conn, studyID := dialTCPStudy(t, database, []common.ChannelDef{
		{ChannelID: 0, Label: "F3", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 512},
	})
	defer conn.Close()

	want := []int16{10, 20, 30, 40}
	payload, err := EncodeWriteBatch(studyID, 0, common.DataTypeADC_RAW_INT16, 0, want)
	require.NoError(t, err)
	require.NoError(t, WriteFrame(conn, MsgWriteBatch, payload))
	require.NoError(t, WriteFrame(conn, MsgFlushStudy, EncodeFlushStudy(studyID)))
	time.Sleep(50 * time.Millisecond)

	require.NoError(t, WriteFrame(conn, MsgReadBatchReq, EncodeReadBatchReq(studyID, 0, common.DataTypeADC_RAW_INT16, 0, 4)))
	frame, err := ReadFrame(conn)
	require.NoError(t, err)
	require.Equal(t, MsgReadBatchResp, frame.MsgType)
	_, _, _, _, count, data, err := DecodeWriteBatch(frame.Payload)
	require.NoError(t, err)
	assert.Equal(t, 4, count)
	got := make([]int16, count)
	for i := 0; i < count; i++ {
		got[i] = int16(data[i*2]) | int16(data[i*2+1])<<8
	}
	assert.Equal(t, want, got)
}

func TestTCPReadCompressedBatchRoundTrip(t *testing.T) {
	database, err := db.Open(db.Options{DataDir: t.TempDir(), MemTableSize: 64 * 1024 * 1024})
	require.NoError(t, err)
	t.Cleanup(func() { database.Close() })

	conn, studyID := dialTCPStudy(t, database, []common.ChannelDef{
		{ChannelID: 0, Label: "F3", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 512},
	})
	defer conn.Close()

	want := []int16{10, 20, 30, 40}
	payload, err := EncodeWriteBatch(studyID, 0, common.DataTypeADC_RAW_INT16, 0, want)
	require.NoError(t, err)
	require.NoError(t, WriteFrame(conn, MsgWriteBatch, payload))
	require.NoError(t, WriteFrame(conn, MsgFlushStudy, EncodeFlushStudy(studyID)))
	time.Sleep(50 * time.Millisecond)

	req := EncodeReadCompressedBatchReq(studyID, 0, common.DataTypeADC_RAW_INT16, 0, 4, uint8(compress.BlockCodecLZ4))
	require.NoError(t, WriteFrame(conn, MsgReadCompressedBatchReq, req))
	frame, err := ReadFrame(conn)
	require.NoError(t, err)
	require.Equal(t, MsgReadCompressedBatchResp, frame.MsgType)

	_, _, dataType, _, count, algo, compressedPayload, err := DecodeReadCompressedBatchResp(frame.Payload)
	require.NoError(t, err)
	require.Equal(t, uint8(common.DataTypeADC_RAW_INT16), dataType)
	require.Equal(t, uint32(4), count)
	got, err := compress.DecodeInt16SamplesRange(compressedPayload, algo, int(count), 0, int(count))
	require.NoError(t, err)
	assert.Equal(t, want, got)
}

func TestTCPListGetSearchRoundTrip(t *testing.T) {
	database, err := db.Open(db.Options{DataDir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { database.Close() })

	conn, studyID := dialTCPStudyWithAttrs(t, database,
		[]common.ChannelDef{{ChannelID: 0, Label: "F3", SampleRate: 512}},
		common.StudyAttrs{Lab: "PKU", Paradigm: "oddball"},
	)
	defer conn.Close()

	require.NoError(t, WriteFrame(conn, MsgListStudiesReq, nil))
	frame, err := ReadFrame(conn)
	require.NoError(t, err)
	require.Equal(t, MsgListStudiesResp, frame.MsgType)
	listJSON, err := DecodeJSONPayload(frame.Payload)
	require.NoError(t, err)
	var list studyListResp
	require.NoError(t, json.Unmarshal(listJSON, &list))
	require.Len(t, list.Studies, 1)
	assert.Equal(t, studyID, list.Studies[0].StudyID)

	require.NoError(t, WriteFrame(conn, MsgGetStudyReq, EncodeStudyIDReq(studyID)))
	frame, err = ReadFrame(conn)
	require.NoError(t, err)
	require.Equal(t, MsgGetStudyResp, frame.MsgType)
	studyJSON, err := DecodeJSONPayload(frame.Payload)
	require.NoError(t, err)
	var study common.Study
	require.NoError(t, json.Unmarshal(studyJSON, &study))
	assert.Equal(t, "PKU", study.Attributes.Lab)

	attrsJSON, _ := json.Marshal(map[string]string{"lab": "PKU", "paradigm": "oddball"})
	require.NoError(t, WriteFrame(conn, MsgSearchStudiesReq, EncodeSearchStudiesReq(attrsJSON)))
	frame, err = ReadFrame(conn)
	require.NoError(t, err)
	require.Equal(t, MsgSearchStudiesResp, frame.MsgType)
	searchJSON, err := DecodeJSONPayload(frame.Payload)
	require.NoError(t, err)
	var search studyListResp
	require.NoError(t, json.Unmarshal(searchJSON, &search))
	require.Len(t, search.Studies, 1)
	assert.Equal(t, studyID, search.Studies[0].StudyID)
}

func TestTCPReadEventsRoundTrip(t *testing.T) {
	database, err := db.Open(db.Options{DataDir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { database.Close() })

	conn, studyID := dialTCPStudy(t, database, []common.ChannelDef{
		{ChannelID: 0, Label: "F3", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 512},
	})
	defer conn.Close()

	events := []common.Event{{Onset: 100, Duration: 50, Code: "A", Description: "trial", ChannelID: 0xFFFF}}
	eventData, err := EncodeEventsList(events)
	require.NoError(t, err)
	require.NoError(t, WriteFrame(conn, MsgWriteEvents, EncodeWriteEvents(studyID, eventData)))
	time.Sleep(50 * time.Millisecond)

	require.NoError(t, WriteFrame(conn, MsgReadEventsReq, EncodeReadEventsReq(studyID, nil)))
	frame, err := ReadFrame(conn)
	require.NoError(t, err)
	require.Equal(t, MsgReadEventsResp, frame.MsgType)
	got, err := DecodeEventsList(frame.Payload)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "A", got[0].Code)
}

func dialTCPStudy(t *testing.T, database *db.DB, channels []common.ChannelDef) (net.Conn, string) {
	t.Helper()
	return dialTCPStudyWithAttrs(t, database, channels, common.StudyAttrs{})
}

func dialTCPStudyWithAttrs(t *testing.T, database *db.DB, channels []common.ChannelDef, attrs common.StudyAttrs) (net.Conn, string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { ln.Close() })

	srv := NewServer(database, ServerConfig{})
	go func() {
		conn, acceptErr := ln.Accept()
		if acceptErr != nil {
			return
		}
		srv.handleConnection(conn)
	}()

	conn, err := net.Dial("tcp", ln.Addr().String())
	require.NoError(t, err)

	require.NoError(t, WriteFrame(conn, MsgHandshakeReq, EncodeHandshakeReq("test-client")))
	frame, err := ReadFrame(conn)
	require.NoError(t, err)
	require.Equal(t, MsgHandshakeResp, frame.MsgType)

	chJSON, _ := json.Marshal(channels)
	attrsJSON, _ := json.Marshal(attrs)
	require.NoError(t, WriteFrame(conn, MsgCreateStudy, EncodeCreateStudy("tcp-test", chJSON, attrsJSON)))
	frame, err = ReadFrame(conn)
	require.NoError(t, err)
	studyID, err := DecodeCreateStudyResp(frame.Payload)
	require.NoError(t, err)
	return conn, studyID
}

func TestTCPAcceptRejectsDisallowedIP(t *testing.T) {
	database, err := db.Open(db.Options{
		DataDir:      t.TempDir(),
		MemTableSize: 64 * 1024 * 1024,
	})
	require.NoError(t, err)
	t.Cleanup(func() { database.Close() })

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	_, portStr, err := net.SplitHostPort(ln.Addr().String())
	require.NoError(t, err)
	require.NoError(t, ln.Close())

	allowed, err := ipallow.New([]string{"10.0.0.0/8"})
	require.NoError(t, err)
	srv := NewServer(database, ServerConfig{AllowedIPs: allowed})
	go func() { _ = srv.Start(mustAtoi(portStr)) }()
	t.Cleanup(func() { _ = srv.Stop() })

	time.Sleep(50 * time.Millisecond)

	conn, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", portStr))
	require.NoError(t, err)
	defer conn.Close()
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(500*time.Millisecond)))
	buf := make([]byte, 1)
	_, readErr := conn.Read(buf)
	assert.Error(t, readErr)
}

func mustAtoi(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		panic(err)
	}
	return n
}
