package metadata

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"io/fs"
	"strings"
)

var (
	ooxmlExtensions = map[string]struct{}{
		"docx": {}, "docm": {}, "dotx": {}, "dotm": {},
		"xlsx": {}, "xlsm": {}, "xltx": {}, "xltm": {}, "xlsb": {},
		"pptx": {}, "pptm": {}, "potx": {}, "potm": {}, "ppsx": {}, "ppsm": {},
	}
	odfExtensions = map[string]struct{}{
		"odt": {}, "ott": {}, "ods": {}, "ots": {}, "odp": {}, "otp": {}, "odg": {}, "otg": {},
	}
	officeDocumentExtensions = map[string]struct{}{
		"doc": {}, "docx": {}, "docm": {}, "dot": {}, "dotx": {}, "dotm": {},
		"odt": {}, "ott": {}, "rtf": {}, "pages": {},
	}
	officeSpreadsheetExtensions = map[string]struct{}{
		"xls": {}, "xlsx": {}, "xlsm": {}, "xlt": {}, "xltx": {}, "xltm": {}, "xlsb": {},
		"ods": {}, "ots": {}, "numbers": {},
	}
	officePresentationExtensions = map[string]struct{}{
		"ppt": {}, "pptx": {}, "pptm": {}, "pot": {}, "potx": {}, "potm": {}, "pps": {}, "ppsx": {}, "ppsm": {},
		"odp": {}, "otp": {}, "key": {},
	}
)

func isOOXML(ext string) bool {
	_, ok := ooxmlExtensions[ext]
	return ok
}

func isODF(ext string) bool {
	_, ok := odfExtensions[ext]
	return ok
}

func isOfficeExtension(ext string) bool {
	_, doc := officeDocumentExtensions[ext]
	_, sheet := officeSpreadsheetExtensions[ext]
	_, pres := officePresentationExtensions[ext]
	return doc || sheet || pres
}

func officeKindForExtension(ext string) string {
	if _, ok := officeSpreadsheetExtensions[ext]; ok {
		return KindSpreadsheet
	}
	if _, ok := officePresentationExtensions[ext]; ok {
		return KindPresentation
	}
	if _, ok := officeDocumentExtensions[ext]; ok {
		return KindDocument
	}
	return ""
}

const maxOfficeXMLBytes = 2 << 20

type ooxmlCore struct {
	Title          string `xml:"title"`
	Subject        string `xml:"subject"`
	Creator        string `xml:"creator"`
	Keywords       string `xml:"keywords"`
	Description    string `xml:"description"`
	LastModifiedBy string `xml:"lastModifiedBy"`
	Revision       string `xml:"revision"`
	Category       string `xml:"category"`
	ContentStatus  string `xml:"contentStatus"`
	Language       string `xml:"language"`
	Version        string `xml:"version"`
	Created        string `xml:"created"`
	Modified       string `xml:"modified"`
	LastPrinted    string `xml:"lastPrinted"`
}

type ooxmlApp struct {
	Application          string `xml:"Application"`
	AppVersion           string `xml:"AppVersion"`
	Company              string `xml:"Company"`
	Manager              string `xml:"Manager"`
	Template             string `xml:"Template"`
	TotalTime            string `xml:"TotalTime"`
	Pages                string `xml:"Pages"`
	Words                string `xml:"Words"`
	Characters           string `xml:"Characters"`
	CharactersWithSpaces string `xml:"CharactersWithSpaces"`
	Lines                string `xml:"Lines"`
	Paragraphs           string `xml:"Paragraphs"`
	Slides               string `xml:"Slides"`
	HiddenSlides         string `xml:"HiddenSlides"`
	Notes                string `xml:"Notes"`
	MMClips              string `xml:"MMClips"`
}

type ooxmlWorkbook struct {
	Sheets []struct {
		Name string `xml:"name,attr"`
	} `xml:"sheets>sheet"`
}

func (e *Extractor) extractOffice(path, name string, tags map[string]map[string]any) (*OfficeInfo, []string) {
	ext := extensionOf(name)
	if isOOXML(ext) {
		return extractOOXML(path, ext)
	}
	if isODF(ext) {
		return extractODF(path, ext)
	}
	return nil, nil
}

func extractOOXML(path, ext string) (*OfficeInfo, []string) {
	notes := []string{}
	reader, err := zip.OpenReader(path)
	if err != nil {
		notes = appendUnique(notes, "unable to read office document structure")
		return &OfficeInfo{Format: ext, Error: "unable to read office document properties"}, notes
	}
	defer func() { _ = reader.Close() }()

	info := &OfficeInfo{Format: ext}
	if data, err := readZipEntry(&reader.Reader, "docProps/core.xml"); err == nil {
		var core ooxmlCore
		if xml.Unmarshal(data, &core) == nil {
			info.Title = cleanText(core.Title, 500)
			info.Subject = cleanText(core.Subject, 500)
			info.Creator = cleanText(core.Creator, 300)
			info.Keywords = cleanText(core.Keywords, 500)
			info.Description = cleanText(core.Description, 2000)
			info.LastModifiedBy = cleanText(core.LastModifiedBy, 300)
			info.Revision = cleanText(core.Revision, 60)
			info.Category = cleanText(core.Category, 200)
			info.ContentStatus = cleanText(core.ContentStatus, 120)
			info.Language = cleanText(core.Language, 60)
			info.Version = cleanText(core.Version, 60)
			info.CreatedAt = cleanText(core.Created, 80)
			info.ModifiedAt = cleanText(core.Modified, 80)
			info.LastPrintedAt = cleanText(core.LastPrinted, 80)
		}
	}
	if data, err := readZipEntry(&reader.Reader, "docProps/app.xml"); err == nil {
		var app ooxmlApp
		if xml.Unmarshal(data, &app) == nil {
			info.Application = cleanText(app.Application, 160)
			info.AppVersion = cleanText(app.AppVersion, 60)
			info.Company = cleanText(app.Company, 300)
			info.Manager = cleanText(app.Manager, 200)
			info.Template = cleanText(app.Template, 300)
			info.TotalTimeMinutes = parseIntLoose(app.TotalTime)
			info.Pages = parseIntLoose(app.Pages)
			info.Words = parseIntLoose(app.Words)
			info.Characters = parseIntLoose(app.Characters)
			info.CharactersWithSpaces = parseIntLoose(app.CharactersWithSpaces)
			info.Lines = parseIntLoose(app.Lines)
			info.Paragraphs = parseIntLoose(app.Paragraphs)
			info.Slides = parseIntLoose(app.Slides)
			info.HiddenSlides = parseIntLoose(app.HiddenSlides)
			info.Notes = parseIntLoose(app.Notes)
		}
	}
	if data, err := readZipEntry(&reader.Reader, "docProps/custom.xml"); err == nil {
		info.Custom = parseCustomProperties(data)
	}
	if ext == "xlsx" || ext == "xlsm" || ext == "xltx" || ext == "xltm" || ext == "xlsb" {
		if data, err := readZipEntry(&reader.Reader, "xl/workbook.xml"); err == nil {
			var workbook ooxmlWorkbook
			if xml.Unmarshal(data, &workbook) == nil {
				for _, sheet := range workbook.Sheets {
					if name := cleanText(sheet.Name, 200); name != "" && len(info.Worksheets) < 200 {
						info.Worksheets = append(info.Worksheets, name)
					}
				}
			}
		}
	}
	if info.Slides == 0 && (strings.HasPrefix(ext, "ppt") || strings.HasPrefix(ext, "pot") || strings.HasPrefix(ext, "pps")) {
		count := 0
		for _, file := range reader.File {
			name := strings.ReplaceAll(file.Name, "\\", "/")
			if strings.HasPrefix(name, "ppt/slides/slide") && strings.HasSuffix(name, ".xml") && !strings.Contains(name, "_rels") {
				count++
			}
		}
		info.Slides = count
	}
	return info, notes
}

func extractODF(path, ext string) (*OfficeInfo, []string) {
	notes := []string{}
	reader, err := zip.OpenReader(path)
	if err != nil {
		notes = appendUnique(notes, "unable to read office document structure")
		return &OfficeInfo{Format: ext, Error: "unable to read office document properties"}, notes
	}
	defer func() { _ = reader.Close() }()
	info := &OfficeInfo{Format: ext}
	data, err := readZipEntry(&reader.Reader, "meta.xml")
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			notes = appendUnique(notes, "unable to read ODF metadata")
		}
		return info, notes
	}
	parseODFMeta(data, info)
	return info, notes
}

func parseODFMeta(data []byte, info *OfficeInfo) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	capture := ""
	var text strings.Builder
	keywords := []string{}
	custom := map[string]string{}
	customName := ""
	for {
		token, err := dec.Token()
		if err != nil {
			break
		}
		switch typed := token.(type) {
		case xml.StartElement:
			local := typed.Name.Local
			switch local {
			case "document-statistic":
				for _, attr := range typed.Attr {
					n := parseIntLoose(attr.Value)
					switch attr.Name.Local {
					case "page-count":
						info.Pages = n
					case "paragraph-count":
						info.Paragraphs = n
					case "word-count":
						info.Words = n
					case "character-count":
						info.Characters = n
					case "table-count":
						info.Tables = n
					case "image-count":
						info.Images = n
					case "object-count":
						info.Objects = n
					}
				}
			case "user-defined":
				for _, attr := range typed.Attr {
					if attr.Name.Local == "name" {
						customName = cleanText(attr.Value, 100)
					}
				}
				capture = local
				text.Reset()
			case "template":
				for _, attr := range typed.Attr {
					if attr.Name.Local == "href" && info.Template == "" {
						info.Template = cleanText(attr.Value, 300)
					}
				}
			case "title", "subject", "creator", "description", "language", "initial-creator",
				"creation-date", "date", "editing-cycles", "editing-duration", "generator", "keyword":
				capture = local
				text.Reset()
			}
		case xml.CharData:
			if capture != "" {
				text.Write(typed)
			}
		case xml.EndElement:
			if capture == "" || typed.Name.Local != capture {
				continue
			}
			value := cleanText(text.String(), 2000)
			switch capture {
			case "title":
				info.Title = value
			case "subject":
				info.Subject = value
			case "creator":
				info.Creator = value
			case "initial-creator":
				if info.Creator == "" {
					info.Creator = value
				}
			case "description":
				info.Description = value
			case "language":
				info.Language = value
			case "creation-date":
				info.CreatedAt = value
			case "date":
				info.ModifiedAt = value
			case "editing-cycles":
				info.Revision = value
			case "generator":
				info.Application = value
			case "keyword":
				if len(keywords) < 100 && value != "" {
					keywords = append(keywords, value)
				}
			case "user-defined":
				if customName != "" && len(custom) < 50 {
					custom[customName] = cleanText(value, 1000)
				}
			}
			capture = ""
		}
	}
	if len(keywords) > 0 {
		info.Keywords = strings.Join(keywords, ", ")
	}
	if len(custom) > 0 {
		info.Custom = custom
	}
}

func parseCustomProperties(data []byte) map[string]string {
	custom := map[string]string{}
	dec := xml.NewDecoder(bytes.NewReader(data))
	inProperty := false
	depth := 0
	name := ""
	var text strings.Builder
	for {
		token, err := dec.Token()
		if err != nil {
			break
		}
		switch typed := token.(type) {
		case xml.StartElement:
			if inProperty {
				depth++
				continue
			}
			if typed.Name.Local != "property" {
				continue
			}
			for _, attr := range typed.Attr {
				if attr.Name.Local == "name" {
					name = cleanText(attr.Value, 100)
				}
			}
			inProperty = true
			depth = 0
			text.Reset()
		case xml.CharData:
			if inProperty {
				text.Write(typed)
			}
		case xml.EndElement:
			if !inProperty {
				continue
			}
			if depth > 0 {
				depth--
				continue
			}
			value := cleanText(text.String(), 1000)
			if name != "" && len(custom) < 50 {
				custom[name] = value
			}
			inProperty = false
			name = ""
		}
	}
	return custom
}

func readZipEntry(reader *zip.Reader, name string) ([]byte, error) {
	for _, file := range reader.File {
		entryName := strings.ReplaceAll(file.Name, "\\", "/")
		if entryName != name {
			continue
		}
		if file.UncompressedSize64 > maxOfficeXMLBytes {
			return nil, errors.New("office metadata entry is too large")
		}
		rc, err := file.Open()
		if err != nil {
			return nil, err
		}
		data, readErr := io.ReadAll(io.LimitReader(rc, maxOfficeXMLBytes+1))
		_ = rc.Close()
		if readErr != nil {
			return nil, readErr
		}
		if len(data) > maxOfficeXMLBytes {
			return nil, errors.New("office metadata entry is too large")
		}
		data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
		return data, nil
	}
	return nil, fs.ErrNotExist
}

func fillOfficeFromTags(info *OfficeInfo, tags map[string]map[string]any) {
	if info == nil {
		return
	}
	if info.Title == "" {
		info.Title = lookupString(tags, "XMP", "Title")
	}
	if info.Creator == "" {
		info.Creator = lookupString(tags, "XMP", "Creator")
	}
	if info.Description == "" {
		info.Description = lookupString(tags, "XMP", "Description")
	}
	if info.CreatedAt == "" {
		info.CreatedAt = lookupString(tags, "XMP", "CreateDate")
	}
	if info.ModifiedAt == "" {
		info.ModifiedAt = lookupString(tags, "XMP", "ModifyDate")
	}
	if info.Format == "" {
		info.Format = parseOfficeFormat(lookupString(tags, "File", "FileType"))
	}
}

func parseOfficeFormat(fileType string) string {
	lower := strings.ToLower(strings.TrimSpace(fileType))
	switch {
	case strings.Contains(lower, "word"):
		return "docx"
	case strings.Contains(lower, "excel"), strings.Contains(lower, "spreadsheet"):
		return "xlsx"
	case strings.Contains(lower, "powerpoint"), strings.Contains(lower, "presentation"):
		return "pptx"
	default:
		return strings.TrimSpace(fileType)
	}
}
