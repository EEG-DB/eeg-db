package tcpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"strings"

	"github.com/EEG-DB/eeg-db/internal/application"
	"github.com/EEG-DB/eeg-db/internal/platform"
	"github.com/EEG-DB/eeg-db/pkg/audit"
	pb "github.com/EEG-DB/eeg-db/proto/gen/go/eegdb/v1"
	storage "github.com/EEG-DB/eegdb-storage"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// Only metadata uses the platform's JSON field mapping (including stored
// label arrays). Samples go straight from typed slices to little-endian bytes.
func researchMetadata(src any, dst proto.Message) error {
	data, err := json.Marshal(src)
	if err != nil {
		return err
	}
	return protojson.Unmarshal(data, dst)
}

func (s *protobufSession) handleResearch(ctx context.Context, conn net.Conn, r *pb.Envelope) (*pb.Envelope, error) {
	if r.GetAnnotationRequest() != nil || r.GetPersonRequest() != nil {
		if s.userID == 0 {
			return nil, &protobufRequestError{code: pb.ErrorCode_ERROR_CODE_UNAUTHENTICATED, message: "authenticated account required"}
		}
	}
	limit := 1 << 20
	if r.GetAnnotationRequest() != nil {
		limit = 8 << 20
	}
	if proto.Size(r) > limit {
		return nil, protobufServiceError(storage.LimitExceeded("research request too large"))
	}
	if s.querySlots != nil && (r.GetWindowsRequest() != nil || r.GetDuplicatesRequest() != nil || r.GetDatasetRequest().GetOperation() == pb.DatasetRequest_FREEZE) {
		select {
		case s.querySlots <- struct{}{}:
			defer func() { <-s.querySlots }()
		default:
			return nil, protobufServiceError(storage.Busy("query slots exhausted"))
		}
	}
	key := s.databaseID
	if r.GetDuplicatesRequest() == nil && (r.GetWindowsRequest() == nil || r.GetWindowsRequest().SnapshotId != "") {
		if s.research.PlatformDB == nil {
			return nil, protobufServiceError(storage.Busy("catalog unavailable"))
		}
		if rt, ok := s.services.RuntimeService.(interface{ DataDir() string }); ok {
			var err error
			key, err = platform.DatabaseKey(key, rt.DataDir())
			if err != nil {
				return nil, protobufServiceError(storage.Busy("database identity unavailable"))
			}
		}
	}
	out := &pb.Envelope{}
	var err error
	var study, op string
	switch b := r.Body.(type) {
	case *pb.Envelope_PersonRequest:
		q := b.PersonRequest
		study, op = q.StudyId, q.Operation.String()
		v := &pb.PersonResponse{}
		err = s.person(ctx, key, q, v)
		out.Body = &pb.Envelope_PersonResponse{PersonResponse: v}
	case *pb.Envelope_AnnotationRequest:
		q := b.AnnotationRequest
		study, op = q.StudyId, q.Operation.String()
		v := &pb.AnnotationResponse{}
		err = s.annotation(ctx, key, q, v)
		out.Body = &pb.Envelope_AnnotationResponse{AnnotationResponse: v}
	case *pb.Envelope_DatasetRequest:
		q := b.DatasetRequest
		op = q.Operation.String()
		v := &pb.DatasetResponse{}
		err = s.dataset(ctx, key, q, v)
		out.Body = &pb.Envelope_DatasetResponse{DatasetResponse: v}
	case *pb.Envelope_DuplicatesRequest:
		q := b.DuplicatesRequest
		report, e := application.CheckDuplicates(ctx, s.services, q.StudyIds, q.Mode, s.research.MaxReadSamples)
		v := &pb.DuplicatesResponse{}
		err = e
		if err == nil {
			err = researchMetadata(report, v)
		}
		out.Body = &pb.Envelope_DuplicatesResponse{DuplicatesResponse: v}
	case *pb.Envelope_WindowsRequest:
		v := &pb.WindowsResponse{}
		err = s.windows(ctx, key, b.WindowsRequest, v)
		out.Body = &pb.Envelope_WindowsResponse{WindowsResponse: v}
	}
	if err != nil {
		var pe *protobufRequestError
		if errors.As(err, &pe) {
			return nil, pe
		}
		mapped := protobufServiceError(err).(*protobufRequestError)
		if mapped.code == pb.ErrorCode_ERROR_CODE_INTERNAL {
			mapped.message = "research operation failed"
		}
		return nil, mapped
	}
	switch {
	case out.GetWindowsResponse() != nil:
		for _, w := range out.GetWindowsResponse().Windows {
			s.auditMutation(conn, audit.ActionQueryChannels, w.StudyId, map[string]any{"snapshot_id": r.GetWindowsRequest().SnapshotId, "idx_start": w.IdxStart, "idx_end": w.IdxEnd, "sample_count": w.SampleCount})
		}
	case out.GetDuplicatesResponse() != nil:
		for _, fp := range out.GetDuplicatesResponse().Fingerprints {
			s.auditMutation(conn, "check_duplicates", fp.StudyId, map[string]any{"mode": out.GetDuplicatesResponse().Mode, "samples": fp.Samples})
		}
	default:
		detail := map[string]any{"operation": op}
		if a := r.GetAnnotationRequest(); a != nil {
			detail["set_id"] = a.SetId
			detail["task_id"] = a.TaskId
		}
		if d := out.GetDatasetResponse().GetDataset(); d != nil {
			detail["snapshot_id"] = d.SnapshotId
		}
		s.auditMutation(conn, audit.Action(protobufMessageName(r)), study, detail)
	}
	if proto.Size(out)+len(s.databaseID)+32 > int(ProtobufMaxEnvelopeSize) {
		return nil, protobufServiceError(storage.LimitExceeded("response exceeds frame limit"))
	}
	return out, nil
}

func (s *protobufSession) person(ctx context.Context, key string, q *pb.PersonRequest, out *pb.PersonResponse) error {
	db := s.research.PlatformDB
	switch q.Operation {
	case pb.PersonRequest_LINK, pb.PersonRequest_LOOKUP, pb.PersonRequest_UNLINK:
		meta, err := s.services.GetStudyMetadata(ctx, q.StudyId)
		if err != nil {
			return err
		}
		var link platform.PersonLink
		switch q.Operation {
		case pb.PersonRequest_LOOKUP:
			link, err = platform.LookupPerson(ctx, db, key, q.StudyId)
		case pb.PersonRequest_UNLINK:
			link, err = platform.UnlinkStudy(ctx, db, key, q.StudyId, q.PersonId, s.username, q.Reason)
		default:
			value := q.Identifier
			if q.UsePatientId {
				if value != "" {
					return storage.InvalidArgument("choose one identifier source")
				}
				value = meta.PatientID
				switch strings.ToLower(strings.TrimSpace(value)) {
				case "", "x", "unknown", "none", "n/a", "na", "anonymous", "anon", "-", "未提供", "未知":
					return storage.InvalidArgument("verified identifier required")
				}
			}
			link, err = platform.LinkStudy(ctx, db, key, q.StudyId, s.username, platform.Identifier{Issuer: q.Issuer, Value: value, Hint: q.MatchHint})
		}
		if err != nil {
			return err
		}
		return researchMetadata(link, out)
	case pb.PersonRequest_MERGE, pb.PersonRequest_DISTINCT:
		id, err := platform.ResolvePeople(ctx, db, s.username, platform.Resolution{Person: q.PersonId, Other: q.OtherId, Reason: q.Reason}, q.Operation == pb.PersonRequest_MERGE)
		out.MergeId = id
		return err
	case pb.PersonRequest_UNDO:
		out.MergeId = q.MergeId
		return platform.UndoMerge(ctx, db, q.MergeId, s.username)
	case pb.PersonRequest_HISTORY:
		h, err := platform.PersonHistory(ctx, db, q.PersonId)
		if err != nil {
			return err
		}
		return researchMetadata(map[string]any{"history": h}, out)
	case pb.PersonRequest_STUDIES:
		ids, err := platform.PersonStudies(ctx, db, key, q.PersonId)
		out.StudyIds = ids
		return err
	}
	return storage.InvalidArgument("unknown person operation")
}

func (s *protobufSession) annotation(ctx context.Context, key string, q *pb.AnnotationRequest, out *pb.AnnotationResponse) error {
	meta, err := s.services.GetStudyMetadata(ctx, q.StudyId)
	if err != nil {
		return err
	}
	a := platform.AnnotationStore{Storage: s.services.AnnotationService, DB: s.research.PlatformDB, Database: key, StudyID: q.StudyId, Actor: s.username, Channels: meta.Channels}
	labels := make([]platform.Label, len(q.Labels))
	for i, l := range q.Labels {
		labels[i] = platform.Label{DefinitionID: l.DefinitionId, TimeKind: l.TimeKind, ID: l.LabelId, Label: l.Label, StartUS: l.StartUs, EndUS: l.EndUs, Confidence: l.Confidence, Attributes: l.Attributes}
		for _, c := range l.ChannelIds {
			if c > 65535 {
				return storage.InvalidArgument("channel id out of range")
			}
			labels[i].ChannelIDs = append(labels[i].ChannelIDs, uint16(c))
		}
		for _, d := range l.Derivations {
			ref := storage.Derivation{MontageID: d.MontageId, ID: d.Id, Name: d.Name, Version: d.Version}
			for _, w := range d.Inputs {
				if w.ChannelId > 65535 {
					return storage.InvalidArgument("channel id out of range")
				}
				ref.Inputs = append(ref.Inputs, storage.SignalWeight{ChannelID: uint16(w.ChannelId), Weight: w.Weight})
			}
			labels[i].Derivations = append(labels[i].Derivations, ref)
		}
		if l.ChannelId != nil {
			if *l.ChannelId > 65535 {
				return storage.InvalidArgument("channel id out of range")
			}
			id := uint16(*l.ChannelId)
			labels[i].ChannelID = &id
		}
	}
	var result any
	field := "version"
	switch q.Operation {
	case pb.AnnotationRequest_CREATE:
		var layer *storage.AnnotationLayer
		if l := q.Layer; l != nil {
			layer = &storage.AnnotationLayer{ID: l.LayerId, Name: l.Name, Scope: l.Scope, Modes: l.Modes, EpochUS: l.EpochUs, Exclusive: l.Exclusive}
			for _, d := range l.Labels {
				layer.Labels = append(layer.Labels, storage.LabelDefinition{ID: d.Id, Name: d.Name, Color: d.Color, Key: d.Key})
			}
		}
		result, err = a.CreateInLayer(ctx, q.Name, labels, layer)
	case pb.AnnotationRequest_HISTORY:
		field = "versions"
		result, err = a.History(ctx, q.SetId)
	case pb.AnnotationRequest_GET:
		if q.Revision != nil && q.GetRevision() <= 0 {
			return storage.InvalidArgument("invalid revision")
		}
		result, err = a.Version(ctx, q.SetId, q.GetRevision())
	case pb.AnnotationRequest_REVISE:
		result, err = a.Revise(ctx, q.SetId, q.BaseRevision, labels)
	case pb.AnnotationRequest_PUBLISH:
		result, err = a.Publish(ctx, q.SetId, q.GetRevision())
	case pb.AnnotationRequest_CREATE_TASK:
		if err = application.ValidateAnnotators(ctx, s.serviceResolver, s.databaseID, q.Annotators); err != nil {
			return err
		}
		field = "task"
		result, err = a.CreateTask(ctx, q.Name, q.Annotators)
	case pb.AnnotationRequest_LIST_TASKS:
		field = "tasks"
		result, err = a.Tasks(ctx)
	case pb.AnnotationRequest_GET_TASK:
		field = "task"
		result, err = a.Task(ctx, q.TaskId)
	case pb.AnnotationRequest_SUBMIT:
		field = "submission"
		result, err = a.SubmitLabels(ctx, q.TaskId, labels)
	case pb.AnnotationRequest_REVIEW:
		field = "task"
		result, err = a.ReviewLabels(ctx, q.TaskId, q.Note, labels)
	case pb.AnnotationRequest_PUBLISH_CONSENSUS:
		result, err = a.PublishConsensus(ctx, q.TaskId)
	default:
		return storage.InvalidArgument("unknown annotation operation")
	}
	if err != nil {
		return err
	}
	return researchMetadata(map[string]any{field: result}, out)
}

func (s *protobufSession) dataset(ctx context.Context, key string, q *pb.DatasetRequest, out *pb.DatasetResponse) error {
	a := s.research.Archive
	if a == nil {
		return storage.Busy("archive unavailable")
	}
	var d *platform.Dataset
	var err error
	switch q.Operation {
	case pb.DatasetRequest_FREEZE:
		req := platform.DatasetRequest{Name: q.Name, Version: q.Version, Seed: q.Seed}
		for _, w := range q.Weights {
			req.Weights = append(req.Weights, int(w))
		}
		for _, m := range q.Members {
			req.Members = append(req.Members, platform.Selection{StudyID: m.StudyId, SetID: m.SetId, Revision: m.Revision})
		}
		d, err = a.Freeze(ctx, key, s.username, s.services, req, s.research.MaxReadSamples)
	case pb.DatasetRequest_LIST:
		list, e := a.List(ctx, key)
		if e != nil {
			return e
		}
		return researchMetadata(map[string]any{"datasets": list}, out)
	case pb.DatasetRequest_GET:
		data, e := a.Manifest(ctx, key, q.SnapshotId)
		d, err = &data, e
	case pb.DatasetRequest_CHECK:
		report, e := a.Check(ctx, key, q.SnapshotId)
		if e != nil {
			return e
		}
		out.Check = &pb.LeakageReport{Clear: report.Clear, Unresolved: report.Unresolved, AssignmentChanged: report.AssignmentChanged}
		for _, ids := range report.Overlap {
			out.Check.Overlap = append(out.Check.Overlap, &pb.StudyGroup{StudyIds: ids})
		}
		return nil
	default:
		return storage.InvalidArgument("unknown dataset operation")
	}
	if err != nil {
		return err
	}
	out.Dataset = &pb.Dataset{SnapshotId: d.SnapshotID, Name: d.Name, Version: d.Version, Created: d.Created, Seed: d.Seed, FingerprintVersion: d.FingerprintVersion}
	for _, w := range d.Weights {
		out.Dataset.Weights = append(out.Dataset.Weights, int32(w))
	}
	for _, m := range d.Members {
		member := &pb.DatasetMember{StudyId: m.StudyID, SetId: m.SetID, Revision: m.Revision, SubjectId: m.SubjectID, Split: m.Split, SignalSha256: m.SignalSHA, SourceSha256: m.SourceSHA}
		for _, ch := range m.Channels {
			member.Channels = append(member.Channels, &pb.FrozenChannel{Channel: channelToProto(ch.ChannelDef), EndIndexExclusive: ch.End})
		}
		if len(m.Labels) > 0 {
			var labels pb.AnnotationVersion
			if err := researchMetadata(map[string]any{"labels": m.Labels}, &labels); err != nil {
				return err
			}
			member.Labels = labels.Labels
		}
		out.Dataset.Members = append(out.Dataset.Members, member)
	}
	return nil
}

func (s *protobufSession) windows(ctx context.Context, key string, q *pb.WindowsRequest, out *pb.WindowsResponse) error {
	var studies application.StudyMetadataReader = s.services.StudyService
	signals := s.services.MultiSignalQueryService
	out.SnapshotId = q.SnapshotId
	if q.SnapshotId != "" {
		if s.research.Archive == nil {
			return storage.Busy("archive unavailable")
		}
		reader, err := s.research.Archive.Snapshot(ctx, key, q.SnapshotId)
		if err != nil {
			return err
		}
		studies = reader
		signals = application.NewMultiSignalQueryService(reader, reader)
	}
	if len(q.Windows) > application.MaxWindows {
		return storage.LimitExceeded("too many windows")
	}
	windows := make([]application.SignalWindow, len(q.Windows))
	for i, w := range q.Windows {
		channels, err := protobufReferenceIDs(w.Channels)
		if err != nil {
			return err
		}
		refs, err := protobufReferenceIDs(w.References)
		if err != nil {
			return err
		}
		windows[i] = application.SignalWindow{StudyID: w.StudyId, Channels: channels, References: refs, Physical: w.Physical, IndexStart: w.IdxStart, IndexEnd: w.IdxEnd, StartUS: w.StartUs, EndUS: w.EndUs}
	}
	results, err := application.QueryWindows(ctx, studies, signals, windows, s.research.MaxSamples, s.research.MaxReadSamples)
	if err != nil {
		return err
	}
	for i, w := range results {
		result := &pb.WindowResult{StudyId: w.StudyID, IdxStart: w.StartIndex, IdxEnd: w.EndIndex, SampleCount: uint64(w.SampleCount), SampleRate: w.SampleRate, Labels: w.Labels}
		for _, ch := range w.Channels {
			data, count, typ, err := encodeSampleBytes(ch.Samples.Values())
			if err != nil {
				return err
			}
			channel := &pb.QueryChannelResponse{StudyId: w.StudyID, ChannelId: uint32(ch.ChannelID), StartIndex: w.StartIndex, DataType: typ, SampleCount: count, SamplesLe: data, Spans: protoSpans(ch.Spans), Unit: ch.Unit, Physical: windows[i].Physical, EffectiveSampleRate: w.SampleRate, DownsampleFactor: 1}
			for _, id := range ch.References {
				channel.ReferenceChannelIds = append(channel.ReferenceChannelIds, uint32(id))
			}
			result.Channels = append(result.Channels, channel)
		}
		out.Windows = append(out.Windows, result)
	}
	return nil
}
