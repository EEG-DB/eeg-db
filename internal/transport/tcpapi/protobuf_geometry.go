package tcpapi

import (
	pb "github.com/EEG-DB/eeg-db/proto/gen/go/eegdb/v1"
	domain "github.com/EEG-DB/eegdb-storage/pkg/storage"
	"google.golang.org/protobuf/proto"
)

func geometryFromProto(m *pb.Geometry) (*domain.Geometry, error) {
	if m == nil {
		return nil, nil
	}
	if proto.Size(m) > 4<<20 {
		return nil, invalidProtobufRequest("geometry exceeds 4 MiB")
	}
	out := &domain.Geometry{}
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
func geometryToProto(m *domain.Geometry) *pb.Geometry {
	if m == nil {
		return nil
	}
	out := &pb.Geometry{}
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

func coordinatesToProto(values []*float64) []*pb.Coordinate {
	var out []*pb.Coordinate
	for _, v := range values {
		out = append(out, &pb.Coordinate{Value: v})
	}
	return out
}
func coordinatesFromProto(values []*pb.Coordinate) []*float64 {
	var out []*float64
	for _, v := range values {
		out = append(out, v.Value)
	}
	return out
}
func locationToProto(l *domain.ChannelLocation) *pb.ChannelLocation {
	if l == nil {
		return nil
	}
	return &pb.ChannelLocation{CoordinateFrame: int32(l.CoordinateFrame), Position: coordinatesToProto(l.Position), Reference: coordinatesToProto(l.Reference), Orientation: coordinatesToProto(l.Orientation)}
}
func locationFromProto(l *pb.ChannelLocation) *domain.ChannelLocation {
	if l == nil {
		return nil
	}
	return &domain.ChannelLocation{CoordinateFrame: int(l.CoordinateFrame), Position: coordinatesFromProto(l.Position), Reference: coordinatesFromProto(l.Reference), Orientation: coordinatesFromProto(l.Orientation)}
}
