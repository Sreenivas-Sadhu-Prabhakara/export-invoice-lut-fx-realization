package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/export-invoice-lut-fx-realization/internal/ledger"
)

// maxBodyBytes caps every request body; one entry is a few hundred bytes.
const maxBodyBytes = 1 << 20

// Server is the local web interface and its JSON API over one Store. All of it
// is same-origin on the loopback address; nothing is sent anywhere else.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
	safe  http.Handler
	now   func() time.Time
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux(), now: time.Now}
	s.mux.Handle("GET /", http.FileServerFS(ui))
	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/board", s.handleBoard)
	s.mux.HandleFunc("GET /api/board.csv", s.handleBoardCSV)
	s.mux.HandleFunc("POST /api/entry", s.handleEntry)
	// Another web page open in the same browser must not be able to post
	// entries here (a forged settings entry could make overdue money read green).
	s.safe = http.NewCrossOriginProtection().Handler(s.mux)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.safe.ServeHTTP(w, r)
}

// today is taken at the moment of each request, so a page left open overnight
// does not keep yesterday's date.
func (s *Server) today() time.Time { return ledger.Day(s.now()) }

type entryView struct {
	Entry   ledger.Entry      `json:"entry"`
	Live    bool              `json:"live"`
	Summary string            `json:"summary"`
	Form    ledger.EntryInput `json:"form"`
	Status  string            `json:"status"`
}

type liveInvoice struct {
	Number   string `json:"number"`
	Currency string `json:"currency"`
	Label    string `json:"label"`
}

type stateResponse struct {
	Today      string          `json:"today"`
	DataFile   string          `json:"dataFile"`
	Currencies []string        `json:"currencies"`
	Params     ledger.Params   `json:"params"`
	Defaults   ledger.Params   `json:"defaults"`
	Sources    []ledger.Source `json:"sources"`
	Entries    []entryView     `json:"entries"`
	Invoices   []liveInvoice   `json:"invoices"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	out := stateResponse{Today: ledger.FormatDate(s.today()), DataFile: s.store.Path(), Currencies: ledger.Currencies(),
		Defaults: ledger.DefaultParams(), Sources: ledger.Sources(), Entries: []entryView{}, Invoices: []liveInvoice{}}
	s.store.Read(func(l *ledger.Ledger) {
		live := l.Live()
		out.Params = live.Params
		corrected := map[int]int{}
		voided := map[int]int{}
		for _, e := range l.Entries {
			if e.Supersedes > 0 {
				corrected[e.Supersedes] = e.Seq
			}
			if e.Void != nil {
				voided[e.Void.Target] = e.Seq
			}
		}
		for i := len(l.Entries) - 1; i >= 0; i-- { // newest first
			e := l.Entries[i]
			v := entryView{Entry: e, Live: live.IsLive(e.Seq), Summary: e.Summary(), Form: e.AsInput(), Status: "current"}
			switch {
			case corrected[e.Seq] > 0:
				v.Status = fmt.Sprintf("superseded by entry %d", corrected[e.Seq])
			case voided[e.Seq] > 0:
				v.Status = fmt.Sprintf("voided by entry %d", voided[e.Seq])
			case e.Kind == ledger.KindVoid:
				v.Status = "void"
			}
			if e.Kind == ledger.KindSettings && e.Seq != latestSettings(l) {
				v.Live, v.Status = false, "replaced by later settings"
			}
			out.Entries = append(out.Entries, v)
		}
		for _, e := range live.Board(s.today()).Rows {
			out.Invoices = append(out.Invoices, liveInvoice{Number: e.Number, Currency: e.Currency,
				Label: fmt.Sprintf("%s (%s, %s outstanding)", e.Number, e.Buyer, e.Outstanding)})
		}
	})
	writeJSON(w, http.StatusOK, out)
}

func latestSettings(l *ledger.Ledger) int {
	seq := 0
	for _, e := range l.Entries {
		if e.Kind == ledger.KindSettings {
			seq = e.Seq
		}
	}
	return seq
}

func (s *Server) asOf(r *http.Request) (time.Time, error) {
	raw := strings.TrimSpace(r.URL.Query().Get("asOf"))
	if raw == "" {
		return s.today(), nil
	}
	return ledger.ParseDate(raw)
}

func (s *Server) board(r *http.Request) (ledger.Board, error) {
	asOf, err := s.asOf(r)
	if err != nil {
		return ledger.Board{}, err
	}
	var b ledger.Board
	s.store.Read(func(l *ledger.Ledger) { b = l.Live().Board(asOf) })
	return b, nil
}

func (s *Server) handleBoard(w http.ResponseWriter, r *http.Request) {
	b, err := s.board(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, b)
}

func (s *Server) handleBoardCSV(w http.ResponseWriter, r *http.Request) {
	b, err := s.board(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var buf bytes.Buffer
	if err := ledger.WriteBoardCSV(&buf, b); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="export-realisation-board-%s.csv"`, b.AsOf))
	_, _ = w.Write(buf.Bytes())
}

type entryResponse struct {
	Saved   bool         `json:"saved"`
	Entry   ledger.Entry `json:"entry"`
	Changes []string     `json:"changes"`
}

// handleEntry appends one entry. With ?preview=1 it saves nothing and only
// says which invoices the entry would change, so a correction can be checked
// before it goes into the log.
func (s *Server) handleEntry(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	var in ledger.EntryInput
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("could not read the entry: %w", err))
		return
	}
	preview := r.URL.Query().Get("preview") == "1"
	now := s.now()
	var saved ledger.Entry
	before, after, err := s.store.Write(preview, func(l *ledger.Ledger) error {
		e, err := l.Append(in, now)
		saved = e
		return err
	})
	if err != nil {
		status := http.StatusBadRequest
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			status = http.StatusRequestEntityTooLarge
		}
		writeError(w, status, err)
		return
	}
	day := ledger.Day(now)
	writeJSON(w, http.StatusOK, entryResponse{Saved: !preview, Entry: saved,
		Changes: ledger.Changes(before.Live().Board(day), after.Live().Board(day))})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(true)
	_ = enc.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
