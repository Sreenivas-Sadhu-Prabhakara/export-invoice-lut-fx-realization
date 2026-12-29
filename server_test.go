package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/sreenivas-sadhu-prabhakara/export-invoice-lut-fx-realization/internal/ledger"
	"time"
)

func testServer(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	srv := NewServer(store, fstest.MapFS{"index.html": {Data: []byte("<p>ok</p>")}})
	srv.now = func() time.Time { return time.Date(2026, 12, 29, 11, 0, 0, 0, time.Local) }
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	return ts, path
}

func post(t *testing.T, ts *httptest.Server, path, body string) (int, map[string]any) {
	t.Helper()
	res, err := http.Post(ts.URL+path, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

func get(t *testing.T, ts *httptest.Server, path string) (int, string) {
	t.Helper()
	res, err := http.Get(ts.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(raw)
}

func TestEntryRoundTripAndPreview(t *testing.T) {
	ts, path := testServer(t)
	code, out := post(t, ts, "/api/entry", `{"kind":"invoice","invoice":{"number":"EX-1","date":"2026-10-15","supply":"services","buyer":"Acme","currency":"USD","amount":"12,500.00","route":"lut"}}`)
	if code != 200 || out["saved"] != true {
		t.Fatalf("save: %d %v", code, out)
	}
	code, out = post(t, ts, "/api/entry", `{"kind":"rate","rate":{"date":"2026-10-15","currency":"USD","rate":"1,5","per":1,"source":"bank"}}`)
	if code != 400 || !strings.Contains(out["error"].(string), `"1,5"`) {
		t.Fatalf("bad comma: %d %v", code, out)
	}
	code, out = post(t, ts, "/api/entry?preview=1", `{"kind":"rate","rate":{"date":"2026-10-15","currency":"USD","rate":"83","per":1,"source":"bank"}}`)
	if code != 200 || out["saved"] != false || !strings.Contains(out["changes"].([]any)[0].(string), "EX-1: booked at (none) -> Rs 10,37,500.00") {
		t.Fatalf("preview: %d %v", code, out)
	}
	raw, _ := os.ReadFile(path)
	if strings.Contains(string(raw), `"rate"`) {
		t.Fatal("a preview must not save")
	}
	if code, _ := post(t, ts, "/api/entry", `{"kind":"invoice","bogus":1}`); code != 400 {
		t.Fatalf("unknown field accepted: %d", code)
	}
	code, body := get(t, ts, "/api/board?asOf=2026-12-29")
	if code != 200 || !strings.Contains(body, "No LUT on record covers 2026-10-15") {
		t.Fatalf("board: %s", body)
	}
	if code, _ := get(t, ts, "/api/board?asOf=29/12/2026"); code != 400 {
		t.Fatal("a bad as-of date must be refused")
	}
	code, body = get(t, ts, "/api/board.csv")
	if code != 200 || !strings.Contains(body, "EX-1") || !strings.Contains(body, "2026-12-29") {
		t.Fatalf("csv: %d %s", code, body)
	}
	code, body = get(t, ts, "/api/state")
	if code != 200 || !strings.Contains(body, `"amount":"12500.00"`) || !strings.Contains(body, "rbi.org.in") {
		t.Fatalf("state: %s", body)
	}
	// restart: the saved entry is still there
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	store.Read(func(l *ledger.Ledger) {
		if len(l.Entries) != 1 {
			t.Fatalf("after restart: %d entries", len(l.Entries))
		}
	})
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("data file mode %v", info.Mode().Perm())
	}
}

func TestDamagedFilesRefused(t *testing.T) {
	dir := t.TempDir()
	cases := map[string]string{
		"empty":     "",
		"cut":       `{"version":1,"entries":[{"seq":1,`,
		"notours":   `{"hello":"world"}`,
		"tampered":  `{"version":1,"entries":[{"seq":1,"kind":"rate","recordedAt":"2026-12-29T10:00:00Z","rate":{"date":"2026-12-01","currency":"USD","rate4":0,"per":1,"source":"x"}}]}`,
		"reordered": `{"version":1,"entries":[{"seq":2,"kind":"lut","recordedAt":"2026-12-29T10:00:00Z","lut":{"fy":"2026-27","arn":"A","filedOn":"2026-04-01"}}]}`,
	}
	for name, body := range cases {
		path := filepath.Join(dir, name+".json")
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenStore(path); err == nil {
			t.Errorf("%s file opened", name)
		}
		if raw, _ := os.ReadFile(path); string(raw) != body {
			t.Errorf("%s file was changed by a failed open", name)
		}
	}
}

func TestRefusedEntryLeavesFileAlone(t *testing.T) {
	ts, path := testServer(t)
	post(t, ts, "/api/entry", `{"kind":"lut","lut":{"fy":"2026-27","arn":"AD1","filedOn":"2026-04-01"}}`)
	before, _ := os.ReadFile(path)
	if code, _ := post(t, ts, "/api/entry", `{"kind":"lut","lut":{"fy":"2026-27","arn":"AD2","filedOn":"2026-04-02"}}`); code != 400 {
		t.Fatal("a second LUT for the year was accepted")
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("a refused entry changed the file")
	}
}

// Review: another site open in the same browser must not be able to post an
// entry (a forged settings entry would push every FEMA due date out).
func TestCrossSitePostRefused(t *testing.T) {
	ts, path := testServer(t)
	body := `{"kind":"settings","settings":{"femaRegimeStart":"2026-10-01","femaMonths":60,"femaMonthsINR":60,"cautionMonths":60,"goodsExportMonths":3,"servicesMonths":60,"servicesFemaFrom":"2024-07-10","graceDays":15,"dueSoonDays":30,"staleRateDays":7,"lutRenewDays":30}}`
	req, _ := http.NewRequest("POST", ts.URL+"/api/entry", strings.NewReader(body))
	req.Header.Set("Content-Type", "text/plain")
	req.Header.Set("Origin", "https://evil.example")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-site post: status %d, want 403", res.StatusCode)
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("a refused cross-site post wrote the data file")
	}
	if code, _ := post(t, ts, "/api/entry", body); code != 200 {
		t.Fatalf("same-origin post: %d", code)
	}
}
