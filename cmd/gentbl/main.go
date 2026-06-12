// Command gentbl downloads game tables from Google Sheets and emits
// AES-encrypted Protocol Buffer table files, a Go port of ProjectH's
// utils/sbin/gen_to_tbl.js pipeline (Excel→Sheets, FlatBuffers→protobuf).
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"strings"

	"github.com/dakgg/go_googlesheet_sync/internal/sheets"
)

func main() {
	outDir := flag.String("out", "", "output directory (overrides config output_dir)")
	configPath := flag.String("config", "config.json", "config file path")
	flag.Parse()

	cfg, err := loadConfig(*configPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	// -out overrides config; without it, keep the configured output_dir.
	if *outDir != "" {
		cfg.OutputDir = *outDir
	}

	gen, err := newGenerator(cfg)
	if err != nil {
		log.Fatalf("generator: %v", err)
	}

	svc, err := sheets.NewClient(context.Background(), cfg.CredentialsFile, cfg.TokenDir)
	if err != nil {
		log.Fatalf("sheets client: %v", err)
	}

	for group, spreadsheetID := range cfg.Tables {
		// A group whose name contains "localization" (any case) is the
		// translation spreadsheet; each of its tabs is one language.
		isLang := strings.Contains(strings.ToLower(group), "localization")

		tabs, err := sheets.ListTabs(svc, spreadsheetID)
		if err != nil {
			log.Printf("list tabs for %s: %v", group, err)
			continue
		}

		for _, tab := range tabs {
			if strings.HasPrefix(tab, "#") {
				continue
			}
			raw, err := sheets.ReadTab(svc, spreadsheetID, tab)
			if err != nil {
				log.Printf("  read %s/%s: %v", group, tab, err)
				continue
			}

			sheet, err := newSheet(tab, raw)
			if err != nil {
				if _, ok := errors.AsType[errEmptySheet](err); ok {
					log.Printf("  skip %s/%s: empty (rows=%d, need name/type/desc + data)", group, tab, len(raw))
					continue
				}
				log.Printf("  parse %s/%s: %v", group, tab, err)
				continue
			}

			if isLang {
				gen.addLangSheet(tab, sheet)
				log.Printf("addLang. %s/%s (%d entries)", group, tab, len(sheet.Rows))
			} else {
				gen.addDataSheet(sheet)
				log.Printf("addFile. %s/%s", group, tab)
			}
		}
	}

	if err := gen.Export(); err != nil {
		log.Fatalf("export: %v", err)
	}
}
