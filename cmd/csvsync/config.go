package main

import (
	"encoding/json"
	"fmt"
	"os"
)

type Config struct {
	CredentialsFile string                `json:"credentials_file"`
	TokenDir        string                `json:"token_dir"`  // directory containing Google.Apis token file
	SheetFile       string                `json:"sheet_file"` // sheet.json path
	OutputDir       string                `json:"output_dir"`
	Tables          map[string]TableEntry `json:"tables"` // overrides sheet_file if set
}

type TableEntry struct {
	SpreadsheetID string `json:"spreadsheet_id"`
	SheetName     string `json:"sheet_name"` // tab name; defaults to table name if empty
}

func loadConfig(path string) (*Config, error) {
	cfg := &Config{
		CredentialsFile: "credentials.json",
		TokenDir:        "token.json",
		SheetFile:       "sheet.json",
		OutputDir:       "../shared/table",
	}

	data, err := os.ReadFile(path)
	if err == nil {
		if err := json.Unmarshal(data, cfg); err != nil {
			return nil, fmt.Errorf("parse %s: %w", path, err)
		}
	}

	// If no tables defined explicitly, load from sheet.json.
	if len(cfg.Tables) == 0 {
		if err := loadSheetJSON(cfg); err != nil {
			return nil, err
		}
	}
	return cfg, nil
}

// loadSheetJSON reads { "TableName": "spreadsheetId" } into cfg.Tables.
// The sheet tab name defaults to the table name.
func loadSheetJSON(cfg *Config) error {
	data, err := os.ReadFile(cfg.SheetFile)
	if err != nil {
		return fmt.Errorf("read %s: %w", cfg.SheetFile, err)
	}
	var raw map[string]string
	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("parse %s: %w", cfg.SheetFile, err)
	}
	cfg.Tables = make(map[string]TableEntry, len(raw))
	for name, id := range raw {
		cfg.Tables[name] = TableEntry{SpreadsheetID: id, SheetName: name}
	}
	return nil
}
