package results

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/pierow2k/nlookup/internal/faadb"
)

// writeWithFormat is a generic helper that iterates over records, builds a table
// for each, and renders them using the provided render function. It handles
// writing the final output to the io.Writer.
func writeWithFormat(
	writer io.Writer,
	records []faadb.Record,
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
func WriteColorTable(writer io.Writer, records []faadb.Record) error {
	return writeWithFormat(writer, records, func(Table table.Writer) string {
		Table.SetStyle(table.StyleColoredBright)

		return Table.Render()
	})
}

// WriteTextTable formats and writes the records as a plain, non-colorized
// text table. Suitable for environments that do not support ANSI color codes.
func WriteTextTable(writer io.Writer, records []faadb.Record) error {
	return writeWithFormat(writer, records, func(Table table.Writer) string {
		Table.SetStyle(table.StyleDefault)

		return Table.Render()
	})
}

// WriteCSV formats and writes the records as CSV (Comma-Separated Values).
// Note: For structured data like this, CSV output will contain one row per field
// per record, repeating the header for each record block.
func WriteCSV(writer io.Writer, records []faadb.Record) error {
	return writeWithFormat(writer, records, func(Table table.Writer) string {
		return Table.RenderCSV()
	})
}

// WriteTSV formats and writes the records as TSV (Tab-Separated Values).
func WriteTSV(writer io.Writer, records []faadb.Record) error {
	return writeWithFormat(writer, records, func(t table.Writer) string {
		return t.RenderTSV()
	})
}

// WriteMarkdown formats and writes the records as a GitHub-flavored Markdown table.
func WriteMarkdown(writer io.Writer, records []faadb.Record) error {
	return writeWithFormat(writer, records, func(Table table.Writer) string {
		return Table.RenderMarkdown()
	})
}

// WriteHTML formats and writes the records as an HTML table.
// It applies the CSS class "faadb-table" for styling.
func WriteHTML(writer io.Writer, records []faadb.Record) error {
	return writeWithFormat(writer, records, func(Table table.Writer) string {
		Table.Style().HTML = table.HTMLOptions{
			CSSClass:    "faadb-table",
			EmptyColumn: "&nbsp;",
			EscapeText:  true,
			Newline:     "<br/>",
		}

		return Table.RenderHTML()
	})
}

// errWriter wraps an io.Writer and captures the first error encountered.
type errWriter struct {
	w   io.Writer
	err error
}

// Write implements io.Writer. After the first error, all writes become no-ops.
func (ew *errWriter) Write(p []byte) (int, error) {
	if ew.err != nil {
		return 0, ew.err
	}

	n, err := ew.w.Write(p)
	ew.err = err

	return n, fmt.Errorf("write failed:%w", err)
}

// WriteBriefResults writes a smaller subset of records.
func WriteBriefResults(writer io.Writer, records []faadb.Record) error {
	totalRecords := len(records)
	errWrite := &errWriter{w: writer}

	for i, record := range records {
		if totalRecords > 1 {
			_, _ = fmt.Fprintf(errWrite, "--- Record %d of %d ---\n", i+1, totalRecords)
		}

		_, _ = fmt.Fprintf(errWrite, "N-Number: %s\n", formatNNumber(record.NNumber))
		_, _ = fmt.Fprintf(errWrite, "Name:     %s\n", record.Name)
		_, _ = fmt.Fprintf(errWrite, "Location: %s, %s %s\n", record.City, record.State, record.ZipCode)
		_, _ = fmt.Fprintf(errWrite, "Aircraft: %s (%s)\n", record.MfrMdlCode, record.YearMfr)
	}

	return errWrite.err
}

// WriteJSON prints the results as JSON.
func WriteJSON(writer io.Writer, records []faadb.Record) error {
	data, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return fmt.Errorf("marshaling JSON: %w", err)
	}

	errWrite := &errWriter{w: writer}
	_, _ = fmt.Fprintln(errWrite, string(data))

	return errWrite.err
}
