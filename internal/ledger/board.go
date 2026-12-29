package ledger

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Flag is one finding on an invoice, always with the rule it comes from.
type Flag struct {
	Level string `json:"level"` // "red", "amber" or "info"
	Text  string `json:"text"`
	Rule  string `json:"rule"`
}

// Row is one invoice as of a date.
type Row struct {
	Seq          int      `json:"seq"`
	Number       string   `json:"number"`
	Date         string   `json:"date"`
	Supply       string   `json:"supply"`
	ShipDate     string   `json:"shipDate"`
	Buyer        string   `json:"buyer"`
	Currency     string   `json:"currency"`
	Route        string   `json:"route"`
	Amount       string   `json:"amount"`
	Realised     string   `json:"realised"`
	Outstanding  string   `json:"outstanding"`
	OutMinor     int64    `json:"outstandingMinor"`
	ExpectedDate string   `json:"expectedDate"`
	FEMABasis    string   `json:"femaBasis"`
	FEMAPeriod   string   `json:"femaPeriod"`
	FEMADue      string   `json:"femaDue"` // empty when it cannot be known yet
	DaysToDue    *int     `json:"daysToDue"`
	GSTClock     string   `json:"gstClock"`
	LUT          string   `json:"lut"`
	BookRate     string   `json:"bookRate"`
	BookedINR    string   `json:"bookedINR"`
	RealisedINR  string   `json:"realisedINR"`
	FXDiff       string   `json:"fxDiff"`
	EstimateINR  string   `json:"estimateINR"`
	EstimateRate string   `json:"estimateRate"`
	Receipts     []string `json:"receipts"`
	Level        string   `json:"level"` // red, amber, green (open, on time) or done
	Flags        []Flag   `json:"flags"`
}

// LUTStatus is the cover on the as-of date itself.
type LUTStatus struct {
	Level string   `json:"level"`
	Text  string   `json:"text"`
	Rule  string   `json:"rule"`
	Notes []string `json:"notes"`
}

// Exposure is one currency's totals. Currencies are never added together.
type Exposure struct {
	Currency    string `json:"currency"`
	Invoices    int    `json:"invoices"`
	Invoiced    string `json:"invoiced"`
	Realised    string `json:"realised"`
	Outstanding string `json:"outstanding"`
	Overdue     string `json:"overdue"`
	Unallocated string `json:"unallocated"`
	EstimateINR string `json:"estimateINR"`
}

// Unallocated is money received but not applied to any invoice.
type Unallocated struct {
	Seq    int    `json:"seq"`
	Ref    string `json:"ref"`
	Date   string `json:"date"`
	Amount string `json:"amount"`
}

// Counts summarise the rows.
type Counts struct {
	Red   int `json:"red"`
	Amber int `json:"amber"`
	Green int `json:"green"`
	Done  int `json:"done"`
}

// Board is the whole picture on one date.
type Board struct {
	AsOf        string        `json:"asOf"`
	Params      Params        `json:"params"`
	LUT         LUTStatus     `json:"lut"`
	Rows        []Row         `json:"rows"`
	Counts      Counts        `json:"counts"`
	Exposure    []Exposure    `json:"exposure"`
	Unallocated []Unallocated `json:"unallocated"`
	Empty       string        `json:"empty"`
}

const (
	ruleFEMA     = "FEMA (Export and Import of Goods and Services) Regulations 2026, regulation 5(1)"
	ruleTransit  = "FEMA Regulations 2026, transitional provisions: exports before 1 October 2026 are left to the AD bank"
	ruleCaution  = "FEMA Regulations 2026 as amended: unrealised over 1 year after the due or extended date"
	rule96AGoods = "CGST Rules 2017, rule 96A(1)(a)"
	rule96ASvc   = "CGST Rules 2017, rule 96A(1)(b)"
	ruleLUT      = "CGST Rules 2017, rule 96A(1) and Notification 37/2017-Central Tax, clause (ii)"
	ruleWithdraw = "Notification 37/2017-Central Tax, clause (iii)"
	ruleOwnTerms = "your own credit terms, not a legal deadline"
	ruleRates    = "this tool's rate log"
)

// part is one receipt's contribution to one invoice.
type part struct {
	date   time.Time
	ref    string
	amount int64
	inr    int64
}

// parts lists what live receipts apply to an invoice, with each one's share of
// the rupees the bank credited.
func (lv *Live) parts(number string) []part {
	var out []part
	for _, r := range lv.Receipts {
		rc := r.Receipt
		var applied int64
		for _, a := range rc.Allocations {
			applied += a.Amount
		}
		var given int64
		for i, a := range rc.Allocations {
			share := Share(rc.INRCredited, a.Amount, rc.Amount)
			if applied == rc.Amount && i == len(rc.Allocations)-1 {
				share = rc.INRCredited - given // a fully applied receipt splits its rupees exactly
			}
			given += share
			if Norm(a.Invoice) == Norm(number) {
				out = append(out, part{date: mustDate(rc.Date), ref: rc.Ref, amount: a.Amount, inr: share})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].date.Before(out[j].date) })
	return out
}

func sumBy(parts []part, d time.Time) (amount, inr int64) {
	for _, p := range parts {
		if !p.date.After(d) {
			amount += p.amount
			inr += p.inr
		}
	}
	return
}

// rateOn is the latest logged rate for a currency dated on or before d.
func (lv *Live) rateOn(cur string, d time.Time) *Rate {
	var best *Rate
	for _, e := range lv.Rates {
		r := e.Rate
		if r.Currency != cur || mustDate(r.Date).After(d) {
			continue
		}
		if best == nil || r.Date > best.Date {
			best = r
		}
	}
	return best
}

// lutCovering is the LUT whose cover includes day d: from its filing date (or
// 1 April, if filed before the year began) to 31 March.
func (lv *Live) lutCovering(d time.Time) (*LUT, bool) {
	for _, e := range lv.LUTs {
		start, end, _ := ParseFY(e.LUT.FY)
		from := start
		if filed := mustDate(e.LUT.FiledOn); filed.After(from) {
			from = filed
		}
		if !d.Before(from) && !d.After(end) {
			return e.LUT, true
		}
	}
	return nil, false
}

func lutText(l *LUT) string {
	return fmt.Sprintf("LUT %s, ARN %s, filed %s", l.FY, l.ARN, l.FiledOn)
}

func plural(n int, one string) string {
	if n == 1 || n == -1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %ss", n, one)
}

// Board derives the picture on asOf. Receipts count only from the day the bank
// credited them, so a past or future date can be looked at too.
func (lv *Live) Board(asOf time.Time) Board {
	p := lv.Params
	b := Board{AsOf: FormatDate(asOf), Params: p, Rows: []Row{}, Exposure: []Exposure{}, Unallocated: []Unallocated{}}

	numbers := make([]string, 0, len(lv.Invoices))
	for k := range lv.Invoices {
		numbers = append(numbers, k)
	}
	sort.Strings(numbers)
	for _, k := range numbers {
		b.Rows = append(b.Rows, lv.row(lv.Invoices[k], asOf))
	}
	rank := map[string]int{"red": 0, "amber": 1, "green": 2, "done": 3}
	sort.SliceStable(b.Rows, func(i, j int) bool {
		a, c := b.Rows[i], b.Rows[j]
		if rank[a.Level] != rank[c.Level] {
			return rank[a.Level] < rank[c.Level]
		}
		return a.FEMADue < c.FEMADue
	})
	for _, r := range b.Rows {
		switch r.Level {
		case "red":
			b.Counts.Red++
		case "amber":
			b.Counts.Amber++
		case "green":
			b.Counts.Green++
		default:
			b.Counts.Done++
		}
	}
	if len(b.Rows) == 0 {
		b.Empty = "No invoices recorded yet. An empty board means nothing has been entered, not that nothing is due."
	}
	b.LUT = lv.lutStatus(asOf, b.Rows)
	b.Exposure, b.Unallocated = lv.exposure(asOf, b.Rows)
	return b
}

func (lv *Live) row(e Entry, asOf time.Time) Row {
	p := lv.Params
	inv := e.Invoice
	exp := currencies[inv.Currency]
	invDate := mustDate(inv.Date)
	parts := lv.parts(inv.Number)
	realised, realisedINR := sumBy(parts, asOf)
	out := inv.Amount - realised
	r := Row{Seq: e.Seq, Number: inv.Number, Date: inv.Date, Supply: inv.Supply, ShipDate: inv.ShipDate, Buyer: inv.Buyer,
		Currency: inv.Currency, Route: inv.Route, Amount: Money(inv.Amount, inv.Currency), Realised: Money(realised, inv.Currency),
		Outstanding: Money(out, inv.Currency), OutMinor: out, ExpectedDate: inv.ExpectedDate, Receipts: []string{}, Flags: []Flag{}}
	for _, pt := range parts {
		if !pt.date.After(asOf) {
			r.Receipts = append(r.Receipts, fmt.Sprintf("%s on %s: %s", pt.ref, FormatDate(pt.date), Money(pt.amount, inv.Currency)))
		}
	}
	add := func(level, text, rule string) { r.Flags = append(r.Flags, Flag{level, text, rule}) }

	// ---- the FEMA clock ----
	regime := mustDate(p.FEMARegimeStart)
	var basis time.Time
	hasBasis := true
	switch {
	case inv.Supply == "services":
		basis, r.FEMABasis = invDate, "invoice date "+inv.Date
	case inv.ShipDate != "":
		basis, r.FEMABasis = mustDate(inv.ShipDate), "shipment "+inv.ShipDate
	default:
		hasBasis, r.FEMABasis = false, "not shipped yet"
	}
	var due time.Time
	dueKnown := false
	if hasBasis {
		months := 0
		switch {
		case inv.BankMonths > 0:
			months, r.FEMAPeriod = inv.BankMonths, plural(inv.BankMonths, "month")+", as your AD bank confirmed"
		case !basis.Before(regime) && (inv.Currency == "INR" || inv.SettledINR):
			months, r.FEMAPeriod = p.FEMAMonthsINR, plural(p.FEMAMonthsINR, "month")+" (invoiced or settled in rupees)"
		case !basis.Before(regime):
			months, r.FEMAPeriod = p.FEMAMonths, plural(p.FEMAMonths, "month")
		default:
			r.FEMAPeriod = "not confirmed"
			add("amber", fmt.Sprintf("Exported before %s: the realisation period is for your AD bank to confirm. Enter the months it confirms to get a due date; until then this invoice has no FEMA due date, which is not the same as being on time.", p.FEMARegimeStart), ruleTransit)
		}
		if months > 0 {
			due, dueKnown = AddMonths(basis, months), true
			if inv.ExtendedTo != "" {
				if ext := mustDate(inv.ExtendedTo); ext.After(due) {
					due = ext
					r.FEMAPeriod += ", extended by the bank to " + inv.ExtendedTo
				} else {
					add("amber", fmt.Sprintf("The extension date %s is not after the due date %s, so it changes nothing; check what the bank granted.", inv.ExtendedTo, FormatDate(due)), ruleFEMA)
				}
			}
		}
	} else if out > 0 {
		add("amber", "Not shipped yet: the FEMA clock starts on the shipment date. Enter it when the goods leave.", ruleFEMA)
	}
	if dueKnown {
		r.FEMADue = FormatDate(due)
		days := DaysBetween(asOf, due)
		r.DaysToDue = &days
		switch {
		case out > 0 && asOf.After(due):
			add("red", fmt.Sprintf("FEMA realisation overdue: %s not received by %s (%s ago). Ask your AD bank about an extension or a reduction.", Money(out, inv.Currency), r.FEMADue, plural(-days, "day")), ruleFEMA)
			if !asOf.Before(regime) && asOf.After(AddMonths(due, p.CautionMonths)) {
				text := fmt.Sprintf("Unrealised more than %s after the due date: further exports only against full advance payment or an irrevocable letter of credit.", plural(p.CautionMonths, "month"))
				if basis.Before(regime) {
					text += " This export is from before " + p.FEMARegimeStart + ": confirm with your AD bank how this applies."
				}
				add("red", text, ruleCaution)
			}
		case out > 0 && days <= p.DueSoonDays:
			add("amber", fmt.Sprintf("FEMA realisation due in %s, on %s: %s still to come.", plural(days, "day"), r.FEMADue, Money(out, inv.Currency)), ruleFEMA)
		}
		var late int64
		for _, pt := range parts {
			if pt.date.After(due) && !pt.date.After(asOf) {
				late += pt.amount
			}
		}
		if late > 0 {
			add("amber", fmt.Sprintf("%s arrived after the due date %s. Check that the bank recorded an extension.", Money(late, inv.Currency), r.FEMADue), ruleFEMA)
		}
	}
	if out > 0 && inv.ExpectedDate != "" && asOf.After(mustDate(inv.ExpectedDate)) {
		add("amber", fmt.Sprintf("Expected by %s; %s has not arrived.", inv.ExpectedDate, Money(out, inv.Currency)), ruleOwnTerms)
	}

	// ---- the GST clock (rule 96A), only for exports under LUT ----
	if inv.Route == "igst" {
		r.GSTClock = "IGST paid on this invoice: no LUT and no rule 96A clock"
	} else {
		if l, ok := lv.lutCovering(invDate); ok {
			r.LUT = lutText(l)
		} else {
			add("red", fmt.Sprintf("No LUT on record covers %s. The LUT has to be furnished before export, for the financial year; without one, IGST was payable on this invoice.", inv.Date), ruleLUT)
		}
		if inv.Supply == "goods" {
			limit := AddMonths(invDate, p.GoodsExportMonths)
			payBy := limit.AddDate(0, 0, p.GraceDays)
			r.GSTClock = fmt.Sprintf("goods must leave India by %s", FormatDate(limit))
			switch {
			case inv.ShipDate == "" && asOf.After(limit):
				add("red", fmt.Sprintf("Not exported within %s of the invoice (by %s): IGST with interest was payable by %s.", plural(p.GoodsExportMonths, "month"), FormatDate(limit), FormatDate(payBy)), rule96AGoods)
			case inv.ShipDate != "" && mustDate(inv.ShipDate).After(limit):
				add("red", fmt.Sprintf("Exported on %s, after the %s limit of %s: IGST with interest was payable by %s.", inv.ShipDate, plural(p.GoodsExportMonths, "month"), FormatDate(limit), FormatDate(payBy)), rule96AGoods)
			case inv.ShipDate == "" && DaysBetween(asOf, limit) <= p.DueSoonDays:
				add("amber", fmt.Sprintf("Not shipped, and the goods must leave India by %s (%s).", FormatDate(limit), plural(DaysBetween(asOf, limit), "day")), rule96AGoods)
			}
		} else {
			limit := AddMonths(invDate, p.ServicesMonths)
			basisText := plural(p.ServicesMonths, "month") + " from the invoice"
			if !invDate.Before(mustDate(p.ServicesFEMAFrom)) {
				switch {
				case dueKnown && due.After(limit):
					limit, basisText = due, "the FEMA due date, which is later than "+plural(p.ServicesMonths, "month")
				case !dueKnown:
					basisText += "; it may be later once the FEMA period is known"
				}
			}
			payBy := limit.AddDate(0, 0, p.GraceDays)
			r.GSTClock = fmt.Sprintf("payment due by %s (%s)", FormatDate(limit), basisText)
			atLimit, _ := sumBy(parts, limit)
			switch {
			case asOf.After(limit) && atLimit < inv.Amount:
				text := fmt.Sprintf("Payment not received in full by %s: IGST with interest on the unrealised %s was payable by %s.", FormatDate(limit), Money(inv.Amount-atLimit, inv.Currency), FormatDate(payBy))
				if out == 0 {
					text += " The money arrived later; ask your adviser about the refund."
				}
				add("red", text, rule96ASvc)
			case out > 0 && DaysBetween(asOf, limit) <= p.DueSoonDays:
				add("amber", fmt.Sprintf("Rule 96A limit in %s, on %s: %s still to come.", plural(DaysBetween(asOf, limit), "day"), FormatDate(limit), Money(out, inv.Currency)), rule96ASvc)
			}
		}
	}

	// ---- rupee values at logged rates ----
	var bookRate *Rate
	if inv.Currency == "INR" {
		r.BookRate, r.BookedINR = "rupee invoice", Rupees(inv.Amount)
	} else if bookRate = lv.rateOn(inv.Currency, invDate); bookRate == nil {
		add("amber", fmt.Sprintf("No %s rate logged on or before %s: rupee value not computed. Log the rate you book this invoice at.", inv.Currency, inv.Date), ruleRates)
	} else {
		r.BookRate = RateText(bookRate.Rate4, bookRate.Per, inv.Currency) + " of " + bookRate.Date
		r.BookedINR = Rupees(Convert(inv.Amount, exp, bookRate.Rate4, bookRate.Per))
		if age := DaysBetween(mustDate(bookRate.Date), invDate); age > p.StaleRateDays {
			add("amber", fmt.Sprintf("The %s rate used is from %s, %s before the invoice. Log the rate for the invoice date if you have it.", inv.Currency, bookRate.Date, plural(age, "day")), ruleRates)
		}
	}
	if realised > 0 {
		r.RealisedINR = Rupees(realisedINR)
		switch {
		case inv.Currency == "INR":
			r.FXDiff = Rupees(0)
		case bookRate != nil:
			r.FXDiff = Rupees(realisedINR - Convert(realised, exp, bookRate.Rate4, bookRate.Per))
		}
	}
	if out > 0 {
		if inv.Currency == "INR" {
			r.EstimateINR, r.EstimateRate = Rupees(out), "rupee invoice"
		} else if now := lv.rateOn(inv.Currency, asOf); now != nil {
			r.EstimateINR = Rupees(Convert(out, exp, now.Rate4, now.Per))
			r.EstimateRate = RateText(now.Rate4, now.Per, inv.Currency) + " of " + now.Date
		} else {
			r.EstimateRate = "no rate logged"
		}
	}

	r.Level = "green"
	if out == 0 {
		r.Level = "done"
	}
	for _, f := range r.Flags {
		if f.Level == "red" {
			r.Level = "red"
			break
		}
		if f.Level == "amber" {
			r.Level = "amber"
		}
	}
	return r
}

func (lv *Live) lutStatus(asOf time.Time, rows []Row) LUTStatus {
	s := LUTStatus{Rule: ruleLUT, Notes: []string{}}
	l, ok := lv.lutCovering(asOf)
	switch {
	case len(lv.LUTs) == 0:
		s.Level, s.Text = "red", "No LUT recorded. Until one is filed, an export invoice needs IGST paid (or a bond)."
	case !ok:
		s.Level, s.Text = "red", fmt.Sprintf("No LUT on record covers %s. An export invoice dated that day would need IGST paid, unless an LUT is filed first.", FormatDate(asOf))
	default:
		_, end, _ := ParseFY(l.FY)
		left := DaysBetween(asOf, end)
		s.Level, s.Text = "green", fmt.Sprintf("Covered by %s, through %s (%s left).", lutText(l), FormatDate(end), plural(left, "day"))
		if left <= lv.Params.LUTRenewDays {
			if next, ok := lv.lutCovering(end.AddDate(0, 0, 1)); ok {
				s.Notes = append(s.Notes, "Next year's is recorded: "+lutText(next)+".")
			} else {
				s.Level = "amber"
				s.Notes = append(s.Notes, "File next year's LUT before the first export invoice of April.")
			}
		}
	}
	var hit []string
	for _, r := range rows {
		for _, f := range r.Flags {
			if f.Level == "red" && (f.Rule == rule96AGoods || f.Rule == rule96ASvc) {
				hit = append(hit, r.Number)
			}
		}
	}
	if len(hit) > 0 {
		if s.Level == "green" {
			s.Level = "amber"
		}
		s.Notes = append(s.Notes, fmt.Sprintf("Rule 96A tax fell due on %s. Unless that tax and interest were paid, the facility to export without IGST is deemed withdrawn until they are (%s). This tool does not record that payment.", strings.Join(hit, ", "), ruleWithdraw))
	}
	return s
}

func (lv *Live) exposure(asOf time.Time, rows []Row) ([]Exposure, []Unallocated) {
	type acc struct {
		n                                      int
		invoiced, realised, out, overdue, free int64
		est                                    int64
		open, missing                          int
	}
	by := map[string]*acc{}
	get := func(c string) *acc {
		if by[c] == nil {
			by[c] = &acc{}
		}
		return by[c]
	}
	for _, r := range rows {
		inv := lv.Invoices[Norm(r.Number)].Invoice
		a := get(inv.Currency)
		a.n++
		a.invoiced += inv.Amount
		a.realised += inv.Amount - r.OutMinor
		a.out += r.OutMinor
		if r.FEMADue != "" && r.OutMinor > 0 && asOf.After(mustDate(r.FEMADue)) {
			a.overdue += r.OutMinor
		}
		if r.OutMinor > 0 {
			a.open++
			if r.EstimateINR == "" {
				a.missing++
			} else if inv.Currency == "INR" {
				a.est += r.OutMinor
			} else {
				now := lv.rateOn(inv.Currency, asOf)
				a.est += Convert(r.OutMinor, currencies[inv.Currency], now.Rate4, now.Per)
			}
		}
	}
	var free []Unallocated
	for _, e := range lv.Receipts {
		rc := e.Receipt
		if mustDate(rc.Date).After(asOf) {
			continue
		}
		left := rc.Amount
		for _, al := range rc.Allocations {
			left -= al.Amount
		}
		if left > 0 {
			get(rc.Currency).free += left
			free = append(free, Unallocated{Seq: e.Seq, Ref: rc.Ref, Date: rc.Date, Amount: Money(left, rc.Currency)})
		}
	}
	codes := make([]string, 0, len(by))
	for c := range by {
		codes = append(codes, c)
	}
	sort.Strings(codes)
	out := []Exposure{}
	for _, c := range codes {
		a := by[c]
		est := Rupees(a.est)
		if a.missing > 0 {
			est = fmt.Sprintf("%s, leaving out %s with no rate logged", est, plural(a.missing, "invoice"))
		}
		if a.missing > 0 && a.missing == a.open {
			est = fmt.Sprintf("not computed: no %s rate logged for %s", c, plural(a.missing, "invoice"))
		}
		if a.out == 0 {
			est = "nothing outstanding"
		}
		out = append(out, Exposure{Currency: c, Invoices: a.n, Invoiced: Money(a.invoiced, c), Realised: Money(a.realised, c),
			Outstanding: Money(a.out, c), Overdue: Money(a.overdue, c), Unallocated: Money(a.free, c), EstimateINR: est})
	}
	if free == nil {
		free = []Unallocated{}
	}
	return out, free
}

// Changes names every invoice whose reading differs between two boards, so a
// correction says what it moves before it is saved.
func Changes(before, after Board) []string {
	index := func(b Board) map[string]Row {
		m := map[string]Row{}
		for _, r := range b.Rows {
			m[Norm(r.Number)] = r
		}
		return m
	}
	was, now := index(before), index(after)
	var out []string
	for k, a := range now {
		w, ok := was[k]
		if !ok {
			out = append(out, fmt.Sprintf("%s: added", a.Number))
			continue
		}
		var diffs []string
		for _, f := range []struct{ name, old, new string }{
			{"amount", w.Amount, a.Amount}, {"realised", w.Realised, a.Realised}, {"FEMA due", w.FEMADue, a.FEMADue},
			{"GST clock", w.GSTClock, a.GSTClock}, {"LUT", w.LUT, a.LUT}, {"booked at", w.BookedINR, a.BookedINR},
			{"rupees received", w.RealisedINR, a.RealisedINR}, {"FX difference", w.FXDiff, a.FXDiff},
			{"outstanding rupee estimate", w.EstimateINR, a.EstimateINR}, {"status", w.Level, a.Level},
		} {
			if f.old != f.new {
				diffs = append(diffs, fmt.Sprintf("%s %s -> %s", f.name, blank(f.old), blank(f.new)))
			}
		}
		if len(diffs) > 0 {
			out = append(out, a.Number+": "+strings.Join(diffs, "; "))
		}
	}
	for k, w := range was {
		if _, ok := now[k]; !ok {
			out = append(out, w.Number+": removed")
		}
	}
	sort.Strings(out)
	if out == nil {
		out = []string{}
	}
	return out
}

func blank(s string) string {
	if s == "" {
		return "(none)"
	}
	return s
}
