package results

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/pierow2k/faadb/internal/faafile"
)

// JSONRecord is a JSON-serializable representation of faafile.Record. It
// provides explicit JSON tags with camelCase field names and converts the
// fixed-size OtherNames array to a slice for cleaner output.
type JSONRecord struct {
	// NNumber is the aircraft registration number (tail number), e.g., "N12345".
	NNumber string `json:"nNumber"`
	// SerialNumber is the manufacturer's assigned serial number for the aircraft.
	SerialNumber string `json:"serialNumber"`
	// MfrMdlCode is the FAA-assigned manufacturer model code.
	MfrMdlCode string `json:"mfrMdlCode"`
	// EngMfrMdl is the engine manufacturer and model designation.
	EngMfrMdl string `json:"engMfrMdl"`
	// YearMfr is the year of manufacture as a four-digit string.
	YearMfr string `json:"yearMfr"`
	// TypeRegistrant classifies the registrant type (e.g., Individual, Corporation).
	TypeRegistrant string `json:"typeRegistrant"`
	// Name is the primary registrant's legal name.
	Name string `json:"name"`
	// Street is the first line of the registrant's street address.
	Street string `json:"street"`
	// Street2 is the second line of the registrant's street address, if applicable.
	Street2 string `json:"street2"`
	// City is the registrant's city of residence or business.
	City string `json:"city"`
	// State is the registrant's two-letter state code.
	State string `json:"state"`
	// ZipCode is the registrant's postal ZIP code.
	ZipCode string `json:"zipCode"`
	// Region is the FAA region code where the aircraft is registered.
	Region string `json:"region"`
	// County is the registrant's county name.
	County string `json:"county"`
	// Country is the registrant's three-letter country code.
	Country string `json:"country"`
	// LastActionDate is the date of the most recent action on this record (YYYYMMDD).
	LastActionDate string `json:"lastActionDate"`
	// CertIssueDate is the date the certificate was issued (YYYYMMDD).
	CertIssueDate string `json:"certIssueDate"`
	// Certification is the type of airworthiness certification held.
	Certification string `json:"certification"`
	// TypeAircraft is the aircraft type classification code.
	TypeAircraft string `json:"typeAircraft"`
	// TypeEngine is the engine type classification code.
	TypeEngine string `json:"typeEngine"`
	// StatusCode indicates the current registration status.
	StatusCode string `json:"statusCode"`
	// ModeSCode is the Mode S transponder decimal code.
	ModeSCode string `json:"modeSCode"`
	// FractOwner indicates whether the aircraft has fractional ownership.
	FractOwner string `json:"fractOwner"`
	// AirWorthDate is the date the airworthiness certificate was issued.
	AirWorthDate string `json:"airWorthDate"`
	// OtherNames contains up to four additional registrant names from the FAA record.
	// Only indices 0-3 are populated from the source file.
	OtherNames []string `json:"otherNames"`
	// ExpirationDate is the registration expiration date (YYYYMMDD).
	ExpirationDate string `json:"expirationDate"`
	// UniqueID is the FAA-assigned unique identifier for this record.
	UniqueID string `json:"uniqueId"`
	// KitMfr is the kit manufacturer name for amateur-built aircraft.
	KitMfr string `json:"kitMfr"`
	// KitModel is the kit model designation for amateur-built aircraft.
	KitModel string `json:"kitModel"`
	// ModeSCodeHex is the Mode S transponder code in hexadecimal format.
	ModeSCodeHex string `json:"modeSCodeHex"`
}

// ToJSONRecord converts an faafile.Record into a jsonRecord suitable for
// JSON encoding. Empty strings in the OtherNames array are filtered out,
// and the fixed-size array is converted to a slice.
func ToJSONRecord(record faafile.Record) JSONRecord {
	other := make([]string, 0, len(record.OtherNames))
	for _, name := range record.OtherNames {
		if name != "" {
			other = append(other, name)
		}
	}

	return JSONRecord{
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

// ToJSONRecords converts a slice of faafile.Record to a slice of JSONRecord.
// This prepares the data for serialization by the consumer (e.g., Gin).
func ToJSONRecords(records []faafile.Record) []JSONRecord {
	jsonRecords := make([]JSONRecord, len(records))
	for i, r := range records {
		jsonRecords[i] = ToJSONRecord(r)
	}

	return jsonRecords
}

// ToJSON returns the given aircraft records as formatted JSON. Each record
// is converted to camelCase field names for JSON output. Empty entries in
// the OtherNames array are omitted.
//
// If indent is true, the JSON output is pretty-printed with two-space
// indentation. Otherwise, compact JSON is produced.
//
// Returns an error if JSON marshaling fails.
func ToJSON(records []faafile.Record, indent bool) (string, error) {
	jsonRecords := ToJSONRecords(records)

	var (
		data []byte
		err  error
	)

	if indent {
		data, err = json.MarshalIndent(jsonRecords, "", "  ")
	} else {
		data, err = json.Marshal(jsonRecords)
	}

	if err != nil {
		return "", fmt.Errorf("marshaling JSON: %w", err)
	}

	return string(data), nil
}

// WriteJSON writes the given aircraft records to the provided writer as
// formatted JSON. Each record is converted to camelCase field names for
// JSON output. Empty entries in the OtherNames array are omitted.
//
// The JSON output is pretty-printed with two-space indentation.
//
// Returns an error if JSON marshaling fails or if writing to the writer
// fails.
func WriteJSON(writer io.Writer, records []faafile.Record) error {
	data, err := ToJSON(records, false)
	if err != nil {
		return err
	}

	// _, err = fmt.Fprintln(writer, string(data))
	_, err = fmt.Fprint(writer, data)
	if err != nil {
		return fmt.Errorf("writing output failed: %w", err)
	}

	return nil
}
