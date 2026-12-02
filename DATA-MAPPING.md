# FAA CSV-to-SQLite mapping

`faadb update` downloads the FAA registration archive and extracts `MASTER.txt`,
a comma-delimited file. It normalizes the CSV and checks its SHA-256 against
the last committed snapshot. For changed data, it loads the CSV into a private
SQLite database, then replaces the live `MASTER` table and snapshot metadata in
one transaction. See the [default database paths](README.md#database-location)
by platform. A failed import leaves the previous `MASTER` data in place.

## Field mapping

The importer matches each CSV header to the SQLite column of the same name.
CSV column order can change. Header matching is case-sensitive after removing
the UTF-8 byte-order mark (BOM) and surrounding whitespace. For example,
` KIT MODEL` maps to `KIT MODEL`. The importer skips an unnamed final column
when its values are empty and skips additional named columns outside the mapping.

| Group | CSV headers and SQLite column names |
| --- | --- |
| Aircraft | `N-NUMBER`, `SERIAL NUMBER`, `MFR MDL CODE`, `ENG MFR MDL`, `YEAR MFR`, `TYPE AIRCRAFT`, `TYPE ENGINE`, `KIT MFR`, `KIT MODEL` |
| Registrant | `TYPE REGISTRANT`, `NAME`, `STREET`, `STREET2`, `CITY`, `STATE`, `ZIP CODE`, `REGION`, `COUNTY`, `COUNTRY`, `FRACT OWNER` |
| Additional registrant names | `OTHER NAMES(1)`, `OTHER NAMES(2)`, `OTHER NAMES(3)`, `OTHER NAMES(4)`, `OTHER NAMES(5)` |
| Registration dates and status | `LAST ACTION DATE`, `CERT ISSUE DATE`, `CERTIFICATION`, `STATUS CODE`, `AIR WORTH DATE`, `EXPIRATION DATE` |
| FAA identifier and transponder | `UNIQUE ID`, `MODE S CODE`, `MODE S CODE HEX` |

All 34 fields use SQLite `TEXT`. Normalization trims trailing spaces from
values. Leading zeros survive, dates and codes keep their CSV representation,
and blank fields are stored as empty strings. `UNIQUE ID` must be nonblank and
unique. The transaction log uses it to match records across imports.

SQLite generates `ID`, an integer primary key that records import order. The
table is rebuilt on refresh, so a registration can receive a different `ID`
on the next import.

See pages 1–8 for FAA field definitions and code values. [FAA Aircraft Registration Master File](https://registry.faa.gov/database/ardata.pdf#page=1)

## Troubleshooting

| Error | What to check |
| --- | --- |
| Missing or repeated CSV header | Compare the normalized header with the field list. A renamed or case-changed header can appear to be missing. |
| Malformed CSV row | Check the row cited in the error for quoting and delimiters. Each row must have the same number of fields as the header, including any empty trailing field. |
| Blank or duplicate FAA ID | Check `UNIQUE ID` in the source CSV. A blank value or a repeated ID aborts the import. |
| File size difference exceeds threshold | Compare the new normalized CSV size with `faadb_update_state.csv_bytes`, the size from the last successful import. The guard rejects a difference greater than 20% in either direction when a baseline exists. |

Inspect the schema and count the imported rows using the absolute path printed
by `faadb update`.

```sh
sqlite3 -readonly '/path/to/faa_reg.sqlite' '.schema MASTER'
sqlite3 -readonly '/path/to/faa_reg.sqlite' 'SELECT COUNT(*) FROM MASTER;'
```

When you change the field mapping, update `masterColumns`, which also defines
the search projection. Keep the `scanRecord` destinations in the same order.
[Importer](internal/faafile/import.go) · [Search projection](internal/faafile/search.go)
