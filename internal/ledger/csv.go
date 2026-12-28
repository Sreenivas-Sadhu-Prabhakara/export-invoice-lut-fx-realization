package ledger

import (
	"encoding/csv"
	"io"
	"strings"
)

// WriteBoardCSV writes the board, one invoice per line, flags joined. A cell
// that a spreadsheet would run as a formula is prefixed with an apostrophe.
func WriteBoardCSV(w io.Writer, b Board) error {
	out := csv.NewWriter(w)
	head := []string{"as of", "status", "invoice", "date", "supply", "shipment", "buyer", "currency", "route", "amount",
		"realised", "outstanding", "expected by", "FEMA basis", "FEMA period", "FEMA due", "GST clock (rule 96A)", "LUT",
		"booking rate", "booked INR", "realised INR", "FX difference INR", "outstanding INR estimate", "estimate rate", "flags"}
	if err := out.Write(head); err != nil {
		return err
	}
	for _, r := range b.Rows {
		var flags []string
		for _, f := range r.Flags {
			flags = append(flags, strings.ToUpper(f.Level)+": "+f.Text+" ["+f.Rule+"]")
		}
		line := []string{b.AsOf, r.Level, r.Number, r.Date, r.Supply, r.ShipDate, r.Buyer, r.Currency, r.Route, r.Amount,
			r.Realised, r.Outstanding, r.ExpectedDate, r.FEMABasis, r.FEMAPeriod, r.FEMADue, r.GSTClock, r.LUT,
			r.BookRate, r.BookedINR, r.RealisedINR, r.FXDiff, r.EstimateINR, r.EstimateRate, strings.Join(flags, " | ")}
		for i, c := range line {
			line[i] = safeCell(c)
		}
		if err := out.Write(line); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

func safeCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}
