package metadata

import "time"

const (
	// EventFileMetadata is the outbox event type used to queue metadata extraction.
	EventFileMetadata = "file_metadata"
	// SchemaVersion is the version of the normalized metadata document layout.
	SchemaVersion = 1
	// ExtractorVersion is bumped whenever extractors change enough to warrant re-extraction.
	ExtractorVersion = 1
)

const (
	StatusNone        = "none"
	StatusPending     = "pending"
	StatusProcessing  = "processing"
	StatusReady       = "ready"
	StatusFailed      = "failed"
	StatusUnsupported = "unsupported"
)

const (
	KindImage        = "image"
	KindVideo        = "video"
	KindAudio        = "audio"
	KindPDF          = "pdf"
	KindDocument     = "document"
	KindSpreadsheet  = "spreadsheet"
	KindPresentation = "presentation"
	KindArchive      = "archive"
	KindText         = "text"
	KindSVG          = "svg"
	KindOther        = "other"
)

// Document is the normalized, size-bounded metadata document stored in JSONB.
type Document struct {
	SchemaVersion int                       `json:"schema_version"`
	Kind          string                    `json:"kind"`
	Common        CommonInfo                `json:"common"`
	Image         *ImageInfo                `json:"image,omitempty"`
	Video         *VideoInfo                `json:"video,omitempty"`
	Audio         *AudioInfo                `json:"audio,omitempty"`
	PDF           *PDFInfo                  `json:"pdf,omitempty"`
	Office        *OfficeInfo               `json:"office,omitempty"`
	Archive       *ArchiveInfo              `json:"archive,omitempty"`
	Text          *TextInfo                 `json:"text,omitempty"`
	Tags          map[string]map[string]any `json:"tags,omitempty"`
	Notes         []string                  `json:"notes,omitempty"`
}

type CommonInfo struct {
	Format        string `json:"format,omitempty"`
	DetectedMIME  string `json:"detected_mime,omitempty"`
	MIMETypeMatch *bool  `json:"mime_type_match,omitempty"`
}

type ImageInfo struct {
	Format           string           `json:"format,omitempty"`
	Width            int              `json:"width,omitempty"`
	Height           int              `json:"height,omitempty"`
	Megapixels       float64          `json:"megapixels,omitempty"`
	AspectRatio      string           `json:"aspect_ratio,omitempty"`
	Orientation      string           `json:"orientation,omitempty"`
	OrientationValue int              `json:"orientation_value,omitempty"`
	ColorSpace       string           `json:"color_space,omitempty"`
	BitDepth         int              `json:"bit_depth,omitempty"`
	Channels         int              `json:"channels,omitempty"`
	HasAlpha         *bool            `json:"has_alpha,omitempty"`
	DPIX             float64          `json:"dpi_x,omitempty"`
	DPIY             float64          `json:"dpi_y,omitempty"`
	PrintWidthInch   float64          `json:"print_width_in,omitempty"`
	PrintHeightInch  float64          `json:"print_height_in,omitempty"`
	Compression      string           `json:"compression,omitempty"`
	ICCProfile       *ICCProfileInfo  `json:"icc_profile,omitempty"`
	Animation        *AnimationInfo   `json:"animation,omitempty"`
	Camera           *CameraInfo      `json:"camera,omitempty"`
	Lens             *LensInfo        `json:"lens,omitempty"`
	Exposure         *ExposureInfo    `json:"exposure,omitempty"`
	Dates            *CaptureDates    `json:"dates,omitempty"`
	GPS              *GPSInfo         `json:"gps,omitempty"`
	Location         *LocationInfo    `json:"location,omitempty"`
	Description      *DescriptiveInfo `json:"description,omitempty"`
	MakerNoteSummary map[string]any   `json:"maker_note_summary,omitempty"`
}

type ICCProfileInfo struct {
	Description string `json:"description,omitempty"`
	Version     string `json:"version,omitempty"`
	Class       string `json:"class,omitempty"`
	ColorSpace  string `json:"color_space,omitempty"`
	SizeBytes   int64  `json:"size_bytes,omitempty"`
}

type AnimationInfo struct {
	FrameCount      int     `json:"frame_count,omitempty"`
	DurationSeconds float64 `json:"duration_seconds,omitempty"`
	LoopCount       int     `json:"loop_count,omitempty"`
}

type CameraInfo struct {
	Make         string `json:"make,omitempty"`
	Model        string `json:"model,omitempty"`
	SerialNumber string `json:"serial_number,omitempty"`
	OwnerName    string `json:"owner_name,omitempty"`
	Software     string `json:"software,omitempty"`
	Firmware     string `json:"firmware,omitempty"`
}

type LensInfo struct {
	Make             string  `json:"make,omitempty"`
	Model            string  `json:"model,omitempty"`
	SerialNumber     string  `json:"serial_number,omitempty"`
	Specification    string  `json:"specification,omitempty"`
	MinFocalLengthMM float64 `json:"min_focal_length_mm,omitempty"`
	MaxFocalLengthMM float64 `json:"max_focal_length_mm,omitempty"`
	MaxAperture      float64 `json:"max_aperture,omitempty"`
}

type ExposureInfo struct {
	ExposureTimeSeconds  float64 `json:"exposure_time_seconds,omitempty"`
	ExposureTime         string  `json:"exposure_time,omitempty"`
	FNumber              float64 `json:"f_number,omitempty"`
	ISO                  int     `json:"iso,omitempty"`
	ExposureProgram      string  `json:"exposure_program,omitempty"`
	ExposureMode         string  `json:"exposure_mode,omitempty"`
	ExposureBias         float64 `json:"exposure_bias,omitempty"`
	MeteringMode         string  `json:"metering_mode,omitempty"`
	Flash                string  `json:"flash,omitempty"`
	WhiteBalance         string  `json:"white_balance,omitempty"`
	LightSource          string  `json:"light_source,omitempty"`
	FocusMode            string  `json:"focus_mode,omitempty"`
	FocusDistanceM       float64 `json:"focus_distance_m,omitempty"`
	DigitalZoom          float64 `json:"digital_zoom,omitempty"`
	FocalLengthMM        float64 `json:"focal_length_mm,omitempty"`
	FocalLength35mmMM    float64 `json:"focal_length_35mm_mm,omitempty"`
	MaxApertureValue     float64 `json:"max_aperture_value,omitempty"`
	LensSpecificationRaw string  `json:"-"`
}

type CaptureDates struct {
	CapturedAt          string `json:"captured_at,omitempty"`
	CreatedAt           string `json:"created_at,omitempty"`
	ModifiedAt          string `json:"modified_at,omitempty"`
	DigitizedAt         string `json:"digitized_at,omitempty"`
	OffsetTime          string `json:"offset_time,omitempty"`
	OffsetTimeOriginal  string `json:"offset_time_original,omitempty"`
	OffsetTimeDigitized string `json:"offset_time_digitized,omitempty"`
}

type GPSInfo struct {
	Latitude  *float64 `json:"latitude,omitempty"`
	Longitude *float64 `json:"longitude,omitempty"`
	AltitudeM *float64 `json:"altitude_m,omitempty"`
	Direction *float64 `json:"direction,omitempty"`
	Speed     *float64 `json:"speed,omitempty"`
	SpeedRef  string   `json:"speed_ref,omitempty"`
	AccuracyM *float64 `json:"accuracy_m,omitempty"`
	Timestamp string   `json:"timestamp,omitempty"`
	MapDatum  string   `json:"map_datum,omitempty"`
}

type LocationInfo struct {
	City        string `json:"city,omitempty"`
	State       string `json:"state,omitempty"`
	Country     string `json:"country,omitempty"`
	CountryCode string `json:"country_code,omitempty"`
	Sublocation string `json:"sublocation,omitempty"`
	Location    string `json:"location,omitempty"`
}

type DescriptiveInfo struct {
	Title        string   `json:"title,omitempty"`
	Headline     string   `json:"headline,omitempty"`
	Description  string   `json:"description,omitempty"`
	Caption      string   `json:"caption,omitempty"`
	Keywords     []string `json:"keywords,omitempty"`
	Creator      string   `json:"creator,omitempty"`
	Credit       string   `json:"credit,omitempty"`
	Source       string   `json:"source,omitempty"`
	Copyright    string   `json:"copyright,omitempty"`
	UsageTerms   string   `json:"usage_terms,omitempty"`
	Rating       *float64 `json:"rating,omitempty"`
	Label        string   `json:"label,omitempty"`
	Instructions string   `json:"instructions,omitempty"`
	JobID        string   `json:"job_id,omitempty"`
	DocumentID   string   `json:"document_id,omitempty"`
}

type VideoInfo struct {
	Format          string           `json:"format,omitempty"`
	FormatLongName  string           `json:"format_long_name,omitempty"`
	DurationSeconds float64          `json:"duration_seconds,omitempty"`
	BitRate         int64            `json:"bit_rate,omitempty"`
	SizeBytes       int64            `json:"size_bytes,omitempty"`
	CreatedAt       string           `json:"created_at,omitempty"`
	ContainerTags   *MediaTags       `json:"container_tags,omitempty"`
	Streams         []VideoStream    `json:"streams,omitempty"`
	AudioStreams    []AudioStream    `json:"audio_streams,omitempty"`
	SubtitleStreams []SubtitleStream `json:"subtitle_streams,omitempty"`
	Chapters        []ChapterInfo    `json:"chapters,omitempty"`
}

type VideoStream struct {
	Index              int     `json:"index"`
	Codec              string  `json:"codec,omitempty"`
	CodecLongName      string  `json:"codec_long_name,omitempty"`
	Profile            string  `json:"profile,omitempty"`
	Level              int     `json:"level,omitempty"`
	CodecTag           string  `json:"codec_tag,omitempty"`
	Width              int     `json:"width,omitempty"`
	Height             int     `json:"height,omitempty"`
	CodedWidth         int     `json:"coded_width,omitempty"`
	CodedHeight        int     `json:"coded_height,omitempty"`
	SampleAspectRatio  string  `json:"sample_aspect_ratio,omitempty"`
	DisplayAspectRatio string  `json:"display_aspect_ratio,omitempty"`
	PixelFormat        string  `json:"pixel_format,omitempty"`
	BitDepth           int     `json:"bit_depth,omitempty"`
	FrameRate          string  `json:"frame_rate,omitempty"`
	AverageFrameRate   string  `json:"average_frame_rate,omitempty"`
	FrameCount         int64   `json:"frame_count,omitempty"`
	DurationSeconds    float64 `json:"duration_seconds,omitempty"`
	BitRate            int64   `json:"bit_rate,omitempty"`
	Rotation           int     `json:"rotation,omitempty"`
	FieldOrder         string  `json:"field_order,omitempty"`
	ColorRange         string  `json:"color_range,omitempty"`
	ColorSpace         string  `json:"color_space,omitempty"`
	ColorTransfer      string  `json:"color_transfer,omitempty"`
	ColorPrimaries     string  `json:"color_primaries,omitempty"`
	ChromaLocation     string  `json:"chroma_location,omitempty"`
	HDRFormat          string  `json:"hdr_format,omitempty"`
	MasteringDisplay   string  `json:"mastering_display,omitempty"`
	MaxContentLight    int     `json:"max_content_light,omitempty"`
	MaxAverageLight    int     `json:"max_average_light,omitempty"`
	Language           string  `json:"language,omitempty"`
	Title              string  `json:"title,omitempty"`
	Default            bool    `json:"default,omitempty"`
	Forced             bool    `json:"forced,omitempty"`
	AttachedPicture    bool    `json:"attached_picture,omitempty"`
}

type AudioStream struct {
	Index           int     `json:"index"`
	Codec           string  `json:"codec,omitempty"`
	CodecLongName   string  `json:"codec_long_name,omitempty"`
	Profile         string  `json:"profile,omitempty"`
	CodecTag        string  `json:"codec_tag,omitempty"`
	SampleRate      int     `json:"sample_rate,omitempty"`
	Channels        int     `json:"channels,omitempty"`
	ChannelLayout   string  `json:"channel_layout,omitempty"`
	SampleFormat    string  `json:"sample_format,omitempty"`
	BitDepth        int     `json:"bit_depth,omitempty"`
	BitRate         int64   `json:"bit_rate,omitempty"`
	DurationSeconds float64 `json:"duration_seconds,omitempty"`
	Language        string  `json:"language,omitempty"`
	Title           string  `json:"title,omitempty"`
	Default         bool    `json:"default,omitempty"`
	Forced          bool    `json:"forced,omitempty"`
	AttachedPicture bool    `json:"attached_picture,omitempty"`
}

type SubtitleStream struct {
	Index    int    `json:"index"`
	Codec    string `json:"codec,omitempty"`
	Language string `json:"language,omitempty"`
	Title    string `json:"title,omitempty"`
	Default  bool   `json:"default,omitempty"`
	Forced   bool   `json:"forced,omitempty"`
}

type ChapterInfo struct {
	Index        int     `json:"index"`
	StartSeconds float64 `json:"start_seconds,omitempty"`
	EndSeconds   float64 `json:"end_seconds,omitempty"`
	Title        string  `json:"title,omitempty"`
}

type AudioInfo struct {
	Format          string        `json:"format,omitempty"`
	FormatLongName  string        `json:"format_long_name,omitempty"`
	DurationSeconds float64       `json:"duration_seconds,omitempty"`
	BitRate         int64         `json:"bit_rate,omitempty"`
	SizeBytes       int64         `json:"size_bytes,omitempty"`
	Codec           string        `json:"codec,omitempty"`
	CodecLongName   string        `json:"codec_long_name,omitempty"`
	Profile         string        `json:"profile,omitempty"`
	SampleRate      int           `json:"sample_rate,omitempty"`
	Channels        int           `json:"channels,omitempty"`
	ChannelLayout   string        `json:"channel_layout,omitempty"`
	SampleFormat    string        `json:"sample_format,omitempty"`
	BitDepth        int           `json:"bit_depth,omitempty"`
	Streams         []AudioStream `json:"streams,omitempty"`
	Tags            *MediaTags    `json:"tags,omitempty"`
	CoverArt        *CoverArtInfo `json:"cover_art,omitempty"`
	Chapters        []ChapterInfo `json:"chapters,omitempty"`
}

type MediaTags struct {
	Title       string            `json:"title,omitempty"`
	Artist      string            `json:"artist,omitempty"`
	Album       string            `json:"album,omitempty"`
	AlbumArtist string            `json:"album_artist,omitempty"`
	Composer    string            `json:"composer,omitempty"`
	Lyricist    string            `json:"lyricist,omitempty"`
	Genre       string            `json:"genre,omitempty"`
	Date        string            `json:"date,omitempty"`
	Track       string            `json:"track,omitempty"`
	Disc        string            `json:"disc,omitempty"`
	Comment     string            `json:"comment,omitempty"`
	Lyrics      string            `json:"lyrics,omitempty"`
	BPM         string            `json:"bpm,omitempty"`
	ISRC        string            `json:"isrc,omitempty"`
	Copyright   string            `json:"copyright,omitempty"`
	Publisher   string            `json:"publisher,omitempty"`
	Encoder     string            `json:"encoder,omitempty"`
	Location    string            `json:"location,omitempty"`
	Description string            `json:"description,omitempty"`
	Extra       map[string]string `json:"extra,omitempty"`
}

type CoverArtInfo struct {
	Format    string `json:"format,omitempty"`
	MIME      string `json:"mime,omitempty"`
	Width     int    `json:"width,omitempty"`
	Height    int    `json:"height,omitempty"`
	SizeBytes int64  `json:"size_bytes,omitempty"`
}

type PDFInfo struct {
	Version           string    `json:"version,omitempty"`
	PageCount         int       `json:"page_count,omitempty"`
	PageSize          string    `json:"page_size,omitempty"`
	PageWidthPoints   float64   `json:"page_width_pts,omitempty"`
	PageHeightPoints  float64   `json:"page_height_pts,omitempty"`
	PageRotation      int       `json:"page_rotation,omitempty"`
	Encrypted         bool      `json:"encrypted,omitempty"`
	EncryptionDetails string    `json:"encryption_details,omitempty"`
	Optimized         bool      `json:"optimized,omitempty"`
	Linearized        bool      `json:"linearized,omitempty"`
	Tagged            bool      `json:"tagged,omitempty"`
	HasForms          bool      `json:"has_forms,omitempty"`
	HasJavaScript     bool      `json:"has_javascript,omitempty"`
	UserProperties    bool      `json:"user_properties,omitempty"`
	Suspects          bool      `json:"suspects,omitempty"`
	FileSizeBytes     int64     `json:"file_size_bytes,omitempty"`
	Title             string    `json:"title,omitempty"`
	Subject           string    `json:"subject,omitempty"`
	Keywords          string    `json:"keywords,omitempty"`
	Author            string    `json:"author,omitempty"`
	Creator           string    `json:"creator,omitempty"`
	Producer          string    `json:"producer,omitempty"`
	CreationDate      string    `json:"creation_date,omitempty"`
	ModDate           string    `json:"mod_date,omitempty"`
	FontCount         int       `json:"font_count,omitempty"`
	EmbeddedFontCount int       `json:"embedded_font_count,omitempty"`
	SubsetFontCount   int       `json:"subset_font_count,omitempty"`
	UnicodeFontCount  int       `json:"unicode_font_count,omitempty"`
	MissingFontCount  int       `json:"missing_font_count,omitempty"`
	Fonts             []PDFFont `json:"fonts,omitempty"`
	ImageCount        int       `json:"image_count,omitempty"`
	Error             string    `json:"error,omitempty"`
}

type PDFFont struct {
	Name     string `json:"name,omitempty"`
	Type     string `json:"type,omitempty"`
	Encoding string `json:"encoding,omitempty"`
	Embedded bool   `json:"embedded,omitempty"`
	Subset   bool   `json:"subset,omitempty"`
	Unicode  bool   `json:"unicode,omitempty"`
}

type OfficeInfo struct {
	Format               string            `json:"format,omitempty"`
	Title                string            `json:"title,omitempty"`
	Subject              string            `json:"subject,omitempty"`
	Creator              string            `json:"creator,omitempty"`
	LastModifiedBy       string            `json:"last_modified_by,omitempty"`
	Keywords             string            `json:"keywords,omitempty"`
	Category             string            `json:"category,omitempty"`
	Description          string            `json:"description,omitempty"`
	Revision             string            `json:"revision,omitempty"`
	ContentStatus        string            `json:"content_status,omitempty"`
	Language             string            `json:"language,omitempty"`
	Version              string            `json:"version,omitempty"`
	CreatedAt            string            `json:"created_at,omitempty"`
	ModifiedAt           string            `json:"modified_at,omitempty"`
	LastPrintedAt        string            `json:"last_printed_at,omitempty"`
	Application          string            `json:"application,omitempty"`
	AppVersion           string            `json:"app_version,omitempty"`
	Company              string            `json:"company,omitempty"`
	Manager              string            `json:"manager,omitempty"`
	Template             string            `json:"template,omitempty"`
	TotalTimeMinutes     int               `json:"total_time_minutes,omitempty"`
	Pages                int               `json:"pages,omitempty"`
	Words                int               `json:"words,omitempty"`
	Characters           int               `json:"characters,omitempty"`
	CharactersWithSpaces int               `json:"characters_with_spaces,omitempty"`
	Lines                int               `json:"lines,omitempty"`
	Paragraphs           int               `json:"paragraphs,omitempty"`
	Slides               int               `json:"slides,omitempty"`
	HiddenSlides         int               `json:"hidden_slides,omitempty"`
	Notes                int               `json:"notes,omitempty"`
	Worksheets           []string          `json:"worksheets,omitempty"`
	Tables               int               `json:"tables,omitempty"`
	Images               int               `json:"images,omitempty"`
	Objects              int               `json:"objects,omitempty"`
	Custom               map[string]string `json:"custom,omitempty"`
	Error                string            `json:"error,omitempty"`
}

type ArchiveInfo struct {
	Format            string  `json:"format,omitempty"`
	FileCount         int     `json:"file_count,omitempty"`
	FolderCount       int     `json:"folder_count,omitempty"`
	UncompressedBytes int64   `json:"uncompressed_bytes,omitempty"`
	CompressedBytes   int64   `json:"compressed_bytes,omitempty"`
	CompressionRatio  float64 `json:"compression_ratio,omitempty"`
	Truncated         bool    `json:"truncated,omitempty"`
	Error             string  `json:"error,omitempty"`
}

type TextInfo struct {
	Encoding       string         `json:"encoding,omitempty"`
	HasBOM         bool           `json:"has_bom,omitempty"`
	LineCount      int            `json:"line_count,omitempty"`
	WordCount      int            `json:"word_count,omitempty"`
	CharacterCount int            `json:"character_count,omitempty"`
	NonEmptyLines  int            `json:"non_empty_lines,omitempty"`
	MaxLineLength  int            `json:"max_line_length,omitempty"`
	AnalyzedBytes  int64          `json:"analyzed_bytes,omitempty"`
	Truncated      bool           `json:"truncated,omitempty"`
	JSON           *JSONInfo      `json:"json,omitempty"`
	Delimited      *DelimitedInfo `json:"delimited,omitempty"`
	SVG            *SVGInfo       `json:"svg,omitempty"`
}

type JSONInfo struct {
	Valid         bool   `json:"valid"`
	RootType      string `json:"root_type,omitempty"`
	TopLevelKeys  int    `json:"top_level_keys,omitempty"`
	TopLevelItems int    `json:"top_level_items,omitempty"`
}

type DelimitedInfo struct {
	Delimiter   string   `json:"delimiter,omitempty"`
	RowCount    int      `json:"row_count,omitempty"`
	ColumnCount int      `json:"column_count,omitempty"`
	Header      []string `json:"header,omitempty"`
	Truncated   bool     `json:"truncated,omitempty"`
	ParseError  string   `json:"parse_error,omitempty"`
}

type SVGInfo struct {
	Width        string `json:"width,omitempty"`
	Height       string `json:"height,omitempty"`
	ViewBox      string `json:"view_box,omitempty"`
	ElementCount int    `json:"element_count,omitempty"`
	HasScript    bool   `json:"has_script,omitempty"`
	Title        string `json:"title,omitempty"`
	Description  string `json:"description,omitempty"`
}

// Response is the internal API service response. Handler packages map it to
// their own Swagger-annotated response models.
type Response struct {
	NodeID           int64      `json:"node_id"`
	VersionID        int64      `json:"version_id"`
	Status           string     `json:"status"`
	Stale            bool       `json:"stale"`
	CanRefresh       bool       `json:"can_refresh"`
	Basic            BasicInfo  `json:"basic"`
	Metadata         []byte     `json:"metadata"`
	Error            string     `json:"error,omitempty"`
	ExtractedAt      *time.Time `json:"extracted_at,omitempty"`
	UpdatedAt        *time.Time `json:"updated_at,omitempty"`
	ExtractorVersion int        `json:"extractor_version,omitempty"`
}

type BasicInfo struct {
	Name             string     `json:"name"`
	Kind             string     `json:"kind"`
	Extension        string     `json:"extension,omitempty"`
	SizeBytes        int64      `json:"size_bytes"`
	MimeType         string     `json:"mime_type"`
	SHA256           string     `json:"sha256,omitempty"`
	VersionID        int64      `json:"version_id"`
	VersionNumber    int32      `json:"version_number"`
	IndexStatus      string     `json:"index_status,omitempty"`
	ModifiedAt       *time.Time `json:"modified_at,omitempty"`
	VersionCreatedAt *time.Time `json:"version_created_at,omitempty"`
}
