package main

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"io"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/types/dynamicpb"
)

// sample sheet: header / type / desc / data rows, with an inline array column,
// a localized column, a '#'-comment column, and an "eof" terminator.
func sampleRaw() [][]string {
	return [][]string{
		{"ItemID", "Name", "Reward", "Price", "#Memo"},
		{"int", "LocalizeString", "array<int>", "float", "string"},
		{"id", "display name", "rewards", "cost", "note"},
		{"1", "ITEM_SWORD", "[10, 20]", "9.5", "ignore me"},
		{"2", "ITEM_SHIELD", "[30, 40]", "1,200.5", "x"},
		{"", "stop here", "0", "0", ""},
		{"3", "after eof", "0", "0", ""},
	}
}

func TestSchemaParsing(t *testing.T) {
	s, err := newSheet("Item", sampleRaw())
	if err != nil {
		t.Fatalf("newSheet: %v", err)
	}

	// Reward + Reward_1 merge into one array column; #Memo dropped.
	wantCols := []struct {
		name      string
		typ       string
		isArray   bool
		localized bool
	}{
		{"ItemID", "int", false, false},
		{"Name", "string", false, true},
		{"Reward", "int", true, false},
		{"Price", "float", false, false},
	}
	if len(s.Cols) != len(wantCols) {
		t.Fatalf("cols = %d, want %d (%+v)", len(s.Cols), len(wantCols), s.Cols)
	}
	for i, w := range wantCols {
		c := s.Cols[i]
		if c.Name != w.name || c.Type != w.typ || c.IsArray != w.isArray || c.Localized != w.localized {
			t.Errorf("col %d = %+v, want %v", i, c, w)
		}
	}

	// Two data rows before the empty-first-cell terminator.
	if len(s.Rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(s.Rows))
	}

	r0 := s.Rows[0]
	if r0["ItemID"].(int64) != 1 {
		t.Errorf("ItemID = %v, want 1", r0["ItemID"])
	}
	if got := r0["Reward"].([]any); len(got) != 2 || got[0].(int64) != 10 || got[1].(int64) != 20 {
		t.Errorf("Reward = %v, want [10 20]", got)
	}

	// Inline "[a,b,c]" literals expand into array elements.
	raw := sampleRaw()
	raw[0] = []string{"ItemID", "Tags"}
	raw[1] = []string{"int", "array<int>"}
	raw[2] = []string{"id", "tags"}
	raw[3] = []string{"1", "[10, 20, 30]"}
	raw[4] = []string{"2", "[]"}
	raw[5] = []string{"3", "5"} // bare value still works
	raw = raw[:6]
	inline, err := newSheet("Inline", raw)
	if err != nil {
		t.Fatalf("inline newSheet: %v", err)
	}
	if got := inline.Rows[0]["Tags"].([]any); len(got) != 3 || got[2].(int64) != 30 {
		t.Errorf("inline Tags row0 = %v, want [10 20 30]", got)
	}
	if got := inline.Rows[1]["Tags"]; got != nil {
		if s, ok := got.([]any); !ok || len(s) != 0 {
			t.Errorf("inline Tags row1 = %v, want empty", got)
		}
	}
	if got := inline.Rows[2]["Tags"].([]any); len(got) != 1 || got[0].(int64) != 5 {
		t.Errorf("inline Tags row2 = %v, want [5]", got)
	}
	// Currency formatting (commas) stripped on float parse.
	if r0 := s.Rows[1]; r0["Price"].(float64) != 1200.5 {
		t.Errorf("Price = %v, want 1200.5", r0["Price"])
	}
}

func TestCryptoPipelineRoundTrip(t *testing.T) {
	a, err := newAES128("96C7CF3BC0A8008CD6B62137A854D9AB", "0AA124F335C3E5CF1F483AD74F7306E2")
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte("hello \x00\x01\x02 protobuf binary payload")

	body, err := a.encodeAndEncrypt(raw)
	if err != nil {
		t.Fatal(err)
	}

	// Reverse: AES decrypt → base64 → gunzip → base64 → raw.
	b64gz, err := a.decrypt(body)
	if err != nil {
		t.Fatal(err)
	}
	gz, err := base64.StdEncoding.DecodeString(b64gz)
	if err != nil {
		t.Fatal(err)
	}
	zr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		t.Fatal(err)
	}
	b64raw, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	got, err := base64.StdEncoding.DecodeString(string(b64raw))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, raw) {
		t.Fatalf("round trip = %q, want %q", got, raw)
	}
}

func TestSerializeSheetUnmarshal(t *testing.T) {
	s, err := newSheet("Item", sampleRaw())
	if err != nil {
		t.Fatal(err)
	}
	// Drop localized cols like the data export does.
	dataCols, _ := splitLocalized(s.Cols)
	data := &Sheet{Name: s.Name, Cols: dataCols, Rows: s.Rows}

	_, bin, err := serializeSheet(data)
	if err != nil {
		t.Fatal(err)
	}

	// Rebuild the descriptor independently and decode the binary.
	fdp := buildFileDescriptor(data.Name, uniqueCols(dataCols))
	fd, err := protodesc.NewFile(fdp, nil)
	if err != nil {
		t.Fatal(err)
	}
	tableDesc := fd.Messages().ByName("Item")
	msg := dynamicpb.NewMessage(tableDesc)
	if err := proto.Unmarshal(bin, msg); err != nil {
		t.Fatal(err)
	}

	rows := msg.Get(tableDesc.Fields().ByName("Rows")).List()
	if rows.Len() != 2 {
		t.Fatalf("decoded rows = %d, want 2", rows.Len())
	}
	row0 := rows.Get(0).Message()
	rowDesc := tableDesc.ParentFile().Messages().ByName("CItem")
	if id := row0.Get(rowDesc.Fields().ByName("ItemID")).Int(); id != 1 {
		t.Errorf("ItemID = %d, want 1", id)
	}
	reward := row0.Get(rowDesc.Fields().ByName("Reward")).List()
	if reward.Len() != 2 || reward.Get(0).Int() != 10 || reward.Get(1).Int() != 20 {
		t.Errorf("Reward decoded wrong: len=%d", reward.Len())
	}
}
