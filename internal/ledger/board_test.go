package ledger

import (
	"bytes"
	"encoding/json"
	"math/rand"
	"strings"
	"testing"
	"time"
)

var today = time.Date(2027, 6, 30, 10, 0, 0, 0, time.UTC)

type book struct {
	t *testing.T
	l *Ledger
}

func newBook(t *testing.T) *book { return &book{t, New()} }

func (b *book) add(in EntryInput) Entry {
	b.t.Helper()
	e, err := b.l.Append(in, today)
	if err != nil {
		b.t.Fatalf("append %s: %v", in.Kind, err)
	}
	return e
}

func (b *book) refuse(in EntryInput, says string) {
	b.t.Helper()
	_, err := b.l.Append(in, today)
	if err == nil || !strings.Contains(err.Error(), says) {
		b.t.Fatalf("append %s: error %v, want one saying %q", in.Kind, err, says)
	}
}

func inv(number, date, supply, ship, cur, amount, route string) EntryInput {
	return EntryInput{Kind: KindInvoice, Invoice: &InvoiceInput{Number: number, Date: date, Supply: supply, ShipDate: ship,
		Buyer: "Buyer", Currency: cur, Amount: amount, Route: route}}
}

func rcpt(ref, date, cur, amount, inr string, allocs ...string) EntryInput {
	r := &ReceiptInput{Ref: ref, Date: date, Currency: cur, Amount: amount, INRCredited: inr}
	for i := 0; i+1 < len(allocs); i += 2 {
		r.Allocations = append(r.Allocations, AllocationInput{Invoice: allocs[i], Amount: allocs[i+1]})
	}
	return EntryInput{Kind: KindReceipt, Receipt: r}
}

func rate(date, cur, r string, per int64) EntryInput {
	return EntryInput{Kind: KindRate, Rate: &RateInput{Date: date, Currency: cur, Rate: r, Per: per, Source: "bank TT buying"}}
}

func lut(fy, filed string) EntryInput {
	return EntryInput{Kind: KindLUT, LUT: &LUT{FY: fy, ARN: "AD290326000123X", FiledOn: filed}}
}

func (b *book) board(asOf string) Board { return b.l.Live().Board(mustDate(asOf)) }

func (b *book) row(asOf, number string) Row {
	b.t.Helper()
	for _, r := range b.board(asOf).Rows {
		if r.Number == number {
			return r
		}
	}
	b.t.Fatalf("no row %s", number)
	return Row{}
}

func hasFlag(r Row, level, text string) bool {
	for _, f := range r.Flags {
		if f.Level == level && strings.Contains(f.Text, text) {
			return true
		}
	}
	return false
}

// Mislead 1: a wrong FEMA due date (wrong basis, wrong period, a guessed
// period for an old export, an extension ignored).
func TestFEMADueDates(t *testing.T) {
	b := newBook(t)
	b.add(lut("2026-27", "2026-04-02"))
	b.add(inv("S-1", "2026-10-15", "services", "", "USD", "12,500.00", "lut"))
	b.add(inv("G-1", "2026-10-10", "goods", "2026-10-20", "USD", "8000", "lut"))
	b.add(inv("R-1", "2026-11-01", "services", "", "INR", "5,00,000", "lut"))
	settled := inv("S-2", "2026-11-01", "services", "", "USD", "100", "lut")
	settled.Invoice.SettledINR = true
	b.add(settled)
	b.add(inv("OLD-1", "2026-06-10", "services", "", "USD", "1000", "lut"))
	banked := inv("OLD-2", "2026-06-10", "services", "", "USD", "1000", "lut")
	banked.Invoice.BankMonths = 9
	b.add(banked)
	ext := inv("S-3", "2026-10-15", "services", "", "USD", "100", "lut")
	ext.Invoice.ExtendedTo = "2027-10-31"
	b.add(ext)
	b.add(inv("G-2", "2026-12-01", "goods", "", "USD", "100", "lut"))

	asOf := "2026-12-29"
	want := map[string]string{"S-1": "2027-07-15", "G-1": "2027-07-20", "R-1": "2027-11-01", "S-2": "2027-11-01",
		"OLD-1": "", "OLD-2": "2027-03-10", "S-3": "2027-10-31", "G-2": ""}
	for n, due := range want {
		if got := b.row(asOf, n).FEMADue; got != due {
			t.Errorf("%s FEMA due %q, want %q", n, got, due)
		}
	}
	old := b.row(asOf, "OLD-1")
	if old.Level == "green" || !hasFlag(old, "amber", "for your AD bank to confirm") {
		t.Errorf("an old export with no confirmed period must not read on time: %+v", old)
	}
	if !hasFlag(b.row(asOf, "G-2"), "amber", "Not shipped yet") {
		t.Error("unshipped goods not flagged")
	}
	if r := b.row("2027-07-16", "S-1"); r.Level != "red" || !hasFlag(r, "red", "FEMA realisation overdue") {
		t.Errorf("S-1 the day after due: %+v", r.Flags)
	}
	if r := b.row("2027-07-15", "S-1"); hasFlag(r, "red", "FEMA realisation overdue") {
		t.Error("the due date itself is still in time")
	}
	if r := b.row("2027-06-20", "S-1"); !hasFlag(r, "amber", "due in 25 days") {
		t.Errorf("due-soon: %+v", r.Flags)
	}
	// more than a year past due: advance or LC only
	if r := b.row("2028-07-16", "S-1"); !hasFlag(r, "red", "full advance") {
		t.Errorf("caution: %+v", r.Flags)
	}
	if r := b.row("2028-07-15", "S-1"); hasFlag(r, "red", "full advance") {
		t.Error("caution triggered on the anniversary itself")
	}
}

// Mislead 2: an invoice called covered by an LUT that was filed after it, or
// that ran out; no LUT at all reading as nothing to worry about.
func TestLUTCover(t *testing.T) {
	b := newBook(t)
	if s := b.board("2026-12-29").LUT; s.Level != "red" || !strings.Contains(s.Text, "No LUT recorded") {
		t.Errorf("no LUT: %+v", s)
	}
	b.add(lut("2026-27", "2026-05-10"))
	b.add(inv("A", "2026-05-09", "services", "", "USD", "100", "lut")) // a day before filing
	b.add(inv("B", "2026-05-10", "services", "", "USD", "100", "lut")) // filing day
	b.add(inv("C", "2027-04-02", "services", "", "USD", "100", "lut")) // next year, nothing filed
	b.add(inv("D", "2026-05-09", "services", "", "USD", "100", "igst"))
	asOf := "2027-04-05"
	if r := b.row(asOf, "A"); !hasFlag(r, "red", "No LUT on record covers 2026-05-09") {
		t.Errorf("A: %+v", r.Flags)
	}
	if r := b.row(asOf, "B"); r.LUT == "" || hasFlag(r, "red", "No LUT") {
		t.Errorf("B should be covered: %+v", r)
	}
	if r := b.row(asOf, "C"); !hasFlag(r, "red", "No LUT on record covers") {
		t.Errorf("C: %+v", r.Flags)
	}
	if r := b.row(asOf, "D"); hasFlag(r, "red", "No LUT") || !strings.Contains(r.GSTClock, "IGST paid") {
		t.Errorf("an IGST-paid invoice needs no LUT: %+v", r)
	}
	if s := b.board(asOf).LUT; s.Level != "red" {
		t.Errorf("April with no LUT: %+v", s)
	}
	s := b.board("2027-03-10").LUT
	if s.Level != "amber" || !strings.Contains(strings.Join(s.Notes, " "), "next year's") {
		t.Errorf("renewal reminder: %+v", s)
	}
	b.add(lut("2027-28", "2027-03-20"))
	if s := b.board("2027-03-25").LUT; s.Level != "green" || !strings.Contains(strings.Join(s.Notes, " "), "Next year's is recorded") {
		t.Errorf("renewed: %+v", s)
	}
	// filed in March for next year: covers from 1 April, not from filing
	if r := b.row("2027-04-05", "C"); hasFlag(r, "red", "No LUT") {
		t.Errorf("C after the renewal: %+v", r.Flags)
	}
	b.refuse(lut("2027-28", "2027-03-21"), "already recorded")
	b.refuse(lut("2028-29", "2027-07-01"), "after today")
}

// Rule 96A: the GST clock runs separately from the FEMA clock.
func TestRule96AClocks(t *testing.T) {
	b := newBook(t)
	b.add(lut("2025-26", "2025-04-01"))
	b.add(lut("2026-27", "2026-04-01"))
	b.add(inv("G", "2026-10-31", "goods", "", "USD", "100", "lut"))
	b.add(inv("GL", "2026-06-30", "goods", "2026-10-15", "USD", "100", "lut"))
	b.add(inv("S", "2026-10-15", "services", "", "USD", "100", "lut")) // FEMA 9 months < 1 year: 1 year wins
	b.add(inv("SR", "2026-10-15", "services", "", "INR", "100", "lut"))
	ext := inv("SX", "2026-10-15", "services", "", "USD", "100", "lut")
	ext.Invoice.ExtendedTo = "2027-12-31" // FEMA extended past 1 year: the later one wins
	b.add(ext)
	b.add(inv("S24", "2024-07-01", "services", "", "USD", "100", "lut")) // before 10 July 2024: 1 year only

	if r := b.row("2027-01-31", "G"); !strings.Contains(r.GSTClock, "2027-01-31") || hasFlag(r, "red", "Not exported") {
		t.Errorf("G on its limit: %+v", r)
	}
	if r := b.row("2027-02-01", "G"); !hasFlag(r, "red", "IGST with interest was payable by 2027-02-15") {
		t.Errorf("G after its limit: %+v", r.Flags)
	}
	if r := b.row("2026-12-29", "GL"); !hasFlag(r, "red", "after the 3 months limit of 2026-09-30") {
		t.Errorf("GL: %+v", r.Flags)
	}
	if r := b.row("2026-12-29", "S"); !strings.Contains(r.GSTClock, "2027-10-15") {
		t.Errorf("S clock: %s", r.GSTClock)
	}
	if r := b.row("2026-12-29", "SX"); !strings.Contains(r.GSTClock, "2027-12-31") {
		t.Errorf("SX clock: %s", r.GSTClock)
	}
	if r := b.row("2025-01-01", "S24"); !strings.Contains(r.GSTClock, "2025-07-01") {
		t.Errorf("S24 clock: %s", r.GSTClock)
	}
	// money that arrives after the 96A limit still leaves the tax as having been payable
	b.add(rcpt("FIRA-1", "2027-06-20", "USD", "100", "8300", "S", "100"))
	if r := b.row("2027-10-16", "S"); hasFlag(r, "red", "Payment not received") {
		t.Errorf("paid in time: %+v", r.Flags)
	}
	b.refuse(rcpt("FIRA-2", "2027-06-21", "USD", "100", "8300", "SR", "100"), "own currency only")
}

func TestRule96ALateMoneyAndWithdrawal(t *testing.T) {
	l := New()
	at := time.Date(2028, 1, 10, 0, 0, 0, 0, time.UTC)
	must := func(in EntryInput) {
		if _, err := l.Append(in, at); err != nil {
			t.Fatal(err)
		}
	}
	must(lut("2026-27", "2026-04-01"))
	must(lut("2027-28", "2027-04-01"))
	must(inv("S", "2026-10-15", "services", "", "USD", "100", "lut"))
	must(rcpt("F1", "2027-11-01", "USD", "100", "8300", "S", "100"))
	b := l.Live().Board(mustDate("2027-12-01"))
	r := b.Rows[0]
	if !hasFlag(r, "red", "Payment not received in full by 2027-10-15") || !hasFlag(r, "red", "arrived later") {
		t.Errorf("late money: %+v", r.Flags)
	}
	if b.LUT.Level != "amber" || !strings.Contains(strings.Join(b.LUT.Notes, " "), "deemed withdrawn") {
		t.Errorf("an LUT with unpaid rule 96A tax must not read plain green: %+v", b.LUT)
	}
}

// Mislead 3: wrong rupee values — a missing rate read as zero, a stale rate
// used silently, yen quoted per 100.
func TestConversionAtLoggedRates(t *testing.T) {
	b := newBook(t)
	b.add(lut("2026-27", "2026-04-01"))
	b.add(inv("U", "2026-10-15", "services", "", "USD", "12,500.00", "lut"))
	r := b.row("2026-12-29", "U")
	if r.BookedINR != "" || !hasFlag(r, "amber", "rupee value not computed") || r.EstimateRate != "no rate logged" {
		t.Errorf("no rate must say so, not show Rs 0: %+v", r)
	}
	b.add(rate("2026-10-01", "USD", "82.5000", 1))
	if r := b.row("2026-12-29", "U"); !hasFlag(r, "amber", "14 days before the invoice") || r.BookedINR != "Rs 10,31,250.00" {
		t.Errorf("stale rate: %+v", r)
	}
	b.add(rate("2026-10-15", "USD", "83.0000", 1))
	b.add(rate("2026-10-20", "USD", "84.0000", 1)) // after the invoice: not the booking rate
	r = b.row("2026-12-29", "U")
	if r.BookedINR != "Rs 10,37,500.00" || hasFlag(r, "amber", "days before") {
		t.Errorf("booking: %+v", r)
	}
	if r.EstimateINR != "Rs 10,50,000.00" || !strings.Contains(r.EstimateRate, "2026-10-20") {
		t.Errorf("estimate at latest rate: %s at %s", r.EstimateINR, r.EstimateRate)
	}
	// part received: USD 5,000 credited as Rs 4,22,500.00 (84.50)
	b.add(rcpt("FIRA-9", "2026-12-01", "USD", "5,000", "4,22,500.00", "U", "5000"))
	r = b.row("2026-12-29", "U")
	if r.RealisedINR != "Rs 4,22,500.00" || r.FXDiff != "Rs 7,500.00" || r.Outstanding != "USD 7,500.00" {
		t.Errorf("realised %s diff %s out %s", r.RealisedINR, r.FXDiff, r.Outstanding)
	}
	b.add(inv("J", "2026-11-02", "services", "", "JPY", "15,00,000", "lut"))
	b.add(rate("2026-11-02", "JPY", "55.2300", 100))
	if r := b.row("2026-12-29", "J"); r.BookedINR != "Rs 8,28,450.00" {
		t.Errorf("yen per 100: %s", r.BookedINR)
	}
	b.refuse(rate("2026-11-03", "JPY", "55.23", 10), "per 1 or per 100")
	b.refuse(rate("2026-11-02", "JPY", "55.30", 100), "already logged")
	b.refuse(rate("2026-11-03", "INR", "1", 1), "foreign currencies only")
	b.refuse(rate("2026-11-03", "USD", "83.123456", 1), "decimals")
	noSource := rate("2026-11-03", "USD", "83", 1)
	noSource.Rate.Source = ""
	b.refuse(noSource, "where the rate comes from")
}

// Mislead 4: receipts that make an invoice look realised when it is not.
func TestReceiptAllocation(t *testing.T) {
	b := newBook(t)
	b.add(inv("A", "2026-10-15", "services", "", "USD", "1000", "igst"))
	b.add(inv("B", "2026-10-16", "services", "", "USD", "2000", "igst"))
	b.add(inv("E", "2026-10-16", "services", "", "EUR", "500", "igst"))
	b.refuse(rcpt("F1", "2026-11-01", "USD", "500", "41000", "E", "500"), "own currency only")
	b.refuse(rcpt("F1", "2026-11-01", "USD", "1500", "124000", "A", "1500"), "only USD 1,000.00 left")
	b.refuse(rcpt("F1", "2026-11-01", "USD", "500", "41000", "A", "300", "B", "300"), "more than the USD 500.00 received")
	b.refuse(rcpt("F1", "2026-11-01", "USD", "500", "41000", "Z-9", "300"), "no current invoice")
	b.refuse(rcpt("F1", "2026-11-01", "USD", "500", "41000", "A", "100", "a", "100"), "appears twice")
	b.refuse(rcpt("F1", "2027-07-01", "USD", "500", "41000"), "after today")
	// one wire across two invoices, rupees split exactly
	b.add(rcpt("FIRA/001", "2026-11-01", "USD", "1,000.00", "83,333.33", "A", "333.33", "B", "666.67"))
	b.refuse(rcpt("fira 001", "2026-11-02", "USD", "10", "830", "A", "10"), "already recorded")
	a, bb := b.row("2026-12-29", "A"), b.row("2026-12-29", "B")
	if a.RealisedINR != "Rs 27,777.50" || bb.RealisedINR != "Rs 55,555.83" {
		t.Errorf("split: %s + %s", a.RealisedINR, bb.RealisedINR)
	}
	// a receipt dated after the as-of date does not count yet
	if r := b.row("2026-10-31", "A"); r.Realised != "USD 0.00" {
		t.Errorf("as of before the credit: %s", r.Realised)
	}
	// unallocated money is shown, and the invoice still reads unrealised
	b.add(rcpt("FIRA-2", "2026-11-05", "USD", "700", "58100"))
	board := b.board("2026-12-29")
	if len(board.Unallocated) != 1 || board.Unallocated[0].Amount != "USD 700.00" {
		t.Errorf("unallocated: %+v", board.Unallocated)
	}
	for _, x := range board.Exposure {
		if x.Currency == "USD" && (x.Unallocated != "USD 700.00" || x.Outstanding != "USD 2,000.00") {
			t.Errorf("USD exposure: %+v", x)
		}
	}
	if len(board.Exposure) != 2 {
		t.Errorf("currencies must stay apart: %+v", board.Exposure)
	}
}

// Mislead 5: an empty or failed state reading as all clear.
func TestEmptyBoardIsNotAllClear(t *testing.T) {
	b := newBook(t).board("2026-12-29")
	if b.Empty == "" || !strings.Contains(b.Empty, "not that nothing is due") || b.LUT.Level != "red" {
		t.Errorf("empty board: %+v", b)
	}
}

// Mislead 6: history rewritten by an edit, or a late correction giving a
// different answer from one recorded in order.
func TestAppendOnlyCorrections(t *testing.T) {
	b := newBook(t)
	b.add(rate("2026-10-15", "USD", "83", 1))
	first := b.add(inv("INV-001", "2026-10-15", "services", "", "USD", "1000", "igst"))
	b.refuse(inv("inv 001", "2026-10-16", "services", "", "USD", "10", "igst"), `already recorded as "INV-001"`)
	fix := inv("INV-001", "2026-10-15", "services", "", "USD", "1200", "igst")
	fix.Supersedes = first.Seq
	b.refuse(fix, "say why")
	fix.Note = "amount typo"
	second := b.add(fix)
	b.refuse(fix, "not a current entry") // cannot correct a superseded entry twice
	if r := b.row("2026-12-29", "INV-001"); r.Amount != "USD 1,200.00" || r.Seq != second.Seq {
		t.Errorf("correction: %+v", r)
	}
	if len(b.l.Entries) != 3 || b.l.Entries[1].Invoice.Amount != 100000 {
		t.Error("the original must stay in the log")
	}
	renumber := inv("INV-002", "2026-10-15", "services", "", "USD", "1200", "igst")
	renumber.Supersedes, renumber.Note = second.Seq, "wrong number"
	b.refuse(renumber, "keeps the invoice number")

	b.add(rcpt("F1", "2026-11-01", "USD", "1000", "83000", "INV-001", "1000"))
	shrink := inv("INV-001", "2026-10-15", "services", "", "USD", "900", "igst")
	shrink.Supersedes, shrink.Note = second.Seq, "credit note"
	b.refuse(shrink, "more than the corrected amount")
	recur := inv("INV-001", "2026-10-15", "services", "", "EUR", "1200", "igst")
	recur.Supersedes, recur.Note = second.Seq, "currency"
	b.refuse(recur, "before changing its currency")
	b.refuse(EntryInput{Kind: KindVoid, Note: "dup", Void: &Void{Target: second.Seq}}, "correct those receipts first")
	b.refuse(EntryInput{Kind: KindVoid, Note: "x", Void: &Void{Target: 1}}, "say why")
	b.refuse(inv("INV-009", "2027-07-01", "services", "", "USD", "10", "igst"), "after today")

	// correcting a rate names the invoices it moves
	before := b.l.Live().Board(Day(today))
	cr := rate("2026-10-15", "USD", "83.5", 1)
	cr.Supersedes, cr.Note = 1, "wrong rate typed"
	b.add(cr)
	changes := Changes(before, b.l.Live().Board(Day(today)))
	if len(changes) != 1 || !strings.Contains(changes[0], "INV-001: booked at Rs 99,600.00 -> Rs 1,00,200.00") {
		t.Errorf("changes: %v", changes)
	}
}

func TestReplayOrderDoesNotMatter(t *testing.T) {
	b := newBook(t)
	b.add(lut("2026-27", "2026-04-01"))
	b.add(rate("2026-10-15", "USD", "83", 1))
	b.add(inv("A", "2026-10-15", "services", "", "USD", "1000", "lut"))
	b.add(inv("B", "2026-10-15", "goods", "2026-10-20", "USD", "1000", "lut"))
	b.add(rcpt("F2", "2026-12-01", "USD", "400", "33600", "A", "400"))
	b.add(rcpt("F1", "2026-11-01", "USD", "300", "24900", "A", "299.99", "B", "0.01")) // recorded late, dated earlier
	cr := rate("2026-10-15", "USD", "83.25", 1)
	cr.Supersedes, cr.Note = 2, "fix"
	b.add(cr)
	want, _ := json.Marshal(b.board("2026-12-29"))
	for i := 0; i < 20; i++ {
		shuffled := &Ledger{Version: FormatVersion, Entries: append([]Entry(nil), b.l.Entries...)}
		rand.New(rand.NewSource(int64(i))).Shuffle(len(shuffled.Entries), func(x, y int) {
			shuffled.Entries[x], shuffled.Entries[y] = shuffled.Entries[y], shuffled.Entries[x]
		})
		got, _ := json.Marshal(shuffled.Live().Board(mustDate("2026-12-29")))
		if !bytes.Equal(got, want) {
			t.Fatalf("board differs when the log is replayed in another order")
		}
	}
	if r := b.row("2026-11-15", "A"); r.Realised != "USD 299.99" {
		t.Errorf("as of mid-November only the earlier-dated receipt counts: %s", r.Realised)
	}
}

func TestVerifyRefusesDamagedLog(t *testing.T) {
	b := newBook(t)
	b.add(inv("A", "2026-10-15", "services", "", "USD", "1000", "igst"))
	b.add(rcpt("F1", "2026-11-01", "USD", "1000", "83000", "A", "1000"))
	if err := b.l.Verify(); err != nil {
		t.Fatalf("a good log: %v", err)
	}
	raw, _ := json.Marshal(b.l)
	// over-allocate by editing the file by hand
	bad := strings.Replace(string(raw), `"amount":100000}]`, `"amount":200000}]`, 1)
	var l Ledger
	if err := json.Unmarshal([]byte(bad), &l); err != nil {
		t.Fatal(err)
	}
	if err := l.Verify(); err == nil || !strings.Contains(err.Error(), "entry 2") {
		t.Errorf("hand-edited log: %v", err)
	}
	cut := &Ledger{Version: FormatVersion, Entries: b.l.Entries[1:]}
	if err := cut.Verify(); err == nil {
		t.Error("a log missing its first entry was accepted")
	}
	if err := (&Ledger{Version: 9}).Verify(); err == nil {
		t.Error("unknown version accepted")
	}
}

func TestSettingsAreLogged(t *testing.T) {
	b := newBook(t)
	b.add(inv("S", "2026-10-15", "services", "", "USD", "100", "igst"))
	p := DefaultParams()
	p.FEMAMonths = 6
	b.add(EntryInput{Kind: KindSettings, Settings: &p})
	if r := b.row("2026-12-29", "S"); r.FEMADue != "2027-04-15" {
		t.Errorf("after settings change: %s", r.FEMADue)
	}
	p.FEMAMonths = 0
	b.refuse(EntryInput{Kind: KindSettings, Settings: &p}, "between 1 and 60")
	if len(b.l.Entries) != 2 {
		t.Error("the settings change must be in the log")
	}
}

func TestBoardCSV(t *testing.T) {
	b := newBook(t)
	x := inv("=1+1", "2026-10-15", "services", "", "USD", "100", "lut")
	b.add(x)
	var buf bytes.Buffer
	if err := WriteBoardCSV(&buf, b.board("2026-12-29")); err != nil {
		t.Fatal(err)
	}
	s := buf.String()
	if !strings.Contains(s, "'=1+1") || !strings.Contains(s, "RED: No LUT on record") {
		t.Errorf("csv: %s", s)
	}
}

// Review: a correction to the rupees a bank credited, or to the latest rate,
// moves the FX difference and the outstanding estimate; the preview must name
// them instead of saying nothing changes (trap 24).
func TestPreviewNamesRupeeChanges(t *testing.T) {
	b := newBook(t)
	b.add(rate("2026-10-14", "USD", "83.25", 1))
	latest := b.add(rate("2026-12-26", "USD", "85.10", 1))
	b.add(inv("EXP-001", "2026-10-15", "goods", "2026-10-20", "USD", "12,500.00", "igst"))
	fira := b.add(rcpt("FIRA-1", "2026-12-20", "USD", "5,000.00", "4,24,500.00", "EXP-001", "5000"))

	before := b.l.Live().Board(Day(today))
	fix := fira.AsInput()
	fix.Supersedes, fix.Note = fira.Seq, "bank advice says 4,42,500"
	fix.Receipt.INRCredited = "442500.00"
	b.add(fix)
	changes := Changes(before, b.l.Live().Board(Day(today)))
	if len(changes) != 1 || !strings.Contains(changes[0], "rupees received Rs 4,24,500.00 -> Rs 4,42,500.00") ||
		!strings.Contains(changes[0], "FX difference Rs 8,250.00 -> Rs 26,250.00") {
		t.Errorf("receipt rupee correction preview: %v", changes)
	}

	before = b.l.Live().Board(Day(today))
	cr := latest.AsInput()
	cr.Supersedes, cr.Note = latest.Seq, "typo, was 81.50"
	cr.Rate.Rate = "81.5000"
	b.add(cr)
	changes = Changes(before, b.l.Live().Board(Day(today)))
	if len(changes) != 1 || !strings.Contains(changes[0], "outstanding rupee estimate Rs 6,38,250.00 -> Rs 6,11,250.00") {
		t.Errorf("latest-rate correction preview: %v", changes)
	}
}

// Review: a currency whose open invoices all lack a rate has no rupee total;
// it must not read "Rs 0.00".
func TestExposureWithNoRateIsNotZero(t *testing.T) {
	b := newBook(t)
	b.add(inv("EU-1", "2026-10-15", "services", "", "EUR", "3,000.00", "igst"))
	b.add(rate("2026-10-15", "USD", "83", 1))
	b.add(inv("US-1", "2026-10-15", "services", "", "USD", "100", "igst"))
	b.add(inv("US-2", "2026-10-15", "services", "", "USD", "50", "igst"))
	for _, x := range b.board("2026-12-29").Exposure {
		switch x.Currency {
		case "EUR":
			if strings.Contains(x.EstimateINR, "Rs 0.00") || !strings.Contains(x.EstimateINR, "not computed") {
				t.Errorf("EUR estimate with no rate: %q", x.EstimateINR)
			}
		case "USD":
			if x.EstimateINR != "Rs 12,450.00" {
				t.Errorf("USD estimate: %q", x.EstimateINR)
			}
		}
	}
}
