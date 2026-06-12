package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// Generator collects parsed sheets and emits encrypted table files,
// mirroring libs/gen_tbl.js + the export half of libs/flat_buffer.js.
type Generator struct {
	cfg       *Config
	aes       *aes128
	out       string
	data      []*Sheet                     // data sheets, in discovery order
	langs     map[string]map[string]string // language name → (key → translated value)
	langOrder []string                     // language names, in discovery order
}

func newGenerator(cfg *Config) (*Generator, error) {
	a, err := newAES128(cfg.AESKey, cfg.AESIV)
	if err != nil {
		return nil, err
	}
	return &Generator{
		cfg:   cfg,
		aes:   a,
		out:   cfg.OutputDir,
		langs: map[string]map[string]string{},
	}, nil
}

func (g *Generator) addDataSheet(s *Sheet) { g.data = append(g.data, s) }

// addLangSheet records a language tab as a LocalizeKey→LocalizeValue map.
func (g *Generator) addLangSheet(langName string, s *Sheet) {
	m := make(map[string]string, len(s.Rows))
	for _, row := range s.Rows {
		key, _ := row["LocalizeKey"].(string)
		val, _ := row["LocalizeValue"].(string)
		if key != "" {
			m[key] = val
		}
	}
	if _, exists := g.langs[langName]; !exists {
		g.langOrder = append(g.langOrder, langName)
	}
	g.langs[langName] = m
}

type versionInfo struct {
	Size int    `json:"size"`
	Hash string `json:"hash"`
}

type versions struct {
	Date   string                            `json:"date"`
	Sheets map[string]versionInfo            `json:"sheets"`
	Langs  map[string]map[string]versionInfo `json:"langs"`
	Hash   string                            `json:"hash"`
}

// Export writes every data and language table plus the version files.
func (g *Generator) Export() error {
	if err := os.MkdirAll(g.out, 0755); err != nil {
		return err
	}

	ver := versions{
		Date:   kstNow("060102150405"),
		Sheets: map[string]versionInfo{},
		Langs:  map[string]map[string]versionInfo{},
	}
	var schemaConcat []string

	for _, s := range g.data {
		dataCols, locCols := splitLocalized(s.Cols)

		// --- data table (non-localized columns only) ---
		dataSheet := &Sheet{Name: s.Name, Cols: dataCols, Rows: s.Rows}
		schema, body, err := g.writeTable(dataSheet, filepath.Join(g.out, s.Name+".txt"))
		if err != nil {
			return fmt.Errorf("export %s: %w", s.Name, err)
		}
		ver.Sheets[s.Name] = versionInfo{Size: len(body), Hash: hashKey(body)}
		schemaConcat = append(schemaConcat, schema)
		if err := g.writeSchema(s.Name, schema); err != nil {
			return err
		}
		fmt.Printf("generate.data sheet:%s rows:%d\n", s.Name, len(s.Rows))

		// --- language tables (primary key + localized columns), per language ---
		if len(locCols) == 0 {
			continue
		}
		primary := s.Cols[0]
		for _, lang := range g.langOrder {
			langSheet := buildLangSheet(s, primary, locCols, g.langs[lang])
			target := filepath.Join(g.out, lang, s.Name+".txt")
			if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
				return err
			}
			_, body, err := g.writeTable(langSheet, target)
			if err != nil {
				return fmt.Errorf("export lang %s/%s: %w", lang, s.Name, err)
			}
			if ver.Langs[lang] == nil {
				ver.Langs[lang] = map[string]versionInfo{}
			}
			ver.Langs[lang][s.Name] = versionInfo{Size: len(body), Hash: hashKey(body)}
			fmt.Printf("generate.lang sheet:%s lang:%s rows:%d\n", s.Name, lang, len(langSheet.Rows))
		}
	}

	sort.Strings(schemaConcat)
	ver.Hash = hashKey(joinAll(schemaConcat))

	return g.writeVersionFiles(ver)
}

// writeTable serializes a sheet, encrypts it, writes it, and returns the
// .proto schema text and the encrypted body that was written.
func (g *Generator) writeTable(s *Sheet, path string) (schema, body string, err error) {
	schema, bin, err := serializeSheet(s)
	if err != nil {
		return "", "", err
	}
	body, err = g.aes.encodeAndEncrypt(bin)
	if err != nil {
		return "", "", err
	}
	if err := os.WriteFile(path, []byte(body), 0644); err != nil {
		return "", "", err
	}
	return schema, body, nil
}

func (g *Generator) writeSchema(name, schema string) error {
	dir := filepath.Join(g.out, "proto")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, name+".proto"), []byte(schema), 0644)
}

func (g *Generator) writeVersionFiles(ver versions) error {
	verJSON, err := json.Marshal(ver)
	if err != nil {
		return err
	}
	body, err := g.aes.encodeAndEncrypt(verJSON)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(g.out, "_version_.txt"), []byte(body), 0644); err != nil {
		return err
	}

	langs := g.langOrder
	if langs == nil {
		langs = []string{}
	}
	support, err := json.Marshal(langs)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(g.out, "_support_.txt"), support, 0644)
}

// splitLocalized partitions columns into non-localized (data) and localized.
func splitLocalized(cols []*Column) (data, localized []*Column) {
	for _, c := range cols {
		if c.Localized {
			localized = append(localized, c)
		} else {
			data = append(data, c)
		}
	}
	return data, localized
}

// buildLangSheet builds a per-language table of [primary key + localized
// columns] with values translated through the language map.
func buildLangSheet(src *Sheet, primary *Column, locCols []*Column, langMap map[string]string) *Sheet {
	cols := append([]*Column{primary}, locCols...)
	out := &Sheet{Name: src.Name, Cols: cols}

	for _, row := range src.Rows {
		dst := map[string]any{primary.Name: row[primary.Name]}
		for _, col := range locCols {
			raw := row[col.Name]
			if col.IsArray {
				elems := toAnySlice(raw)
				translated := make([]any, len(elems))
				for i, el := range elems {
					translated[i] = translate(langMap, el)
				}
				dst[col.Name] = translated
			} else {
				dst[col.Name] = translate(langMap, raw)
			}
		}
		out.Rows = append(out.Rows, dst)
	}
	return out
}

func translate(langMap map[string]string, v any) string {
	s := fmt.Sprintf("%v", v)
	if t, ok := langMap[s]; ok {
		return t
	}
	return s
}

func kstNow(layout string) string {
	return time.Now().UTC().Add(9 * time.Hour).Format(layout)
}

func joinAll(parts []string) string {
	out := ""
	for _, p := range parts {
		out += p
	}
	return out
}
