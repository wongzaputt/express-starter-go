package web

import (
	"archive/zip"
	"bufio"
	"encoding/xml"
	"fmt"
	"io"
	"time"

	"expressstarter/internal/express"
)

// Excel เขียนไฟล์ .xlsx ทีละแถว (ตารางใหญ่ไม่กินหน่วยความจำ)
// ตัวเลขและเงินเป็นตัวเลขจริง รวมยอดใน Excel ได้ อย่างอื่นเป็นข้อความ รหัสที่ขึ้นต้นด้วย 0 จึงไม่เสีย
type Excel struct {
	z *zip.Writer
	w *bufio.Writer
}

const xmlns = `xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"`

func NewExcel(out io.Writer, headers []string) (*Excel, error) {
	z := zip.NewWriter(out)
	for _, f := range [][2]string{
		{"[Content_Types].xml", `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/><Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/></Types>`},
		{"_rels/.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`},
		{"xl/workbook.xml", `<workbook ` + xmlns + ` xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Sheet1" sheetId="1" r:id="rId1"/></sheets></workbook>`},
		{"xl/_rels/workbook.xml.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/></Relationships>`},
		// รูปแบบ 0 ปกติ · 1 หัวตาราง · 2 เงิน #,##0.00
		{"xl/styles.xml", `<styleSheet ` + xmlns + `><fonts count="2"><font><sz val="11"/><name val="Tahoma"/></font><font><b/><sz val="11"/><name val="Tahoma"/></font></fonts><fills count="2"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill></fills><borders count="1"><border/></borders><cellStyleXfs count="1"><xf/></cellStyleXfs><cellXfs count="3"><xf fontId="0" xfId="0"/><xf fontId="1" xfId="0" applyFont="1"/><xf numFmtId="4" fontId="0" xfId="0" applyNumberFormat="1"/></cellXfs><cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles></styleSheet>`},
	} {
		w, err := z.Create(f[0])
		if err != nil {
			return nil, err
		}
		if _, err := io.WriteString(w, xml.Header+f[1]); err != nil {
			return nil, err
		}
	}
	w, err := z.Create("xl/worksheets/sheet1.xml")
	if err != nil {
		return nil, err
	}
	e := &Excel{z, bufio.NewWriter(w)}
	fmt.Fprintf(e.w, `%s<worksheet %s><sheetViews><sheetView workbookViewId="0"><pane ySplit="1" topLeftCell="A2" activePane="bottomLeft" state="frozen"/></sheetView></sheetViews><sheetFormatPr defaultRowHeight="15"/><cols><col min="1" max="%d" width="16" customWidth="1"/></cols><sheetData>`, xml.Header, xmlns, max(1, len(headers)))
	row := make([]any, len(headers))
	for i, h := range headers {
		row[i] = h
	}
	e.write(row, 1)
	return e, nil
}

// Row เพิ่มหนึ่งแถว
func (e *Excel) Row(values []any) { e.write(values, 0) }

func (e *Excel) write(values []any, textStyle int) {
	e.w.WriteString("<row>")
	for _, v := range values {
		switch v := v.(type) {
		case express.Number:
			fmt.Fprintf(e.w, `<c><v>%s</v></c>`, v)
		case int:
			fmt.Fprintf(e.w, `<c><v>%d</v></c>`, v)
		case express.Money:
			fmt.Fprintf(e.w, `<c s="2"><v>%s</v></c>`, v.Plain())
		case time.Time, string, bool:
			fmt.Fprintf(e.w, `<c t="inlineStr" s="%d"><is><t xml:space="preserve">`, textStyle)
			xml.EscapeText(e.w, []byte(express.Show(v)))
			e.w.WriteString(`</t></is></c>`)
		default:
			e.w.WriteString("<c/>")
		}
	}
	e.w.WriteString("</row>")
}

// Close ปิดไฟล์ ต้องเรียกเสมอ ไม่เช่นนั้นไฟล์จะเปิดไม่ได้
func (e *Excel) Close() error {
	e.w.WriteString("</sheetData></worksheet>")
	if err := e.w.Flush(); err != nil {
		return err
	}
	return e.z.Close()
}
