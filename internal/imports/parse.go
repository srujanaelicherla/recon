package imports

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
)

type Mapping struct {
	DateFormat        string `json:"date_format"`
	AmountMode        string `json:"amount_mode"`
	SignConvention    string `json:"sign_convention"`
	DateColumn        string `json:"date_column"`
	ValueDateColumn   string `json:"value_date_column"`
	DescriptionColumn string `json:"description_column"`
	ReferenceColumn   string `json:"reference_column"`
	DebitColumn       string `json:"debit_column"`
	CreditColumn      string `json:"credit_column"`
	AmountColumn      string `json:"amount_column"`
	IndicatorColumn   string `json:"indicator_column"`
}

type Row struct {
	Number      int
	PostedOn    string
	ValueOn     string
	Description string
	Reference   string
	Direction   string
	AmountMinor int64
	Errors      []string
}

func Parse(filename string, body []byte, mapping Mapping) ([]Row, error) {
	name := strings.ToLower(filename)
	if strings.HasSuffix(name, ".xlsx") {
		return parseXLSX(body, mapping)
	}
	return parseCSV(body, mapping)
}

func parseCSV(body []byte, mapping Mapping) ([]Row, error) {
	body = bytes.TrimPrefix(body, []byte{0xEF, 0xBB, 0xBF})
	reader := csv.NewReader(bytes.NewReader(body))
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = true
	records, err := reader.ReadAll()
	if err != nil && err != io.EOF {
		return nil, err
	}
	if err := limitRows(records); err != nil {
		return nil, err
	}
	return mapRecords(records, mapping), nil
}

func parseXLSX(body []byte, mapping Mapping) ([]Row, error) {
	book, err := excelize.OpenReader(bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	defer book.Close()
	sheet := book.GetSheetName(0)
	records, err := book.GetRows(sheet)
	if err != nil {
		return nil, err
	}
	if err := limitRows(records); err != nil {
		return nil, err
	}
	return mapRecords(records, mapping), nil
}

func limitRows(records [][]string) error {
	if len(records) > 5001 {
		return fmt.Errorf("a statement can contain at most 5000 rows")
	}
	return nil
}

func mapRecords(records [][]string, mapping Mapping) []Row {
	if len(records) == 0 {
		return nil
	}
	header := map[string]int{}
	for i, cell := range records[0] {
		header[strings.ToLower(strings.TrimSpace(cell))] = i
	}
	var rows []Row
	for i := 1; i < len(records); i++ {
		if blank(records[i]) {
			continue
		}
		row := Row{Number: len(rows) + 1}
		row.PostedOn, row.Errors = dateCell(cell(records[i], header, mapping.DateColumn), mapping.DateFormat, row.Errors, "posted date")
		if mapping.ValueDateColumn != "" {
			row.ValueOn, row.Errors = dateCell(cell(records[i], header, mapping.ValueDateColumn), mapping.DateFormat, row.Errors, "value date")
		}
		row.Description = strings.TrimSpace(cell(records[i], header, mapping.DescriptionColumn))
		if row.Description == "" {
			row.Errors = append(row.Errors, "Description is required.")
		}
		if utf8.RuneCountInString(row.Description) > 500 {
			row.Errors = append(row.Errors, "Description is too long.")
		}
		row.Reference = strings.TrimSpace(cell(records[i], header, mapping.ReferenceColumn))
		amount, direction, amountErr := amountOf(records[i], header, mapping)
		row.AmountMinor = amount
		row.Direction = direction
		row.Errors = append(row.Errors, amountErr...)
		rows = append(rows, row)
	}
	return rows
}

func amountOf(record []string, header map[string]int, mapping Mapping) (int64, string, []string) {
	switch mapping.AmountMode {
	case "split_columns":
		debit := strings.TrimSpace(cell(record, header, mapping.DebitColumn))
		credit := strings.TrimSpace(cell(record, header, mapping.CreditColumn))
		if debit == "" && credit == "" {
			return 0, "", []string{"Enter an amount in the debit or credit column."}
		}
		if debit != "" && credit != "" {
			return 0, "", []string{"A row cannot have both a debit and a credit."}
		}
		raw := debit
		direction := "debit"
		if credit != "" {
			raw = credit
			direction = "credit"
		}
		amount, err := parseMinor(raw)
		if err != "" {
			return 0, "", []string{err}
		}
		if amount < 0 {
			amount = -amount
		}
		if amount < 1 {
			return 0, "", []string{"The amount must be at least 0.01."}
		}
		return amount, direction, nil
	case "signed_amount", "indicator":
		raw := strings.TrimSpace(cell(record, header, mapping.AmountColumn))
		amount, err := parseMinor(raw)
		if err != "" {
			return 0, "", []string{err}
		}
		direction := "credit"
		if mapping.AmountMode == "signed_amount" {
			negativeDebit := mapping.SignConvention != "negative_is_credit"
			if amount < 0 {
				direction = "debit"
				if !negativeDebit {
					direction = "credit"
				}
			} else if !negativeDebit {
				direction = "debit"
			}
			if mapping.SignConvention != "negative_is_debit" && mapping.SignConvention != "negative_is_credit" {
				return 0, "", []string{"Choose a sign convention for a signed amount column."}
			}
		} else {
			flag := strings.ToUpper(strings.TrimSpace(cell(record, header, mapping.IndicatorColumn)))
			switch flag {
			case "DR", "DEBIT", "D":
				direction = "debit"
			case "CR", "CREDIT", "C":
				direction = "credit"
			default:
				return 0, "", []string{"The indicator must be debit or credit."}
			}
		}
		if amount < 0 {
			amount = -amount
		}
		if amount < 1 {
			return 0, "", []string{"The amount must be at least 0.01."}
		}
		return amount, direction, nil
	default:
		return 0, "", []string{"Choose how the file shows amounts."}
	}
}

func parseMinor(raw string) (int64, string) {
	raw = strings.TrimSpace(raw)
	raw = strings.ReplaceAll(raw, ",", "")
	raw = strings.TrimPrefix(raw, "+")
	negative := false
	if strings.HasPrefix(raw, "(") && strings.HasSuffix(raw, ")") {
		negative = true
		raw = strings.TrimSuffix(strings.TrimPrefix(raw, "("), ")")
	}
	if strings.HasPrefix(raw, "-") {
		negative = true
		raw = strings.TrimPrefix(raw, "-")
	}
	if raw == "" {
		return 0, "The amount is missing."
	}
	whole, frac, found := strings.Cut(raw, ".")
	if !found {
		frac = "00"
	}
	if len(frac) > 2 {
		return 0, "Use at most 2 decimal places."
	}
	for len(frac) < 2 {
		frac += "0"
	}
	if whole == "" {
		whole = "0"
	}
	major, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, "The amount is not a number."
	}
	minor, err := strconv.ParseInt(frac, 10, 64)
	if err != nil {
		return 0, "The amount is not a number."
	}
	value := major*100 + minor
	if negative {
		value = -value
	}
	return value, ""
}

func dateCell(raw, format string, errs []string, label string) (string, []string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", append(errs, label+" is required.")
	}
	layout := map[string]string{
		"YYYY-MM-DD": "2006-01-02",
		"DD/MM/YYYY": "02/01/2006",
		"MM/DD/YYYY": "01/02/2006",
		"DD-MM-YYYY": "02-01-2006",
	}[format]
	if layout == "" {
		return "", append(errs, "Choose a date format.")
	}
	parsed, err := time.Parse(layout, raw)
	if err != nil || parsed.Year() < 2000 || parsed.Year() > 2100 {
		return "", append(errs, label+" does not match "+format+".")
	}
	return parsed.Format("2006-01-02"), errs
}

func cell(record []string, header map[string]int, name string) string {
	if name == "" {
		return ""
	}
	index, ok := header[strings.ToLower(strings.TrimSpace(name))]
	if !ok || index >= len(record) {
		return ""
	}
	return record[index]
}

func blank(record []string) bool {
	for _, item := range record {
		if strings.TrimSpace(item) != "" {
			return false
		}
	}
	return true
}
