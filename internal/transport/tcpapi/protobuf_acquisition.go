package tcpapi

import (
	pb "github.com/EEG-DB/eeg-db/proto/gen/go/eegdb/v1"
	domain "github.com/EEG-DB/eegdb-storage/pkg/storage"
	"google.golang.org/protobuf/proto"
)

func acquisitionFromProto(m *pb.AcquisitionMetadata) (*domain.AcquisitionMetadata, error) {
	if m == nil {
		return nil, nil
	}
	if proto.Size(m) > 4<<20 {
		return nil, invalidProtobufRequest("acquisition_metadata exceeds 4 MiB")
	}
	out := &domain.AcquisitionMetadata{Version: int(m.Version), Modalities: m.Modalities, FirstSample: m.FirstSample, MeasurementTime: m.MeasurementTime}
	for _, s := range m.Sensors {
		if s.ChannelId > 65535 {
			return nil, invalidProtobufRequest("sensor channel id out of range")
		}
		sensor := domain.AcquisitionSensor{ChannelID: uint16(s.ChannelId), CoilType: int(s.CoilType), CoordinateFrame: int(s.CoordinateFrame), Bad: s.Bad}
		for _, c := range s.Location {
			sensor.Location = append(sensor.Location, c.Value)
		}
		out.Sensors = append(out.Sensors, sensor)
	}
	if t := m.DeviceToHead; t != nil {
		out.DeviceToHead = &domain.CoordinateTransform{From: int(t.FromFrame), To: int(t.ToFrame)}
		for _, row := range t.Matrix {
			out.DeviceToHead.Matrix = append(out.DeviceToHead.Matrix, row.Values)
		}
	}
	for _, p := range m.Digitization {
		out.Digitization = append(out.Digitization, domain.DigitizationPoint{Kind: int(p.Kind), Ident: int(p.Ident), CoordinateFrame: int(p.CoordinateFrame), Position: p.Position})
	}
	return out, nil
}
func acquisitionToProto(m *domain.AcquisitionMetadata) *pb.AcquisitionMetadata {
	if m == nil {
		return nil
	}
	out := &pb.AcquisitionMetadata{Version: int32(m.Version), Modalities: m.Modalities, FirstSample: m.FirstSample, MeasurementTime: m.MeasurementTime}
	for _, s := range m.Sensors {
		sensor := &pb.AcquisitionSensor{ChannelId: uint32(s.ChannelID), CoilType: int32(s.CoilType), CoordinateFrame: int32(s.CoordinateFrame), Bad: s.Bad}
		for _, v := range s.Location {
			sensor.Location = append(sensor.Location, &pb.Coordinate{Value: v})
		}
		out.Sensors = append(out.Sensors, sensor)
	}
	if t := m.DeviceToHead; t != nil {
		out.DeviceToHead = &pb.CoordinateTransform{FromFrame: int32(t.From), ToFrame: int32(t.To)}
		for _, row := range t.Matrix {
			out.DeviceToHead.Matrix = append(out.DeviceToHead.Matrix, &pb.TransformRow{Values: row})
		}
	}
	for _, p := range m.Digitization {
		out.Digitization = append(out.Digitization, &pb.DigitizationPoint{Kind: int32(p.Kind), Ident: int32(p.Ident), CoordinateFrame: int32(p.CoordinateFrame), Position: p.Position})
	}
	return out
}
