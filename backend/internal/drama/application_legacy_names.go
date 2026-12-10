package drama

import "yingce/backend/internal/kernel"

type DramaModelChoice = ModelChoice
type DramaModels = Models
type DramaTextThinking = TextThinking
type DramaSkillRef = SkillRef
type DramaSettings = Settings
type dramaBibleMeta = BibleMeta
type DramaJobView = JobView
type DramaSegmentView = SegmentView
type DramaSegmentRequest = SegmentRequest
type DramaSegmentAudioReference = SegmentAudioReference
type DramaSegmentReference = SegmentReference
type UpdateDramaSegmentRequest = UpdateSegmentRequest

var dramaTaskText = TaskText
var dramaLookHintKey = LookHintKey
var dramaCastName = CastName
var dramaKindIndex = KindIndex
var dramaChoiceCacheKey = ChoiceCacheKey
var assignDramaSegments = AssignSegments
var nonEmpty = NonEmpty
var dramaPromptCondenseAttempts = PromptCondenseAttempts

const DramaStepBible = StepBible
const DramaStepPlan = StepPlan
const DramaStepScript = StepScript
const DramaStepPrompt = StepPrompt
const DramaMediaManual = MediaManual
const DramaMediaAuto = MediaAuto
const DramaReviewSample = ReviewSample
const DramaReviewEvery = ReviewEvery
const DramaReviewAuto = ReviewAuto
const DramaContinuityTailFrame = ContinuityTailFrame
const DramaContinuityParallel = ContinuityParallel
const DramaEpisodeModeAuto = EpisodeModeAuto
const DramaEpisodeModeChapter = EpisodeModeChapter
const dramaMaxChaptersPerEpisode = MaxChaptersPerEpisode
const dramaMaxReferenceLimit = MaxReferenceLimit

var newID = kernel.NewID
var truncateRunes = kernel.TruncateRunes
var parseDramaSettings = ParseSettings
var encodeDramaSettings = EncodeSettings
var parseDramaBibleMeta = ParseBibleMeta
