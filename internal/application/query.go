package application

import storage "github.com/EEG-DB/eegdb-storage/pkg/storage"

const MaxWindows = storage.MaxWindows
const FingerprintVersion = storage.FingerprintVersion

type SignalWindow = storage.SignalWindow
type WindowResult = storage.WindowResult
type StudyFingerprint = storage.StudyFingerprint
type DuplicateReport = storage.DuplicateReport
type DuplicateGroup = storage.DuplicateGroup
type QueryLimitError = storage.QueryLimitError
type SignalQuery = storage.SignalQuery
type SignalQueryResult = storage.SignalQueryResult
type SignalQueryService = storage.SignalQueryService
type MultiSignalQuery = storage.MultiSignalQuery
type MultiSignalQueryResult = storage.MultiSignalQueryResult
type MultiSignalQueryService = storage.MultiSignalQueryService
type BatchSignalReader = storage.BatchSignalReader
type CoverageReader = storage.CoverageReader

var ErrStudyChanged = storage.ErrStudyChanged
var NewSignalQueryService = storage.NewSignalQueryService
var NewMultiSignalQueryService = storage.NewMultiSignalQueryService
var FindChannel = storage.FindChannel
var signalEnd = storage.SignalEnd
var QueryWindows = storage.QueryWindows
var CheckDuplicates = storage.CheckDuplicates
var Fingerprint = storage.Fingerprint
