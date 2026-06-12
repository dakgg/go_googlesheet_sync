// Command csvsync downloads Google Sheets and writes one CSV per tab,
// mirroring the original C# project/sync tool.
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/dakgg/go_googlesheet_sync/internal/sheets"
)

func main() {
	cfg, err := loadConfig("config.json")
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	svc, err := sheets.NewClient(context.Background(), cfg.CredentialsFile, cfg.TokenDir)
	if err != nil {
		log.Fatalf("sheets client: %v", err)
	}

	for key, entry := range cfg.Tables {
		outDir := filepath.Join(cfg.OutputDir, key)
		if err := os.RemoveAll(outDir); err != nil {
			log.Fatalf("remove %s: %v", outDir, err)
		}
		if err := os.MkdirAll(outDir, 0755); err != nil {
			log.Fatalf("create %s: %v", outDir, err)
		}

		tabs, err := sheets.ListTabs(svc, entry.SpreadsheetID)
		if err != nil {
			log.Printf("list tabs for %s: %v", key, err)
			continue
		}

		for _, tab := range tabs {
			rows, err := sheets.ReadTab(svc, entry.SpreadsheetID, tab)
			if err != nil {
				log.Printf("  read %s/%s: %v", key, tab, err)
				continue
			}
			csv := toCsv(rows)
			if csv == "" {
				continue
			}

			name := fmt.Sprintf("%s_%s.csv", key, tab)
			path := filepath.Join(outDir, name)
			if err := os.WriteFile(path, []byte(csv), 0644); err != nil {
				log.Printf("  write %s: %v", path, err)
				continue
			}
			fmt.Printf("저장: %s/%s\n", key, name)
		}
	}
}
