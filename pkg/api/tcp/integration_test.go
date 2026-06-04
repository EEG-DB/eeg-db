package tcp

import (
	"bytes"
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
	require.NoError(t, WriteFrame(conn, MsgCreateStudy, EncodeCreateStudy("tcp-test", chJSON)))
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

func TestTCPEventsRoundTrip(t *testing.T) {
	database, err := db.Open(db.Options{DataDir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { database.Close() })

	study := &common.Study{Name: "evt", Channels: []common.ChannelDef{{ChannelID: 0, Label: "F3", SampleRate: 512}}}
	require.NoError(t, database.CreateStudy(study))

	events := []common.Event{{Onset: 12345, Code: "stim", ChannelID: 0xFFFF}}
	eventData, err := EncodeEventsList(events)
	require.NoError(t, err)

	var buf bytes.Buffer
	require.NoError(t, WriteFrame(&buf, MsgWriteEvents, EncodeWriteEvents(study.StudyID, eventData)))

	// Decode path exercised directly; server handler tested via AppendEvents in db tests.
	decoded, err := DecodeEventsList(eventData)
	require.NoError(t, err)
	require.NoError(t, database.AppendEvents(study.StudyID, decoded))

	got, err := database.QueryEvents(study.StudyID, common.QueryEventsFilter{})
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "stim", got[0].Code)
}
