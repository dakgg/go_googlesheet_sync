package sheets

import (
	"fmt"

	"google.golang.org/api/sheets/v4"
)

// ListTabs returns the title of every sheet tab in the spreadsheet.
func ListTabs(svc *sheets.Service, spreadsheetID string) ([]string, error) {
	ss, err := svc.Spreadsheets.Get(spreadsheetID).Do()
	if err != nil {
		return nil, fmt.Errorf("get spreadsheet %s: %w", spreadsheetID, err)
	}
	names := make([]string, 0, len(ss.Sheets))
	for _, s := range ss.Sheets {
		names = append(names, s.Properties.Title)
	}
	return names, nil
}

// ReadTab returns all cell values from the given tab as a 2D string slice.
// Trailing empty cells in a row may be omitted by the Sheets API, so callers
// must bounds-check column indices.
func ReadTab(svc *sheets.Service, spreadsheetID, tabName string) ([][]string, error) {
	resp, err := svc.Spreadsheets.Values.Get(spreadsheetID, tabName).Do()
	if err != nil {
		return nil, fmt.Errorf("get values (range %q): %w", tabName, err)
	}

	result := make([][]string, len(resp.Values))
	for i, row := range resp.Values {
		strRow := make([]string, len(row))
		for j, cell := range row {
			strRow[j] = fmt.Sprintf("%v", cell)
		}
		result[i] = strRow
	}
	return result, nil
}
