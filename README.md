# Export Invoice LUT & FX Realisation Tracker

Part of [Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/), free open-source tools for micro and small businesses in India and the Philippines.

**Explainer:** https://sreenivas-sadhu-prabhakara.github.io/export-invoice-lut-fx-realization/

## What it does

It tracks each export invoice against three things:

- the Letter of Undertaking (LUT) that let it go out without IGST,
- the FEMA deadline for bringing the money home,
- the rule 96A GST clock.

It also converts at exchange rates you log, and flags anything unrealised or overdue.

- **LUT cover by filing date.** An LUT (FORM GST RFD-11) is recorded with its financial year, ARN and filing date. Cover runs from the filing date (or 1 April, if filed earlier) to 31 March. An LUT-route invoice outside that cover is flagged red. The board says whether the as-of date is covered and reminds you before 31 March.
- **The FEMA clock, per invoice.** It runs from the shipment date for goods (or the date of sale from an overseas warehouse) and from the invoice date for services. For exports from 1 October 2026 the period is 9 months, or 12 if invoiced or settled in rupees. A bank extension replaces the due date. For exports before 1 October 2026 the tool asks for the period your AD bank confirms. Until you enter it there is **no due date and the invoice is amber**, never "on time". It flags money due soon, overdue, received late, or still unrealised more than a year after the due date (advance or LC only).
- **The rule 96A GST clock, kept separate.** Goods must leave India within 3 months of the invoice. Service money must arrive within 1 year or the FEMA period, whichever is later (for invoices from 10 July 2024). After that, IGST with interest falls due within 15 days. When that date has passed, the LUT status warns that, unless the tax was paid, the facility is deemed withdrawn (Notification 37/2017, clause (iii)).
- **Rupees at logged rates.** You log rates (rupees per 1 or per 100 units, up to 4 decimals, with their source). Each invoice is booked at the latest rate on or before its date, and a rate more than 7 days older is called out. Rupees received come from the bank advice, so the FX difference against booking is real. The outstanding amount is estimated at the latest rate on or before the as-of date. **With no rate logged, no rupee value is shown, not Rs 0.**
- **Receipts applied to invoices.** One remittance (FIRA/FIRC/advice) can pay several invoices. Each one is checked: same currency, never more than the receipt, never more than the invoice is still owed. A bank reference is recorded once. Money not applied to any invoice is listed on the board.
- **Any date.** Pick an as-of date to look back or ahead. A receipt counts from the day the bank credited it.
- **Per currency.** Invoiced, realised, outstanding, past due, unapplied and the rupee estimate, one block per currency, never added across currencies.
- **CSV and print** of the board.

It is a single Go binary with an embedded local web interface and one JSON data file. It uses only the standard library, makes no outbound network call of any kind, and files nothing.

### An append-only log

Invoices, receipts, rates, LUTs and changes to the periods are all entries in one log, and nothing is edited or deleted:

- A **correction** is a new entry that supersedes the current one.
- A **void** cancels one.
- Both need a reason, and the original stays in the log, marked.
- Before a correction or void is saved, the tool lists every invoice whose reading it would change.
- Every figure on the board is derived by replaying the log. It depends on which entry supersedes which, not on the order they were typed, so a correction recorded late gives the same board as one recorded in order.
- Each entry keeps the time it was recorded, separate from the dates you assert in it.
- On start-up the whole log is re-checked entry by entry. An empty, cut-off, reordered or hand-edited file that no longer checks is refused with the entry number, never opened as an empty log.

The log is not hash-chained, and the tool does not claim to be tamper-evident.

## Who it's for

Small exporters of goods and services and freelancers billing foreign clients, who need one view of LUT cover, FIRCs and realisation deadlines without a compliance team.

## The named rules it implements

Every figure lives in one file, [`internal/ledger/rules.go`](internal/ledger/rules.go). The tool's Rules tab is built from the same list and shows any period you have changed from its sourced value.

| Rule | What the tool does with it | Source | Checked |
|---|---|---|---|
| FEMA (Export and Import of Goods and Services) Regulations 2026, regulation 5(1), as amended 22 September 2026, in force 1 October 2026 | Realise within 9 months of shipment (goods) or invoice (services) | https://www.rbi.org.in/scripts/BS_FemaNotifications.aspx?Id=13277 | Open MSME law check, 22 Dec 2026, confirmed by a second agent |
| Same, first proviso | 12 months where invoiced or settled in Indian rupees | same | same |
| Same, goods sold from an overseas warehouse | 9 months from the date of sale: enter that date as the shipment date | same | same |
| Same, second proviso | The AD bank may extend: the extended date replaces the due date | same | same |
| Same, as amended | Unrealised more than 1 year after the due or extended date: further exports only against full advance or an irrevocable LC | same | same |
| Same, transitional provisions | Exports before 1 October 2026 are referred to the banks: the tool needs the period your bank confirms | same | same |
| CGST Rules 2017, rule 96A(1)(a) | Goods under LUT not exported within 3 months of the invoice: IGST with interest within 15 days after | https://taxinformation.cbic.gov.in/content/html/tax_repository/gst/rules/cgst_rules/active/chapter10/rule96a_v1.00.html | law check, 22 Dec 2026, confirmed |
| CGST Rules 2017, rule 96A(1)(b) | Services: payment within 1 year or the FEMA period with extensions, whichever is later (invoices from 10 July 2024; 1 year before), then 15 days | same | same |
| Notification 37/2017-Central Tax (4 October 2017), clause (ii) | The LUT is furnished "for a financial year", before export: cover from the filing date or 1 April to 31 March | https://www.gstcouncil.gov.in/sites/default/files/2024-04/notfctn-37-central-tax-english.pdf | official text opened, 29 Dec 2026 |
| Same, clause (iii) | If the rule 96A tax and interest are not paid in time, the facility is deemed withdrawn until paid: a warning on the LUT status | same | same |

Tool conventions, not law:

- Months are counted to the same day number, clamped to the end of a shorter month. Money received on the due date counts as in time.
- Amber 30 days before a due date.
- A booking rate older than 7 days is called out.
- LUT reminder 30 days before 31 March.
- Rupees are rounded half up to the paisa. A receipt's rupees are split across its invoices in proportion to the foreign amount, and the last invoice of a fully applied receipt takes the remainder so the split adds up exactly.

All of these periods are editable under Rules & settings. A change is logged and applies to every invoice, old ones included.

## Install and run

You need Go 1.25 or later.

```sh
go build -o export-invoice-lut-fx-realization .
./export-invoice-lut-fx-realization -addr 127.0.0.1:8080 -data ./export-invoice-lut-fx-realization-data.json
```

Open the printed address. Record your LUT first, then a rate for each invoice date, then invoices and receipts.

Tests: `gofmt -l . && go vet ./... && go test ./...`

## Scope and accuracy: what it does NOT do

- **Files nothing, fetches nothing.** No EDPMS, eBRC, GST portal or bank connection, and no rate feed. You type everything.
- **Does not compute the rule 96A tax or interest amount.** It gives the dates, and it does not record whether that tax was paid.
- **Not covered:** the export declaration for services (from October 2026), reductions and write-offs, the Rs 10 lakh self-declaration route, refund claims (Form RFD-01, replaced 1 December 2026), GSTR-1 Table 6A, and bonds instead of an LUT. For EDPMS, eBRC and write-offs see [Export Proceeds Radar](https://sreenivas-sadhu-prabhakara.github.io/export-proceeds-radar-edpms-ebrc/). For the services export declaration and Table 6A see the [Export-of-Services GST & LUT Helper](https://sreenivas-sadhu-prabhakara.github.io/export-services-gst-lut-helper/).
- **Bank charges abroad:** whether charges deducted abroad count towards realisation is for your AD bank. Apply the amount the bank accepts.
- **Settled in rupees:** the tool cannot see how a foreign-currency invoice was settled. Tick the box when it was, and record the receipt in the invoice's currency with the rupees credited: a receipt can only be applied to invoices in its own currency.
- **Old exports:** for shipments or invoices before 1 October 2026 the tool deliberately computes no FEMA due date until you enter the period your bank confirms.
- **Exchange rates are yours.** Which rate applies for your books or for GST is for your accountant. The tool converts with whatever you log.
- **Not advice.** Nothing here makes anyone compliant.

## Your data

One JSON file, written atomically with mode 0600, so only your user account (and an administrator of the machine) can read it. It holds buyer names, amounts, bank references and ARNs. Back it up by copying it. Do not commit it: `*-data.json` is git-ignored.

MIT licensed.
