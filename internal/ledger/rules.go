package ledger

import "fmt"

// This file is the one place every statutory period and every tool convention
// lives. Each figure names where it comes from; the README's rules table and
// the Rules tab are built from the same list.

// Params are the periods the board works to. Every one can be changed by the
// operator, and a change is itself an entry in the append-only log, so the
// history shows which periods were in force when.
type Params struct {
	FEMARegimeStart string `json:"femaRegimeStart"` // first shipment/invoice date the 2026 Regulations' periods apply to
	FEMAMonths      int    `json:"femaMonths"`      // realisation period, foreign-currency exports
	FEMAMonthsINR   int    `json:"femaMonthsINR"`   // invoiced or settled in rupees
	CautionMonths   int    `json:"cautionMonths"`   // unrealised this long after due: advance/LC only

	GoodsExportMonths int    `json:"goodsExportMonths"` // rule 96A: goods must leave India within
	ServicesMonths    int    `json:"servicesMonths"`    // rule 96A: service payment within (or FEMA, later)
	ServicesFEMAFrom  string `json:"servicesFemaFrom"`  // invoices from this date use "later of" the two
	GraceDays         int    `json:"graceDays"`         // rule 96A: days after the limit to pay the tax

	DueSoonDays   int `json:"dueSoonDays"`   // convention: amber this many days before a due date
	StaleRateDays int `json:"staleRateDays"` // convention: a rate older than this is called out
	LUTRenewDays  int `json:"lutRenewDays"`  // convention: amber this many days before 31 March
}

// DefaultParams are the periods as read on the dates given in Sources.
func DefaultParams() Params {
	return Params{
		FEMARegimeStart: "2026-10-01", FEMAMonths: 9, FEMAMonthsINR: 12, CautionMonths: 12,
		GoodsExportMonths: 3, ServicesMonths: 12, ServicesFEMAFrom: "2024-07-10", GraceDays: 15,
		DueSoonDays: 30, StaleRateDays: 7, LUTRenewDays: 30,
	}
}

// Validate refuses periods that cannot be meant.
func (p Params) Validate() error {
	if _, err := ParseDate(p.FEMARegimeStart); err != nil {
		return fmt.Errorf("FEMA regime start: %w", err)
	}
	if _, err := ParseDate(p.ServicesFEMAFrom); err != nil {
		return fmt.Errorf("rule 96A services 'later of' date: %w", err)
	}
	for _, f := range []struct {
		name   string
		v, max int
	}{
		{"FEMA months", p.FEMAMonths, 60}, {"FEMA months (rupee exports)", p.FEMAMonthsINR, 60},
		{"caution months", p.CautionMonths, 60}, {"rule 96A goods months", p.GoodsExportMonths, 24},
		{"rule 96A services months", p.ServicesMonths, 60}, {"rule 96A days to pay", p.GraceDays, 120},
		{"due-soon days", p.DueSoonDays, 365}, {"stale-rate days", p.StaleRateDays, 365},
		{"LUT reminder days", p.LUTRenewDays, 180},
	} {
		if f.v < 1 || f.v > f.max {
			return fmt.Errorf("%s must be between 1 and %d, not %d", f.name, f.max, f.v)
		}
	}
	return nil
}

// Source is one row of the rules table.
type Source struct {
	Rule    string `json:"rule"`
	Figure  string `json:"figure"`
	Param   string `json:"param,omitempty"` // the Params field it sets, if any
	URL     string `json:"url"`
	Checked string `json:"checked"`
	Status  string `json:"status"` // "sourced", "secondary" or "convention"
}

const (
	rbiFEMA  = "https://www.rbi.org.in/scripts/BS_FemaNotifications.aspx?Id=13277"
	cbic96A  = "https://taxinformation.cbic.gov.in/content/html/tax_repository/gst/rules/cgst_rules/active/chapter10/rule96a_v1.00.html"
	notif37  = "https://www.gstcouncil.gov.in/sites/default/files/2024-04/notfctn-37-central-tax-english.pdf"
	checked1 = "22 December 2026 (Open MSME law check, confirmed by a second agent)"
	checked2 = "29 December 2026 (official text opened)"
)

// Sources lists every rule the board applies.
func Sources() []Source {
	return []Source{
		{"FEMA (Export and Import of Goods and Services) Regulations 2026, regulation 5(1), as amended 22 September 2026", "Realise the full export value within 9 months of shipment (goods) or invoice (services), for exports from 1 October 2026", "femaMonths", rbiFEMA, checked1, "sourced"},
		{"Same, first proviso", "12 months where the export is invoiced or settled in Indian rupees", "femaMonthsINR", rbiFEMA, checked1, "sourced"},
		{"Same, transitional provisions", "Exports before 1 October 2026 are left to the AD banks: this tool asks for the period your bank confirms and computes no due date without it", "femaRegimeStart", rbiFEMA, checked1, "sourced"},
		{"Same, goods sold from an overseas warehouse", "9 months from the date of sale from the warehouse: enter that sale date as the shipment date", "", rbiFEMA, checked1, "sourced"},
		{"Same, second proviso", "The AD bank may extend the period: record the extended date on the invoice", "", rbiFEMA, checked1, "sourced"},
		{"Same, as amended (in force 1 October 2026)", "Money still unrealised more than 1 year after the due or extended date: further exports only against full advance or an irrevocable letter of credit", "cautionMonths", rbiFEMA, checked1, "sourced"},
		{"CGST Rules 2017, rule 96A(1)(a)", "Goods exported under LUT must leave India within 3 months of the invoice date, otherwise IGST with interest within 15 days after", "goodsExportMonths", cbic96A, checked1, "sourced"},
		{"CGST Rules 2017, rule 96A(1)(b)", "Services under LUT: payment within 1 year, or the FEMA period with any extension, whichever is later (invoices from 10 July 2024; 1 year before that), otherwise IGST with interest within 15 days after", "servicesMonths", cbic96A, checked1, "sourced"},
		{"CGST Rules 2017, rule 96A(1)", "15 days after the limit to pay the tax with interest", "graceDays", cbic96A, checked1, "sourced"},
		{"CGST Rules 2017, rule 96A(1) with Notification 37/2017-Central Tax, clause (ii)", "The LUT is furnished before export, for a financial year: cover runs from the filing date (or 1 April, if filed earlier) to 31 March", "", notif37, checked2, "sourced"},
		{"Notification 37/2017-Central Tax, clause (iii)", "If the rule 96A tax and interest are not paid in time, the facility of exporting without IGST is deemed withdrawn until they are paid", "", notif37, checked2, "sourced"},
		{"Tool convention", "Months are counted to the same day number, clamped to the end of a shorter month; money received on the due date counts as in time", "", "", "", "convention"},
		{"Tool convention", "Amber this many days before a due date", "dueSoonDays", "", "", "convention"},
		{"Tool convention", "A rate logged more than this many days before the invoice is called out as stale", "staleRateDays", "", "", "convention"},
		{"Tool convention", "LUT renewal reminder this many days before 31 March", "lutRenewDays", "", "", "convention"},
		{"Tool convention", "Rupee values are rounded half up to the paisa; one receipt's rupees are split across its invoices in proportion to the foreign amount, the last invoice of a fully allocated receipt taking the remainder", "", "", "", "convention"},
	}
}
