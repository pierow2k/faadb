package results

import (
	"encoding/csv"
	"fmt"
	"io"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/pierow2k/faadb/internal/faafile"
)

// writeWithFormat renders a separate table for each record in input order.
// It appends a newline after each rendering and stops at the first write error.
func writeWithFormat(
	writer io.Writer,
	records []faafile.Record,
	render func(table.Writer) string,
) error {
	for index, record := range records {
		table := table.NewWriter()
		buildRecordTable(table, index+1, record)

		output := render(table)
		if _, err := fmt.Fprintln(writer, output); err != nil {
			return fmt.Errorf("writer failed:%w", err)
		}
	}

	return nil
}

// WriteColorTable writes a separate colorized text table for each record.
func WriteColorTable(writer io.Writer, records []faafile.Record) error {
	return writeWithFormat(writer, records, func(Table table.Writer) string {
		Table.SetStyle(table.StyleColoredBright)

		return Table.Render()
	})
}

// WriteTextTable writes a separate plain-text table for each record.
func WriteTextTable(writer io.Writer, records []faafile.Record) error {
	return writeWithFormat(writer, records, func(Table table.Writer) string {
		Table.SetStyle(table.StyleDefault)

		return Table.Render()
	})
}

// WriteCSV writes one CSV table per registration. Each table repeats the
// Field and Value headers and contains one row per displayed field.
func WriteCSV(writer io.Writer, records []faafile.Record) error {
	return writeWithFormat(writer, records, func(Table table.Writer) string {
		return Table.RenderCSV()
	})
}

// WriteTSV writes one tab-separated table per registration, with a header
// and one row per displayed field.
func WriteTSV(writer io.Writer, records []faafile.Record) error {
	return writeWithFormat(writer, records, func(t table.Writer) string {
		return t.RenderTSV()
	})
}

// WriteMarkdown writes one GitHub-flavored Markdown table per registration.
func WriteMarkdown(writer io.Writer, records []faafile.Record) error {
	return writeWithFormat(writer, records, func(Table table.Writer) string {
		return Table.RenderMarkdown()
	})
}

// WriteHTML writes one HTML table per registration and escapes field values.
// Each table has the CSS class "faafile-table".
func WriteHTML(writer io.Writer, records []faafile.Record) error {
	return writeWithFormat(writer, records, func(Table table.Writer) string {
		Table.Style().HTML = table.HTMLOptions{
			CSSClass:    "faafile-table",
			EmptyColumn: "&nbsp;",
			EscapeText:  true,
			Newline:     "<br/>",
		}

		return Table.RenderHTML()
	})
}

// WriteBriefResults writes selected fields as CSV with one header and one
// row per registration. It writes the header even when records is empty.
func WriteBriefResults(writer io.Writer, records []faafile.Record) error {
	output := csv.NewWriter(writer)

	header := []string{
		"N-Number", "ModeSCode", "ModeSCodeHex", "TypeRegistrant", "Name",
		"City", "State", "Zip", "County", "Country", "YearMfr", "MfrMdlCode", "Type",
	}
	if err := output.Write(header); err != nil {
		return fmt.Errorf("write brief CSV header: %w", err)
	}

	for _, record := range records {
		row := []string{
			formatNNumber(record.NNumber), record.ModeSCode, record.ModeSCodeHex, record.TypeRegistrant, record.Name,
			record.City, record.State, record.ZipCode, record.County, record.Country,
			record.YearMfr, record.MfrMdlCode, record.TypeAircraft,
		}
		if err := output.Write(row); err != nil {
			return fmt.Errorf("write brief CSV record: %w", err)
		}
	}

	output.Flush()

	if err := output.Error(); err != nil {
		return fmt.Errorf("flush brief CSV: %w", err)
	}

	return nil
}
