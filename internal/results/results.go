// Package results displays results of an faadb query in a variety of
// output formats.
package results

import (
	"fmt"
	"strings"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/pierow2k/faadb/internal/faafile"
)

// Minimum and Maximum table column widths.
const (
	defaultMinWidth = 24
	defaultMaxWidth = 80
)

// formatNNumber ensures that each nNumber is prefixed with the letter "N".
func formatNNumber(nNumber string) string {
	if nNumber == "" || strings.HasPrefix(strings.ToUpper(nNumber), "N") {
		return nNumber
	}

	return "N" + nNumber
}

// buildRecordTable configures a table.Writer with the data from a single FAA record.
// This function handles the structure and population of the table, separating data
// organization from rendering.
func buildRecordTable(tableData table.Writer, recordNumber int, record faafile.Record) {
	tableData.SetTitle("Record %d", recordNumber)
	tableData.AppendHeader(table.Row{"Field", "Value"})

	appendAircraftDetails(tableData, record)
	appendRegistrantInfo(tableData, record)
	appendCertificationStatus(tableData, record)
	appendTechnicalDetails(tableData, record)
	appendOtherNames(tableData, record.OtherNames[:])

	// Apply column configurations for readability
	tableData.SetColumnConfigs([]table.ColumnConfig{
		{
			Name:     "Field",
			WidthMin: defaultMinWidth,
		},
		{
			Name:     "Value",
			WidthMax: defaultMaxWidth,
		},
	})
}

func appendAircraftDetails(tableData table.Writer, record faafile.Record) {
	tableData.AppendRows([]table.Row{
		{"N-Number", formatNNumber(record.NNumber)},
		{"Serial Number", record.SerialNumber},
		{"Manufacturer/Model Code", record.MfrMdlCode},
		{"Engine Manufacturer/Model", record.EngMfrMdl},
		{"Year Manufactured", record.YearMfr},
	})
	tableData.AppendSeparator()
}

func appendRegistrantInfo(tableData table.Writer, record faafile.Record) {
	tableData.AppendRows([]table.Row{
		{"Registrant Type", record.TypeRegistrant},
		{"Name", record.Name},
		{"Street", record.Street},
		{"Street 2", record.Street2},
		{"City", record.City},
		{"State", record.State},
		{"ZIP Code", record.ZipCode},
		{"County", record.County},
		{"Country", record.Country},
		{"FAA Region", record.Region},
	})
	tableData.AppendSeparator()
}

func appendCertificationStatus(tableData table.Writer, record faafile.Record) {
	tableData.AppendRows([]table.Row{
		{"Last Action Date", record.LastActionDate},
		{"Certificate Issue Date", record.CertIssueDate},
		{"Airworthiness Date", record.AirWorthDate},
		{"Expiration Date", record.ExpirationDate},
		{"Certification", record.Certification},
		{"Aircraft Type", record.TypeAircraft},
		{"Engine Type", record.TypeEngine},
		{"Status Code", record.StatusCode},
		{"Fractional Owner", record.FractOwner},
	})
	tableData.AppendSeparator()
}

func appendTechnicalDetails(tableData table.Writer, record faafile.Record) {
	tableData.AppendRows([]table.Row{
		{"Mode S Code", record.ModeSCode},
		{"Mode S Code (Hex)", record.ModeSCodeHex},
		{"Unique ID", record.UniqueID},
		{"Kit Manufacturer", record.KitMfr},
		{"Kit Model", record.KitModel},
	})
	tableData.AppendSeparator()
}

func appendOtherNames(tableData table.Writer, names []string) {
	for i, name := range names {
		tableData.AppendRow(table.Row{
			fmt.Sprintf("Other Name %d", i+1),
			name,
		})
	}
}
