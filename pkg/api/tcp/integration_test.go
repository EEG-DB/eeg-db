package tcp

import (
	"encoding/json"
	"net"
	"testing"
	"time"

	"github.com/eegdb/eegdb/pkg/common"
	"github.com/eegdb/eegdb/pkg/db"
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

	srv := NewServer(database, 0)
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

func dialTCPStudy(t *testing.T, database *db.DB, channels []common.ChannelDef) (net.Conn, string) {
	t.Helper()
	return dialTCPStudyWithAttrs(t, database, channels, common.StudyAttrs{})
}

func dialTCPStudyWithAttrs(t *testing.T, database *db.DB, channels []common.ChannelDef, attrs common.StudyAttrs) (net.Conn, string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { ln.Close() })

	srv := NewServer(database, 0)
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
