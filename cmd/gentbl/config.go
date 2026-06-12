package main

import (
	"encoding/json"
	"fmt"
	"os"
)

// Config controls the table generator. The AES key/iv default to the values
// hardcoded in the original libs/gen_tbl.js so output stays client-compatible.
type Config struct {
	CredentialsFile string `json:"credentials_file"`
	TokenDir        string `json:"token_dir"`
	SheetFile       string `json:"sheet_file"`
	OutputDir       string `json:"output_dir"`

	AESKey string `json:"aes_key"`
	AESIV  string `json:"aes_iv"`

	// Tables maps a group name to a Google Spreadsheet ID. Loaded from
	// SheetFile when empty.
	Tables map[string]string `json:"tables"`
}

func loadConfig(path string) (*Config, error) {
	cfg := &Config{
		CredentialsFile: "credentials.json",
		TokenDir:        "token.json",
		SheetFile:       "sheet.json",
		OutputDir:       "output/TBL",
		AESKey:          "96C7CF3BC0A8008CD6B62137A854D9AB",
		AESIV:           "0AA124F335C3E5CF1F483AD74F7306E2",
	}

	if data, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(data, cfg); err != nil {
			return nil, fmt.Errorf("parse %s: %w", path, err)
		}
	}

	if len(cfg.Tables) == 0 {
		data, err := os.ReadFile(cfg.SheetFile)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", cfg.SheetFile, err)
		}
		if err := json.Unmarshal(data, &cfg.Tables); err != nil {
			return nil, fmt.Errorf("parse %s: %w", cfg.SheetFile, err)
		}
	}
	return cfg, nil
}
