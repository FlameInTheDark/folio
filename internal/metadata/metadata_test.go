package metadata

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	dbfiles "github.com/FlameInTheDark/folio/internal/database/files"
	storagepkg "github.com/FlameInTheDark/folio/internal/storage"
)

func TestParseExifToolJSONAndBuildImageInfo(t *testing.T) {
	raw := `[{
		"SourceFile": "/tmp/does-not-leak.jpg",
		"ExifTool:ExifToolVersion": 13.3,
		"File:System:FileName": "temp-name.jpg",
		"File:System:Directory": "/tmp/private",
		"File:FileType": "JPEG",
		"File:MIMEType": "image/jpeg",
		"File:ImageWidth": 4032,
		"File:ImageHeight": 3024,
		"File:BitsPerSample": 8,
		"File:ColorComponents": 3,
		"EXIF:IFD0:Make": "Apple",
		"EXIF:IFD0:Model": "iPhone 15 Pro",
		"EXIF:IFD0:Orientation": 6,
		"EXIF:IFD0:XResolution": 72,
		"EXIF:IFD0:YResolution": 72,
		"EXIF:IFD0:ResolutionUnit": 2,
		"EXIF:IFD0:Software": "17.1",
		"EXIF:ExifIFD:ExposureTime": 0.008,
		"EXIF:ExifIFD:FNumber": 1.78,
		"EXIF:ExifIFD:ISO": 80,
		"EXIF:ExifIFD:ExposureProgram": 2,
		"EXIF:ExifIFD:ExposureCompensation": -0.3,
		"EXIF:ExifIFD:MeteringMode": 5,
		"EXIF:ExifIFD:Flash": 16,
		"EXIF:ExifIFD:WhiteBalance": 0,
		"EXIF:ExifIFD:FocalLength": 6.765,
		"EXIF:ExifIFD:FocalLengthIn35mmFormat": 24,
		"EXIF:ExifIFD:LensModel": "iPhone 15 Pro back triple camera",
		"EXIF:ExifIFD:LensMake": "Apple",
		"EXIF:ExifIFD:LensInfo": [2.22, 9, 1.78, 2.8],
		"EXIF:ExifIFD:DateTimeOriginal": "2026:12:20 14:23:11",
		"EXIF:ExifIFD:OffsetTimeOriginal": "+01:00",
		"EXIF:ExifIFD:ColorSpace": 1,
		"EXIF:GPS:GPSLatitude": 47.4979,
		"EXIF:GPS:GPSLatitudeRef": "N",
		"EXIF:GPS:GPSLongitude": 19.0402,
		"EXIF:GPS:GPSLongitudeRef": "E",
		"EXIF:GPS:GPSAltitude": 132.4,
		"EXIF:GPS:GPSImgDirection": 245.5,
		"EXIF:GPS:GPSSpeed": 3.2,
		"EXIF:GPS:GPSSpeedRef": "K",
		"EXIF:GPS:GPSHPositioningError": 4.5,
		"EXIF:IFD1:ThumbnailImage": "(Binary data 6788 bytes, use -b option to extract)",
		"XMP:XMP-dc:Title": "Sunset",
		"XMP:XMP-dc:Description": "A nice photo",
		"XMP:XMP-dc:Creator": ["Alice", "Bob"],
		"XMP:XMP-dc:Subject": ["sunset", "travel", "sunset"],
		"XMP:XMP-dc:Rights": "Copyright Alice",
		"XMP:XMP-xmp:Rating": 5,
		"XMP:XMP-photoshop:City": "Budapest",
		"XMP:XMP-photoshop:Country": "Hungary",
		"IPTC:Caption-Abstract": "IPT C caption",
		"ICC_Profile:ProfileDescription": "Display P3",
		"ICC_Profile:ProfileVersion": "4.0.0",
		"ICC_Profile:ColorSpaceData": "RGB "
	}]`
	summary, err := parseExifToolJSON([]byte(raw), 100, 500)
	if err != nil {
		t.Fatalf("parseExifToolJSON: %v", err)
	}
	if summary.Format != "JPEG" || summary.MIME != "image/jpeg" {
		t.Fatalf("format/mime = %q/%q", summary.Format, summary.MIME)
	}
	if _, ok := summary.Tags["File"]["System:FileName"]; ok {
		t.Fatal("temporary file name leaked into tags")
	}
	if _, ok := summary.Tags["EXIF"]["IFD1:ThumbnailImage"]; ok {
		t.Fatal("thumbnail binary tag was not stripped")
	}
	if _, ok := summary.Tags["ExifTool"]; ok {
		t.Fatal("ExifTool version group should be skipped")
	}

	doc := &Document{SchemaVersion: SchemaVersion, Kind: KindImage, Common: CommonInfo{Format: summary.Format}, Tags: summary.Tags}
	info := buildImageInfo(doc, summary.Tags, nil)
	if info.Width != 4032 || info.Height != 3024 || info.AspectRatio != "4:3" {
		t.Fatalf("unexpected dimensions: %+v", info)
	}
	if info.OrientationValue != 6 || info.Orientation != "Rotate 90 CW" {
		t.Fatalf("orientation = %d %q", info.OrientationValue, info.Orientation)
	}
	if info.ColorSpace != "sRGB" || info.BitDepth != 8 || info.Channels != 3 || info.HasAlpha == nil || *info.HasAlpha {
		t.Fatalf("unexpected color info: %+v", info)
	}
	if info.DPIX != 72 || info.DPIY != 72 || info.PrintWidthInch < 55 || info.PrintWidthInch > 57 {
		t.Fatalf("unexpected dpi/print size: %+v", info)
	}
	if info.Camera == nil || info.Camera.Make != "Apple" || info.Camera.Model != "iPhone 15 Pro" {
		t.Fatalf("camera = %+v", info.Camera)
	}
	if info.Lens == nil || info.Lens.Model == "" || info.Lens.MaxAperture != 1.78 || info.Lens.MinFocalLengthMM != 2.22 {
		t.Fatalf("lens = %+v", info.Lens)
	}
	if info.Exposure == nil || info.Exposure.ISO != 80 || info.Exposure.FNumber != 1.78 || info.Exposure.ExposureTime != "1/125" {
		t.Fatalf("exposure = %+v", info.Exposure)
	}
	if info.Exposure.FocalLengthMM != 6.77 || info.Exposure.FocalLength35mmMM != 24 {
		t.Fatalf("focal length = %+v", info.Exposure)
	}
	if info.Dates == nil || info.Dates.CapturedAt != "2026-12-20T14:23:11+01:00" {
		t.Fatalf("dates = %+v", info.Dates)
	}
	if info.GPS == nil || info.GPS.Latitude == nil || *info.GPS.Latitude != 47.4979 ||
		info.GPS.Longitude == nil || *info.GPS.Longitude != 19.0402 ||
		info.GPS.AltitudeM == nil || *info.GPS.AltitudeM != 132.4 {
		t.Fatalf("gps = %+v", info.GPS)
	}
	if info.Location == nil || info.Location.City != "Budapest" || info.Location.Country != "Hungary" {
		t.Fatalf("location = %+v", info.Location)
	}
	if info.Description == nil || info.Description.Title != "Sunset" || info.Description.Creator != "Alice, Bob" ||
		len(info.Description.Keywords) != 2 || info.Description.Keywords[0] != "sunset" {
		t.Fatalf("description = %+v", info.Description)
	}
	if info.ICCProfile == nil || info.ICCProfile.Description != "Display P3" || info.ICCProfile.Version != "4.0.0" {
		t.Fatalf("icc = %+v", info.ICCProfile)
	}
}

func TestGPSWestAndSouthSigns(t *testing.T) {
	tags := map[string]map[string]any{
		"EXIF": {
			"GPS:GPSLatitude":     32.7,
			"GPS:GPSLatitudeRef":  "S",
			"GPS:GPSLongitude":    115.8,
			"GPS:GPSLongitudeRef": "W",
			"GPS:GPSAltitude":     12.0,
			"GPS:GPSAltitudeRef":  1,
		},
	}
	gps := buildGPSInfo(tags)
	if gps == nil || gps.Latitude == nil || *gps.Latitude != -32.7 || gps.Longitude == nil || *gps.Longitude != -115.8 {
		t.Fatalf("gps signs wrong: %+v", gps)
	}
	if gps.AltitudeM == nil || *gps.AltitudeM != -12 {
		t.Fatalf("altitude sign wrong: %+v", gps.AltitudeM)
	}
}

func TestSanitizeLimitsAndBinaryValues(t *testing.T) {
	big := strings.Repeat("QUJDRA==", 2000)
	raw, _ := json.Marshal([]map[string]any{{
		"EXIF:IFD0:ImageDescription": strings.Repeat("d", 600),
		"EXIF:IFD0:Make":             "Canon",
		"EXIF:IFD0:Model":            "EOS",
		"EXIF:IFD1:ThumbnailImage":   big,
		"File:FileType":              "JPEG",
		"XMP:XMP-dc:Description":     big,
		"XMP:XMP-dc:Title":           strings.Repeat("x", 600),
	}})
	summary, err := parseExifToolJSON(raw, 3, 500)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if summary.TagCount > 3 || !summary.Truncated {
		t.Fatalf("tag limit not enforced: count=%d truncated=%v", summary.TagCount, summary.Truncated)
	}
	if _, ok := summary.Tags["EXIF"]["IFD1:ThumbnailImage"]; ok {
		t.Fatal("binary thumbnail tag should be stripped")
	}
	for _, group := range summary.Tags {
		for _, value := range group {
			if s, ok := value.(string); ok && len(s) > 520 {
				t.Fatalf("value was not bounded: len=%d", len(s))
			}
		}
	}
	if !summary.ValueCut {
		t.Fatal("expected value truncation marker")
	}
}

func TestEncodeDocumentTrimsRawTags(t *testing.T) {
	doc := &Document{
		SchemaVersion: SchemaVersion,
		Kind:          KindImage,
		Common:        CommonInfo{Format: "JPEG"},
		Tags: map[string]map[string]any{
			"EXIF": {"IFD0:Make": "Canon", "IFD0:Model": "EOS", "ExifIFD:ISO": 100},
			"XMP":  {"XMP-dc:Title": strings.Repeat("a", 2000)},
		},
	}
	data, err := encodeDocument(doc, 600)
	if err != nil {
		t.Fatalf("encodeDocument: %v", err)
	}
	if len(data) > 600 {
		t.Fatalf("encoded document exceeds budget: %d", len(data))
	}
	var decoded Document
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	found := false
	for _, note := range decoded.Notes {
		if strings.Contains(note, "storage limit") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected trim note, got %v", decoded.Notes)
	}
}

func TestFFprobeParsingVideoAndAudio(t *testing.T) {
	videoJSON := `{
		"format": {
			"format_name": "mov,mp4,m4a,3gp,3g2,mj2",
			"format_long_name": "QuickTime / MOV",
			"duration": "12.5",
			"size": "1234567",
			"bit_rate": "790000",
			"tags": {"title": "My Video", "artist": "Camera Person", "creation_time": "2026-01-02T03:04:05.000000Z"}
		},
		"streams": [
			{
				"index": 0, "codec_name": "hevc", "codec_long_name": "H.265 / HEVC", "profile": "Main 10",
				"codec_type": "video", "width": 3840, "height": 2160, "pix_fmt": "yuv420p10le",
				"r_frame_rate": "30000/1001", "avg_frame_rate": "30000/1001", "nb_frames": "375",
				"duration": "12.5", "bit_rate": "750000", "color_transfer": "smpte2084",
				"color_primaries": "bt2020", "color_space": "bt2020nc",
				"side_data_list": [
					{"side_data_type": "Display Matrix", "rotation": -90},
					{"side_data_type": "Mastering display metadata", "red_x": "13250/10000", "max_luminance": "10000000/10000"},
					{"side_data_type": "Content light level metadata", "max_content": 1000, "max_average": 400}
				],
				"disposition": {"default": 1},
				"tags": {"language": "eng", "title": "Main"}
			},
			{
				"index": 1, "codec_name": "aac", "codec_long_name": "AAC", "profile": "LC",
				"codec_type": "audio", "sample_rate": "48000", "channels": 2, "channel_layout": "stereo",
				"sample_fmt": "fltp", "bit_rate": "128000", "duration": "12.5",
				"disposition": {"default": 1}, "tags": {"language": "eng"}
			},
			{
				"index": 2, "codec_name": "mov_text", "codec_type": "subtitle", "tags": {"language": "deu"}
			}
		],
		"chapters": [
			{"index": 0, "start_time": "0.0", "end_time": "5.5", "tags": {"title": "Intro"}}
		]
	}`
	out, err := parseFFprobeJSON([]byte(videoJSON))
	if err != nil {
		t.Fatalf("parseFFprobeJSON: %v", err)
	}
	video := buildVideoInfo(out, 0)
	if video == nil {
		t.Fatal("expected video info")
	}
	if video.FormatLongName != "QuickTime / MOV" || video.DurationSeconds != 12.5 || video.BitRate != 790000 {
		t.Fatalf("format info wrong: %+v", video)
	}
	if video.ContainerTags == nil || video.ContainerTags.Title != "My Video" || video.ContainerTags.Artist != "Camera Person" {
		t.Fatalf("container tags wrong: %+v", video.ContainerTags)
	}
	if len(video.Streams) != 1 {
		t.Fatalf("expected 1 video stream, got %d", len(video.Streams))
	}
	stream := video.Streams[0]
	if stream.Width != 3840 || stream.Height != 2160 || stream.FrameCount != 375 || stream.FrameRate != "30000/1001" {
		t.Fatalf("video stream wrong: %+v", stream)
	}
	if stream.Rotation != 270 || stream.HDRFormat != "HDR10 / PQ" || stream.MaxContentLight != 1000 || stream.MaxAverageLight != 400 {
		t.Fatalf("hdr/rotation wrong: %+v", stream)
	}
	if !strings.Contains(stream.MasteringDisplay, "max_luminance=10000000/10000") {
		t.Fatalf("mastering display = %q", stream.MasteringDisplay)
	}
	if len(video.AudioStreams) != 1 || video.AudioStreams[0].SampleRate != 48000 || video.AudioStreams[0].Channels != 2 {
		t.Fatalf("audio streams wrong: %+v", video.AudioStreams)
	}
	if len(video.SubtitleStreams) != 1 || video.SubtitleStreams[0].Language != "deu" {
		t.Fatalf("subtitle streams wrong: %+v", video.SubtitleStreams)
	}
	if len(video.Chapters) != 1 || video.Chapters[0].Title != "Intro" {
		t.Fatalf("chapters wrong: %+v", video.Chapters)
	}

	audioJSON := `{
		"format": {
			"format_name": "mp3", "format_long_name": "MP2/3 (MPEG audio layer 2/3)",
			"duration": "210.25", "bit_rate": "320000", "size": "8400000",
			"tags": {"title": "Song", "artist": "Band", "album": "Album", "genre": "Rock", "track": "3/12", "date": "2020"}
		},
		"streams": [
			{
				"index": 0, "codec_name": "mp3", "codec_type": "audio", "sample_rate": "44100",
				"channels": 2, "channel_layout": "stereo", "sample_fmt": "fltp", "bit_rate": "320000", "duration": "210.25"
			},
			{
				"index": 1, "codec_name": "mjpeg", "codec_type": "video", "width": 600, "height": 600,
				"disposition": {"attached_pic": 1}
			}
		]
	}`
	out, err = parseFFprobeJSON([]byte(audioJSON))
	if err != nil {
		t.Fatalf("parse audio: %v", err)
	}
	audio := buildAudioInfo(out, 0)
	if audio == nil || audio.Codec != "mp3" || audio.SampleRate != 44100 || audio.Channels != 2 || audio.BitDepth != 0 {
		t.Fatalf("audio info wrong: %+v", audio)
	}
	if audio.Tags == nil || audio.Tags.Title != "Song" || audio.Tags.Artist != "Band" || audio.Tags.Track != "3/12" {
		t.Fatalf("audio tags wrong: %+v", audio.Tags)
	}
	if audio.CoverArt == nil || audio.CoverArt.Format != "mjpeg" || audio.CoverArt.Width != 600 || audio.CoverArt.MIME != "image/jpeg" {
		t.Fatalf("cover art wrong: %+v", audio.CoverArt)
	}
}

func TestPDFParsers(t *testing.T) {
	infoOutput := strings.Join([]string{
		"Title:          Quarterly report",
		"Subject:        Finance",
		"Keywords:       q1, budget",
		"Author:         Alice",
		"Creator:        Writer",
		"Producer:       LibreOffice",
		"CreationDate:   Mon Jan  1 12:00:00 2024 UTC",
		"ModDate:        Tue Jan  2 12:00:00 2024 UTC",
		"Tagged:         yes",
		"UserProperties: no",
		"Suspects:       no",
		"Form:           AcroForm",
		"JavaScript:     no",
		"Pages:          2",
		"Encrypted:      yes (print:yes copy:no change:no addNotes:no)",
		"Page size:      595.276 x 841.89 pts (A4)",
		"Page rot:       90",
		"File size:      12345 bytes",
		"Optimized:      no",
		"PDF version:    1.7",
	}, "\n")
	values := parsePDFInfoOutput(infoOutput)
	if values["Title"] != "Quarterly report" || values["Pages"] != "2" || values["PDF version"] != "1.7" {
		t.Fatalf("pdfinfo parse wrong: %+v", values)
	}
	if parseIntLoose(values["Pages"]) != 2 || parseInt64Loose(values["File size"]) != 12345 {
		t.Fatal("numeric parse wrong")
	}
	width, height := parsePageSize(values["Page size"])
	if width != 595.28 || height != 841.89 {
		t.Fatalf("page size = %v x %v", width, height)
	}
	if !parseYesNo(values["Tagged"]) || parseYesNo(values["Optimized"]) {
		t.Fatal("yes/no parse wrong")
	}

	fontOutput := strings.Join([]string{
		"name                                 type              encoding         emb sub uni object ID",
		"------------------------------------ ----------------- ---------------- --- --- --- ---------",
		fmt.Sprintf("%-37s%-18s%-17s%-4s%-4s%-4s%s", "ABCDEF+Arial", "TrueType", "WinAnsi", "yes", "no", "no", "5  0"),
		fmt.Sprintf("%-37s%-18s%-17s%-4s%-4s%-4s%s", "Helvetica", "Type 1", "Standard", "no", "no", "no", "6  0"),
		"",
	}, "\n")
	fonts := parsePDFFontsOutput(fontOutput)
	if fonts.Total != 2 || fonts.Embedded != 1 || fonts.Subset != 0 || fonts.Unicode != 0 {
		t.Fatalf("font summary wrong: %+v", fonts)
	}
	if len(fonts.Fonts) != 2 || fonts.Fonts[0].Name != "ABCDEF+Arial" || !fonts.Fonts[0].Embedded || fonts.Fonts[1].Name != "Helvetica" {
		t.Fatalf("fonts wrong: %+v", fonts.Fonts)
	}

	imageOutput := strings.Join([]string{
		"page   num  type   width height color comp bpc  enc interp  object ID x-ppi y-ppi size ratio",
		"--------------------------------------------------------------------------------------------",
		"   1     0 image    800   600  rgb     3   8  jpeg   no        6  0    72    72  123K 1.5%",
		"   2     1 image    100   100  gray    1   8  png    no        8  0    72    72   12K 2.0%",
		"",
	}, "\n")
	if count := parsePDFImagesOutput(imageOutput); count != 2 {
		t.Fatalf("image count = %d", count)
	}
}

func writeTestZip(t *testing.T, path string, entries map[string]string) {
	t.Helper()
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	for name, content := range entries {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(entry, content); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestOfficeExtraction(t *testing.T) {
	dir := t.TempDir()
	docx := filepath.Join(dir, "report.docx")
	writeTestZip(t, docx, map[string]string{
		"docProps/core.xml": `<?xml version="1.0" encoding="UTF-8"?>
<cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties"
 xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:dcterms="http://purl.org/dc/terms/">
 <dc:title>Quarterly report</dc:title>
 <dc:subject>Finance</dc:subject>
 <dc:creator>Alice</dc:creator>
 <cp:keywords>q1, budget</cp:keywords>
 <dc:description>Report description</dc:description>
 <cp:lastModifiedBy>Bob</cp:lastModifiedBy>
 <cp:revision>4</cp:revision>
 <cp:category>Reports</cp:category>
 <dcterms:created>2026-01-01T10:00:00Z</dcterms:created>
 <dcterms:modified>2026-01-02T11:00:00Z</dcterms:modified>
 <cp:lastPrinted>2026-01-03T12:00:00Z</cp:lastPrinted>
</cp:coreProperties>`,
		"docProps/app.xml": `<?xml version="1.0" encoding="UTF-8"?>
<Properties xmlns="http://schemas.openxmlformats.org/officeDocument/2006/extended-properties">
 <Application>Microsoft Office Word</Application>
 <AppVersion>16.0000</AppVersion>
 <Company>Acme</Company>
 <Manager>Carol</Manager>
 <Template>Normal.dotm</Template>
 <TotalTime>42</TotalTime>
 <Pages>3</Pages>
 <Words>420</Words>
 <Characters>2400</Characters>
 <CharactersWithSpaces>2800</CharactersWithSpaces>
 <Lines>20</Lines>
 <Paragraphs>4</Paragraphs>
</Properties>`,
		"docProps/custom.xml": `<?xml version="1.0" encoding="UTF-8"?>
<Properties xmlns="http://schemas.openxmlformats.org/officeDocument/2006/custom-properties"
 xmlns:vt="http://schemas.openxmlformats.org/officeDocument/2006/docPropsVTypes">
 <property fmtid="{D5CDD505-2E9C-101B-9397-08002B2CF9AE}" pid="2" name="Department"><vt:lpwstr>Engineering</vt:lpwstr></property>
 <property fmtid="{D5CDD505-2E9C-101B-9397-08002B2CF9AE}" pid="3" name="Reviewed"><vt:bool>true</vt:bool></property>
</Properties>`,
	})
	info, notes := extractOOXML(docx, "docx")
	if len(notes) != 0 {
		t.Fatalf("unexpected notes: %v", notes)
	}
	if info.Format != "docx" || info.Title != "Quarterly report" || info.Creator != "Alice" ||
		info.LastModifiedBy != "Bob" || info.Category != "Reports" {
		t.Fatalf("core props wrong: %+v", info)
	}
	if info.CreatedAt != "2026-01-01T10:00:00Z" || info.ModifiedAt != "2026-01-02T11:00:00Z" || info.LastPrintedAt != "2026-01-03T12:00:00Z" {
		t.Fatalf("dates wrong: %+v", info)
	}
	if info.Application != "Microsoft Office Word" || info.Company != "Acme" || info.Manager != "Carol" ||
		info.TotalTimeMinutes != 42 || info.Pages != 3 || info.Words != 420 || info.Paragraphs != 4 {
		t.Fatalf("app props wrong: %+v", info)
	}
	if info.Custom["Department"] != "Engineering" || info.Custom["Reviewed"] != "true" {
		t.Fatalf("custom props wrong: %+v", info.Custom)
	}

	winDocx := filepath.Join(dir, "windows.docx")
	writeTestZip(t, winDocx, map[string]string{
		"docProps\\core.xml": `<cp:coreProperties xmlns:cp="x" xmlns:dc="y"><dc:title>Windows archive</dc:title></cp:coreProperties>`,
	})
	winInfo, _ := extractOOXML(winDocx, "docx")
	if winInfo.Title != "Windows archive" {
		t.Fatalf("backslash zip entry not read: %+v", winInfo)
	}

	xlsx := filepath.Join(dir, "sheet.xlsx")
	writeTestZip(t, xlsx, map[string]string{
		"docProps/app.xml": `<Properties><Application>Microsoft Excel</Application><Slides>0</Slides></Properties>`,
		"xl/workbook.xml":  `<workbook xmlns:r="x"><sheets><sheet name="Summary" sheetId="1"/><sheet name="Data" sheetId="2"/></sheets></workbook>`,
	})
	info, _ = extractOOXML(xlsx, "xlsx")
	if len(info.Worksheets) != 2 || info.Worksheets[0] != "Summary" || info.Worksheets[1] != "Data" {
		t.Fatalf("worksheets wrong: %+v", info.Worksheets)
	}

	pptx := filepath.Join(dir, "slides.pptx")
	writeTestZip(t, pptx, map[string]string{
		"ppt/slides/slide1.xml":            "<p:sld/>",
		"ppt/slides/slide2.xml":            "<p:sld/>",
		"ppt/slides/_rels/slide2.xml.rels": "<Relationships/>",
	})
	info, _ = extractOOXML(pptx, "pptx")
	if info.Slides != 2 {
		t.Fatalf("slides count = %d", info.Slides)
	}

	ods := filepath.Join(dir, "sheet.ods")
	writeTestZip(t, ods, map[string]string{
		"meta.xml": `<?xml version="1.0" encoding="UTF-8"?>
<office:document-meta xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0"
 xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:meta="urn:oasis:names:tc:opendocument:xmlns:meta:1.0"
 xmlns:xlink="http://www.w3.org/1999/xlink">
 <office:meta>
  <dc:title>Budget</dc:title>
  <dc:creator>Alice</dc:creator>
  <dc:description>Yearly budget</dc:description>
  <meta:initial-creator>Original Author</meta:initial-creator>
  <meta:creation-date>2026-02-01T09:00:00</meta:creation-date>
  <dc:date>2026-02-02T10:00:00</dc:date>
  <meta:generator>LibreOffice/7.6</meta:generator>
  <meta:editing-cycles>3</meta:editing-cycles>
  <meta:keyword>budget</meta:keyword>
  <meta:keyword>2026</meta:keyword>
  <meta:document-statistic meta:page-count="2" meta:table-count="1" meta:image-count="4" meta:object-count="0" meta:paragraph-count="10" meta:word-count="99" meta:character-count="500"/>
  <meta:user-defined meta:name="Project">Alpha</meta:user-defined>
 </office:meta>
</office:document-meta>`,
	})
	info, notes = extractODF(ods, "ods")
	if len(notes) != 0 {
		t.Fatalf("unexpected ODF notes: %v", notes)
	}
	if info.Title != "Budget" || info.Creator != "Alice" || info.Description != "Yearly budget" ||
		info.Application != "LibreOffice/7.6" || info.Revision != "3" || info.Keywords != "budget, 2026" {
		t.Fatalf("ODF metadata wrong: %+v", info)
	}
	if info.Tables != 1 || info.Images != 4 || info.Pages != 2 || info.Words != 99 || info.Custom["Project"] != "Alpha" {
		t.Fatalf("ODF stats/custom wrong: %+v", info)
	}
}

func TestTextAndSVGExtraction(t *testing.T) {
	dir := t.TempDir()
	extractor := NewExtractor(Config{}, nil)

	jsonPath := filepath.Join(dir, "data.json")
	data := append([]byte{0xEF, 0xBB, 0xBF}, []byte("{\n  \"name\": \"folio\",\n  \"items\": [1,2,3]\n}\n")...)
	if err := os.WriteFile(jsonPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	info, _, err := readTextSample(jsonPath, "data.json", "application/json")
	if err != nil {
		t.Fatal(err)
	}
	if info.Encoding != "UTF-8 with BOM" || !info.HasBOM || info.LineCount != 4 || info.CharacterCount == 0 || info.WordCount == 0 {
		t.Fatalf("text stats wrong: %+v", info)
	}
	if info.JSON == nil || !info.JSON.Valid || info.JSON.RootType != "object" || info.JSON.TopLevelKeys != 2 {
		t.Fatalf("json stats wrong: %+v", info.JSON)
	}

	csvPath := filepath.Join(dir, "people.csv")
	if err := os.WriteFile(csvPath, []byte("name,age\nAlice,30\nBob,25\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	info, _, err = readTextSample(csvPath, "people.csv", "text/csv")
	if err != nil {
		t.Fatal(err)
	}
	if info.Delimited == nil || info.Delimited.RowCount != 3 || info.Delimited.ColumnCount != 2 ||
		len(info.Delimited.Header) != 2 || info.Delimited.Header[0] != "name" {
		t.Fatalf("csv stats wrong: %+v", info.Delimited)
	}

	badJSON := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(badJSON, []byte("{oops"), 0o600); err != nil {
		t.Fatal(err)
	}
	info, _, err = readTextSample(badJSON, "bad.json", "application/json")
	if err != nil {
		t.Fatal(err)
	}
	if info.JSON == nil || info.JSON.Valid {
		t.Fatalf("expected invalid JSON: %+v", info.JSON)
	}

	svgPath := filepath.Join(dir, "logo.svg")
	svg := `<svg xmlns="http://www.w3.org/2000/svg" width="120" height="80" viewBox="0 0 120 80"><title>Logo</title><desc>Brand mark</desc><script>alert(1)</script><rect width="10" height="10"/></svg>`
	if err := os.WriteFile(svgPath, []byte(svg), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err = extractor.extractText(svgPath, "logo.svg", "image/svg+xml")
	if err != nil {
		t.Fatal(err)
	}
	if info.SVG == nil || info.SVG.Width != "120" || info.SVG.Height != "80" || info.SVG.ViewBox != "0 0 120 80" ||
		info.SVG.Title != "Logo" || info.SVG.Description != "Brand mark" || !info.SVG.HasScript || info.SVG.ElementCount != 5 {
		t.Fatalf("svg info wrong: %+v", info.SVG)
	}

	utf16Path := filepath.Join(dir, "utf16.txt")
	utf16Bytes := []byte{0xFF, 0xFE, 'H', 0, 'i', 0, '\n', 0, '!', 0}
	if err := os.WriteFile(utf16Path, utf16Bytes, 0o600); err != nil {
		t.Fatal(err)
	}
	info, _, err = readTextSample(utf16Path, "utf16.txt", "text/plain")
	if err != nil {
		t.Fatal(err)
	}
	if info.Encoding != "UTF-16 LE with BOM" || info.LineCount != 2 || info.WordCount != 2 {
		t.Fatalf("utf-16 stats wrong: %+v", info)
	}
}

func TestImageHeaderPNGAndExtractFallback(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "pixel.png")
	img := image.NewNRGBA(image.Rect(0, 0, 10, 20))
	img.Set(0, 0, color.NRGBA{R: 255, G: 0, B: 0, A: 128})
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, img); err != nil {
		t.Fatal(err)
	}
	_ = file.Close()
	header := inspectImageHeader(path)
	if header.Width != 10 || header.Height != 20 || header.BitDepth != 8 || header.Channels != 4 || header.HasAlpha == nil || !*header.HasAlpha {
		t.Fatalf("png header wrong: %+v", header)
	}

	cfg := Config{ExifToolPath: filepath.Join(dir, "no-such-exiftool")}
	extractor := NewExtractor(cfg, nil)
	doc, status, errMsg, err := extractor.Extract(context.Background(), ExtractInput{Path: path, Name: "pixel.png", MimeType: "image/png", SizeBytes: 100})
	if err != nil {
		t.Fatalf("extract image: %v", err)
	}
	if status != StatusReady || errMsg != "" {
		t.Fatalf("status = %q err = %q", status, errMsg)
	}
	if doc.Image == nil || doc.Image.Width != 10 || doc.Image.Height != 20 || doc.Image.HasAlpha == nil || !*doc.Image.HasAlpha {
		t.Fatalf("image info fallback wrong: %+v", doc.Image)
	}
	if doc.Common.Format != "PNG" {
		t.Fatalf("format fallback = %q", doc.Common.Format)
	}
	foundNote := false
	for _, note := range doc.Notes {
		if strings.Contains(note, "ExifTool") {
			foundNote = true
		}
	}
	if !foundNote {
		t.Fatalf("expected missing exiftool note, got %v", doc.Notes)
	}

	unknownPath := filepath.Join(dir, "blob.unknown")
	if err := os.WriteFile(unknownPath, bytes.Repeat([]byte{0, 1, 2, 3}, 64), 0o600); err != nil {
		t.Fatal(err)
	}
	doc, status, errMsg, err = extractor.Extract(context.Background(), ExtractInput{Path: unknownPath, Name: "blob.unknown", MimeType: "application/octet-stream", SizeBytes: 256})
	if err != nil {
		t.Fatalf("extract unknown: %v", err)
	}
	if status != StatusUnsupported || errMsg == "" {
		t.Fatalf("unknown status = %q err = %q", status, errMsg)
	}
	if doc.Common.Format != "" {
		t.Fatalf("unknown format = %q", doc.Common.Format)
	}
}

func TestKindForAndMIMEMatch(t *testing.T) {
	cases := []struct {
		name string
		mime string
		want string
	}{
		{"photo.jpg", "image/jpeg", KindImage},
		{"raw.cr3", "application/octet-stream", KindImage},
		{"icon.svg", "image/svg+xml", KindSVG},
		{"clip.mov", "video/quicktime", KindVideo},
		{"song.flac", "audio/flac", KindAudio},
		{"doc.pdf", "application/pdf", KindPDF},
		{"report.docx", "application/vnd.openxmlformats-officedocument.wordprocessingml.document", KindDocument},
		{"sheet.xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", KindSpreadsheet},
		{"deck.pptx", "application/vnd.openxmlformats-officedocument.presentationml.presentation", KindPresentation},
		{"archive.7z", "application/x-7z-compressed", KindArchive},
		{"notes.md", "text/markdown", KindText},
		{"noext", "application/pdf", KindPDF},
		{"data.bin", "application/octet-stream", KindOther},
	}
	for _, tc := range cases {
		if got := KindFor(tc.name, tc.mime); got != tc.want {
			t.Errorf("KindFor(%q, %q) = %q, want %q", tc.name, tc.mime, got, tc.want)
		}
	}
	if match := mimeTypeMatchPointer("image/svg+xml", "", "text/xml; charset=utf-8", KindSVG); match == nil || !*match {
		t.Fatalf("svg should be compatible, got %v", match)
	}
	if match := mimeTypeMatchPointer("image/png", "application/pdf", "image/png", KindImage); match == nil || *match {
		t.Fatalf("mismatched mime should be false, got %v", match)
	}
	if match := mimeTypeMatchPointer("application/vnd.openxmlformats-officedocument.wordprocessingml.document", "application/zip", "application/zip", KindDocument); match == nil || !*match {
		t.Fatalf("office zip should be compatible, got %v", match)
	}
}

type fakeStorage struct {
	data []byte
	size int64
}

func (f *fakeStorage) Put(context.Context, string, io.Reader) error { return nil }
func (f *fakeStorage) Get(context.Context, string) ([]byte, error)  { return f.data, nil }
func (f *fakeStorage) OpenRange(context.Context, string, int64, int64) (io.ReadCloser, error) {
	if f.size > 0 {
		if int64(len(f.data)) > f.size {
			return io.NopCloser(bytes.NewReader(f.data[:f.size])), nil
		}
		return io.NopCloser(bytes.NewReader(f.data)), nil
	}
	return io.NopCloser(bytes.NewReader(f.data)), nil
}
func (f *fakeStorage) Copy(context.Context, string, string) error { return nil }
func (f *fakeStorage) Delete(context.Context, string) error       { return nil }
func (f *fakeStorage) ListObjects(context.Context, string) ([]storagepkg.ObjectItem, error) {
	return nil, nil
}
func (f *fakeStorage) MoveObject(context.Context, string, string) error { return nil }
func (f *fakeStorage) PresignPut(context.Context, string, string, string, int64) (string, map[string][]string, error) {
	return "", nil, nil
}
func (f *fakeStorage) PresignGet(context.Context, string, string, bool) (string, error) {
	return "", nil
}
func (f *fakeStorage) Head(context.Context, string) (*storagepkg.ObjectMeta, error) { return nil, nil }

func TestWorkerMaterializeChecksumAndLimit(t *testing.T) {
	dir := t.TempDir()
	storage := &fakeStorage{data: []byte("hello metadata")}
	worker := &Worker{
		service: &Service{storage: storage},
		cfg:     Config{MaxFileBytes: 100, TempDir: dir}.Normalized(),
	}
	source := fileSource(42, "photo.JPG", storage.data, "")
	path, size, sha, err := worker.materializeFile(context.Background(), source)
	if err != nil {
		t.Fatalf("materializeFile: %v", err)
	}
	defer func() { _ = os.Remove(path) }()
	if size != int64(len(storage.data)) || sha == "" || len(sha) != 64 {
		t.Fatalf("size=%d sha=%q", size, sha)
	}
	if filepath.Ext(path) != ".jpg" {
		t.Fatalf("temp file extension = %q", filepath.Ext(path))
	}
	source.Sha256 = strings.Repeat("a", 64)
	secondPath, _, sha, err := worker.materializeFile(context.Background(), source)
	if err != nil {
		t.Fatalf("materializeFile with existing sha: %v", err)
	}
	defer func() { _ = os.Remove(secondPath) }()
	if sha != "" {
		t.Fatalf("expected skipped hash, got %q", sha)
	}
	_ = os.Remove(path)
	_ = os.Remove(secondPath)

	worker.cfg.MaxFileBytes = 5
	_, _, _, err = worker.materializeFile(context.Background(), fileSource(42, "big.bin", []byte("0123456789"), ""))
	var tooLarge *fileTooLargeError
	if !errors.As(err, &tooLarge) {
		t.Fatalf("expected fileTooLargeError, got %v", err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("temp files leaked: %v", entries)
	}
}

func fileSource(nodeID int64, name string, data []byte, sha string) dbfiles.GetFileMetadataSourceRow {
	return dbfiles.GetFileMetadataSourceRow{
		NodeID: nodeID, OwnerID: 1, VersionID: 2, Name: name, S3Key: "blobs/1/2",
		MimeType: "application/octet-stream", SizeBytes: int64(len(data)), Sha256: sha,
	}
}

func TestHelpers(t *testing.T) {
	if got := normalizeExifDate("2026:12:20 14:23:11", "-05:00"); got != "2026-12-20T14:23:11-05:00" {
		t.Fatalf("date = %q", got)
	}
	if got := formatExposureTime(0.5); got != "1/2" {
		t.Fatalf("exposure = %q", got)
	}
	if got := formatExposureTime(2.5); got != "2.5" {
		t.Fatalf("exposure = %q", got)
	}
	if got := aspectRatio(1920, 1080); got != "16:9" {
		t.Fatalf("aspect = %q", got)
	}
	if got := formatOrientation(8); got != "Rotate 270 CW" {
		t.Fatalf("orientation = %q", got)
	}
	if got := formatFlash(16); got != "Off, did not fire" {
		t.Fatalf("flash = %q", got)
	}
	if got := formatCompression(32773); got != "PackBits" {
		t.Fatalf("compression = %q", got)
	}
	if got := truncateError(strings.Repeat("x", 1000)); len(got) > maxWorkerErrorLength {
		t.Fatalf("truncateError too long: %d", len(got))
	}
	if got := toolNote("ExifTool", errToolUnavailable); !strings.Contains(got, "not available") {
		t.Fatalf("toolNote = %q", got)
	}
}
