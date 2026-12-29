package store

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"
)

type AppError struct {
	Status  int
	Code    string
	Message string
}

func (e *AppError) Error() string { return e.Message }

func ErrBadRequest(code, msg string) error {
	return &AppError{Status: http.StatusBadRequest, Code: code, Message: msg}
}

func ErrNotFound(msg string) error {
	return &AppError{Status: http.StatusNotFound, Code: "NOT_FOUND", Message: msg}
}

func ErrConflict(code, msg string) error {
	return &AppError{Status: http.StatusConflict, Code: code, Message: msg}
}

func ErrForbidden(code, msg string) error {
	return &AppError{Status: 403, Code: code, Message: msg}
}

func ErrGone(code, msg string) error {
	return &AppError{Status: 410, Code: code, Message: msg}
}

func ErrPayloadTooLarge(code, msg string) error {
	return &AppError{Status: 413, Code: code, Message: msg}
}

func NewID(prefix string, byteLen int) string {
	buf := make([]byte, byteLen)
	_, _ = rand.Read(buf)
	return prefix + hex.EncodeToString(buf)
}

func NowUTC() string     { return time.Now().UTC().Format(time.RFC3339) }
func TodayLocal() string { return time.Now().Format("2006-01-02") }

func StarsToDB(stars *float64) (*int, error) {
	if stars == nil {
		return nil, nil
	}
	v := int(math.Round(*stars * 2))
	if v < 1 || v > 10 {
		return nil, ErrBadRequest("INVALID_RATING", "评分范围必须在 0.5 到 5.0 之间")
	}
	return &v, nil
}

func DBToStars(v *int) *float64 {
	if v == nil {
		return nil
	}
	f := float64(*v) / 2.0
	return &f
}

func marshalJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func unmarshalStringSlice(raw string) []string {
	var out []string
	if raw == "" {
		return []string{}
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil || out == nil {
		return []string{}
	}
	return out
}

func unmarshalTone(raw string) [3]string {
	var out [3]string
	if err := json.Unmarshal([]byte(raw), &out); err != nil || out[0] == "" {
		return [3]string{"#1c202c", "#3a4259", "#0f1118"}
	}
	return out
}

func FormatGB(bytes int64) float64 {
	return math.Round((float64(bytes)/(1024*1024*1024))*100) / 100
}

func DaysRemaining(expiresAt string) int {
	t, err := time.Parse(time.RFC3339, expiresAt)
	if err != nil {
		return 0
	}
	d := int(math.Ceil(time.Until(t).Hours() / 24))
	if d < 0 {
		return 0
	}
	return d
}

func HumanDurationUntil(expiresAt string) string {
	t, err := time.Parse(time.RFC3339, expiresAt)
	if err != nil {
		return ""
	}
	rem := time.Until(t)
	if rem <= 0 {
		return "已过期"
	}
	h := int(rem.Hours())
	m := int(rem.Minutes()) % 60
	if h > 0 {
		return fmt.Sprintf("剩余 %dh %dm", h, m)
	}
	return fmt.Sprintf("剩余 %dm", m)
}

func IsZhLang(lang, label string) bool {
	l := strings.ToLower(strings.TrimSpace(lang))
	lb := strings.ToLower(strings.TrimSpace(label))
	for _, k := range []string{"zh", "chi", "zho", "chs", "cht", "sc", "tc", "cmn", "yue"} {
		if l == k || strings.HasPrefix(l, k+"-") || strings.HasPrefix(l, k+"_") {
			return true
		}
	}
	return strings.Contains(lb, "中") || strings.Contains(lb, "简") || strings.Contains(lb, "繁") || strings.Contains(lb, "双语") || strings.Contains(lb, "双字")
}

func PersonInitials(name, orig string) string {
	src := strings.TrimSpace(orig)
	if src == "" {
		src = strings.TrimSpace(name)
	}
	parts := strings.Fields(src)
	if len(parts) >= 2 {
		r1 := []rune(parts[0])
		r2 := []rune(parts[len(parts)-1])
		return strings.ToUpper(string(r1[0]) + string(r2[0]))
	}
	r := []rune(src)
	if len(r) >= 2 {
		return strings.ToUpper(string(r[:2]))
	}
	if len(r) == 1 {
		return strings.ToUpper(string(r[0]))
	}
	return "K"
}

type AudioTrackDTO struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Lang     string `json:"lang"`
	Codec    string `json:"codec"`
	Channels string `json:"channels"`
	Default  bool   `json:"default"`
	Stream   int    `json:"streamIndex"`
}

type SubtitleDTO struct {
	ID          string  `json:"id"`
	Label       string  `json:"label"`
	Lang        string  `json:"lang"`
	Format      string  `json:"format"`
	External    bool    `json:"external"`
	Forced      bool    `json:"forced"`
	Default     bool    `json:"default"`
	OffsetSec   float64 `json:"offsetSec"`
	OrigEnc     string  `json:"origEncoding,omitempty"`
	DownloadURL string  `json:"downloadUrl,omitempty"`
}

type ChapterDTO struct {
	Index    int     `json:"index"`
	Title    string  `json:"title"`
	StartSec float64 `json:"startSec"`
	EndSec   float64 `json:"endSec"`
	Kind     string  `json:"kind"`
}

type MediaInfoDTO struct {
	MediaID             string          `json:"mediaId"`
	FileSizeGB          float64         `json:"fileSizeGB"`
	SizeBytes           int64           `json:"sizeBytes"`
	Resolution          string          `json:"resolution"`
	VideoCodec          string          `json:"videoCodec"`
	HDRType             string          `json:"hdrType"`
	BitrateMbps         float64         `json:"bitrateMbps"`
	DurationSec         float64         `json:"durationSec"`
	FPS                 float64         `json:"fps"`
	Container           string          `json:"container"`
	OrigFilename        string          `json:"origFilename"`
	SHA256              string          `json:"sha256"`
	AudioTracks         []AudioTrackDTO `json:"audioTracks"`
	Subtitles           []SubtitleDTO   `json:"subtitles"`
	Chapters            []ChapterDTO    `json:"chapters"`
	PlayTier            string          `json:"playTier"`
	HasZhSub            bool            `json:"hasZhSub"`
	HasSprite           bool            `json:"hasSprite"`
	Normalized          bool            `json:"normalized"`
	PrepStatus          string          `json:"prepStatus"`
	PrepError           string          `json:"prepError,omitempty"`
	ReusableExportLabel string          `json:"reusableExportLabel,omitempty"`
}

type InsertAfterDTO struct {
	Season  int    `json:"season"`
	Episode int    `json:"episode"`
	Label   string `json:"label"`
}

type EpisodeDTO struct {
	ID            string          `json:"id"`
	SeasonID      string          `json:"seasonId"`
	SeasonNumber  int             `json:"seasonNumber"`
	EpisodeNumber int             `json:"episodeNumber"`
	Title         string          `json:"title"`
	Synopsis      string          `json:"synopsis"`
	AirDate       string          `json:"airDate,omitempty"`
	RuntimeMin    int             `json:"runtimeMin"`
	StillURL      string          `json:"stillUrl"`
	Watched       bool            `json:"watched"`
	WatchCount    int             `json:"watchCount"`
	ProgressSec   int             `json:"progressSec"`
	Rating        *float64        `json:"rating"`
	ShortNote     string          `json:"shortNote,omitempty"`
	HasMedia      bool            `json:"hasMedia"`
	SpecLabel     string          `json:"specLabel"`
	Media         *MediaInfoDTO   `json:"media,omitempty"`
	InsertAfter   *InsertAfterDTO `json:"insertAfter,omitempty"`
}

type SeasonDTO struct {
	ID               string       `json:"id"`
	SeasonNumber     int          `json:"seasonNumber"`
	Title            string       `json:"title"`
	Synopsis         string       `json:"synopsis,omitempty"`
	Year             int          `json:"year"`
	PosterURL        string       `json:"posterUrl,omitempty"`
	Status           string       `json:"status"`
	Rating           *float64     `json:"rating"`
	ShortReview      string       `json:"shortReview,omitempty"`
	WatchCount       int          `json:"watchCount"`
	DefaultAudioLang string       `json:"defaultAudioLang,omitempty"`
	DefaultSubLang   string       `json:"defaultSubLang,omitempty"`
	Episodes         []EpisodeDTO `json:"episodes"`
}

type WorkCreditDTO struct {
	PersonID     string `json:"personId"`
	Name         string `json:"name"`
	OriginalName string `json:"originalName"`
	Role         string `json:"role"`
	Character    string `json:"character,omitempty"`
}

type ExternalIDsDTO struct {
	TMDB    string `json:"tmdb,omitempty"`
	IMDb    string `json:"imdb,omitempty"`
	Douban  string `json:"douban,omitempty"`
	Bangumi string `json:"bangumi,omitempty"`
}

type WorkDTO struct {
	ID                 string          `json:"id"`
	Kind               string          `json:"kind"`
	Title              string          `json:"title"`
	OriginalTitle      string          `json:"originalTitle"`
	SortTitle          string          `json:"sortTitle"`
	Aliases            []string        `json:"aliases"`
	Year               int             `json:"year"`
	Region             string          `json:"region"`
	Genres             []string        `json:"genres"`
	RuntimeMin         int             `json:"runtimeMin"`
	Synopsis           string          `json:"synopsis"`
	PosterURL          string          `json:"posterUrl,omitempty"`
	BackdropURL        string          `json:"backdropUrl"`
	PosterTone         [3]string       `json:"posterTone"`
	PosterAccent       string          `json:"posterAccent"`
	Status             string          `json:"status"`
	Rating             *float64        `json:"rating"`
	ShortReview        string          `json:"shortReview,omitempty"`
	Tags               []string        `json:"tags"`
	ExternalIDs        ExternalIDsDTO  `json:"externalIds"`
	Credits            []WorkCreditDTO `json:"credits"`
	HasMedia           bool            `json:"hasMedia"`
	Media              *MediaInfoDTO   `json:"media,omitempty"`
	TotalSizeGB        float64         `json:"totalSizeGB"`
	HasZhSub           bool            `json:"hasZhSub"`
	ActiveProgressSec  int             `json:"activeProgressSec"`
	ActiveEpisodeID    string          `json:"activeEpisodeId,omitempty"`
	IsRewatching       bool            `json:"isRewatching"`
	HiddenFromContinue bool            `json:"hiddenFromContinue"`
	WatchCount         int             `json:"watchCount"`
	Seasons            []SeasonDTO     `json:"seasons,omitempty"`
	DefaultAudioPref   string          `json:"defaultAudioPref,omitempty"`
	DefaultSubPref     string          `json:"defaultSubPref,omitempty"`
	CreatedAt          string          `json:"createdAt"`
	UpdatedAt          string          `json:"updatedAt"`
}

type DuplicateCandidateDTO struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	WorkCount    int      `json:"workCount"`
	SampleTitles []string `json:"sampleTitles"`
}

type PersonDTO struct {
	ID                 string                 `json:"id"`
	Name               string                 `json:"name"`
	OriginalName       string                 `json:"originalName"`
	Aliases            []string               `json:"aliases"`
	TMDBID             string                 `json:"tmdbId"`
	Initials           string                 `json:"initials"`
	BackdropURL        string                 `json:"backdropUrl"`
	TotalWorks         int                    `json:"totalWorks"`
	WatchedWorks       int                    `json:"watchedWorks"`
	DuplicateCandidate *DuplicateCandidateDTO `json:"duplicateCandidate,omitempty"`
}

type CollectionDTO struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Kind        string   `json:"kind"`
	Description string   `json:"description"`
	WorkIDs     []string `json:"workIds"`
	CreatedAt   string   `json:"createdAt"`
	UpdatedAt   string   `json:"updatedAt"`
}

type WatchLogDTO struct {
	ID                 string   `json:"id"`
	WorkID             string   `json:"workId"`
	SeasonID           string   `json:"seasonId,omitempty"`
	EpisodeID          string   `json:"episodeId,omitempty"`
	Scope              string   `json:"scope"`
	WorkTitle          string   `json:"workTitle"`
	WorkYear           int      `json:"workYear"`
	Date               string   `json:"date"`
	RoundNumber        int      `json:"roundNumber"`
	RoundLabel         string   `json:"roundLabel"`
	SourceType         string   `json:"sourceType"`
	SourceLabel        string   `json:"sourceLabel"`
	Rating             *float64 `json:"rating"`
	Note               string   `json:"note"`
	ArchiveOnly        bool     `json:"archiveOnly"`
	DurationMin        int      `json:"durationMin"`
	IsEstimatedRuntime bool     `json:"isEstimatedRuntime"`
	CreatedAt          string   `json:"createdAt"`
}

type HighlightDTO struct {
	ID           string   `json:"id"`
	WorkID       string   `json:"workId"`
	EpisodeID    string   `json:"episodeId,omitempty"`
	WorkTitle    string   `json:"workTitle"`
	WorkYear     int      `json:"workYear"`
	EpisodeLabel string   `json:"episodeLabel,omitempty"`
	TimestampSec float64  `json:"timestampSec"`
	TimestampMs  int64    `json:"timestampMs"`
	StillURL     string   `json:"stillUrl"`
	RawStillURL  string   `json:"rawStillUrl"`
	QuoteZh      string   `json:"quoteZh"`
	QuoteEn      string   `json:"quoteEn"`
	Note         string   `json:"note"`
	Tags         []string `json:"tags"`
	Starred      bool     `json:"starred"`
	BurnSubtitle bool     `json:"burnSubtitle"`
	CreatedAt    string   `json:"createdAt"`
}

type FontDTO struct {
	ID          string `json:"id"`
	Scope       string `json:"scope"`
	WorkID      string `json:"workId,omitempty"`
	FamilyName  string `json:"familyName"`
	Filename    string `json:"filename"`
	SizeBytes   int64  `json:"sizeBytes"`
	DownloadURL string `json:"downloadUrl"`
	CreatedAt   string `json:"createdAt"`
}

type BackgroundJobDTO struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	TargetType  string `json:"targetType"`
	TargetID    string `json:"targetId"`
	Status      string `json:"status"`
	ProgressPct int    `json:"progressPct"`
	StageText   string `json:"stageText"`
	ErrorMsg    string `json:"errorMsg,omitempty"`
	PayloadJSON string `json:"payloadJson,omitempty"`
	ResultJSON  string `json:"resultJson,omitempty"`
	CreatedAt   string `json:"createdAt"`
	UpdatedAt   string `json:"updatedAt"`
}

type ExportTaskDTO struct {
	ID             string  `json:"id"`
	MediaFileID    string  `json:"mediaFileId"`
	WorkID         string  `json:"workId"`
	WorkTitle      string  `json:"workTitle"`
	Profile        string  `json:"profile"`
	SizeGB         float64 `json:"sizeGB"`
	SizeBytes      int64   `json:"sizeBytes"`
	Status         string  `json:"status"`
	ProgressPct    int     `json:"progressPct"`
	EtaText        string  `json:"etaText,omitempty"`
	PublicReusable bool    `json:"publicReusable"`
	DaysLeft       int     `json:"daysLeft"`
	DownloadURL    string  `json:"downloadUrl,omitempty"`
	StreamURL      string  `json:"streamUrl,omitempty"`
}

type ExternalTokenDTO struct {
	ID          string `json:"id"`
	MediaFileID string `json:"mediaFileId"`
	WorkTitle   string `json:"workTitle"`
	PlayerHint  string `json:"playerHint"`
	Gateway     string `json:"gateway"`
	ExpiresIn   string `json:"expiresIn"`
	ExpiresAt   string `json:"expiresAt"`
	ShortCode   string `json:"shortCode"`
}

type TrashItemDTO struct {
	ID         string  `json:"id"`
	EntityType string  `json:"entityType"`
	EntityID   string  `json:"entityId"`
	Title      string  `json:"title"`
	OriginNote string  `json:"originNote"`
	SizeGB     float64 `json:"sizeGB"`
	SizeBytes  int64   `json:"sizeBytes"`
	DaysLeft   int     `json:"daysLeft"`
	WorkID     string  `json:"workId,omitempty"`
	DeletedAt  string  `json:"deletedAt"`
}

type DirUsageDTO struct {
	MediaBytes   int64 `json:"mediaBytes"`
	CatalogBytes int64 `json:"catalogBytes"`
	CacheBytes   int64 `json:"cacheBytes"`
	TrashBytes   int64 `json:"trashBytes"`
	UploadsBytes int64 `json:"uploadsBytes"`
	DiskTotal    int64 `json:"diskTotalBytes"`
	DiskFree     int64 `json:"diskFreeBytes"`
}

type SystemTelemetryDTO struct {
	Gateway          string      `json:"gateway"`
	MediaWorkCount   int         `json:"mediaWorkCount"`
	ArchiveWorkCount int         `json:"archiveWorkCount"`
	TrashCount       int         `json:"trashCount"`
	LiveGPUSlotsUsed int         `json:"liveGpuSlotsUsed"`
	LiveGPUSlotsMax  int         `json:"liveGpuSlotsMax"`
	BgGPUSlotsUsed   int         `json:"bgGpuSlotsUsed"`
	BgGPUSlotsMax    int         `json:"bgGpuSlotsMax"`
	CurioEnabled     bool        `json:"curioEnabled"`
	YuyanEnabled     bool        `json:"yuyanEnabled"`
	FontCount            int         `json:"fontCount"`
	NormalizedMediaCount int         `json:"normalizedMediaCount"`
	TotalMediaCount      int         `json:"totalMediaCount"`
	LastAuditAt      string      `json:"lastAuditAt,omitempty"`
	LastAuditSummary string      `json:"lastAuditSummary,omitempty"`
	Dirs             DirUsageDTO `json:"dirs"`
}

type AnnualDirectorDTO struct {
	PersonID  string  `json:"personId"`
	Name      string  `json:"name"`
	Count     int     `json:"count"`
	AvgRating float64 `json:"avgRating"`
}

type AnnualGenreDTO struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
	Pct   int    `json:"pct"`
}

type AnnualReportDTO struct {
	Year              int                 `json:"year"`
	AvailableYears    []int               `json:"availableYears"`
	MoviesWatched     int                 `json:"moviesWatched"`
	RewatchCount      int                 `json:"rewatchCount"`
	SeasonsCompleted  int                 `json:"seasonsCompleted"`
	EpisodesWatched   int                 `json:"episodesWatched"`
	MeasuredMin       int                 `json:"measuredMin"`
	EstimatedMin      int                 `json:"estimatedMin"`
	TotalHours        int                 `json:"totalHours"`
	HighlightsCount   int                 `json:"highlightsCount"`
	AvgRating         float64             `json:"avgRating"`
	RatingHistogram   [10]int             `json:"ratingHistogram"`
	TopDirectors      []AnnualDirectorDTO `json:"topDirectors"`
	Genres            []AnnualGenreDTO    `json:"genres"`
	StarredHighlights []HighlightDTO      `json:"starredHighlights"`
}

type SearchResultDTO struct {
	Works      []WorkDTO      `json:"works"`
	Persons    []PersonDTO    `json:"persons"`
	Highlights []HighlightDTO `json:"highlights"`
}

type HomeDTO struct {
	HeroSlides    []WorkDTO     `json:"heroSlides"`
	ContinueQueue []WorkDTO     `json:"continueQueue"`
	RecentWorks   []WorkDTO     `json:"recentWorks"`
	RecentLogs    []WatchLogDTO `json:"recentLogs"`
	YearMovies    int           `json:"yearMovies"`
	YearHours     int           `json:"yearHours"`
	TotalWorks    int           `json:"totalWorks"`
}
