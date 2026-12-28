// Package ledger is the export-invoice log and everything derived from it: LUT
// cover, the FEMA realisation clock, the rule 96A GST clock and rupee values at
// logged exchange rates. Nothing in it touches the network or the disk.
//
// The log is append-only. An invoice, receipt, rate, LUT or settings change is
// recorded once and never edited or deleted; a correction is a new entry that
// names the one it supersedes, and a void is a new entry that names the one it
// cancels, each with a reason. Every figure on the board is derived by
// replaying the log, so there is no stored running total to drift.
package ledger

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Kind is what an entry records.
type Kind string

const (
	KindInvoice  Kind = "invoice"
	KindReceipt  Kind = "receipt"
	KindRate     Kind = "rate"
	KindLUT      Kind = "lut"
	KindVoid     Kind = "void"
	KindSettings Kind = "settings"
)

// FormatVersion is the data file's layout version.
const FormatVersion = 1

// Ledger is the whole data file.
type Ledger struct {
	Version int     `json:"version"`
	Entries []Entry `json:"entries"`
}

// New is an empty log.
func New() *Ledger { return &Ledger{Version: FormatVersion, Entries: []Entry{}} }

// Entry is one line of the log. RecordedAt is when it was typed into this
// tool; the dates inside the payload are the dates the user asserts for the
// event itself. The two are never mixed.
type Entry struct {
	Seq        int      `json:"seq"`
	Kind       Kind     `json:"kind"`
	RecordedAt string   `json:"recordedAt"`
	Supersedes int      `json:"supersedes,omitempty"`
	Note       string   `json:"note,omitempty"`
	Invoice    *Invoice `json:"invoice,omitempty"`
	Receipt    *Receipt `json:"receipt,omitempty"`
	Rate       *Rate    `json:"rate,omitempty"`
	LUT        *LUT     `json:"lut,omitempty"`
	Void       *Void    `json:"void,omitempty"`
	Settings   *Params  `json:"settings,omitempty"`
}

// Invoice is one export invoice. Amount is in minor units of Currency.
type Invoice struct {
	Number       string `json:"number"`
	Date         string `json:"date"`
	Supply       string `json:"supply"`             // "goods" or "services"
	ShipDate     string `json:"shipDate,omitempty"` // goods: shipment, or sale from an overseas warehouse
	Buyer        string `json:"buyer"`
	Currency     string `json:"currency"`
	Amount       int64  `json:"amount"`
	SettledINR   bool   `json:"settledINR,omitempty"` // a foreign-currency invoice settled in rupees
	Route        string `json:"route"`                // "lut" or "igst"
	ExpectedDate string `json:"expectedDate,omitempty"`
	BankMonths   int    `json:"bankMonths,omitempty"` // realisation period your AD bank confirmed
	ExtendedTo   string `json:"extendedTo,omitempty"` // date the AD bank extended realisation to
}

// Receipt is one inward remittance as the bank credited it (FIRA/FIRC or bank
// advice). Amount is foreign minor units; INRCredited is paise.
type Receipt struct {
	Ref         string       `json:"ref"`
	Date        string       `json:"date"`
	Currency    string       `json:"currency"`
	Amount      int64        `json:"amount"`
	INRCredited int64        `json:"inrCredited"`
	Remitter    string       `json:"remitter,omitempty"`
	Allocations []Allocation `json:"allocations"`
}

// Allocation is part of a receipt applied to one invoice.
type Allocation struct {
	Invoice string `json:"invoice"`
	Amount  int64  `json:"amount"`
}

// Rate is a logged exchange rate: Rate4/10^4 rupees for Per units of Currency.
type Rate struct {
	Date     string `json:"date"`
	Currency string `json:"currency"`
	Rate4    int64  `json:"rate4"`
	Per      int64  `json:"per"`
	Source   string `json:"source"`
}

// LUT is one Letter of Undertaking (FORM GST RFD-11) for a financial year.
type LUT struct {
	FY      string `json:"fy"`
	ARN     string `json:"arn"`
	FiledOn string `json:"filedOn"`
}

// Void cancels a live entry.
type Void struct {
	Target int `json:"target"`
}

// ---------- what the interface sends ----------

// EntryInput is an entry as typed: money as text, so the comma and decimal
// rules are applied in one place.
type EntryInput struct {
	Kind       Kind          `json:"kind"`
	Supersedes int           `json:"supersedes"`
	Note       string        `json:"note"`
	Invoice    *InvoiceInput `json:"invoice"`
	Receipt    *ReceiptInput `json:"receipt"`
	Rate       *RateInput    `json:"rate"`
	LUT        *LUT          `json:"lut"`
	Void       *Void         `json:"void"`
	Settings   *Params       `json:"settings"`
}

// InvoiceInput is an invoice as typed.
type InvoiceInput struct {
	Number       string `json:"number"`
	Date         string `json:"date"`
	Supply       string `json:"supply"`
	ShipDate     string `json:"shipDate"`
	Buyer        string `json:"buyer"`
	Currency     string `json:"currency"`
	Amount       string `json:"amount"`
	SettledINR   bool   `json:"settledINR"`
	Route        string `json:"route"`
	ExpectedDate string `json:"expectedDate"`
	BankMonths   int    `json:"bankMonths"`
	ExtendedTo   string `json:"extendedTo"`
}

// ReceiptInput is a receipt as typed.
type ReceiptInput struct {
	Ref         string            `json:"ref"`
	Date        string            `json:"date"`
	Currency    string            `json:"currency"`
	Amount      string            `json:"amount"`
	INRCredited string            `json:"inrCredited"`
	Remitter    string            `json:"remitter"`
	Allocations []AllocationInput `json:"allocations"`
}

// AllocationInput is an allocation as typed.
type AllocationInput struct {
	Invoice string `json:"invoice"`
	Amount  string `json:"amount"`
}

// RateInput is a rate as typed.
type RateInput struct {
	Date     string `json:"date"`
	Currency string `json:"currency"`
	Rate     string `json:"rate"`
	Per      int64  `json:"per"`
	Source   string `json:"source"`
}

// Build turns typed input into an entry, parsing every amount.
func (in EntryInput) Build() (Entry, error) {
	e := Entry{Kind: in.Kind, Supersedes: in.Supersedes, Note: strings.TrimSpace(in.Note)}
	switch in.Kind {
	case KindInvoice:
		if in.Invoice == nil {
			return e, errors.New("the invoice details are missing")
		}
		v := in.Invoice
		cur := strings.ToUpper(strings.TrimSpace(v.Currency))
		exp, err := Exponent(cur)
		if err != nil {
			return e, err
		}
		amount, err := ParseDecimal(v.Amount, exp)
		if err != nil {
			return e, fmt.Errorf("invoice amount: %w", err)
		}
		e.Invoice = &Invoice{Number: strings.TrimSpace(v.Number), Date: strings.TrimSpace(v.Date), Supply: v.Supply,
			ShipDate: strings.TrimSpace(v.ShipDate), Buyer: strings.TrimSpace(v.Buyer), Currency: cur, Amount: amount,
			SettledINR: v.SettledINR && cur != "INR", Route: v.Route, ExpectedDate: strings.TrimSpace(v.ExpectedDate),
			BankMonths: v.BankMonths, ExtendedTo: strings.TrimSpace(v.ExtendedTo)}
	case KindReceipt:
		if in.Receipt == nil {
			return e, errors.New("the receipt details are missing")
		}
		v := in.Receipt
		cur := strings.ToUpper(strings.TrimSpace(v.Currency))
		exp, err := Exponent(cur)
		if err != nil {
			return e, err
		}
		amount, err := ParseDecimal(v.Amount, exp)
		if err != nil {
			return e, fmt.Errorf("amount received: %w", err)
		}
		inr := amount
		if cur != "INR" {
			if inr, err = ParseDecimal(v.INRCredited, 2); err != nil {
				return e, fmt.Errorf("rupees credited: %w", err)
			}
		}
		r := &Receipt{Ref: strings.TrimSpace(v.Ref), Date: strings.TrimSpace(v.Date), Currency: cur, Amount: amount,
			INRCredited: inr, Remitter: strings.TrimSpace(v.Remitter), Allocations: []Allocation{}}
		for i, a := range v.Allocations {
			if strings.TrimSpace(a.Invoice) == "" && strings.TrimSpace(a.Amount) == "" {
				continue
			}
			part, err := ParseDecimal(a.Amount, exp)
			if err != nil {
				return e, fmt.Errorf("allocation %d: %w", i+1, err)
			}
			r.Allocations = append(r.Allocations, Allocation{Invoice: strings.TrimSpace(a.Invoice), Amount: part})
		}
		e.Receipt = r
	case KindRate:
		if in.Rate == nil {
			return e, errors.New("the rate details are missing")
		}
		v := in.Rate
		rate4, err := ParseDecimal(v.Rate, RatePlaces)
		if err != nil {
			return e, fmt.Errorf("rate: %w", err)
		}
		e.Rate = &Rate{Date: strings.TrimSpace(v.Date), Currency: strings.ToUpper(strings.TrimSpace(v.Currency)),
			Rate4: rate4, Per: v.Per, Source: strings.TrimSpace(v.Source)}
	case KindLUT:
		if in.LUT == nil {
			return e, errors.New("the LUT details are missing")
		}
		l := *in.LUT
		l.FY, l.ARN, l.FiledOn = strings.TrimSpace(l.FY), strings.TrimSpace(l.ARN), strings.TrimSpace(l.FiledOn)
		e.LUT = &l
	case KindVoid:
		if in.Void == nil {
			return e, errors.New("say which entry to void")
		}
		v := *in.Void
		e.Void = &v
	case KindSettings:
		if in.Settings == nil {
			return e, errors.New("the settings are missing")
		}
		p := *in.Settings
		e.Settings = &p
	default:
		return e, fmt.Errorf("%q is not a kind of entry", in.Kind)
	}
	return e, nil
}

// Append validates an entry against the log as it stands and adds it. The log
// is changed only if the entry is accepted.
func (l *Ledger) Append(in EntryInput, now time.Time) (Entry, error) {
	e, err := in.Build()
	if err != nil {
		return Entry{}, err
	}
	e.Seq = len(l.Entries) + 1
	e.RecordedAt = now.Format(time.RFC3339)
	if err := l.Live().check(e, Day(now)); err != nil {
		return Entry{}, err
	}
	l.Entries = append(l.Entries, e)
	return e, nil
}

// Verify re-checks a loaded log entry by entry, as though each had just been
// typed on the day it was recorded, and names the first one that fails. A
// hand-edited or damaged file is refused instead of opening as something else.
func (l *Ledger) Verify() error {
	if l.Version != FormatVersion {
		return fmt.Errorf("the data file is layout version %d; this build reads version %d", l.Version, FormatVersion)
	}
	replay := New()
	for i, e := range l.Entries {
		if e.Seq != i+1 {
			return fmt.Errorf("entry %d is numbered %d: the log has been reordered or cut", i+1, e.Seq)
		}
		at, err := time.Parse(time.RFC3339, e.RecordedAt)
		if err != nil {
			return fmt.Errorf("entry %d has no readable recording time", e.Seq)
		}
		if err := replay.Live().check(e, Day(at)); err != nil {
			return fmt.Errorf("entry %d does not check: %w", e.Seq, err)
		}
		replay.Entries = append(replay.Entries, e)
	}
	return nil
}

// ---------- the live state ----------

// Live is what the log says now: the current version of every chain that has
// not been voided. It is derived only from which entries supersede or void
// which, never from the order entries sit in, so a correction recorded late
// gives the same state as one recorded in order.
type Live struct {
	Params   Params
	Invoices map[string]Entry // by Norm(number)
	Receipts []Entry
	Rates    []Entry
	LUTs     []Entry
	head     map[int]Entry
	all      map[int]Entry
}

// Live replays the log.
func (l *Ledger) Live() *Live {
	dead := map[int]bool{}
	all := map[int]Entry{}
	for _, e := range l.Entries {
		all[e.Seq] = e
		if e.Supersedes > 0 {
			dead[e.Supersedes] = true
		}
		if e.Kind == KindVoid && e.Void != nil {
			dead[e.Void.Target] = true
		}
	}
	lv := &Live{Params: DefaultParams(), Invoices: map[string]Entry{}, head: map[int]Entry{}, all: all}
	settingsSeq := 0
	for _, e := range l.Entries {
		if dead[e.Seq] || e.Kind == KindVoid {
			continue
		}
		lv.head[e.Seq] = e
		switch e.Kind {
		case KindInvoice:
			lv.Invoices[Norm(e.Invoice.Number)] = e
		case KindReceipt:
			lv.Receipts = append(lv.Receipts, e)
		case KindRate:
			lv.Rates = append(lv.Rates, e)
		case KindLUT:
			lv.LUTs = append(lv.LUTs, e)
		case KindSettings:
			if e.Seq > settingsSeq {
				settingsSeq, lv.Params = e.Seq, *e.Settings
			}
		}
	}
	return lv
}

// allocated sums what live receipts apply to an invoice, leaving out one
// receipt entry (the one being corrected) when skip is its seq.
func (lv *Live) allocated(number string, skip int) int64 {
	var sum int64
	for _, r := range lv.Receipts {
		if r.Seq == skip {
			continue
		}
		for _, a := range r.Receipt.Allocations {
			if Norm(a.Invoice) == Norm(number) {
				sum += a.Amount
			}
		}
	}
	return sum
}

func (lv *Live) check(e Entry, today time.Time) error {
	if e.Supersedes > 0 || e.Kind == KindVoid {
		if len(e.Note) < 3 {
			return errors.New("say why: a correction or void needs a short reason, kept with it in the log")
		}
	}
	var target Entry
	if e.Supersedes > 0 {
		t, ok := lv.head[e.Supersedes]
		if !ok {
			return fmt.Errorf("entry %d is not a current entry: it was already corrected or voided, or does not exist", e.Supersedes)
		}
		if t.Kind != e.Kind {
			return fmt.Errorf("entry %d is a %s; a correction must be of the same kind", e.Supersedes, t.Kind)
		}
		target = t
	}
	notFuture := func(what, s string) error {
		d, err := ParseDate(s)
		if err != nil {
			return fmt.Errorf("%s: %w", what, err)
		}
		if d.After(today) {
			return fmt.Errorf("%s %s is after today (%s); record it on or after the day it happens", what, s, FormatDate(today))
		}
		return nil
	}

	switch e.Kind {
	case KindInvoice:
		return lv.checkInvoice(e, target, notFuture)
	case KindReceipt:
		return lv.checkReceipt(e, target, notFuture)
	case KindRate:
		r := e.Rate
		if r == nil {
			return errors.New("the rate details are missing")
		}
		if _, err := Exponent(r.Currency); err != nil || r.Currency == "INR" {
			return fmt.Errorf("%q: log rates for foreign currencies only", r.Currency)
		}
		if r.Per != 1 && r.Per != 100 {
			return errors.New("a rate is quoted per 1 or per 100 units (yen is often quoted per 100)")
		}
		if r.Rate4 <= 0 {
			return errors.New("a rate must be more than zero")
		}
		if err := notFuture("rate date", r.Date); err != nil {
			return err
		}
		if r.Source == "" {
			return errors.New("say where the rate comes from (your bank's rate, a reference rate, the rate on the invoice)")
		}
		for _, o := range lv.Rates {
			if o.Seq != e.Supersedes && o.Rate.Currency == r.Currency && o.Rate.Date == r.Date {
				return fmt.Errorf("a %s rate for %s is already logged (entry %d); correct that one instead", r.Currency, r.Date, o.Seq)
			}
		}
	case KindLUT:
		l := e.LUT
		if l == nil {
			return errors.New("the LUT details are missing")
		}
		_, end, err := ParseFY(l.FY)
		if err != nil {
			return err
		}
		if l.ARN == "" {
			return errors.New("the ARN from the acknowledgement is needed")
		}
		if err := notFuture("LUT filing date", l.FiledOn); err != nil {
			return err
		}
		if mustDate(l.FiledOn).After(end) {
			return fmt.Errorf("an LUT for %s cannot be filed after 31 March of that year", l.FY)
		}
		for _, o := range lv.LUTs {
			if o.Seq != e.Supersedes && o.LUT.FY == l.FY {
				return fmt.Errorf("an LUT for %s is already recorded (entry %d); correct that one instead", l.FY, o.Seq)
			}
		}
	case KindVoid:
		if e.Void == nil {
			return errors.New("say which entry to void")
		}
		t, ok := lv.head[e.Void.Target]
		if !ok {
			return fmt.Errorf("entry %d is not a current entry: it was already corrected or voided, or does not exist", e.Void.Target)
		}
		if t.Kind == KindSettings {
			return errors.New("settings are not voided: record new settings instead")
		}
		if t.Kind == KindInvoice {
			if got := lv.allocated(t.Invoice.Number, 0); got > 0 {
				return fmt.Errorf("invoice %s has %s of receipts applied to it; correct those receipts first", t.Invoice.Number, Money(got, t.Invoice.Currency))
			}
		}
	case KindSettings:
		if e.Settings == nil {
			return errors.New("the settings are missing")
		}
		return e.Settings.Validate()
	default:
		return fmt.Errorf("%q is not a kind of entry", e.Kind)
	}
	return nil
}

func (lv *Live) checkInvoice(e Entry, target Entry, notFuture func(string, string) error) error {
	v := e.Invoice
	if v == nil {
		return errors.New("the invoice details are missing")
	}
	key := Norm(v.Number)
	if key == "" {
		return errors.New("the invoice number needs at least one letter or digit")
	}
	if err := notFuture("invoice date", v.Date); err != nil {
		return err
	}
	if v.Supply != "goods" && v.Supply != "services" {
		return errors.New("say whether the invoice is for goods or services")
	}
	if v.Route != "lut" && v.Route != "igst" {
		return errors.New("say whether the invoice went out under LUT (no IGST) or with IGST paid")
	}
	if _, err := Exponent(v.Currency); err != nil {
		return err
	}
	if v.Supply == "services" && v.ShipDate != "" {
		return errors.New("a services invoice has no shipment date: the FEMA clock runs from the invoice date")
	}
	if v.ShipDate != "" {
		if err := notFuture("shipment date", v.ShipDate); err != nil {
			return err
		}
		if mustDate(v.ShipDate).Before(mustDate(v.Date)) {
			return errors.New("the shipment date is before the invoice date; check both")
		}
	}
	for _, d := range []struct{ what, s string }{{"expected date", v.ExpectedDate}, {"extended date", v.ExtendedTo}} {
		if d.s == "" {
			continue
		}
		t, err := ParseDate(d.s)
		if err != nil {
			return fmt.Errorf("%s: %w", d.what, err)
		}
		if t.Before(mustDate(v.Date)) {
			return fmt.Errorf("the %s is before the invoice date", d.what)
		}
	}
	if v.BankMonths < 0 || v.BankMonths > 60 {
		return errors.New("the period your bank confirmed must be between 1 and 60 months, or left empty")
	}
	if e.Supersedes == 0 {
		if o, ok := lv.Invoices[key]; ok {
			return fmt.Errorf("invoice %q is already recorded as %q (entry %d); numbers are compared without case, spaces or punctuation. Correct that entry instead", v.Number, o.Invoice.Number, o.Seq)
		}
		return nil
	}
	old := target.Invoice
	if Norm(old.Number) != key {
		return fmt.Errorf("a correction keeps the invoice number %q; to change the number, void the invoice and record it again", old.Number)
	}
	got := lv.allocated(old.Number, 0)
	if got > 0 && old.Currency != v.Currency {
		return fmt.Errorf("receipts in %s are applied to this invoice; correct those receipts before changing its currency", old.Currency)
	}
	if got > v.Amount {
		return fmt.Errorf("receipts of %s are already applied to this invoice, more than the corrected amount %s", Money(got, v.Currency), Money(v.Amount, v.Currency))
	}
	return nil
}

func (lv *Live) checkReceipt(e Entry, target Entry, notFuture func(string, string) error) error {
	r := e.Receipt
	if r == nil {
		return errors.New("the receipt details are missing")
	}
	if Norm(r.Ref) == "" {
		return errors.New("the bank reference (FIRA/FIRC or advice number) is needed")
	}
	if err := notFuture("date credited", r.Date); err != nil {
		return err
	}
	if _, err := Exponent(r.Currency); err != nil {
		return err
	}
	if r.Amount <= 0 || r.INRCredited <= 0 {
		return errors.New("the amount received and the rupees credited must both be more than zero")
	}
	if r.Currency == "INR" && r.INRCredited != r.Amount {
		return errors.New("a rupee receipt credits exactly its own amount")
	}
	for _, o := range lv.Receipts {
		if o.Seq != e.Supersedes && Norm(o.Receipt.Ref) == Norm(r.Ref) {
			return fmt.Errorf("bank reference %q is already recorded as %q (entry %d); one remittance is recorded once", r.Ref, o.Receipt.Ref, o.Seq)
		}
	}
	var sum int64
	seen := map[string]bool{}
	for _, a := range r.Allocations {
		inv, ok := lv.Invoices[Norm(a.Invoice)]
		if !ok {
			return fmt.Errorf("no current invoice %q to apply this receipt to", a.Invoice)
		}
		if seen[Norm(a.Invoice)] {
			return fmt.Errorf("invoice %q appears twice in this receipt; put it once", a.Invoice)
		}
		seen[Norm(a.Invoice)] = true
		if inv.Invoice.Currency != r.Currency {
			return fmt.Errorf("invoice %s is in %s and this receipt is in %s; a receipt settles invoices in its own currency only", inv.Invoice.Number, inv.Invoice.Currency, r.Currency)
		}
		if a.Amount <= 0 {
			return fmt.Errorf("the amount applied to %s must be more than zero", inv.Invoice.Number)
		}
		left := inv.Invoice.Amount - lv.allocated(inv.Invoice.Number, e.Supersedes)
		if a.Amount > left {
			return fmt.Errorf("invoice %s has only %s left to realise; %s would over-realise it", inv.Invoice.Number, Money(left, r.Currency), Money(a.Amount, r.Currency))
		}
		sum += a.Amount
	}
	if sum > r.Amount {
		return fmt.Errorf("the allocations add up to %s, more than the %s received", Money(sum, r.Currency), Money(r.Amount, r.Currency))
	}
	return nil
}

// Entry returns any entry by its number, live or not.
func (lv *Live) Entry(seq int) (Entry, bool) {
	e, ok := lv.all[seq]
	return e, ok
}

// IsLive says whether an entry is the current version of its chain.
func (lv *Live) IsLive(seq int) bool {
	_, ok := lv.head[seq]
	return ok
}

// AsInput turns an entry back into typed form, so a correction starts from
// the values being corrected.
func (e Entry) AsInput() EntryInput {
	in := EntryInput{Kind: e.Kind, Note: e.Note, LUT: e.LUT, Void: e.Void, Settings: e.Settings}
	plain := func(v int64, cur string) string {
		exp, _ := Exponent(cur)
		return strings.ReplaceAll(FormatMinor(v, exp, false), ",", "")
	}
	switch {
	case e.Invoice != nil:
		v := e.Invoice
		in.Invoice = &InvoiceInput{Number: v.Number, Date: v.Date, Supply: v.Supply, ShipDate: v.ShipDate, Buyer: v.Buyer,
			Currency: v.Currency, Amount: plain(v.Amount, v.Currency), SettledINR: v.SettledINR, Route: v.Route,
			ExpectedDate: v.ExpectedDate, BankMonths: v.BankMonths, ExtendedTo: v.ExtendedTo}
	case e.Receipt != nil:
		v := e.Receipt
		in.Receipt = &ReceiptInput{Ref: v.Ref, Date: v.Date, Currency: v.Currency, Amount: plain(v.Amount, v.Currency),
			INRCredited: plain(v.INRCredited, "INR"), Remitter: v.Remitter, Allocations: []AllocationInput{}}
		for _, a := range v.Allocations {
			in.Receipt.Allocations = append(in.Receipt.Allocations, AllocationInput{Invoice: a.Invoice, Amount: plain(a.Amount, v.Currency)})
		}
	case e.Rate != nil:
		v := e.Rate
		in.Rate = &RateInput{Date: v.Date, Currency: v.Currency, Rate: FormatMinor(v.Rate4, RatePlaces, false), Per: v.Per, Source: v.Source}
	}
	return in
}

// Summary is one line describing an entry, for the log.
func (e Entry) Summary() string {
	switch {
	case e.Invoice != nil:
		v := e.Invoice
		return fmt.Sprintf("Invoice %s of %s, %s, %s to %s, %s", v.Number, v.Date, v.Supply, Money(v.Amount, v.Currency), v.Buyer, map[string]string{"lut": "under LUT", "igst": "IGST paid"}[v.Route])
	case e.Receipt != nil:
		v := e.Receipt
		var parts []string
		for _, a := range v.Allocations {
			parts = append(parts, fmt.Sprintf("%s %s", a.Invoice, Money(a.Amount, v.Currency)))
		}
		applied := "not applied to any invoice"
		if len(parts) > 0 {
			applied = "applied to " + strings.Join(parts, ", ")
		}
		return fmt.Sprintf("Receipt %s credited %s: %s = %s, %s", v.Ref, v.Date, Money(v.Amount, v.Currency), Rupees(v.INRCredited), applied)
	case e.Rate != nil:
		v := e.Rate
		return fmt.Sprintf("Rate %s on %s (%s)", RateText(v.Rate4, v.Per, v.Currency), v.Date, v.Source)
	case e.LUT != nil:
		return fmt.Sprintf("LUT for %s, ARN %s, filed %s", e.LUT.FY, e.LUT.ARN, e.LUT.FiledOn)
	case e.Void != nil:
		return fmt.Sprintf("Void of entry %d", e.Void.Target)
	case e.Settings != nil:
		p := e.Settings
		return fmt.Sprintf("Settings: FEMA %d / %d months (rupee) from %s, caution %d, rule 96A goods %d, services %d from %s, %d days to pay; amber %d days, stale rate %d days, LUT reminder %d days",
			p.FEMAMonths, p.FEMAMonthsINR, p.FEMARegimeStart, p.CautionMonths, p.GoodsExportMonths, p.ServicesMonths, p.ServicesFEMAFrom, p.GraceDays, p.DueSoonDays, p.StaleRateDays, p.LUTRenewDays)
	}
	return string(e.Kind)
}
