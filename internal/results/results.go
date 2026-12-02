// Package results formats FAA registration records for CLI and HTTP output.
package results

import (
	"fmt"
	"strings"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/pierow2k/faadb/internal/faafile"
)

const (
	// defaultMinWidth is the minimum display width of the field label column.
	defaultMinWidth = 24
	// defaultMaxWidth caps the display width of the field value column.
	defaultMaxWidth = 80
)

// formatNNumber adds the display prefix N to a non-empty number that lacks
// it. Existing N and n prefixes keep their original case.
func formatNNumber(nNumber string) string {
	if nNumber == "" || strings.HasPrefix(strings.ToUpper(nNumber), "N") {
		return nNumber
	}

	return "N" + nNumber
}

// buildRecordTable lays out one registration as field and value rows.
// recordNumber is its one-based position in the output.
func buildRecordTable(tableData table.Writer, recordNumber int, record faafile.Record) {
	tableData.SetTitle("Record %d", recordNumber)
	tableData.AppendHeader(table.Row{"Field", "Value"})

	appendAircraftDetails(tableData, record)
	appendRegistrantInfo(tableData, record)
	appendCertificationStatus(tableData, record)
	appendTechnicalDetails(tableData, record)
	appendOtherNames(tableData, record.OtherNames[:])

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

// appendAircraftDetails adds aircraft identifiers and manufacturing details, then a separator.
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

// appendRegistrantInfo adds the registrant and mailing address, then a separator.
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

// appendCertificationStatus adds dates and certification and registration codes, then a separator.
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

// appendTechnicalDetails adds transponder codes, the FAA ID, and kit details, then a separator.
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

// appendOtherNames writes the original name slots in order, including empty slots.
func appendOtherNames(tableData table.Writer, names []string) {
	for i, name := range names {
		tableData.AppendRow(table.Row{
			fmt.Sprintf("Other Name %d", i+1),
			name,
		})
	}
}
