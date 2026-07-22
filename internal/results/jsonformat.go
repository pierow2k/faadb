package results

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/pierow2k/nlookup/internal/faadb"
)

// jsonRecord is a JSON-serializable representation of faadb.Record. It
// provides explicit JSON tags with camelCase field names and converts the
// fixed-size OtherNames array to a slice for cleaner output.
type jsonRecord struct {
	NNumber        string   `json:"nNumber"`
	SerialNumber   string   `json:"serialNumber"`
	MfrMdlCode     string   `json:"mfrMdlCode"`
	EngMfrMdl      string   `json:"engMfrMdl"`
	YearMfr        string   `json:"yearMfr"`
	TypeRegistrant string   `json:"typeRegistrant"`
	Name           string   `json:"name"`
	Street         string   `json:"street"`
	Street2        string   `json:"street2"`
	City           string   `json:"city"`
	State          string   `json:"state"`
	ZipCode        string   `json:"zipCode"`
	Region         string   `json:"region"`
	County         string   `json:"county"`
	Country        string   `json:"country"`
	LastActionDate string   `json:"lastActionDate"`
	CertIssueDate  string   `json:"certIssueDate"`
	Certification  string   `json:"certification"`
	TypeAircraft   string   `json:"typeAircraft"`
	TypeEngine     string   `json:"typeEngine"`
	StatusCode     string   `json:"statusCode"`
	ModeSCode      string   `json:"modeSCode"`
	FractOwner     string   `json:"fractOwner"`
	AirWorthDate   string   `json:"airWorthDate"`
	OtherNames     []string `json:"otherNames"`
	ExpirationDate string   `json:"expirationDate"`
	UniqueID       string   `json:"uniqueId"`
	KitMfr         string   `json:"kitMfr"`
	KitModel       string   `json:"kitModel"`
	ModeSCodeHex   string   `json:"modeSCodeHex"`
}

// toJSONRecord converts an faadb.Record into a jsonRecord suitable for
// JSON encoding. Empty strings in the OtherNames array are filtered out,
// and the fixed-size array is converted to a slice.
func toJSONRecord(record faadb.Record) jsonRecord {
	other := make([]string, 0, len(record.OtherNames))
	for _, name := range record.OtherNames {
		if name != "" {
			other = append(other, name)
		}
	}

	return jsonRecord{
		NNumber:        record.NNumber,
		SerialNumber:   record.SerialNumber,
		MfrMdlCode:     record.MfrMdlCode,
		EngMfrMdl:      record.EngMfrMdl,
		YearMfr:        record.YearMfr,
		TypeRegistrant: record.TypeRegistrant,
		Name:           record.Name,
		Street:         record.Street,
		Street2:        record.Street2,
		City:           record.City,
		State:          record.State,
		ZipCode:        record.ZipCode,
		Region:         record.Region,
		County:         record.County,
		Country:        record.Country,
		LastActionDate: record.LastActionDate,
		CertIssueDate:  record.CertIssueDate,
		Certification:  record.Certification,
		TypeAircraft:   record.TypeAircraft,
		TypeEngine:     record.TypeEngine,
		StatusCode:     record.StatusCode,
		ModeSCode:      record.ModeSCode,
		FractOwner:     record.FractOwner,
		AirWorthDate:   record.AirWorthDate,
		OtherNames:     other,
		ExpirationDate: record.ExpirationDate,
		UniqueID:       record.UniqueID,
		KitMfr:         record.KitMfr,
		KitModel:       record.KitModel,
		ModeSCodeHex:   record.ModeSCodeHex,
	}
}

// WriteJSON writes the given aircraft records to the provided writer as
// formatted JSON. Each record is converted to camelCase field names for
// JSON output. Empty entries in the OtherNames array are omitted.
//
// The JSON output is pretty-printed with two-space indentation.
//
// Returns an error if JSON marshaling fails or if writing to the writer
// fails.
func WriteJSON(writer io.Writer, records []faadb.Record) error {
	jsonRecords := make([]jsonRecord, len(records))
	for i, r := range records {
		jsonRecords[i] = toJSONRecord(r)
	}

	data, err := json.MarshalIndent(jsonRecords, "", "  ")
	if err != nil {
		return fmt.Errorf("marshaling JSON: %w", err)
	}

	_, err = fmt.Fprintln(writer, string(data))
	if err != nil {
		return fmt.Errorf("writing output failed: %w", err)
	}

	return nil
}
