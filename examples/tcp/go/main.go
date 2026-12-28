// Run from the eeg-db module. Each run creates one synthetic Study.
package main

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"strings"
	"time"

	"github.com/EEG-DB/eeg-db/internal/transport/tcpapi"
	pb "github.com/EEG-DB/eeg-db/proto/gen/go/eegdb/v1"
	"golang.org/x/term"
	"google.golang.org/protobuf/proto"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	user := flag.String("user", "", "account with write access")
	db := flag.String("database", "default", "test database")
	addr := flag.String("addr", "localhost:8081", "TLS address")
	ca := flag.String("ca", "data/tls/ca.crt", "trusted CA file")
	flag.Parse()
	if *user == "" {
		return fmt.Errorf("provide -user")
	}
	pem, err := os.ReadFile(*ca)
	if err != nil {
		return err
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(pem) {
		return fmt.Errorf("invalid CA")
	}
	// Read before connecting so interactive input cannot expire the handshake.
	var password []byte
	if term.IsTerminal(int(os.Stdin.Fd())) {
		fmt.Fprint(os.Stderr, "Password: ")
		password, err = term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(os.Stderr)
	} else {
		password, err = io.ReadAll(os.Stdin)
	}
	if err != nil {
		return err
	}
	conn, err := tls.DialWithDialer(&net.Dialer{Timeout: 10 * time.Second}, "tcp", *addr, &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12})
	if err != nil {
		return err
	}
	defer conn.Close()
	reader := tcpapi.NewProtobufFrameReader(conn)
	var id uint64
	call := func(req *pb.Envelope) (*pb.Envelope, error) {
		id++
		req.ProtocolVersion, req.DatabaseId, req.RequestId = 1, *db, id
		if err := conn.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
			return nil, err
		}
		if err := tcpapi.WriteProtobufEnvelope(conn, req); err != nil {
			return nil, err
		}
		res, err := reader.ReadEnvelope()
		if err != nil {
			return nil, err
		}
		if res.RequestId != id || res.ProtocolVersion != 1 {
			return nil, fmt.Errorf("unexpected response header")
		}
		if e := res.GetErrorResponse(); e != nil {
			return nil, fmt.Errorf("%s: %s", e.Code, e.Message)
		}
		return res, nil
	}
	reply, err := call(&pb.Envelope{Body: &pb.Envelope_HandshakeRequest{HandshakeRequest: &pb.HandshakeRequest{ClientName: "go-quickstart"}}})
	if err != nil {
		return err
	}
	hello := reply.GetHandshakeResponse()
	if hello == nil {
		return fmt.Errorf("missing handshake response")
	}
	if hello.AuthRequired {
		auth := &pb.AuthRequest{Username: *user, Password: strings.TrimRight(string(password), "\r\n")}
		reply, err = call(&pb.Envelope{Body: &pb.Envelope_AuthRequest{AuthRequest: auth}})
		if err != nil {
			return err
		}
		if !reply.GetAuthResponse().GetAuthenticated() {
			return fmt.Errorf("authentication failed")
		}
	}
	const dtype = pb.DataType_DATA_TYPE_INT16
	study := &pb.CreateStudyRequest{Name: "tcp-demo", Channels: []*pb.ChannelDefinition{{
		ChannelId: 0, Label: "F3", Type: "EEG", Unit: "uV", SampleRate: 256, DataType: dtype,
		DigitalMin: -32768, DigitalMax: 32767, PhysicalMin: -500, PhysicalMax: 500,
	}}}
	reply, err = call(&pb.Envelope{Body: &pb.Envelope_CreateStudyRequest{CreateStudyRequest: study}})
	if err != nil {
		return err
	}
	sid := reply.GetCreateStudyResponse().GetStudy().GetStudyId()
	if sid == "" {
		return fmt.Errorf("missing study ID")
	}
	fmt.Println("study_id:", sid)
	// Four signed little-endian INT16 values: 12, 0, -8, 9.
	data := []byte{12, 0, 0, 0, 248, 255, 9, 0}
	batch := &pb.WriteBatchRequest{StudyId: sid, ChannelId: 0, DataType: dtype, SampleCount: 4, SamplesLe: data}
	reply, err = call(&pb.Envelope{Body: &pb.Envelope_WriteBatchRequest{WriteBatchRequest: batch}})
	if err != nil {
		return err
	}
	if reply.GetWriteBatchResponse().GetWritten() != 4 {
		return fmt.Errorf("write count mismatch")
	}
	query := &pb.QueryChannelRequest{StudyId: sid, ChannelId: 0, StartIndex: proto.Uint64(0), EndIndex: proto.Uint64(4)}
	reply, err = call(&pb.Envelope{Body: &pb.Envelope_QueryChannelRequest{QueryChannelRequest: query}})
	if err != nil {
		return err
	}
	result := reply.GetQueryChannelResponse()
	if result == nil || result.SampleCount != 4 || result.DataType != dtype || !bytes.Equal(data, result.SamplesLe) || len(result.Spans) != 1 || result.Spans[0].StartIndex != 0 || result.Spans[0].SampleCount != 4 {
		return fmt.Errorf("readback mismatch")
	}
	fmt.Println("verified: [12, 0, -8, 9]")
	return tcpapi.WriteProtobufEnvelope(conn, &pb.Envelope{ProtocolVersion: 1, DatabaseId: *db, RequestId: id + 1, Body: &pb.Envelope_CloseRequest{CloseRequest: &pb.CloseRequest{}}})
}
