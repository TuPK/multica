package sdlcaudit

import (
	"bytes"
	"errors"
	"strings"

	"github.com/xuri/excelize/v2"
)

// readXLSX makes one section per visible sheet and one line per row.
func readXLSX(raw []byte, d *Document) error {
	f, err := excelize.OpenReader(bytes.NewReader(raw))
	if err != nil {
		return errors.New("not a readable Excel file")
	}
	defer f.Close()
	for _, sheet := range f.GetSheetList() {
		if visible, err := f.GetSheetVisible(sheet); err != nil || !visible {
			continue
		}
		rows, err := f.GetRows(sheet)
		if err != nil {
			return errors.New("sheet " + sheet + " cannot be read")
		}
		d.addSection(sheet, 1)
		for _, row := range rows {
			for i := range row {
				row[i] = strings.Join(strings.Fields(row[i]), " ")
			}
			d.addLine(strings.Join(row, "\t"))
		}
	}
	return nil
}
