package metadata

import (
	"bufio"
	"encoding/binary"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"strconv"
	"strings"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

type imageHeader struct {
	Width     int
	Height    int
	BitDepth  int
	Channels  int
	HasAlpha  *bool
	FromImage bool
}

func inspectImageHeader(path string) *imageHeader {
	header := &imageHeader{}
	if file, err := os.Open(path); err == nil {
		defer func() { _ = file.Close() }()
		if cfg, _, decodeErr := image.DecodeConfig(bufio.NewReader(file)); decodeErr == nil {
			header.Width = cfg.Width
			header.Height = cfg.Height
			header.FromImage = true
		}
	}
	// PNG header carries bit depth, color type, and alpha information even when
	// the image decoder isn't available.
	if file, err := os.Open(path); err == nil {
		defer func() { _ = file.Close() }()
		var sig [8]byte
		if _, err := io.ReadFull(file, sig[:]); err == nil && string(sig[:]) == "\x89PNG\r\n\x1a\n" {
			var ihdr [18]byte
			if _, err := io.ReadFull(file, ihdr[:]); err == nil && string(ihdr[4:8]) == "IHDR" {
				width := int(binary.BigEndian.Uint32(ihdr[8:12]))
				height := int(binary.BigEndian.Uint32(ihdr[12:16]))
				if width > 0 && height > 0 {
					header.Width = width
					header.Height = height
				}
				header.BitDepth = int(ihdr[16])
				switch ihdr[17] {
				case 0:
					header.Channels = 1
					alpha := false
					header.HasAlpha = &alpha
				case 2:
					header.Channels = 3
					alpha := false
					header.HasAlpha = &alpha
				case 3:
					header.Channels = 1
				case 4:
					header.Channels = 2
					alpha := true
					header.HasAlpha = &alpha
				case 6:
					header.Channels = 4
					alpha := true
					header.HasAlpha = &alpha
				}
			}
		}
	}
	return header
}

func buildImageInfo(doc *Document, tags map[string]map[string]any, header *imageHeader) *ImageInfo {
	info := &ImageInfo{}
	info.Format = lookupString(tags, "File", "FileType")
	if info.Format == "" && doc.Common.Format != "" {
		info.Format = doc.Common.Format
	}

	width, _ := lookupInt(tags, "File", "ImageWidth")
	height, _ := lookupInt(tags, "File", "ImageHeight")
	if width <= 0 {
		width, _ = lookupInt(tags, "EXIF", "ExifImageWidth", "PixelXDimension", "ImageWidth")
	}
	if height <= 0 {
		height, _ = lookupInt(tags, "EXIF", "ExifImageHeight", "PixelYDimension", "ImageHeight")
	}
	if width <= 0 && header != nil {
		width = header.Width
	}
	if height <= 0 && header != nil {
		height = header.Height
	}
	info.Width = width
	info.Height = height
	if width > 0 && height > 0 {
		info.Megapixels = round2(float64(width) * float64(height) / 1_000_000)
		info.AspectRatio = aspectRatio(width, height)
	}

	if orientation, ok := lookupInt(tags, "EXIF", "Orientation"); ok {
		info.Orientation = formatOrientation(orientation)
		info.OrientationValue = orientation
	}

	if colorSpace, ok := lookupTag(tags, "EXIF", "ColorSpace"); ok {
		info.ColorSpace = formatColorSpace(tags, colorSpace)
	}
	if info.ColorSpace == "" {
		info.ColorSpace = formatColorSpace(tags, nil)
	}

	if depth, ok := intFromTag(tags, "File", "BitsPerSample"); ok {
		info.BitDepth = depth
	} else if depth, ok := intFromTag(tags, "EXIF", "BitsPerSample"); ok {
		info.BitDepth = depth
	} else if depth, ok := intFromTag(tags, "PNG", "BitDepth"); ok {
		info.BitDepth = depth
	} else if header != nil && header.BitDepth > 0 {
		info.BitDepth = header.BitDepth
	}

	if channels, ok := intFromTag(tags, "File", "ColorComponents"); ok {
		info.Channels = channels
	} else if channels, ok := intFromTag(tags, "PNG", "ColorComponents", "Channels"); ok {
		info.Channels = channels
	} else if header != nil && header.Channels > 0 {
		info.Channels = header.Channels
	}

	alpha := false
	alphaKnown := false
	if header != nil && header.HasAlpha != nil {
		alpha = *header.HasAlpha
		alphaKnown = true
	}
	if !alphaKnown {
		if components, ok := intFromTag(tags, "File", "ColorComponents"); ok {
			switch components {
			case 2, 4:
				alpha = true
			default:
				alpha = false
			}
			alphaKnown = true
		}
	}
	if pngColorType, ok := lookupTag(tags, "PNG", "ColorType"); ok {
		if n, ok := valueInt(pngColorType); ok {
			switch n {
			case 4, 6:
				alpha = true
				alphaKnown = true
			case 0, 2, 3:
				alpha = false
				alphaKnown = true
			}
		} else if s := strings.ToLower(valueString(pngColorType)); s != "" {
			switch {
			case strings.Contains(s, "alpha") || strings.Contains(s, "rgba"):
				alpha = true
				alphaKnown = true
			case strings.Contains(s, "rgb") || strings.Contains(s, "gray") || strings.Contains(s, "palette"):
				alpha = false
				alphaKnown = true
			}
		}
	}
	if alphaKnown {
		info.HasAlpha = &alpha
	}

	// Resolution / DPI.
	resX, hasX := lookupFloat(tags, "EXIF", "XResolution")
	resY, hasY := lookupFloat(tags, "EXIF", "YResolution")
	if hasX && hasY && resX > 0 && resY > 0 {
		unit, unitOK := lookupInt(tags, "EXIF", "ResolutionUnit")
		if unitOK && unit == 3 {
			resX *= 2.54
			resY *= 2.54
		}
		info.DPIX = round2(resX)
		info.DPIY = round2(resY)
	} else if jx, ok := lookupFloat(tags, "JFIF", "XResolution"); ok {
		if jy, okY := lookupFloat(tags, "JFIF", "YResolution"); okY && jx > 0 && jy > 0 {
			unit, _ := lookupInt(tags, "JFIF", "ResolutionUnit")
			if unit == 2 {
				jx *= 2.54
				jy *= 2.54
			}
			info.DPIX = round2(jx)
			info.DPIY = round2(jy)
		}
	}
	if info.DPIX > 0 && info.DPIY > 0 && width > 0 && height > 0 {
		info.PrintWidthInch = round2(float64(width) / info.DPIX)
		info.PrintHeightInch = round2(float64(height) / info.DPIY)
	}

	if compression, ok := lookupTag(tags, "EXIF", "Compression"); ok {
		info.Compression = formatCompression(compression)
	} else if compression, ok := lookupTag(tags, "File", "Compression"); ok {
		info.Compression = formatCompression(compression)
	}

	if profile := buildICCProfile(tags); profile != nil {
		info.ICCProfile = profile
	}

	frameCount, _ := lookupInt(tags, "", "FrameCount")
	duration, _ := lookupFloat(tags, "", "Duration")
	loopCount, _ := lookupInt(tags, "", "AnimationIterations", "LoopCount")
	if frameCount > 1 || (duration > 0 && frameCount > 0) || loopCount > 0 {
		info.Animation = &AnimationInfo{
			FrameCount:      frameCount,
			DurationSeconds: round4(duration),
			LoopCount:       loopCount,
		}
	}

	if camera := buildCameraInfo(tags); camera != nil {
		info.Camera = camera
	}
	if lens := buildLensInfo(tags); lens != nil {
		info.Lens = lens
	}
	if exposure := buildExposureInfo(tags); exposure != nil {
		info.Exposure = exposure
	}
	if dates := buildCaptureDates(tags); dates != nil {
		info.Dates = dates
	}
	if gps := buildGPSInfo(tags); gps != nil {
		info.GPS = gps
	}
	if location := buildLocationInfo(tags); location != nil {
		info.Location = location
	}
	if description := buildDescriptiveInfo(tags); description != nil {
		info.Description = description
	}
	return info
}

func intFromTag(tags map[string]map[string]any, group string, names ...string) (int, bool) {
	value, ok := lookupTag(tags, group, names...)
	if !ok {
		return 0, false
	}
	if n, ok := valueInt(value); ok {
		return n, true
	}
	switch typed := value.(type) {
	case []any:
		if len(typed) > 0 {
			return valueInt(typed[0])
		}
	case string:
		fields := strings.Fields(typed)
		if len(fields) > 0 {
			return valueInt(fields[0])
		}
	}
	return 0, false
}

func buildICCProfile(tags map[string]map[string]any) *ICCProfileInfo {
	profile := &ICCProfileInfo{
		Description: lookupString(tags, "ICC_Profile", "ProfileDescription", "ProfileName", "DeviceModel", "Description"),
		Version:     lookupString(tags, "ICC_Profile", "ProfileVersion"),
		Class:       lookupString(tags, "ICC_Profile", "ProfileClass"),
		ColorSpace:  lookupString(tags, "ICC_Profile", "ColorSpaceData", "ColorSpace"),
	}
	if value, ok := lookupTag(tags, "ICC_Profile", "ProfileSize"); ok {
		if size, ok := valueInt64(value); ok {
			profile.SizeBytes = size
		}
	}
	if profile.Description == "" && profile.Version == "" && profile.Class == "" && profile.ColorSpace == "" && profile.SizeBytes == 0 {
		return nil
	}
	return profile
}

func buildCameraInfo(tags map[string]map[string]any) *CameraInfo {
	camera := &CameraInfo{
		Make:  cleanText(lookupString(tags, "EXIF", "Make"), 120),
		Model: cleanText(lookupString(tags, "EXIF", "Model", "CameraModelName"), 160),
		SerialNumber: cleanText(firstNonEmpty(
			lookupString(tags, "EXIF", "SerialNumber", "BodySerialNumber", "CameraSerialNumber"),
			lookupString(tags, "MakerNotes", "SerialNumber", "CameraSerialNumber"),
			lookupString(tags, "XMP", "SerialNumber", "BodySerialNumber"),
		), 120),
		OwnerName: cleanText(firstNonEmpty(
			lookupString(tags, "EXIF", "OwnerName", "CameraOwnerName"),
			lookupString(tags, "XMP", "OwnerName"),
		), 160),
		Software: cleanText(firstNonEmpty(
			lookupString(tags, "EXIF", "Software"),
			lookupString(tags, "XMP", "CreatorTool"),
		), 200),
		Firmware: cleanText(firstNonEmpty(
			lookupString(tags, "EXIF", "FirmwareVersion"),
			lookupString(tags, "MakerNotes", "FirmwareVersion", "Firmware"),
		), 120),
	}
	if camera.Make == "" && camera.Model == "" && camera.SerialNumber == "" && camera.OwnerName == "" && camera.Software == "" && camera.Firmware == "" {
		return nil
	}
	return camera
}

func buildLensInfo(tags map[string]map[string]any) *LensInfo {
	lens := &LensInfo{
		Make:         cleanText(lookupString(tags, "EXIF", "LensMake"), 120),
		Model:        cleanText(firstNonEmpty(lookupString(tags, "EXIF", "LensModel", "LensID"), lookupString(tags, "Composite", "LensID", "Lens")), 200),
		SerialNumber: cleanText(firstNonEmpty(lookupString(tags, "EXIF", "LensSerialNumber"), lookupString(tags, "MakerNotes", "LensSerialNumber")), 120),
	}
	if value, ok := lookupTag(tags, "EXIF", "LensInfo"); ok {
		var numbers []float64
		if list, ok := value.([]any); ok {
			for _, item := range list {
				if n, ok := valueFloat(item); ok {
					numbers = append(numbers, n)
				}
			}
		} else if raw := strings.TrimSpace(valueString(value)); raw != "" {
			lens.Specification = cleanText(raw, 120)
			for _, field := range strings.Fields(raw) {
				if n, ok := valueFloat(field); ok {
					numbers = append(numbers, n)
				}
			}
		}
		if len(numbers) >= 2 {
			lens.MinFocalLengthMM = round2(numbers[0])
			lens.MaxFocalLengthMM = round2(numbers[1])
			if lens.Specification == "" {
				parts := make([]string, 0, len(numbers))
				for _, n := range numbers {
					parts = append(parts, strings.TrimRight(strings.TrimRight(formatFloat(n), "0"), "."))
				}
				lens.Specification = strings.Join(parts, " ")
			}
		}
		if len(numbers) >= 4 {
			a, b := numbers[2], numbers[3]
			switch {
			case a > 0 && b > 0:
				lens.MaxAperture = round2(minFloat(a, b))
			case a > 0:
				lens.MaxAperture = round2(a)
			case b > 0:
				lens.MaxAperture = round2(b)
			}
		}
	}
	if lens.Make == "" && lens.Model == "" && lens.SerialNumber == "" && lens.Specification == "" &&
		lens.MinFocalLengthMM == 0 && lens.MaxFocalLengthMM == 0 && lens.MaxAperture == 0 {
		return nil
	}
	return lens
}

func buildExposureInfo(tags map[string]map[string]any) *ExposureInfo {
	exposure := &ExposureInfo{}
	if seconds, ok := lookupFloat(tags, "EXIF", "ExposureTime"); ok && seconds > 0 {
		exposure.ExposureTimeSeconds = round4(seconds)
		exposure.ExposureTime = formatExposureTime(seconds)
	} else if seconds, ok := lookupFloat(tags, "Composite", "ShutterSpeed"); ok && seconds > 0 {
		exposure.ExposureTimeSeconds = round4(seconds)
		exposure.ExposureTime = formatExposureTime(seconds)
	}
	if fnumber, ok := lookupFloat(tags, "EXIF", "FNumber"); ok && fnumber > 0 {
		exposure.FNumber = round2(fnumber)
	} else if fnumber, ok := lookupFloat(tags, "Composite", "Aperture"); ok && fnumber > 0 {
		exposure.FNumber = round2(fnumber)
	}
	if iso, ok := intFromTag(tags, "EXIF", "ISO", "ISOSpeedRatings", "RecommendedExposureIndex"); ok && iso > 0 {
		exposure.ISO = iso
	}
	if value, ok := lookupTag(tags, "EXIF", "ExposureProgram"); ok {
		if n, ok := valueInt(value); ok {
			exposure.ExposureProgram = formatExposureProgram(n)
		} else {
			exposure.ExposureProgram = valueString(value)
		}
	}
	if value, ok := lookupTag(tags, "EXIF", "ExposureMode"); ok {
		if n, ok := valueInt(value); ok {
			exposure.ExposureMode = formatExposureMode(n)
		} else {
			exposure.ExposureMode = valueString(value)
		}
	}
	if bias, ok := lookupFloat(tags, "EXIF", "ExposureCompensation"); ok {
		exposure.ExposureBias = round2(bias)
	}
	if value, ok := lookupTag(tags, "EXIF", "MeteringMode"); ok {
		if n, ok := valueInt(value); ok {
			exposure.MeteringMode = formatMeteringMode(n)
		} else {
			exposure.MeteringMode = valueString(value)
		}
	}
	if value, ok := lookupTag(tags, "EXIF", "Flash"); ok {
		if n, ok := valueInt(value); ok {
			exposure.Flash = formatFlash(n)
		} else {
			exposure.Flash = valueString(value)
		}
	}
	if value, ok := lookupTag(tags, "EXIF", "WhiteBalance"); ok {
		if n, ok := valueInt(value); ok {
			exposure.WhiteBalance = formatWhiteBalance(n)
		} else {
			exposure.WhiteBalance = valueString(value)
		}
	}
	if value, ok := lookupTag(tags, "EXIF", "LightSource"); ok {
		if n, ok := valueInt(value); ok {
			exposure.LightSource = formatLightSource(n)
		} else {
			exposure.LightSource = valueString(value)
		}
	}
	if focus, ok := lookupTag(tags, "EXIF", "FocusMode"); ok {
		exposure.FocusMode = valueString(focus)
	}
	if distance, ok := lookupFloat(tags, "EXIF", "SubjectDistance", "FocusDistance"); ok {
		exposure.FocusDistanceM = round2(distance)
	}
	if zoom, ok := lookupFloat(tags, "EXIF", "DigitalZoomRatio"); ok && zoom > 0 {
		exposure.DigitalZoom = round2(zoom)
	}
	if focal, ok := lookupFloat(tags, "EXIF", "FocalLength"); ok && focal > 0 {
		exposure.FocalLengthMM = round2(focal)
	}
	if focal35, ok := lookupFloat(tags, "EXIF", "FocalLengthIn35mmFormat"); ok && focal35 > 0 {
		exposure.FocalLength35mmMM = round2(focal35)
	} else if focal35, ok := lookupFloat(tags, "Composite", "FocalLength35efl"); ok && focal35 > 0 {
		exposure.FocalLength35mmMM = round2(focal35)
	}
	if maxAperture, ok := lookupFloat(tags, "EXIF", "MaxApertureValue"); ok && maxAperture > 0 {
		exposure.MaxApertureValue = round2(maxAperture)
	}
	if exposure.ExposureTime == "" && exposure.FNumber == 0 && exposure.ISO == 0 &&
		exposure.ExposureProgram == "" && exposure.ExposureMode == "" && exposure.ExposureBias == 0 &&
		exposure.MeteringMode == "" && exposure.Flash == "" && exposure.WhiteBalance == "" &&
		exposure.LightSource == "" && exposure.FocusMode == "" && exposure.FocusDistanceM == 0 &&
		exposure.DigitalZoom == 0 && exposure.FocalLengthMM == 0 && exposure.FocalLength35mmMM == 0 &&
		exposure.MaxApertureValue == 0 {
		return nil
	}
	return exposure
}

func buildCaptureDates(tags map[string]map[string]any) *CaptureDates {
	offset := lookupString(tags, "EXIF", "OffsetTime")
	offsetOriginal := lookupString(tags, "EXIF", "OffsetTimeOriginal")
	offsetDigitized := lookupString(tags, "EXIF", "OffsetTimeDigitized")
	original := lookupString(tags, "EXIF", "DateTimeOriginal")
	created := lookupString(tags, "EXIF", "CreateDate", "DateTimeDigitized")
	modified := lookupString(tags, "EXIF", "ModifyDate", "DateTime")
	if original == "" {
		original = lookupString(tags, "XMP", "DateTimeOriginal", "DateCreated")
	}
	if created == "" {
		created = lookupString(tags, "XMP", "CreateDate")
	}
	if modified == "" {
		modified = lookupString(tags, "XMP", "ModifyDate")
	}
	if offset == "" && offsetOriginal == "" && offsetDigitized == "" && original == "" && created == "" && modified == "" {
		return nil
	}
	dates := &CaptureDates{
		OffsetTime:          offset,
		OffsetTimeOriginal:  offsetOriginal,
		OffsetTimeDigitized: offsetDigitized,
	}
	originalOffset := firstNonEmpty(offsetOriginal, offset)
	dates.CapturedAt = normalizeExifDate(original, originalOffset)
	dates.CreatedAt = normalizeExifDate(created, firstNonEmpty(offsetDigitized, offset))
	dates.ModifiedAt = normalizeExifDate(modified, offset)
	if offsetDigitized != "" {
		dates.DigitizedAt = normalizeExifDate(created, offsetDigitized)
	}
	return dates
}

func buildGPSInfo(tags map[string]map[string]any) *GPSInfo {
	gps := &GPSInfo{}
	if lat, ok := gpsCoordinate(tags, "GPSLatitude", "GPSLatitudeRef"); ok {
		gps.Latitude = floatPtr(lat)
	}
	if lon, ok := gpsCoordinate(tags, "GPSLongitude", "GPSLongitudeRef"); ok {
		gps.Longitude = floatPtr(lon)
	}
	if latitude, longitude := gps.Latitude, gps.Longitude; latitude == nil || longitude == nil {
		if value, ok := lookupFloat(tags, "Composite", "GPSLatitude"); ok {
			gps.Latitude = floatPtr(value)
		}
		if value, ok := lookupFloat(tags, "Composite", "GPSLongitude"); ok {
			gps.Longitude = floatPtr(value)
		}
	}
	if altitude, ok := lookupFloat(tags, "EXIF", "GPSAltitude"); ok {
		if ref, okRef := lookupInt(tags, "EXIF", "GPSAltitudeRef"); okRef && ref == 1 && altitude > 0 {
			altitude = -altitude
		}
		gps.AltitudeM = floatPtr(round2(altitude))
	} else if altitude, ok := lookupFloat(tags, "Composite", "GPSAltitude"); ok {
		gps.AltitudeM = floatPtr(round2(altitude))
	}
	if direction, ok := lookupFloat(tags, "EXIF", "GPSImgDirection", "GPSDestBearing"); ok {
		gps.Direction = floatPtr(round2(direction))
	}
	if speed, ok := lookupFloat(tags, "EXIF", "GPSSpeed"); ok {
		gps.Speed = floatPtr(round2(speed))
		gps.SpeedRef = lookupString(tags, "EXIF", "GPSSpeedRef")
	}
	if accuracy, ok := lookupFloat(tags, "EXIF", "GPSHPositioningError", "GPSPositioningError"); ok {
		gps.AccuracyM = floatPtr(round2(accuracy))
	}
	gps.Timestamp = lookupString(tags, "EXIF", "GPSDateTime")
	if gps.Timestamp == "" {
		date := lookupString(tags, "EXIF", "GPSDateStamp")
		clock := lookupString(tags, "EXIF", "GPSTimeStamp")
		if date != "" || clock != "" {
			gps.Timestamp = strings.TrimSpace(date + " " + clock)
		}
	}
	gps.MapDatum = lookupString(tags, "EXIF", "GPSMapDatum")
	if gps.Latitude == nil && gps.Longitude == nil && gps.AltitudeM == nil && gps.Direction == nil &&
		gps.Speed == nil && gps.AccuracyM == nil && gps.Timestamp == "" && gps.MapDatum == "" {
		return nil
	}
	return gps
}

func gpsCoordinate(tags map[string]map[string]any, valueName, refName string) (float64, bool) {
	value, ok := lookupFloat(tags, "EXIF", valueName)
	if !ok {
		value, ok = lookupFloat(tags, "XMP", valueName)
	}
	if !ok {
		return 0, false
	}
	ref := strings.ToUpper(strings.TrimSpace(firstNonEmpty(lookupString(tags, "EXIF", refName), lookupString(tags, "XMP", refName))))
	if (ref == "S" || ref == "W") && value > 0 {
		value = -value
	}
	return value, true
}

func buildLocationInfo(tags map[string]map[string]any) *LocationInfo {
	location := &LocationInfo{
		City:        cleanText(firstNonEmpty(lookupString(tags, "IPTC", "City"), lookupString(tags, "XMP", "City")), 160),
		State:       cleanText(firstNonEmpty(lookupString(tags, "IPTC", "Province-State", "State"), lookupString(tags, "XMP", "State", "ProvinceState")), 160),
		Country:     cleanText(firstNonEmpty(lookupString(tags, "IPTC", "Country-PrimaryLocationName", "Country"), lookupString(tags, "XMP", "Country")), 160),
		CountryCode: cleanText(firstNonEmpty(lookupString(tags, "IPTC", "Country-PrimaryLocationCode", "CountryCode"), lookupString(tags, "XMP", "CountryCode", "ISO3166CountryCode")), 16),
		Sublocation: cleanText(firstNonEmpty(lookupString(tags, "IPTC", "Sub-location", "Sublocation"), lookupString(tags, "XMP", "Sublocation", "Location")), 200),
		Location:    cleanText(firstNonEmpty(lookupString(tags, "XMP", "Location"), lookupString(tags, "IPTC", "Location")), 200),
	}
	if location.City == "" && location.State == "" && location.Country == "" && location.CountryCode == "" && location.Sublocation == "" && location.Location == "" {
		return nil
	}
	return location
}

func buildDescriptiveInfo(tags map[string]map[string]any) *DescriptiveInfo {
	description := &DescriptiveInfo{
		Title:        cleanText(firstNonEmpty(lookupString(tags, "XMP", "Title"), lookupString(tags, "IPTC", "ObjectName", "Title")), 300),
		Headline:     cleanText(firstNonEmpty(lookupString(tags, "XMP", "Headline"), lookupString(tags, "IPTC", "Headline")), 300),
		Description:  cleanText(firstNonEmpty(lookupString(tags, "XMP", "Description"), lookupString(tags, "EXIF", "ImageDescription")), 2000),
		Caption:      cleanText(firstNonEmpty(lookupString(tags, "IPTC", "Caption-Abstract"), lookupString(tags, "XMP", "Caption")), 2000),
		Creator:      cleanText(firstNonEmpty(lookupString(tags, "XMP", "Creator"), lookupString(tags, "IPTC", "By-line", "Creator"), lookupString(tags, "EXIF", "Artist")), 300),
		Credit:       cleanText(firstNonEmpty(lookupString(tags, "XMP", "Credit"), lookupString(tags, "IPTC", "Credit")), 300),
		Source:       cleanText(firstNonEmpty(lookupString(tags, "XMP", "Source"), lookupString(tags, "IPTC", "Source")), 300),
		Copyright:    cleanText(firstNonEmpty(lookupString(tags, "XMP", "Rights", "Copyright"), lookupString(tags, "IPTC", "CopyrightNotice"), lookupString(tags, "EXIF", "Copyright")), 500),
		UsageTerms:   cleanText(lookupString(tags, "XMP", "UsageTerms"), 500),
		Label:        cleanText(lookupString(tags, "XMP", "Label"), 120),
		Instructions: cleanText(firstNonEmpty(lookupString(tags, "XMP", "Instructions"), lookupString(tags, "IPTC", "SpecialInstructions")), 1000),
		JobID:        cleanText(firstNonEmpty(lookupString(tags, "XMP", "JobID", "JobIdentifier"), lookupString(tags, "IPTC", "TransmissionReference")), 160),
		DocumentID:   cleanText(lookupString(tags, "XMP", "DocumentID"), 160),
	}
	if keywords, ok := lookupTag(tags, "XMP", "Subject", "Keywords"); ok {
		description.Keywords = cleanKeywords(valueStrings(keywords))
	}
	if len(description.Keywords) == 0 {
		if keywords, ok := lookupTag(tags, "IPTC", "Keywords"); ok {
			description.Keywords = cleanKeywords(valueStrings(keywords))
		}
	}
	if rating, ok := lookupFloat(tags, "XMP", "Rating", "RatingPercent"); ok && rating > 0 {
		description.Rating = floatPtr(rating)
	}
	if description.Title == "" && description.Headline == "" && description.Description == "" && description.Caption == "" &&
		len(description.Keywords) == 0 && description.Creator == "" && description.Credit == "" && description.Source == "" &&
		description.Copyright == "" && description.UsageTerms == "" && description.Rating == nil && description.Label == "" &&
		description.Instructions == "" && description.JobID == "" && description.DocumentID == "" {
		return nil
	}
	return description
}

func cleanKeywords(values []string) []string {
	out := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		value = cleanText(value, 200)
		if value == "" {
			continue
		}
		key := strings.ToLower(value)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, value)
		if len(out) >= 100 {
			break
		}
	}
	return out
}

func floatPtr(v float64) *float64 { return &v }

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func formatFloat(v float64) string {
	return strconv.FormatFloat(round4(v), 'f', -1, 64)
}

func minFloat(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}
