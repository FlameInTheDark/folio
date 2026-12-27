package metadata

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
)

type flexString string

func (f *flexString) UnmarshalJSON(data []byte) error {
	raw := strings.TrimSpace(string(data))
	if raw == "" || raw == "null" {
		*f = ""
		return nil
	}
	if raw[0] == '"' {
		var value string
		if err := json.Unmarshal(data, &value); err != nil {
			return err
		}
		*f = flexString(value)
		return nil
	}
	*f = flexString(raw)
	return nil
}

func (f flexString) String() string { return string(f) }

func (f flexString) Float() float64 {
	value, err := strconv.ParseFloat(strings.TrimSpace(string(f)), 64)
	if err != nil {
		return 0
	}
	return value
}

func (f flexString) Int() int {
	if i, err := strconv.ParseInt(strings.TrimSpace(string(f)), 10, 64); err == nil {
		return int(i)
	}
	return int(f.Float())
}

func (f flexString) Int64() int64 {
	if i, err := strconv.ParseInt(strings.TrimSpace(string(f)), 10, 64); err == nil {
		return i
	}
	return int64(f.Float())
}

type ffprobeOutput struct {
	Format   ffprobeFormat    `json:"format"`
	Streams  []ffprobeStream  `json:"streams"`
	Chapters []ffprobeChapter `json:"chapters"`
}

type ffprobeFormat struct {
	FormatName     string         `json:"format_name"`
	FormatLongName string         `json:"format_long_name"`
	Duration       flexString     `json:"duration"`
	Size           flexString     `json:"size"`
	BitRate        flexString     `json:"bit_rate"`
	Tags           map[string]any `json:"tags"`
}

type ffprobeStream struct {
	Index              flexString       `json:"index"`
	CodecName          string           `json:"codec_name"`
	CodecLongName      string           `json:"codec_long_name"`
	Profile            string           `json:"profile"`
	CodecType          string           `json:"codec_type"`
	CodecTagString     string           `json:"codec_tag_string"`
	Width              flexString       `json:"width"`
	Height             flexString       `json:"height"`
	CodedWidth         flexString       `json:"coded_width"`
	CodedHeight        flexString       `json:"coded_height"`
	SampleAspectRatio  string           `json:"sample_aspect_ratio"`
	DisplayAspectRatio string           `json:"display_aspect_ratio"`
	PixFmt             string           `json:"pix_fmt"`
	Level              flexString       `json:"level"`
	ColorRange         string           `json:"color_range"`
	ColorSpace         string           `json:"color_space"`
	ColorTransfer      string           `json:"color_transfer"`
	ColorPrimaries     string           `json:"color_primaries"`
	ChromaLocation     string           `json:"chroma_location"`
	FieldOrder         string           `json:"field_order"`
	RFrameRate         string           `json:"r_frame_rate"`
	AvgFrameRate       string           `json:"avg_frame_rate"`
	TimeBase           string           `json:"time_base"`
	Duration           flexString       `json:"duration"`
	BitRate            flexString       `json:"bit_rate"`
	NbFrames           flexString       `json:"nb_frames"`
	BitsPerRawSample   flexString       `json:"bits_per_raw_sample"`
	BitsPerSample      flexString       `json:"bits_per_sample"`
	SampleRate         flexString       `json:"sample_rate"`
	Channels           flexString       `json:"channels"`
	ChannelLayout      string           `json:"channel_layout"`
	SampleFmt          string           `json:"sample_fmt"`
	Disposition        map[string]int   `json:"disposition"`
	Tags               map[string]any   `json:"tags"`
	SideDataList       []map[string]any `json:"side_data_list"`
}

type ffprobeChapter struct {
	Index     flexString     `json:"index"`
	StartTime flexString     `json:"start_time"`
	EndTime   flexString     `json:"end_time"`
	Tags      map[string]any `json:"tags"`
}

func (e *Extractor) runFFprobe(ctx context.Context, path string) (*ffprobeOutput, error) {
	args := []string{"-v", "error", "-print_format", "json", "-show_format", "-show_streams", "-show_chapters", path}
	data, err := runLimitedCommand(ctx, e.cfg.FFprobeTimeout, e.cfg.ToolOutputBytes, nil, e.cfg.FFprobePath, args...)
	if err != nil {
		return nil, err
	}
	return parseFFprobeJSON(data)
}

func parseFFprobeJSON(data []byte) (*ffprobeOutput, error) {
	var out ffprobeOutput
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func buildMediaTags(tags map[string]any) *MediaTags {
	if len(tags) == 0 {
		return nil
	}
	media := &MediaTags{}
	extra := map[string]string{}
	hasKnown := false
	for key, rawValue := range tags {
		value := cleanText(valueString(rawValue), 2048)
		if value == "" {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "title":
			hasKnown = true
			media.Title = value
		case "artist":
			hasKnown = true
			media.Artist = value
		case "album":
			hasKnown = true
			media.Album = value
		case "album_artist", "albumartist":
			hasKnown = true
			media.AlbumArtist = value
		case "composer":
			hasKnown = true
			media.Composer = value
		case "lyricist":
			hasKnown = true
			media.Lyricist = value
		case "genre":
			hasKnown = true
			media.Genre = value
		case "date", "year":
			hasKnown = true
			media.Date = value
		case "track", "tracknumber":
			hasKnown = true
			media.Track = value
		case "disc", "discnumber":
			hasKnown = true
			media.Disc = value
		case "comment":
			hasKnown = true
			media.Comment = value
		case "lyrics", "unsyncedlyrics", "syncedlyrics":
			hasKnown = true
			media.Lyrics = cleanText(value, 4000)
		case "bpm":
			hasKnown = true
			media.BPM = value
		case "isrc":
			hasKnown = true
			media.ISRC = value
		case "copyright":
			hasKnown = true
			media.Copyright = value
		case "publisher":
			hasKnown = true
			media.Publisher = value
		case "encoder", "encoded_by":
			hasKnown = true
			media.Encoder = value
		case "location":
			hasKnown = true
			media.Location = value
		case "description":
			hasKnown = true
			media.Description = value
		default:
			if len(extra) >= 100 {
				continue
			}
			safeKey := cleanText(key, 100)
			if safeKey == "" {
				continue
			}
			extra[safeKey] = cleanText(value, 512)
		}
	}
	if len(extra) > 0 {
		media.Extra = extra
	}
	if !hasKnown && len(extra) == 0 {
		return nil
	}
	return media
}

func tagLookupFold(tags map[string]any, names ...string) string {
	for _, name := range names {
		for key, value := range tags {
			if strings.EqualFold(key, name) {
				if s := strings.TrimSpace(valueString(value)); s != "" {
					return s
				}
			}
		}
	}
	return ""
}

func streamDefault(disposition map[string]int, key string) bool {
	return disposition != nil && disposition[key] == 1
}

func streamRotation(stream ffprobeStream) int {
	rotation := 0
	if raw := tagLookupFold(stream.Tags, "rotate", "rotation"); raw != "" {
		if value, ok := valueFloat(raw); ok {
			rotation = int(value)
		}
	}
	for _, side := range stream.SideDataList {
		sideType := strings.ToLower(valueString(side["side_data_type"]))
		if strings.Contains(sideType, "display matrix") || strings.Contains(sideType, "rotation") {
			if value, ok := valueFloat(side["rotation"]); ok {
				rotation = int(value)
			}
		}
	}
	return normalizeRotation(rotation)
}

func normalizeRotation(rotation int) int {
	rotation %= 360
	if rotation < 0 {
		rotation += 360
	}
	if rotation == 360 {
		return 0
	}
	return rotation
}

func hdrDetails(stream ffprobeStream) (format, mastering string, maxContent, maxAverage int) {
	switch strings.ToLower(stream.ColorTransfer) {
	case "smpte2084", "smpte-st-2084":
		format = "HDR10 / PQ"
	case "arib-std-b67":
		format = "HLG"
	}
	for _, side := range stream.SideDataList {
		sideType := strings.ToLower(valueString(side["side_data_type"]))
		switch {
		case strings.Contains(sideType, "mastering display"):
			parts := make([]string, 0, 8)
			for _, key := range []string{"red_x", "red_y", "green_x", "green_y", "blue_x", "blue_y", "white_x", "white_y", "max_luminance", "min_luminance"} {
				if value, ok := side[key]; ok {
					parts = append(parts, key+"="+cleanText(valueString(value), 40))
				}
			}
			mastering = strings.Join(parts, ", ")
		case strings.Contains(sideType, "content light"):
			if value, ok := valueFloat(side["max_content"]); ok {
				maxContent = int(value)
			}
			if value, ok := valueFloat(side["max_average"]); ok {
				maxAverage = int(value)
			}
		case strings.Contains(sideType, "dovi") || strings.Contains(sideType, "dolby vision"):
			format = "Dolby Vision"
		}
	}
	if format == "" && mastering != "" {
		format = "HDR"
	}
	return format, mastering, maxContent, maxAverage
}

type ffprobeAnalysis struct {
	videoStreams    []VideoStream
	audioStreams    []AudioStream
	subtitleStreams []SubtitleStream
	chapters        []ChapterInfo
	coverArt        *CoverArtInfo
}

func analyzeFFprobe(out *ffprobeOutput) ffprobeAnalysis {
	var result ffprobeAnalysis
	for _, stream := range out.Streams {
		streamType := strings.ToLower(strings.TrimSpace(stream.CodecType))
		attachedPicture := streamDefault(stream.Disposition, "attached_pic")
		switch streamType {
		case "video":
			if attachedPicture {
				if result.coverArt == nil {
					result.coverArt = &CoverArtInfo{
						Format: stream.CodecName,
						MIME:   imageMIMEForCodec(stream.CodecName),
						Width:  stream.Width.Int(),
						Height: stream.Height.Int(),
					}
				}
				continue
			}
			hdrFormat, mastering, maxContent, maxAverage := hdrDetails(stream)
			bitDepth := stream.BitsPerRawSample.Int()
			if bitDepth == 0 {
				bitDepth = stream.BitsPerSample.Int()
			}
			result.videoStreams = append(result.videoStreams, VideoStream{
				Index:              stream.Index.Int(),
				Codec:              stream.CodecName,
				CodecLongName:      stream.CodecLongName,
				Profile:            stream.Profile,
				Level:              stream.Level.Int(),
				CodecTag:           stream.CodecTagString,
				Width:              stream.Width.Int(),
				Height:             stream.Height.Int(),
				CodedWidth:         stream.CodedWidth.Int(),
				CodedHeight:        stream.CodedHeight.Int(),
				SampleAspectRatio:  stream.SampleAspectRatio,
				DisplayAspectRatio: stream.DisplayAspectRatio,
				PixelFormat:        stream.PixFmt,
				BitDepth:           bitDepth,
				FrameRate:          stream.RFrameRate,
				AverageFrameRate:   stream.AvgFrameRate,
				FrameCount:         stream.NbFrames.Int64(),
				DurationSeconds:    round4(stream.Duration.Float()),
				BitRate:            stream.BitRate.Int64(),
				Rotation:           streamRotation(stream),
				FieldOrder:         stream.FieldOrder,
				ColorRange:         stream.ColorRange,
				ColorSpace:         stream.ColorSpace,
				ColorTransfer:      stream.ColorTransfer,
				ColorPrimaries:     stream.ColorPrimaries,
				ChromaLocation:     stream.ChromaLocation,
				HDRFormat:          hdrFormat,
				MasteringDisplay:   mastering,
				MaxContentLight:    maxContent,
				MaxAverageLight:    maxAverage,
				Language:           tagLookupFold(stream.Tags, "language"),
				Title:              tagLookupFold(stream.Tags, "title"),
				Default:            streamDefault(stream.Disposition, "default"),
				Forced:             streamDefault(stream.Disposition, "forced"),
			})
		case "audio":
			if attachedPicture {
				if result.coverArt == nil {
					result.coverArt = &CoverArtInfo{
						Format: stream.CodecName,
						MIME:   imageMIMEForCodec(stream.CodecName),
						Width:  stream.Width.Int(),
						Height: stream.Height.Int(),
					}
				}
				continue
			}
			bitDepth := stream.BitsPerSample.Int()
			if bitDepth == 0 {
				bitDepth = stream.BitsPerRawSample.Int()
			}
			result.audioStreams = append(result.audioStreams, AudioStream{
				Index:           stream.Index.Int(),
				Codec:           stream.CodecName,
				CodecLongName:   stream.CodecLongName,
				Profile:         stream.Profile,
				CodecTag:        stream.CodecTagString,
				SampleRate:      stream.SampleRate.Int(),
				Channels:        stream.Channels.Int(),
				ChannelLayout:   stream.ChannelLayout,
				SampleFormat:    stream.SampleFmt,
				BitDepth:        bitDepth,
				BitRate:         stream.BitRate.Int64(),
				DurationSeconds: round4(stream.Duration.Float()),
				Language:        tagLookupFold(stream.Tags, "language"),
				Title:           tagLookupFold(stream.Tags, "title"),
				Default:         streamDefault(stream.Disposition, "default"),
				Forced:          streamDefault(stream.Disposition, "forced"),
			})
		case "subtitle":
			result.subtitleStreams = append(result.subtitleStreams, SubtitleStream{
				Index:    stream.Index.Int(),
				Codec:    stream.CodecName,
				Language: tagLookupFold(stream.Tags, "language"),
				Title:    tagLookupFold(stream.Tags, "title"),
				Default:  streamDefault(stream.Disposition, "default"),
				Forced:   streamDefault(stream.Disposition, "forced"),
			})
		}
	}
	for i, chapter := range out.Chapters {
		if i >= 100 {
			break
		}
		result.chapters = append(result.chapters, ChapterInfo{
			Index:        chapter.Index.Int(),
			StartSeconds: round4(chapter.StartTime.Float()),
			EndSeconds:   round4(chapter.EndTime.Float()),
			Title:        cleanText(tagLookupFold(chapter.Tags, "title"), 300),
		})
	}
	return result
}

func buildVideoInfo(out *ffprobeOutput, sizeBytes int64) *VideoInfo {
	if out == nil {
		return nil
	}
	analysis := analyzeFFprobe(out)
	format := out.Format
	duration := round4(format.Duration.Float())
	bitRate := format.BitRate.Int64()
	size := format.Size.Int64()
	if size <= 0 {
		size = sizeBytes
	}
	created := cleanText(tagLookupFold(format.Tags, "creation_time"), 80)
	if format.FormatName == "" && format.FormatLongName == "" && duration == 0 && bitRate == 0 &&
		len(analysis.videoStreams) == 0 && len(analysis.audioStreams) == 0 && len(analysis.subtitleStreams) == 0 && len(analysis.chapters) == 0 {
		return nil
	}
	info := &VideoInfo{
		Format:          format.FormatName,
		FormatLongName:  format.FormatLongName,
		DurationSeconds: duration,
		BitRate:         bitRate,
		SizeBytes:       size,
		CreatedAt:       created,
		ContainerTags:   buildMediaTags(format.Tags),
		Streams:         analysis.videoStreams,
		AudioStreams:    analysis.audioStreams,
		SubtitleStreams: analysis.subtitleStreams,
		Chapters:        analysis.chapters,
	}
	return info
}

func buildAudioInfo(out *ffprobeOutput, sizeBytes int64) *AudioInfo {
	if out == nil {
		return nil
	}
	analysis := analyzeFFprobe(out)
	format := out.Format
	duration := round4(format.Duration.Float())
	bitRate := format.BitRate.Int64()
	size := format.Size.Int64()
	if size <= 0 {
		size = sizeBytes
	}
	if format.FormatName == "" && format.FormatLongName == "" && duration == 0 && bitRate == 0 && len(analysis.audioStreams) == 0 {
		return nil
	}
	info := &AudioInfo{
		Format:          format.FormatName,
		FormatLongName:  format.FormatLongName,
		DurationSeconds: duration,
		BitRate:         bitRate,
		SizeBytes:       size,
		Streams:         analysis.audioStreams,
		Tags:            buildMediaTags(format.Tags),
		CoverArt:        analysis.coverArt,
		Chapters:        analysis.chapters,
	}
	if len(analysis.audioStreams) > 0 {
		primary := analysis.audioStreams[0]
		info.Codec = primary.Codec
		info.CodecLongName = primary.CodecLongName
		info.Profile = primary.Profile
		info.SampleRate = primary.SampleRate
		info.Channels = primary.Channels
		info.ChannelLayout = primary.ChannelLayout
		info.SampleFormat = primary.SampleFormat
		info.BitDepth = primary.BitDepth
		if info.BitRate == 0 {
			info.BitRate = primary.BitRate
		}
	}
	if info.CoverArt == nil {
		for _, stream := range analysis.audioStreams {
			if stream.AttachedPicture {
				info.CoverArt = &CoverArtInfo{Format: stream.Codec}
				break
			}
		}
	}
	return info
}

func imageMIMEForCodec(codec string) string {
	switch strings.ToLower(strings.TrimSpace(codec)) {
	case "mjpeg", "jpeg", "jpegls":
		return "image/jpeg"
	case "png":
		return "image/png"
	case "webp":
		return "image/webp"
	case "bmp":
		return "image/bmp"
	case "gif":
		return "image/gif"
	case "tiff":
		return "image/tiff"
	default:
		return ""
	}
}
