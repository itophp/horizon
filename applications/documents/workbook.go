package documents

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"math"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
)

const (
	maxSheets     = 8
	maxRows       = 1000
	maxColumns    = 64
	maxCells      = 16000
	maxCellText   = 4096
	maxTextBytes  = 1 << 20
	workbookMIME  = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	spreadsheetNS = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
	officeRelNS   = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	packageRelNS  = "http://schemas.openxmlformats.org/package/2006/relationships"
)

var (
	errInvalidWorkbook    = errors.New("invalid workbook")
	escapedExcelCharacter = regexp.MustCompile(`_[xX][0-9a-fA-F]{4}_`)
)

type workbookInput struct {
	Filename string           `json:"filename"`
	Sheets   []worksheetInput `json:"sheets"`
}

type worksheetInput struct {
	Name string           `json:"name"`
	Rows [][]workbookCell `json:"rows"`
}

type workbookCell struct {
	Text    *string  `json:"text"`
	Number  *float64 `json:"number"`
	Boolean *bool    `json:"boolean"`
}

func workbookFilename(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\") || !validXMLText(name) || strings.ContainsAny(name, "\t\r\n") {
		return "", errInvalidWorkbook
	}
	switch ext := path.Ext(name); {
	case ext == "" && !strings.HasSuffix(name, "."):
		name += ".xlsx"
	case strings.EqualFold(ext, ".xlsx") && len(name) > len(ext):
		name = strings.TrimSpace(name[:len(name)-len(ext)]) + ".xlsx"
	default:
		return "", errInvalidWorkbook
	}
	return name, nil
}

func writeWorkbook(ctx context.Context, sheets []worksheetInput) ([]byte, error) {
	if len(sheets) == 0 || len(sheets) > maxSheets {
		return nil, errInvalidWorkbook
	}
	var buffer bytes.Buffer
	archive := zip.NewWriter(&buffer)
	var manifest, workbook, relationships strings.Builder
	manifest.WriteString(`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>`)
	fmt.Fprintf(&workbook, `<workbook xmlns="%s" xmlns:r="%s"><sheets>`, spreadsheetNS, officeRelNS)
	fmt.Fprintf(&relationships, `<Relationships xmlns="%s">`, packageRelNS)

	var cellCount, textBytes int
	for i, sheet := range sheets {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !validWorksheet(sheet, sheets[:i]) {
			return nil, errInvalidWorkbook
		}
		id := i + 1
		relativePath := fmt.Sprintf("worksheets/sheet%d.xml", id)
		fmt.Fprintf(&manifest, `<Override PartName="/xl/%s" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>`, relativePath)
		fmt.Fprintf(&relationships, `<Relationship Id="rId%d" Type="%s/worksheet" Target="%s"/>`, id, officeRelNS, relativePath)
		fmt.Fprintf(&workbook, `<sheet name="%s" sheetId="%d" r:id="rId%d"/>`, escapeExcelText(sheet.Name), id, id)
		var worksheet strings.Builder
		fmt.Fprintf(&worksheet, `<worksheet xmlns="%s"><sheetData>`, spreadsheetNS)
		for rowIndex, row := range sheet.Rows {
			cellCount += len(row)
			if len(row) > maxColumns || cellCount > maxCells {
				return nil, errInvalidWorkbook
			}
			fmt.Fprintf(&worksheet, `<row r="%d">`, rowIndex+1)
			for column, cell := range row {
				if cell.Text != nil {
					textBytes += len(*cell.Text)
					if textBytes > maxTextBytes {
						return nil, errInvalidWorkbook
					}
				}
				if err := writeCell(&worksheet, cellAddress(column+1, rowIndex+1), cell); err != nil {
					return nil, err
				}
			}
			worksheet.WriteString("</row>")
		}
		worksheet.WriteString("</sheetData></worksheet>")
		if err := writePart(archive, "xl/"+relativePath, worksheet.String()); err != nil {
			return nil, err
		}
	}

	manifest.WriteString("</Types>")
	workbook.WriteString("</sheets></workbook>")
	relationships.WriteString("</Relationships>")
	rootRelationships := fmt.Sprintf(`<Relationships xmlns="%s"><Relationship Id="rId1" Type="%s/officeDocument" Target="xl/workbook.xml"/></Relationships>`, packageRelNS, officeRelNS)
	for _, part := range []struct{ name, body string }{
		{"[Content_Types].xml", manifest.String()},
		{"_rels/.rels", rootRelationships},
		{"xl/workbook.xml", workbook.String()},
		{"xl/_rels/workbook.xml.rels", relationships.String()},
	} {
		if err := writePart(archive, part.name, part.body); err != nil {
			return nil, err
		}
	}
	if err := archive.Close(); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func validWorksheet(sheet worksheetInput, previous []worksheetInput) bool {
	name := sheet.Name
	if strings.TrimSpace(name) == "" || len(utf16.Encode([]rune(name))) > 31 ||
		strings.ContainsAny(name, "[]:*?/\\\t\n\r") || strings.HasPrefix(name, "'") ||
		strings.HasSuffix(name, "'") || strings.EqualFold(name, "History") ||
		!validXMLText(name) || len(sheet.Rows) > maxRows {
		return false
	}
	for _, other := range previous {
		if strings.EqualFold(name, other.Name) {
			return false
		}
	}
	return true
}

func writePart(archive *zip.Writer, name, body string) error {
	part, err := archive.Create(name)
	if err != nil {
		return err
	}
	_, err = fmt.Fprint(part, xml.Header, body)
	return err
}

func writeCell(out *strings.Builder, address string, cell workbookCell) error {
	switch {
	case cell.Text != nil:
		if cell.Number != nil || cell.Boolean != nil || !validXMLText(*cell.Text) || len(utf16.Encode([]rune(*cell.Text))) > maxCellText {
			return errInvalidWorkbook
		}
		fmt.Fprintf(out, `<c r="%s" t="inlineStr"><is><t xml:space="preserve">%s</t></is></c>`, address, escapeExcelText(*cell.Text))
	case cell.Number != nil:
		if cell.Boolean != nil || math.IsNaN(*cell.Number) || math.IsInf(*cell.Number, 0) {
			return errInvalidWorkbook
		}
		fmt.Fprintf(out, `<c r="%s" t="n"><v>%s</v></c>`, address, strconv.FormatFloat(*cell.Number, 'g', -1, 64))
	case cell.Boolean != nil:
		value := 0
		if *cell.Boolean {
			value = 1
		}
		fmt.Fprintf(out, `<c r="%s" t="b"><v>%d</v></c>`, address, value)
	}
	return nil
}

func cellAddress(column, row int) string {
	var letters [3]byte
	start := len(letters)
	for column > 0 {
		column--
		start--
		letters[start] = byte('A' + column%26)
		column /= 26
	}
	return string(letters[start:]) + strconv.Itoa(row)
}

func validXMLText(text string) bool {
	for _, char := range text {
		if char < ' ' && char != '\t' && char != '\n' && char != '\r' || char == 0xfffe || char == 0xffff {
			return false
		}
	}
	return true
}

func escapeExcelText(text string) string {
	// Escape the leading underscore of literal SpreadsheetML escape sequences.
	text = escapedExcelCharacter.ReplaceAllStringFunc(text, func(match string) string {
		return "_x005F_" + match[1:]
	})
	var out strings.Builder
	// strings.Builder writes cannot fail.
	_ = xml.EscapeText(&out, []byte(text))
	return out.String()
}
