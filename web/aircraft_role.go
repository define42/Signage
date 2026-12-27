package main

import (
	"regexp"
	"strings"
)

// Require a flight number after the ICAO operator code to avoid treating
// registrations that start with the same letters as airline callsigns.
var airlineCallsign = regexp.MustCompile(`^[A-Z]{3}[0-9][A-Z0-9]{0,4}$`)

// ADS-B weight categories alone can't distinguish passenger and cargo flights.
// Prefer military status and rotorcraft identification over operator estimates.
func aircraftRole(icaoType, category, flight string, dbFlags uint) string {
	model := strings.ToUpper(strings.TrimSpace(icaoType))
	if dbFlags&1 != 0 { // readsb military database flag
		return "military"
	}
	switch model {
	case "A400", "C17", "C5M", "C30J", "E3CF", "EUFI", "F15", "F16", "F18H",
		"F18S", "F22", "F35", "F35A", "F35B", "F35C", "K35R", "P8":
		return "military"
	}
	if strings.EqualFold(strings.TrimSpace(category), "A7") {
		return "helicopter"
	}
	switch model {
	case "A109", "A139", "A169", "A189", "AS32", "AS50", "AS55", "AS65",
		"B06", "B407", "B412", "EC20", "EC25", "EC30", "EC35", "EC45",
		"EC55", "H160", "H175", "R22", "R44", "R66", "S76", "S92":
		return "helicopter"
	case "A337", "A3ST", "BLCF":
		return "cargo"
	}

	// Dedicated operators can fly the same models as passenger airlines.
	call := strings.ToUpper(strings.TrimSpace(flight))
	if airlineCallsign.MatchString(call) {
		switch call[:3] {
		case "ABR", "BCS", "BOX", "CAO", "CJT", "CKK", "CKS", "CLX", "CSS",
			"DHK", "DHL", "FDX", "GEC", "GTI", "MPH", "PAC", "SQC", "SRR", "TAY", "UPS":
			return "cargo"
		case "EJA", "EJM", "FJO", "NJE", "VJT":
			return "private"
		case "QTR", "THY", "UAE":
			// These airlines also use their callsigns for freighter services.
			switch model {
			case "A321", "A333", "B738", "B77W":
				return "passenger"
			}
		case "AAL", "ACA", "AEE", "AFR", "AUA", "BAW", "BEL", "BTI", "CCA", "CES", "CFG",
			"DAL", "DLH", "DTR", "EDW", "EIN", "EJU", "EUK", "EWG", "EZY", "FIN",
			"FLI", "HOP", "IBE", "ICE", "JAF", "KLC", "KLM", "LHX", "LOT",
			"NOZ", "NSZ", "PIA", "RYR", "SAS", "SWR", "TAP", "TKJ", "TOM", "TRA",
			"TVS", "UAL", "VLG", "WIF", "WZZ":
			return "passenger"
		}
	}

	// Leave mixed-use airframes (e.g. B77L or B763) unknown without
	// stronger evidence. Light aircraft and business jets are estimates.
	switch model {
	case "A19N", "A20N", "A21N", "A319", "A320", "A359", "A35K", "A388", "B37M", "B38M", "B39M",
		"B788", "B789", "B78X", "BCS1", "BCS3", "CRJ9", "E290", "E295", "E75L", "E75S":
		return "passenger"
	case "BE33", "BE36", "C150", "C152", "C172", "C182", "C206", "C210",
		"C25A", "C25B", "C25C", "C510", "C525", "C56X", "C680", "C68A", "C700",
		"CL30", "CL35", "CL60", "DA40", "DA42", "DA62", "E50P", "E55P",
		"F2TH", "F900", "FA7X", "FA8X", "G280", "GL5T", "GL7T", "GLEX",
		"GLF4", "GLF5", "GLF6", "P28A", "P28B", "P28R", "PC12", "PC24",
		"SR20", "SR22", "TBM8", "TBM9":
		return "private"
	}
	return "unknown"
}
