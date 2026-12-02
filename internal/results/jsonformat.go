package results

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/pierow2k/faadb/internal/faafile"
)

// JSONRecord is the aircraft registration sent in CLI and HTTP JSON output.
// Field names use camelCase. FAA codes and dates remain strings.
type JSONRecord struct {
	// NNumber is the registration number without the N prefix, such as "12345".
	NNumber string `json:"nNumber"`
	// SerialNumber is the manufacturer's assigned serial number for the aircraft.
	SerialNumber string `json:"serialNumber"`
	// MfrMdlCode identifies the aircraft manufacturer, model, and series.
	MfrMdlCode string `json:"mfrMdlCode"`
	// EngMfrMdl is the FAA code for the engine manufacturer and model.
	EngMfrMdl string `json:"engMfrMdl"`
	// YearMfr is the year of manufacture as a four-digit string.
	YearMfr string `json:"yearMfr"`
	// TypeRegistrant is the FAA code for the registrant type, such as individual or corporation.
	TypeRegistrant string `json:"typeRegistrant"`
	// Name is the first registrant name on the registration application.
	Name string `json:"name"`
	// Street is the first line of the registrant's street address.
	Street string `json:"street"`
	// Street2 is the second line of the registrant's street address, if applicable.
	Street2 string `json:"street2"`
	// City is the city in the registrant's mailing address.
	City string `json:"city"`
	// State is the registrant's two-letter state code.
	State string `json:"state"`
	// ZipCode is the registrant's postal ZIP code.
	ZipCode string `json:"zipCode"`
	// Region is the FAA code for the registrant's region.
	Region string `json:"region"`
	// County is the FAA code for the registrant's mailing county.
	County string `json:"county"`
	// Country is the two-character code for the registrant's mailing country.
	Country string `json:"country"`
	// LastActionDate is the date of the most recent action on this record (YYYYMMDD).
	LastActionDate string `json:"lastActionDate"`
	// CertIssueDate is the date the certificate was issued (YYYYMMDD).
	CertIssueDate string `json:"certIssueDate"`
	// Certification encodes the airworthiness class and approved operations.
	Certification string `json:"certification"`
	// TypeAircraft is the aircraft type classification code.
	TypeAircraft string `json:"typeAircraft"`
	// TypeEngine is the engine type classification code.
	TypeEngine string `json:"typeEngine"`
	// StatusCode indicates the current registration status.
	StatusCode string `json:"statusCode"`
	// ModeSCode is the aircraft transponder address in octal.
	ModeSCode string `json:"modeSCode"`
	// FractOwner is "Y" for fractional ownership and blank otherwise.
	FractOwner string `json:"fractOwner"`
	// AirWorthDate is the recorded airworthiness date.
	AirWorthDate string `json:"airWorthDate"`
	// OtherNames lists the recorded co-owner or partnership names in source order.
	OtherNames []string `json:"otherNames"`
	// ExpirationDate is the registration expiration date (YYYYMMDD).
	ExpirationDate string `json:"expirationDate"`
	// UniqueID is the FAA identifier used to match records across snapshots.
	UniqueID string `json:"uniqueId"`
	// KitMfr is the kit manufacturer name for amateur-built aircraft.
	KitMfr string `json:"kitMfr"`
	// KitModel is the kit model designation for amateur-built aircraft.
	KitModel string `json:"kitModel"`
	// ModeSCodeHex is the Mode S transponder code in hexadecimal format.
	ModeSCodeHex string `json:"modeSCodeHex"`
}

// ToJSONRecord converts record to a [JSONRecord] and skips blank other names.
// When every other name is blank, the slice encodes as an empty JSON array.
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

// ToJSONRecords converts records in input order. Empty input returns a
// non-nil empty slice so the result encodes as a JSON array.
func ToJSONRecords(records []faafile.Record) []JSONRecord {
	jsonRecords := make([]JSONRecord, len(records))
	for i, r := range records {
		jsonRecords[i] = ToJSONRecord(r)
	}

	return jsonRecords
}

// ToJSON encodes records as a JSON array. If indent is true, it uses two
// spaces per indentation level. It returns an empty string on an encoding error.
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

// WriteJSON writes a compact JSON array of records to writer without a
// trailing newline. It returns any encoding or write error.
func WriteJSON(writer io.Writer, records []faafile.Record) error {
	data, err := ToJSON(records, false)
	if err != nil {
		return err
	}

	_, err = fmt.Fprint(writer, data)
	if err != nil {
		return fmt.Errorf("writing output failed: %w", err)
	}

	return nil
}
