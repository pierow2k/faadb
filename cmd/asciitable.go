package cmd

import (
	"fmt"
	"io"
	"strings"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"

	"github.com/pierow2k/nlookup/internal/faadb"
)

func printDetailRecord(cmd *cobra.Command, records []faadb.Record) {
	for i, record := range records {
		printRecordTable(cmd.OutOrStdout(), i+1, record)
	}
}

func printRecordTable(w io.Writer, recordNumber int, record faadb.Record) {
	t := table.NewWriter()

	t.SetStyle(table.StyleDefault)
	t.SetTitle("Record %d", recordNumber)
	t.AppendHeader(table.Row{"Field", "Value"})

	t.AppendRows([]table.Row{
		{"N-Number", formatNNumber(record.NNumber)},
		{"Serial Number", record.SerialNumber},
		{"Manufacturer/Model Code", record.MfrMdlCode},
		{"Engine Manufacturer/Model", record.EngMfrMdl},
		{"Year Manufactured", record.YearMfr},
	})

	t.AppendSeparator()

	t.AppendRows([]table.Row{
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

	t.AppendSeparator()

	t.AppendRows([]table.Row{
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

	t.AppendSeparator()

	t.AppendRows([]table.Row{
		{"Mode S Code", record.ModeSCode},
		{"Mode S Code (Hex)", record.ModeSCodeHex},
		{"Unique ID", record.UniqueID},
		{"Kit Manufacturer", record.KitMfr},
		{"Kit Model", record.KitModel},
	})

	t.AppendSeparator()

	for i, name := range record.OtherNames {
		t.AppendRow(table.Row{
			fmt.Sprintf("Other Name %d", i+1),
			name,
		})
	}

	t.SetColumnConfigs([]table.ColumnConfig{
		{
			Name:     "Field",
			WidthMin: 24,
		},
		{
			Name:     "Value",
			WidthMax: 80,
		},
	})

	fmt.Fprintln(w, t.Render())
}

func formatNNumber(nNumber string) string {
	if nNumber == "" || strings.HasPrefix(strings.ToUpper(nNumber), "N") {
		return nNumber
	}

	return "N" + nNumber
}
