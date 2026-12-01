package loadcmd

// insertSQL inserts a full row into the MASTER table. Column names are quoted
// to handle hyphens/spaces; the number of placeholders matches the column count.
const insertSQL = `
	INSERT INTO MASTER (
		"N-NUMBER", "SERIAL NUMBER", "MFR MDL CODE", "ENG MFR MDL", "YEAR MFR",
		"TYPE REGISTRANT", "NAME", "STREET", "STREET2", "CITY",
		"STATE", "ZIP CODE", "REGION", "COUNTY", "COUNTRY",
		"LAST ACTION DATE", "CERT ISSUE DATE", "CERTIFICATION", "TYPE AIRCRAFT", "TYPE ENGINE",
		"STATUS CODE", "MODE S CODE", "FRACT OWNER", "AIR WORTH DATE", "OTHER NAMES(1)",
		"OTHER NAMES(2)", "OTHER NAMES(3)", "OTHER NAMES(4)", "OTHER NAMES(5)", "EXPIRATION DATE",
		"UNIQUE ID", "KIT MFR", "KIT MODEL", "MODE S CODE HEX"
	) VALUES (
		?, ?, ?, ?, ?,
		?, ?, ?, ?, ?,
		?, ?, ?, ?, ?,
		?, ?, ?, ?, ?,
		?, ?, ?, ?, ?,
		?, ?, ?, ?, ?,
		?, ?, ?, ?
	);
`
