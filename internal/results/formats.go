package results

import (
	"encoding/csv"
	"fmt"
	"io"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/pierow2k/faadb/internal/faafile"
)

// writeWithFormat is a generic helper that iterates over records, builds a table
// for each, and renders them using the provided render function. It handles
// writing the final output to the io.Writer.
func writeWithFormat(
	writer io.Writer,
	records []faafile.Record,
	render func(table.Writer) string,
) error {
	for index, record := range records {
		table := table.NewWriter()
		buildRecordTable(table, index+1, record)

		// Render the table for the current record and write to output.
		// We add a newline after each table to separate records visually.
		output := render(table)
		if _, err := fmt.Fprintln(writer, output); err != nil {
			return fmt.Errorf("writer failed:%w", err)
		}
	}

	return nil
}

// WriteColorTable formats and writes the records as a colorized,
// human-readable text table. This is the default output format.
func WriteColorTable(writer io.Writer, records []faafile.Record) error {
	return writeWithFormat(writer, records, func(Table table.Writer) string {
		Table.SetStyle(table.StyleColoredBright)

		return Table.Render()
	})
}

// WriteTextTable formats and writes the records as a plain, non-colorized
// text table. Suitable for environments that do not support ANSI color codes.
func WriteTextTable(writer io.Writer, records []faafile.Record) error {
	return writeWithFormat(writer, records, func(Table table.Writer) string {
		Table.SetStyle(table.StyleDefault)

		return Table.Render()
	})
}

// WriteCSV formats and writes the records as CSV (Comma-Separated Values).
// Note: For structured data like this, CSV output will contain one row per field
// per record, repeating the header for each record block.
func WriteCSV(writer io.Writer, records []faafile.Record) error {
	return writeWithFormat(writer, records, func(Table table.Writer) string {
		return Table.RenderCSV()
	})
}

// WriteTSV formats and writes the records as TSV (Tab-Separated Values).
func WriteTSV(writer io.Writer, records []faafile.Record) error {
	return writeWithFormat(writer, records, func(t table.Writer) string {
		return t.RenderTSV()
	})
}

// WriteMarkdown formats and writes the records as a GitHub-flavored Markdown table.
func WriteMarkdown(writer io.Writer, records []faafile.Record) error {
	return writeWithFormat(writer, records, func(Table table.Writer) string {
		return Table.RenderMarkdown()
	})
}

// WriteHTML formats and writes the records as an HTML table.
// It applies the CSS class "faafile-table" for styling.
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

// WriteBriefResults writes a CSV header and one row per registration.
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
