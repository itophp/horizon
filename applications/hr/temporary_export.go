package hr

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"io"
	"regexp"

	c "horizon/foundation/kernel/capability/contracts"
)

// Generate the download directly from the authorized cursor. This is a
// transient HR result, never an unscoped workspace file or an AI attachment.
func (p Plugin) exportTemporary(ctx context.Context, in c.Input) (c.Output, error) {
	args, err := p.temporaryArgs(ctx, in, true)
	if err != nil {
		return c.Output{}, err
	}
	rows, err := p.Core.Pool.Query(ctx, temporaryTree+`SELECT e.id::text,e.employee_no,e.profile,
 e.start_date::text,coalesce(e.end_date::text,''),coalesce(j.name,''),coalesce(d.path,''),`+temporaryStatus+temporarySelection+` ORDER BY e.id DESC`, args...)
	if err != nil {
		return c.Output{}, err
	}
	defer rows.Close()
	var buf bytes.Buffer
	archive := zip.NewWriter(&buf)
	for path, body := range temporaryWorkbookParts {
		part, err := archive.Create(path)
		if err != nil {
			return c.Output{}, err
		}
		if _, err = io.WriteString(part, body); err != nil {
			return c.Output{}, err
		}
	}
	sheet, err := archive.Create("xl/worksheets/sheet1.xml")
	if err != nil {
		return c.Output{}, err
	}
	if _, err = io.WriteString(sheet, `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`); err != nil {
		return c.Output{}, err
	}
	if err = temporaryRow(sheet, 1, "ID", "状态", "工号", "姓名", "性别", "职位", "招聘渠道", "民族", "身份证号", "家庭住址", "是否内宿", "入职日期", "联系方式", "学历", "公司", "部门", "用工结束日期"); err != nil {
		return c.Output{}, err
	}
	statuses := map[string]string{"active": "在职", "departed": "离职", "upcoming": "待开始"}
	dorm := map[string]string{"yes": "是", "no": "否"}
	count := 0
	for rows.Next() {
		var id, no, start, end, job, dept, status string
		var v object
		if err = rows.Scan(&id, &no, &v, &start, &end, &job, &dept, &status); err != nil {
			return c.Output{}, err
		}
		count++
		if count >= 1048576 {
			return c.Output{}, c.Invalid("maxItems", "rows", "1048575")
		}
		if err = temporaryRow(sheet, count+1, id, statuses[status], no, str(v, "name"), str(v, "gender"), job, str(v, "channel"), str(v, "ethnicity"), str(v, "idNumber"), str(v, "address"), dorm[str(v, "dormitory")], start, str(v, "phone"), str(v, "education"), str(v, "company"), dept, end); err != nil {
			return c.Output{}, err
		}
	}
	if err = rows.Err(); err != nil {
		return c.Output{}, err
	}
	if _, err = io.WriteString(sheet, "</sheetData></worksheet>"); err != nil {
		return c.Output{}, err
	}
	if err = archive.Close(); err != nil {
		return c.Output{}, err
	}
	return c.Output{Data: object{"count": count, "content": base64.StdEncoding.EncodeToString(buf.Bytes())}}, nil
}

var temporaryExcelEscape = regexp.MustCompile(`_[xX][0-9a-fA-F]{4}_`)

// Inline strings preserve leading zeroes and never evaluate user input as a formula.
func temporaryRow(w io.Writer, n int, values ...string) error {
	var row bytes.Buffer
	fmt.Fprintf(&row, `<row r="%d">`, n)
	for i, value := range values {
		fmt.Fprintf(&row, `<c r="%c%d" t="inlineStr"><is><t xml:space="preserve">`, 'A'+i, n)
		value = temporaryExcelEscape.ReplaceAllStringFunc(value, func(v string) string { return "_x005F_" + v[1:] })
		if err := xml.EscapeText(&row, []byte(value)); err != nil {
			return err
		}
		row.WriteString("</t></is></c>")
	}
	row.WriteString("</row>")
	_, err := row.WriteTo(w)
	return err
}

var temporaryWorkbookParts = map[string]string{
	"[Content_Types].xml":        `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/></Types>`,
	"_rels/.rels":                `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`,
	"xl/workbook.xml":            `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="临时工档案" sheetId="1" r:id="rId1"/></sheets></workbook>`,
	"xl/_rels/workbook.xml.rels": `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`,
}
